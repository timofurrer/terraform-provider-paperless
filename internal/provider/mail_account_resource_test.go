// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

func testAccMailAccountConfig(provider, body string) string {
	return provider + "\nresource \"paperless_mail_account\" \"test\" {\n" + body + "\n}\n"
}

// TestAccMailAccountResource_basic creates a minimal account, updates every
// attribute in place, sends the password only on create and when
// password_wo_version changes, and repairs drift.
func TestAccMailAccountResource_basic(t *testing.T) {
	c := testAccClient(t)
	rec := newTestAccMailRecorder(t)
	admin := testAccTagCallerID(t, c)
	daily := testAccTagCreateUser(t, c)
	other := testAccTagCreateUser(t, c)
	family := testAccTagCreateGroup(t, c)
	name := testAccName(t, "mail-account")
	const addr = "paperless_mail_account.test"
	var id int64
	idSame := statecheck.CompareValue(compare.ValuesSame())

	minimal := func(extra string) string {
		return testAccMailAccountConfig(rec.providerConfig(), fmt.Sprintf(`
  name        = %q
  imap_server = "imap.example.com"
  imap_port   = 993
  username    = "scans@example.com"
%s`, name, extra))
	}
	full := func(password string, version int) string {
		v := ""
		if version > 0 {
			v = fmt.Sprintf("password_wo_version = %d", version)
		}
		return testAccMailAccountConfig(rec.providerConfig(), fmt.Sprintf(`
  name          = "%s-renamed"
  imap_server   = "mail.example.com"
  imap_port     = 143
  imap_security = "starttls"
  username      = "other@example.com"
  character_set = "US-ASCII"
  is_token      = true
  owner         = %d
  view_users    = [%d]
  change_groups = [%d]
  password_wo   = %q
  %s
`, name, daily, other, family, password, v))
	}
	// fullState returns new checks for each step: CompareValue counts its
	// AddStateValue calls.
	fullState := func(extra ...statecheck.StateCheck) []statecheck.StateCheck {
		return append([]statecheck.StateCheck{
			idSame.AddStateValue(addr, tfjsonpath.New("id")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("name"), knownvalue.StringExact(name+"-renamed")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("imap_server"), knownvalue.StringExact("mail.example.com")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("imap_port"), knownvalue.Int64Exact(143)),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("imap_security"), knownvalue.StringExact("starttls")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("username"), knownvalue.StringExact("other@example.com")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("character_set"), knownvalue.StringExact("US-ASCII")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("is_token"), knownvalue.Bool(true)),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(daily)),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet(other)),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("password_wo"), knownvalue.Null()),
		}, extra...)
	}
	update := tfresource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
	}
	empty := tfresource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_mail_account", api.MailAccountsPath),
		Steps: []tfresource.TestStep{
			{
				// 1: minimal configuration: SSL, UTF-8, owned by the caller.
				Config: minimal(`  password_wo = "first-secret"`),
				ConfigStateChecks: []statecheck.StateCheck{
					idSame.AddStateValue(addr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("imap_server"), knownvalue.StringExact("imap.example.com")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("imap_port"), knownvalue.Int64Exact(993)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("imap_security"), knownvalue.StringExact("ssl")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("username"), knownvalue.StringExact("scans@example.com")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("character_set"), knownvalue.StringExact("UTF-8")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("is_token"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(admin)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("password_wo"), knownvalue.Null()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("password_wo_version"), knownvalue.Null()),
				},
				Check: tfresource.ComposeTestCheckFunc(
					testAccTagStoreID(addr, &id),
					rec.checkPasswords("POST password=first-secret"),
					testAccMailCheckAccountAPI(t, func(a api.MailAccount) error {
						if a.IMAPSecurity != 2 || a.AccountType != api.MailAccountTypeIMAP || a.IsToken || a.CharacterSet != "UTF-8" {
							return fmt.Errorf("API mail account: %+v", a)
						}
						return testAccMailPerms(a.Ownership, testAccTagPerms{owner: admin})
					}),
				),
			},
			{
				// 2: every attribute updated in place. The new password_wo
				// is not sent: password_wo_version did not change.
				Config:            full("second-secret", 0),
				ConfigPlanChecks:  update,
				ConfigStateChecks: fullState(),
				Check: tfresource.ComposeTestCheckFunc(
					rec.checkPasswords("PATCH no password"),
					testAccMailCheckAccountAPI(t, func(a api.MailAccount) error {
						if a.Name != name+"-renamed" || a.IMAPServer != "mail.example.com" || a.IMAPPort == nil || *a.IMAPPort != 143 ||
							a.IMAPSecurity != 3 || a.Username != "other@example.com" || a.CharacterSet != "US-ASCII" || !a.IsToken {
							return fmt.Errorf("API mail account not updated: %+v", a)
						}
						return testAccMailPerms(a.Ownership, testAccTagPerms{
							owner: daily, viewUsers: []int64{other}, viewGroups: []int64{family}, changeGroups: []int64{family},
						})
					}),
				),
			},
			{
				// 3: setting password_wo_version sends the password.
				Config:            full("third-secret", 1),
				ConfigPlanChecks:  update,
				ConfigStateChecks: fullState(statecheck.ExpectKnownValue(addr, tfjsonpath.New("password_wo_version"), knownvalue.Int64Exact(1))),
				Check:             rec.checkPasswords("PATCH password=third-secret"),
			},
			{
				// 4: a new password without a version change plans nothing.
				Config:           full("fourth-secret", 1),
				ConfigPlanChecks: empty,
				Check:            rec.checkPasswords(),
			},
			{
				// 5: bumping the version sends the new password.
				Config:            full("fifth-secret", 2),
				ConfigPlanChecks:  update,
				ConfigStateChecks: fullState(statecheck.ExpectKnownValue(addr, tfjsonpath.New("password_wo_version"), knownvalue.Int64Exact(2))),
				Check:             rec.checkPasswords("PATCH password=fifth-secret"),
			},
			{
				ResourceName:            addr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password_wo", "password_wo_version"},
			},
			{
				// 6: a version bump needs the password.
				Config: testAccMailAccountConfig(rec.providerConfig(), fmt.Sprintf(`
  name                = "%s-renamed"
  imap_server         = "mail.example.com"
  imap_port           = 143
  username            = "other@example.com"
  password_wo_version = 3
`, name)),
				PlanOnly:    true,
				ExpectError: testAccTagErrorRegexp("Missing mail account password", "password_wo_version` changed"),
			},
			{
				// 7: back to the minimal configuration: the defaults apply
				// again, the owner stays, the password is not sent.
				Config:           minimal(`  password_wo = "fifth-secret"` + "\n  password_wo_version = 2"),
				ConfigPlanChecks: update,
				ConfigStateChecks: []statecheck.StateCheck{
					idSame.AddStateValue(addr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("imap_security"), knownvalue.StringExact("ssl")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("character_set"), knownvalue.StringExact("UTF-8")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("is_token"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(daily)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet()),
				},
				Check: tfresource.ComposeTestCheckFunc(
					rec.checkPasswords("PATCH no password"),
					testAccMailCheckAccountAPI(t, func(a api.MailAccount) error {
						if a.IMAPSecurity != 2 || a.CharacterSet != "UTF-8" || a.IsToken {
							return fmt.Errorf("API mail account not reset: %+v", a)
						}
						return testAccMailPerms(a.Ownership, testAccTagPerms{owner: daily})
					}),
				),
			},
			{
				// 8: removing password_wo and its version stops managing the
				// password; nothing is sent.
				Config:           minimal(""),
				ConfigPlanChecks: update,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("password_wo_version"), knownvalue.Null()),
				},
				Check: rec.checkPasswords("PATCH no password"),
			},
			{
				// 9: changes made outside of Terraform show up as drift and
				// are reverted, without sending the password.
				PreConfig: testAccMailPatch(t, api.MailAccountsPath, &id, map[string]any{
					"imap_server": "drift.example.com", "imap_security": 1, "character_set": "ISO-8859-1",
				}),
				Config: minimal(""),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("imap_server"), knownvalue.StringExact("imap.example.com")),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("imap_security"), knownvalue.StringExact("ssl")),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("character_set"), knownvalue.StringExact("UTF-8")),
					},
				},
				Check: tfresource.ComposeTestCheckFunc(
					rec.checkPasswords("PATCH no password"),
					testAccMailCheckAccountAPI(t, func(a api.MailAccount) error {
						if a.IMAPServer != "imap.example.com" || a.IMAPSecurity != 2 || a.CharacterSet != "UTF-8" {
							return fmt.Errorf("API mail account not repaired: %+v", a)
						}
						return nil
					}),
				),
			},
		},
	})
}

