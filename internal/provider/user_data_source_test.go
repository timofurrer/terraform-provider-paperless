// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccUserDataSource(t *testing.T) {
	username := testAccName(t, "user-ds")
	group := testAccName(t, "user-ds-group")

	config := testAccProviderConfig + fmt.Sprintf(`
resource "paperless_group" "test" {
  name = %q
}

resource "paperless_user" "test" {
  username         = %q
  email            = "ds@example.com"
  first_name       = "Dana"
  last_name        = "Source"
  is_staff         = true
  groups           = [paperless_group.test.id]
  user_permissions = ["view_tag"]
}

data "paperless_user" "test" {
  username = paperless_user.test.username
}

data "paperless_user" "admin" {
  username = "admin"
}
`, group, username)

	const ds = "data.paperless_user.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_user", "/users/"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "id", "paperless_user.test", "id"),
					resource.TestCheckResourceAttr(ds, "username", username),
					resource.TestCheckResourceAttr(ds, "email", "ds@example.com"),
					resource.TestCheckResourceAttr(ds, "first_name", "Dana"),
					resource.TestCheckResourceAttr(ds, "last_name", "Source"),
					resource.TestCheckResourceAttr(ds, "is_active", "true"),
					resource.TestCheckResourceAttr(ds, "is_staff", "true"),
					resource.TestCheckResourceAttr(ds, "is_superuser", "false"),
					resource.TestCheckResourceAttr(ds, "groups.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(ds, "groups.*", "paperless_group.test", "id"),
					resource.TestCheckResourceAttr(ds, "user_permissions.#", "1"),
					resource.TestCheckTypeSetElemAttr(ds, "user_permissions.*", "view_tag"),
					// The existing superuser of the test instance.
					resource.TestCheckResourceAttrSet("data.paperless_user.admin", "id"),
					resource.TestCheckResourceAttr("data.paperless_user.admin", "is_superuser", "true"),
				),
			},
		},
	})
}

func TestAccUserDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
data "paperless_user" "test" {
  username = %q
}
`, testAccName(t, "user-missing")),
				ExpectError: regexp.MustCompile(`User not found`),
			},
		},
	})
}
