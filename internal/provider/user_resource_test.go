// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"errors"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// testAccCanLogin reports whether the test instance accepts the credentials.
func testAccCanLogin(t *testing.T, username, password string) bool {
	t.Helper()
	_, err := testAccLogin(t.Context(), username, password)
	if err != nil && !errors.Is(err, errLoginRejected) {
		t.Fatal(err)
	}
	return err == nil
}

func testAccCheckLogin(t *testing.T, username, password string, want bool) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if got := testAccCanLogin(t, username, password); got != want {
			return fmt.Errorf("login of %s with password %q: got %v, want %v", username, password, got, want)
		}
		return nil
	}
}

func TestAccUserResource(t *testing.T) {
	username := testAccName(t, "user")
	group := testAccName(t, "user-group")
	const addr = "paperless_user.test"
	const pw1 = "First-Passw0rd-xyz"
	const pw2 = "Second-Passw0rd-xyz"
	const pw3 = "Third-Passw0rd-xyz"

	groups := func(extra string) string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "paperless_group" "test" {
  name        = %q
  permissions = ["view_tag"]
}

resource "paperless_group" "second" {
  name = "%s-2"
}

resource "paperless_user" "test" {
  username = %q
%s}
`, group, group, username, extra)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_user", "/users/"),
		Steps: []resource.TestStep{
			{
				// Minimal: no password, so the account cannot log in yet.
				Config: groups(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(addr, "id"),
					resource.TestCheckResourceAttr(addr, "username", username),
					resource.TestCheckResourceAttr(addr, "email", ""),
					resource.TestCheckResourceAttr(addr, "first_name", ""),
					resource.TestCheckResourceAttr(addr, "last_name", ""),
					resource.TestCheckResourceAttr(addr, "is_active", "true"),
					resource.TestCheckResourceAttr(addr, "is_staff", "false"),
					resource.TestCheckResourceAttr(addr, "is_superuser", "false"),
					resource.TestCheckResourceAttr(addr, "groups.#", "0"),
					resource.TestCheckResourceAttr(addr, "user_permissions.#", "0"),
					resource.TestCheckNoResourceAttr(addr, "password_wo"),
					testAccCheckLogin(t, username, "", false),
				),
			},
			{
				// Update every plain attribute, add groups and a first password.
				Config: groups(fmt.Sprintf(`  email               = "partner@example.com"
  first_name          = "Pat"
  last_name           = "Example"
  is_active           = false
  is_staff            = true
  groups              = [paperless_group.test.id, paperless_group.second.id]
  user_permissions    = ["view_document", "add_tag"]
  password_wo         = %q
  password_wo_version = 1
`, pw1)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "email", "partner@example.com"),
					resource.TestCheckResourceAttr(addr, "first_name", "Pat"),
					resource.TestCheckResourceAttr(addr, "last_name", "Example"),
					resource.TestCheckResourceAttr(addr, "is_active", "false"),
					resource.TestCheckResourceAttr(addr, "is_staff", "true"),
					resource.TestCheckResourceAttr(addr, "groups.#", "2"),
					resource.TestCheckResourceAttr(addr, "user_permissions.#", "2"),
					resource.TestCheckTypeSetElemAttr(addr, "user_permissions.*", "view_document"),
					resource.TestCheckTypeSetElemAttr(addr, "user_permissions.*", "add_tag"),
					resource.TestCheckResourceAttr(addr, "password_wo_version", "1"),
					resource.TestCheckNoResourceAttr(addr, "password_wo"),
				),
			},
			{
				// Re-activate (an inactive user cannot log in) and verify the password.
				Config: groups(fmt.Sprintf(`  email               = "partner@example.com"
  first_name          = "Pat"
  last_name           = "Example"
  is_staff            = true
  is_superuser        = true
  groups              = [paperless_group.test.id]
  user_permissions    = ["view_document", "add_tag"]
  password_wo         = %q
  password_wo_version = 1
`, pw1)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "is_active", "true"),
					resource.TestCheckResourceAttr(addr, "is_superuser", "true"),
					resource.TestCheckResourceAttr(addr, "groups.#", "1"),
					testAccCheckLogin(t, username, pw1, true),
				),
			},
			{
				// A different password without a version bump is not sent.
				Config: groups(fmt.Sprintf(`  email               = "partner@example.com"
  first_name          = "Pat"
  last_name           = "Example"
  is_staff            = true
  is_superuser        = true
  groups              = [paperless_group.test.id]
  user_permissions    = ["view_document", "add_tag"]
  password_wo         = %q
  password_wo_version = 1
`, pw2)),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckLogin(t, username, pw1, true),
					testAccCheckLogin(t, username, pw2, false),
				),
			},
			{
				// Bumping the version sends the new password.
				Config: groups(fmt.Sprintf(`  email               = "partner@example.com"
  first_name          = "Pat"
  last_name           = "Example"
  is_staff            = true
  is_superuser        = true
  groups              = [paperless_group.test.id]
  user_permissions    = ["view_document", "add_tag"]
  password_wo         = %q
  password_wo_version = 2
`, pw3)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "password_wo_version", "2"),
					testAccCheckLogin(t, username, pw1, false),
					testAccCheckLogin(t, username, pw3, true),
				),
			},
			{
				ResourceName:            addr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password_wo", "password_wo_version"},
			},
			{
				// Back to the defaults: the attributes fall back, the password is untouched.
				Config: groups(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "email", ""),
					resource.TestCheckResourceAttr(addr, "is_staff", "false"),
					resource.TestCheckResourceAttr(addr, "is_superuser", "false"),
					resource.TestCheckResourceAttr(addr, "groups.#", "0"),
					resource.TestCheckResourceAttr(addr, "user_permissions.#", "0"),
					testAccCheckLogin(t, username, pw3, true),
				),
			},
			{
				// Deleted outside Terraform: the plan recreates it.
				PreConfig: func() {
					client := testAccClient(t)
					u, err := api.FindUserByUsername(t.Context(), client, username)
					if err != nil {
						t.Fatal(err)
					}
					if err := api.DeleteUser(t.Context(), client, u.ID); err != nil {
						t.Fatal(err)
					}
				},
				Config: groups(""),
				Check:  resource.TestCheckResourceAttrSet(addr, "id"),
			},
		},
	})
}

func TestAccUserResource_weakPassword(t *testing.T) {
	username := testAccName(t, "user-weak")
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_user", "/users/"),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "paperless_user" "test" {
  username    = %q
  password_wo = "a"
}
`, username),
				ExpectError: regexp.MustCompile(`Error creating user[\s\S]*password`),
			},
		},
	})
}

func TestAccUserResource_importInvalidID(t *testing.T) {
	username := testAccName(t, "user-badid")
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_user", "/users/"),
		Steps: []resource.TestStep{
			{Config: testAccProviderConfig + fmt.Sprintf("resource \"paperless_user\" \"test\" {\n  username = %q\n}\n", username)},
			{
				ResourceName:  "paperless_user.test",
				ImportState:   true,
				ImportStateId: "nope",
				ExpectError:   regexp.MustCompile(`expected a numeric object ID`),
			},
		},
	})
}