// TestAccMailAccountResource_import brings an account created outside of
// Terraform, owned by another user and shared, under management. Neither the
// import nor later updates touch its password.
func TestAccMailAccountResource_import(t *testing.T) {
	c := testAccClient(t)
	rec := newTestAccMailRecorder(t)
	daily := testAccTagCreateUser(t, c)
	other := testAccTagCreateUser(t, c)
	family := testAccTagCreateGroup(t, c)
	name := testAccName(t, "mail-account")
	id := testAccMailCreate(t, c, api.MailAccountsPath, map[string]any{
		"name":          name,
		"imap_server":   "imap.example.com",
		"imap_port":     993,
		"imap_security": 2,
		"username":      "scans@example.com",
		"password":      "stored-secret",
		"character_set": "UTF-8",
		"owner":         daily,
		"set_permissions": map[string]any{
			"view":   map[string]any{"users": []int64{other}, "groups": []int64{}},
			"change": map[string]any{"users": []int64{}, "groups": []int64{family}},
		},
	})
	const addr = "paperless_mail_account.test"

	config := func(characterSet string) string {
		return testAccMailAccountConfig(rec.providerConfig(), fmt.Sprintf(`
  name          = %q
  imap_server   = "imap.example.com"
  imap_port     = 993
  imap_security = "ssl"
  username      = "scans@example.com"
  character_set = %q
  owner         = %d
  view_users    = [%d]
  change_groups = [%d]

  # Not sent: password_wo_version is not set.
  password_wo = "not-the-stored-secret"
`, name, characterSet, daily, other, family))
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_mail_account", api.MailAccountsPath),
		Steps: []tfresource.TestStep{
			{
				Config: config("UTF-8") + fmt.Sprintf(`
import {
  to = %s
  id = "%d"
}
`, addr, id),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionNoop)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("id"), knownvalue.Int64Exact(id)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(daily)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("is_token"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet(other)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("password_wo_version"), knownvalue.Null()),
				},
				Check: rec.checkNoWrites(),
			},
			{
				// The import block can go once the account is in the state.
				Config:           config("UTF-8"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				Check:            rec.checkNoWrites(),
			},
			{
				// An update after the import leaves the password alone.
				Config: config("US-ASCII"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				Check: rec.checkPasswords("PATCH no password"),
			},
			// Import steps take the configuration of the previous step (see
			// TestAccTagResource_import).
			{
				ResourceName:            addr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password_wo", "password_wo_version"},
			},
			{
				ResourceName:  addr,
				ImportState:   true,
				ImportStateId: "not-a-number",
				ExpectError:   testAccTagErrorRegexp("expected a numeric object ID"),
			},
		},
	})
}

