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

func TestAccGroupDataSource(t *testing.T) {
	name := testAccName(t, "group-ds")
	other := name + "-other"
	lower := name

	config := testAccProviderConfig + fmt.Sprintf(`
resource "paperless_group" "test" {
  name        = %q
  permissions = ["view_document", "view_tag"]
}

resource "paperless_group" "other" {
  name = %q
}

data "paperless_group" "test" {
  name = paperless_group.test.name
}
`, lower, other)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_group", "/groups/"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.paperless_group.test", "id", "paperless_group.test", "id"),
					resource.TestCheckResourceAttr("data.paperless_group.test", "name", lower),
					resource.TestCheckResourceAttr("data.paperless_group.test", "permissions.#", "2"),
					resource.TestCheckTypeSetElemAttr("data.paperless_group.test", "permissions.*", "view_document"),
					resource.TestCheckTypeSetElemAttr("data.paperless_group.test", "permissions.*", "view_tag"),
				),
			},
		},
	})
}

// TestAccGroupDataSource_exactCase creates two groups whose names differ only
// in case outside of Terraform and expects the exact match.
func TestAccGroupDataSource_exactCase(t *testing.T) {
	base := testAccName(t, "group-case")
	upper := base + "-Abc"
	lower := base + "-abc"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					client := testAccClient(t)
					for _, n := range []string{upper, lower} {
						g, err := api.CreateGroup(t.Context(), client, api.GroupRequest{Name: n, Permissions: []string{}})
						if err != nil {
							t.Fatal(err)
						}
						t.Cleanup(func() { _ = api.DeleteGroup(t.Context(), client, g.ID) })
					}
				},
				Config: testAccProviderConfig + fmt.Sprintf(`
data "paperless_group" "test" {
  name = %q
}
`, lower),
				Check: resource.TestCheckResourceAttr("data.paperless_group.test", "name", lower),
			},
		},
	})
}

func TestAccGroupDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
data "paperless_group" "test" {
  name = %q
}
`, testAccName(t, "group-missing")),
				ExpectError: regexp.MustCompile(`Group not found`),
			},
		},
	})
}
