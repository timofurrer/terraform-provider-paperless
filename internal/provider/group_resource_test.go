// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

func testAccGroupConfig(name, permissions string) string {
	return testAccProviderConfig + fmt.Sprintf(`
resource "paperless_group" "test" {
  name = %q
%s}
`, name, permissions)
}

func TestAccGroupResource(t *testing.T) {
	name := testAccName(t, "group")
	renamed := name + "-renamed"
	const addr = "paperless_group.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_group", "/groups/"),
		Steps: []resource.TestStep{
			{
				// Minimal: only the name; permissions default to empty.
				Config: testAccGroupConfig(name, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(addr, "id"),
					resource.TestCheckResourceAttr(addr, "name", name),
					resource.TestCheckResourceAttr(addr, "permissions.#", "0"),
				),
			},
			{
				// Update permissions and name in place.
				Config: testAccGroupConfig(renamed, `  permissions = ["view_document", "add_tag", "view_tag"]
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "name", renamed),
					resource.TestCheckResourceAttr(addr, "permissions.#", "3"),
					resource.TestCheckTypeSetElemAttr(addr, "permissions.*", "view_document"),
					resource.TestCheckTypeSetElemAttr(addr, "permissions.*", "add_tag"),
					resource.TestCheckTypeSetElemAttr(addr, "permissions.*", "view_tag"),
				),
			},
			{
				// Removing the attribute falls back to the default (no permissions).
				Config: testAccGroupConfig(renamed, ""),
				Check:  resource.TestCheckResourceAttr(addr, "permissions.#", "0"),
			},
			{
				Config: testAccGroupConfig(renamed, `  permissions = ["view_document"]
`),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Deleted outside Terraform: Read drops it from state, the plan recreates it.
				PreConfig: func() {
					client := testAccClient(t)
					g, err := api.FindGroupByName(t.Context(), client, renamed)
					if err != nil {
						t.Fatal(err)
					}
					if err := api.DeleteGroup(t.Context(), client, g.ID); err != nil {
						t.Fatal(err)
					}
				},
				Config: testAccGroupConfig(renamed, `  permissions = ["view_document"]
`),
				Check: resource.TestCheckResourceAttr(addr, "permissions.#", "1"),
			},
		},
	})
}

func TestAccGroupResource_importInvalidID(t *testing.T) {
	name := testAccName(t, "group-badid")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_group", "/groups/"),
		Steps: []resource.TestStep{
			{Config: testAccGroupConfig(name, "")},
			{
				ResourceName:  "paperless_group.test",
				ImportState:   true,
				ImportStateId: "not-a-number",
				ExpectError:   regexp.MustCompile(`expected a numeric object ID`),
			},
		},
	})
}