// TestAccMailAccountResource_oauth refuses to import an OAuth account: the
// API cannot create or repair one.
func TestAccMailAccountResource_oauth(t *testing.T) {
	c := testAccClient(t)
	name := testAccName(t, "mail-oauth")
	id := testAccMailCreate(t, c, api.MailAccountsPath, map[string]any{
		"name":         name,
		"imap_server":  "imap.example.com",
		"imap_port":    993,
		"username":     "scans@example.com",
		"password":     "access-token",
		"is_token":     true,
		"account_type": 2,
	})

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config: testAccMailAccountConfig(testAccProviderConfig, fmt.Sprintf(`
  name        = %q
  imap_server = "imap.example.com"
  imap_port   = 993
  username    = "scans@example.com"
  is_token    = true
`, name)) + fmt.Sprintf(`
import {
  to = paperless_mail_account.test
  id = "%d"
}
`, id),
				ExpectError: testAccTagErrorRegexp("Unsupported mail account type", "gmail_oauth"),
			},
		},
	})
}

// TestAccMailAccountResource_disappears deletes the account outside of
// Terraform: it is created again, with the password.
func TestAccMailAccountResource_disappears(t *testing.T) {
	rec := newTestAccMailRecorder(t)
	name := testAccName(t, "mail-account")
	const addr = "paperless_mail_account.test"
	var id int64
	idDiffers := statecheck.CompareValue(compare.ValuesDiffer())
	config := testAccMailAccountConfig(rec.providerConfig(), fmt.Sprintf(`
  name                = %q
  imap_server         = "imap.example.com"
  imap_port           = 993
  username            = "scans@example.com"
  password_wo         = "secret"
  password_wo_version = 1
`, name))

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_mail_account", api.MailAccountsPath),
		Steps: []tfresource.TestStep{
			{
				Config:            config,
				ConfigStateChecks: []statecheck.StateCheck{idDiffers.AddStateValue(addr, tfjsonpath.New("id"))},
				Check:             tfresource.ComposeTestCheckFunc(testAccTagStoreID(addr, &id), rec.checkPasswords("POST password=secret")),
			},
			{
				PreConfig: testAccMailDelete(t, api.MailAccountsPath, &id),
				Config:    config,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{idDiffers.AddStateValue(addr, tfjsonpath.New("id"))},
				Check:             rec.checkPasswords("POST password=secret"),
			},
		},
	})
}

