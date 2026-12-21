// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// TestAccMailAccountDataSource_basic looks up a managed account by name and
// compares all attributes, and an OAuth account set up outside of Terraform.
func TestAccMailAccountDataSource_basic(t *testing.T) {
	c := testAccClient(t)
	daily := testAccTagCreateUser(t, c)
	family := testAccTagCreateGroup(t, c)
	name := testAccName(t, "mail-account")
	oauth := testAccName(t, "mail-oauth")
	testAccMailCreate(t, c, api.MailAccountsPath, map[string]any{
		"name":         oauth,
		"imap_server":  "imap.example.com",
		"imap_port":    993,
		"username":     "scans@example.com",
		"password":     "access-token",
		"is_token":     true,
		"account_type": 3,
	})
	const res = "paperless_mail_account.test"
	const ds = "data.paperless_mail_account.test"

	compareAll := []statecheck.StateCheck{}
	for _, attr := range []string{
		"id", "name", "imap_server", "imap_port", "imap_security", "username", "character_set", "is_token",
		"owner", "view_users", "view_groups", "change_users", "change_groups",
	} {
		compareAll = append(compareAll, statecheck.CompareValuePairs(res, tfjsonpath.New(attr), ds, tfjsonpath.New(attr), compare.ValuesSame()))
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_mail_account", api.MailAccountsPath),
		Steps: []tfresource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "paperless_mail_account" "test" {
  name          = %q
  imap_server   = "imap.example.com"
  imap_port     = 143
  imap_security = "starttls"
  username      = "scans@example.com"
  character_set = "US-ASCII"
  password_wo   = "secret"
  owner         = %d
  change_groups = [%d]
}

data "paperless_mail_account" "test" {
  name = paperless_mail_account.test.name
}

data "paperless_mail_account" "oauth" {
  name = %q
}
`, name, daily, family, oauth),
				ConfigStateChecks: append(compareAll,
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("account_type"), knownvalue.StringExact("imap")),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("imap_security"), knownvalue.StringExact("starttls")),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
					statecheck.ExpectKnownValue("data.paperless_mail_account.oauth", tfjsonpath.New("account_type"), knownvalue.StringExact("outlook_oauth")),
					statecheck.ExpectKnownValue("data.paperless_mail_account.oauth", tfjsonpath.New("is_token"), knownvalue.Bool(true)),
				),
			},
		},
	})
}

// TestAccMailAccountDataSource_notFound: names are case-sensitive.
func TestAccMailAccountDataSource_notFound(t *testing.T) {
	c := testAccClient(t)
	name := testAccName(t, "mail-account")
	testAccMailCreate(t, c, api.MailAccountsPath, map[string]any{
		"name": name, "imap_server": "imap.example.com", "imap_port": 993, "username": "u", "password": "secret",
	})

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
data "paperless_mail_account" "test" {
  name = %q
}
`, strings.ToUpper(name)),
				ExpectError: testAccTagErrorRegexp(fmt.Sprintf("No mail account named %q found", strings.ToUpper(name))),
			},
		},
	})
}