// TestAccMailAccountResource_validation covers errors reported at plan time.
func TestAccMailAccountResource_validation(t *testing.T) {
	account := func(body string) string {
		return testAccMailAccountConfig(testAccProviderConfig, `
  name        = "invalid"
  imap_server = "imap.example.com"
  username    = "scans@example.com"
`+body)
	}
	steps := []struct {
		config string
		err    *regexp.Regexp
	}{
		{account(`imap_port = 0
  password_wo = "x"`), regexp.MustCompile(`imap_port value must be between 1 and 65535`)},
		{account(`imap_port = 65536
  password_wo = "x"`), regexp.MustCompile(`imap_port value must be between 1 and 65535`)},
		{account(`imap_port = 993
  imap_security = "tls"
  password_wo = "x"`), regexp.MustCompile(`value must be one of`)},
		{account(`imap_port = 993
  password_wo = "**********"`), regexp.MustCompile("must contain a character other than")},
		{account(`imap_port = 993
  password_wo = ""`), regexp.MustCompile("must contain a character other than")},
		{account(`imap_port = 993
  character_set = ""
  password_wo = "x"`), regexp.MustCompile(`string length must be between 1 and 256`)},
		{account(`imap_port = 993`), testAccTagErrorRegexp("Missing mail account password", "needs a password to create")},
		{account(`imap_port = 993
  password_wo_version = 1`), testAccTagErrorRegexp("Missing mail account password")},
	}
	var testSteps []tfresource.TestStep
	for _, s := range steps {
		testSteps = append(testSteps, tfresource.TestStep{Config: s.config, PlanOnly: true, ExpectError: s.err})
	}
	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    testSteps,
	})
}
