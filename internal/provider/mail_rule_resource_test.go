// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// testAccMailRuleAccounts are two mail accounts for rule tests.
func testAccMailRuleAccounts(name string) string {
	return fmt.Sprintf(`
resource "paperless_mail_account" "a" {
  name        = "%[1]s-a"
  imap_server = "imap.example.com"
  imap_port   = 993
  username    = "a@example.com"
  password_wo = "secret"
}

resource "paperless_mail_account" "b" {
  name        = "%[1]s-b"
  imap_server = "imap.example.com"
  imap_port   = 993
  username    = "b@example.com"
  password_wo = "secret"
}
`, name)
}

func testAccMailRuleConfig(name, body string) string {
	return testAccProviderConfig + testAccMailRuleAccounts(name) + "\nresource \"paperless_mail_rule\" \"test\" {\n" + body + "\n}\n"
}

func testAccMailStr(v *string) string {
	if v == nil {
		return "<null>"
	}
	return fmt.Sprintf("%q", *v)
}

// TestAccMailRuleResource_basic creates a minimal rule, updates every
// attribute in place, goes back to the defaults and repairs drift.
func TestAccMailRuleResource_basic(t *testing.T) {
	c := testAccClient(t)
	admin := testAccTagCallerID(t, c)
	daily := testAccTagCreateUser(t, c)
	other := testAccTagCreateUser(t, c)
	family := testAccTagCreateGroup(t, c)
	name := testAccName(t, "mail-rule")
	tag1 := testAccTagCreateTag(t, c, map[string]any{"name": name + "-tag1"})
	tag2 := testAccTagCreateTag(t, c, map[string]any{"name": name + "-tag2"})
	correspondent := testAccMailCreate(t, c, "/correspondents/", map[string]any{"name": name})
	documentType := testAccMailCreate(t, c, "/document_types/", map[string]any{"name": name})
	const addr = "paperless_mail_rule.test"
	var id int64
	idSame := statecheck.CompareValue(compare.ValuesSame())

	minimal := testAccMailRuleConfig(name, fmt.Sprintf(`
  name    = %q
  account = paperless_mail_account.a.id
`, name))
	defaultState := func() []statecheck.StateCheck {
		return []statecheck.StateCheck{
			idSame.AddStateValue(addr, tfjsonpath.New("id")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
			statecheck.CompareValuePairs(addr, tfjsonpath.New("account"), "paperless_mail_account.a", tfjsonpath.New("id"), compare.ValuesSame()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("enabled"), knownvalue.Bool(true)),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("folder"), knownvalue.StringExact("INBOX")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_from"), knownvalue.Null()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_to"), knownvalue.Null()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_subject"), knownvalue.Null()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_body"), knownvalue.Null()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_attachment_filename_include"), knownvalue.Null()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_attachment_filename_exclude"), knownvalue.Null()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("maximum_age"), knownvalue.Int64Exact(30)),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("action"), knownvalue.StringExact("mark_read")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("action_parameter"), knownvalue.Null()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("assign_title_from"), knownvalue.StringExact("subject")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("assign_tags"), testAccTagIDSet()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("assign_correspondent_from"), knownvalue.StringExact("nothing")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("assign_correspondent"), knownvalue.Null()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("assign_document_type"), knownvalue.Null()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("assign_owner_from_rule"), knownvalue.Bool(true)),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("order"), knownvalue.Int64Exact(0)),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("attachment_type"), knownvalue.StringExact("attachments_only")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("consumption_scope"), knownvalue.StringExact("attachments_only")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("pdf_layout"), knownvalue.StringExact("system_default")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("stop_processing"), knownvalue.Bool(false)),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet()),
		}
	}
	// checkDefaultsAPI checks what the server stores for the minimal
	// configuration.
	checkDefaultsAPI := func(owner int64) func(api.MailRule) error {
		return func(r api.MailRule) error {
			for what, v := range map[string]*string{
				"filter_from": r.FilterFrom, "filter_to": r.FilterTo, "filter_subject": r.FilterSubject,
				"filter_body": r.FilterBody, "filter_attachment_filename_include": r.FilterAttachmentFilenameInclude,
				"filter_attachment_filename_exclude": r.FilterAttachmentFilenameExclude,
			} {
				if v != nil && *v != "" {
					return fmt.Errorf("API %s = %s, want none", what, testAccMailStr(v))
				}
			}
			if !r.Enabled || r.Folder != "INBOX" || r.MaximumAge != 30 || r.Action != 3 ||
				(r.ActionParameter != nil && *r.ActionParameter != "") || r.AssignTitleFrom != 1 || len(r.AssignTags) != 0 ||
				r.AssignCorrespondentFrom != 1 || r.AssignCorrespondent != nil || r.AssignDocumentType != nil ||
				!r.AssignOwnerFromRule || r.Order != 0 || r.AttachmentType != 1 || r.ConsumptionScope != 1 || r.PdfLayout != 0 ||
				r.StopProcessing {
				return fmt.Errorf("API mail rule not at the defaults: %+v", r)
			}
			return testAccMailPerms(r.Ownership, testAccTagPerms{owner: owner})
		}
	}
	update := tfresource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_mail_rule", api.MailRulesPath),
		Steps: []tfresource.TestStep{
			{
				// 1: minimal configuration: the server defaults.
				Config: minimal,
				ConfigStateChecks: append(defaultState(),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(admin))),
				Check: tfresource.ComposeTestCheckFunc(
					testAccTagStoreID(addr, &id),
					testAccMailCheckRuleAPI(t, checkDefaultsAPI(admin)),
				),
			},
			{
				// 2: every attribute updated in place.
				Config: testAccMailRuleConfig(name, fmt.Sprintf(`
  name                               = "%s-renamed"
  account                            = paperless_mail_account.b.id
  enabled                            = false
  folder                             = "INBOX.Invoices"
  filter_from                        = "billing@example.com"
  filter_to                          = "scans@example.com"
  filter_subject                     = "Invoice"
  filter_body                        = "amount due"
  filter_attachment_filename_include = "*.pdf,*invoice*"
  filter_attachment_filename_exclude = "*logo*"
  maximum_age                        = 0
  action                             = "move"
  action_parameter                   = "INBOX.Done"
  assign_title_from                  = "attachment_filename"
  assign_tags                        = %s
  assign_correspondent_from          = "custom"
  assign_correspondent               = %d
  assign_document_type               = %d
  assign_owner_from_rule             = false
  order                              = -5
  attachment_type                    = "everything"
  consumption_scope                  = "everything"
  pdf_layout                         = "html_only"
  stop_processing                    = true
  owner                              = %d
  view_users                         = [%d]
  change_groups                      = [%d]
`, name, testAccTagIDs(tag1, tag2), correspondent, documentType, daily, other, family)),
				ConfigPlanChecks: update,
				ConfigStateChecks: []statecheck.StateCheck{
					idSame.AddStateValue(addr, tfjsonpath.New("id")),
					statecheck.CompareValuePairs(addr, tfjsonpath.New("account"), "paperless_mail_account.b", tfjsonpath.New("id"), compare.ValuesSame()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("name"), knownvalue.StringExact(name+"-renamed")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("enabled"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("folder"), knownvalue.StringExact("INBOX.Invoices")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_from"), knownvalue.StringExact("billing@example.com")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_to"), knownvalue.StringExact("scans@example.com")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_subject"), knownvalue.StringExact("Invoice")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_body"), knownvalue.StringExact("amount due")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_attachment_filename_include"), knownvalue.StringExact("*.pdf,*invoice*")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_attachment_filename_exclude"), knownvalue.StringExact("*logo*")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("maximum_age"), knownvalue.Int64Exact(0)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("action"), knownvalue.StringExact("move")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("action_parameter"), knownvalue.StringExact("INBOX.Done")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("assign_title_from"), knownvalue.StringExact("attachment_filename")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("assign_tags"), testAccTagIDSet(tag1, tag2)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("assign_correspondent_from"), knownvalue.StringExact("custom")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("assign_correspondent"), knownvalue.Int64Exact(correspondent)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("assign_document_type"), knownvalue.Int64Exact(documentType)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("assign_owner_from_rule"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("order"), knownvalue.Int64Exact(-5)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("attachment_type"), knownvalue.StringExact("everything")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("consumption_scope"), knownvalue.StringExact("everything")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("pdf_layout"), knownvalue.StringExact("html_only")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("stop_processing"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(daily)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet(other)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
				},
				Check: testAccMailCheckRuleAPI(t, func(r api.MailRule) error {
					tags := slices.Sorted(slices.Values(r.AssignTags))
					if r.Name != name+"-renamed" || r.Enabled || r.Folder != "INBOX.Invoices" ||
						testAccMailStr(r.FilterFrom) != `"billing@example.com"` || testAccMailStr(r.FilterTo) != `"scans@example.com"` ||
						testAccMailStr(r.FilterSubject) != `"Invoice"` || testAccMailStr(r.FilterBody) != `"amount due"` ||
						testAccMailStr(r.FilterAttachmentFilenameInclude) != `"*.pdf,*invoice*"` ||
						testAccMailStr(r.FilterAttachmentFilenameExclude) != `"*logo*"` || r.MaximumAge != 0 || r.Action != 2 ||
						testAccMailStr(r.ActionParameter) != `"INBOX.Done"` || r.AssignTitleFrom != 2 ||
						!slices.Equal(tags, slices.Sorted(slices.Values([]int64{tag1, tag2}))) || r.AssignCorrespondentFrom != 4 ||
						r.AssignCorrespondent == nil || *r.AssignCorrespondent != correspondent ||
						r.AssignDocumentType == nil || *r.AssignDocumentType != documentType || r.AssignOwnerFromRule ||
						r.Order != -5 || r.AttachmentType != 2 || r.ConsumptionScope != 3 || r.PdfLayout != 3 || !r.StopProcessing {
						return fmt.Errorf("API mail rule not updated: %+v", r)
					}
					return testAccMailPerms(r.Ownership, testAccTagPerms{
						owner: daily, viewUsers: []int64{other}, viewGroups: []int64{family}, changeGroups: []int64{family},
					})
				}),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// 3: tag action with an Apple Mail color, correspondent from
				// the sender, and filters set to "" explicitly: they stay ""
				// without a diff.
				Config: testAccMailRuleConfig(name, fmt.Sprintf(`
  name                      = %q
  account                   = paperless_mail_account.a.id
  action                    = "tag"
  action_parameter          = "apple:green"
  assign_correspondent_from = "email"
  consumption_scope         = "eml_only"
  pdf_layout                = "text_html"
  filter_from               = ""
  filter_subject            = ""
  owner                     = %d
`, name, daily)),
				ConfigPlanChecks: update,
				ConfigStateChecks: []statecheck.StateCheck{
					idSame.AddStateValue(addr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("action"), knownvalue.StringExact("tag")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("action_parameter"), knownvalue.StringExact("apple:green")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("assign_correspondent_from"), knownvalue.StringExact("email")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("assign_correspondent"), knownvalue.Null()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("consumption_scope"), knownvalue.StringExact("eml_only")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("pdf_layout"), knownvalue.StringExact("text_html")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_from"), knownvalue.StringExact("")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_subject"), knownvalue.StringExact("")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_to"), knownvalue.Null()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("assign_tags"), testAccTagIDSet()),
				},
				Check: testAccMailCheckRuleAPI(t, func(r api.MailRule) error {
					if r.Action != 5 || testAccMailStr(r.ActionParameter) != `"apple:green"` || r.AssignCorrespondentFrom != 2 ||
						r.AssignCorrespondent != nil || r.ConsumptionScope != 2 || r.PdfLayout != 1 ||
						testAccMailStr(r.FilterFrom) != `""` || r.FilterTo != nil || len(r.AssignTags) != 0 {
						return fmt.Errorf("API mail rule not updated: %+v", r)
					}
					return nil
				}),
			},
			{
				// 4: back to the minimal configuration: everything returns to
				// the defaults, the owner stays.
				Config:           minimal,
				ConfigPlanChecks: update,
				ConfigStateChecks: append(defaultState(),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(daily))),
				Check: testAccMailCheckRuleAPI(t, checkDefaultsAPI(daily)),
			},
			{
				// 5: changes made outside of Terraform show up as drift and
				// are reverted. A filter of "" (stored by clients that send
				// empty form fields) is the same as none and no drift.
				PreConfig: testAccMailPatch(t, api.MailRulesPath, &id, map[string]any{
					"maximum_age": 90, "assign_tags": []int64{tag1}, "filter_from": "", "filter_body": "",
					"action": 1, "action_parameter": "",
				}),
				Config: minimal,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("maximum_age"), knownvalue.Int64Exact(30)),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("assign_tags"), testAccTagIDSet()),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("action"), knownvalue.StringExact("mark_read")),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("filter_from"), knownvalue.Null()),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("action_parameter"), knownvalue.Null()),
					},
				},
				ConfigStateChecks: append(defaultState(),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(daily))),
				Check: testAccMailCheckRuleAPI(t, checkDefaultsAPI(daily)),
			},
		},
	})
}

// TestAccMailRuleResource_import covers the use case the resources were
// built for: an IMAP account and a rule that deletes processed mails, owned
// by a non-admin user and set up outside of Terraform, imported without
// changes. Nothing is written, so the account's password stays.
func TestAccMailRuleResource_import(t *testing.T) {
	c := testAccClient(t)
	rec := newTestAccMailRecorder(t)
	daily := testAccTagCreateUser(t, c)
	name := testAccName(t, "mail-scans")
	tag := testAccTagCreateTag(t, c, map[string]any{"name": name, "owner": daily})
	accountID := testAccMailCreate(t, c, api.MailAccountsPath, map[string]any{
		"name":          name,
		"imap_server":   "imap.example.com",
		"imap_port":     993,
		"imap_security": 2,
		"username":      "scans@example.com",
		"password":      "stored-secret",
		"character_set": "UTF-8",
		"owner":         daily,
	})
	ruleID := testAccMailCreate(t, c, api.MailRulesPath, map[string]any{
		"name":                      name,
		"account":                   accountID,
		"folder":                    "INBOX",
		"maximum_age":               7,
		"action":                    1,
		"assign_title_from":         1,
		"assign_correspondent_from": 1,
		"assign_tags":               []int64{tag},
		"assign_owner_from_rule":    true,
		"attachment_type":           1,
		"consumption_scope":         1,
		"pdf_layout":                0,
		"order":                     1,
		"enabled":                   true,
		"stop_processing":           false,
		"owner":                     daily,
	})
	const account = "paperless_mail_account.scans"
	const rule = "paperless_mail_rule.scans"

	config := rec.providerConfig() + fmt.Sprintf(`
resource "paperless_mail_account" "scans" {
  name          = %[1]q
  imap_server   = "imap.example.com"
  imap_port     = 993
  imap_security = "ssl"
  username      = "scans@example.com"
  character_set = "UTF-8"
  password_wo   = "not-the-stored-secret"
  owner         = %[2]d
}

resource "paperless_mail_rule" "scans" {
  name                      = %[1]q
  account                   = paperless_mail_account.scans.id
  folder                    = "INBOX"
  maximum_age               = 7
  action                    = "delete"
  assign_title_from         = "subject"
  assign_correspondent_from = "nothing"
  assign_tags               = [%[3]d]
  assign_owner_from_rule    = true
  attachment_type           = "attachments_only"
  consumption_scope         = "attachments_only"
  pdf_layout                = "system_default"
  order                     = 1
  enabled                   = true
  stop_processing           = false
  owner                     = %[2]d
}
`, name, daily, tag)
	noop := tfresource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{
			plancheck.ExpectResourceAction(account, plancheck.ResourceActionNoop),
			plancheck.ExpectResourceAction(rule, plancheck.ResourceActionNoop),
		},
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: tfresource.ComposeTestCheckFunc(
			testAccCheckDestroyed(t, "paperless_mail_rule", api.MailRulesPath),
			testAccCheckDestroyed(t, "paperless_mail_account", api.MailAccountsPath),
		),
		Steps: []tfresource.TestStep{
			{
				Config: config + fmt.Sprintf(`
import {
  to = %s
  id = "%d"
}

import {
  to = %s
  id = "%d"
}
`, account, accountID, rule, ruleID),
				ConfigPlanChecks: noop,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(account, tfjsonpath.New("id"), knownvalue.Int64Exact(accountID)),
					statecheck.ExpectKnownValue(rule, tfjsonpath.New("id"), knownvalue.Int64Exact(ruleID)),
					statecheck.ExpectKnownValue(rule, tfjsonpath.New("account"), knownvalue.Int64Exact(accountID)),
					statecheck.ExpectKnownValue(rule, tfjsonpath.New("action_parameter"), knownvalue.Null()),
					statecheck.ExpectKnownValue(rule, tfjsonpath.New("filter_from"), knownvalue.Null()),
				},
				Check: rec.checkNoWrites(),
			},
			{
				Config:           config,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				Check:            rec.checkNoWrites(),
			},
			// Import steps take the configuration of the previous step (see
			// TestAccTagResource_import).
			{
				ResourceName:            account,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password_wo", "password_wo_version"},
			},
			{
				ResourceName:      rule,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:  rule,
				ImportState:   true,
				ImportStateId: "0",
				ExpectError:   testAccTagErrorRegexp("expected a numeric object ID"),
			},
		},
	})
}

// TestAccMailRuleResource_disappears deletes the rule outside of Terraform,
// then its account (which deletes the rule with it): both are created again.
func TestAccMailRuleResource_disappears(t *testing.T) {
	name := testAccName(t, "mail-rule")
	const addr = "paperless_mail_rule.test"
	const accountAddr = "paperless_mail_account.a"
	var ruleID, accountID int64
	idDiffers := statecheck.CompareValue(compare.ValuesDiffer())
	config := testAccMailRuleConfig(name, fmt.Sprintf(`
  name    = %q
  account = paperless_mail_account.a.id
`, name))

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_mail_rule", api.MailRulesPath),
		Steps: []tfresource.TestStep{
			{
				Config:            config,
				ConfigStateChecks: []statecheck.StateCheck{idDiffers.AddStateValue(addr, tfjsonpath.New("id"))},
				Check:             testAccTagStoreID(addr, &ruleID),
			},
			{
				PreConfig: testAccMailDelete(t, api.MailRulesPath, &ruleID),
				Config:    config,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate),
						plancheck.ExpectResourceAction(accountAddr, plancheck.ResourceActionNoop),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{idDiffers.AddStateValue(addr, tfjsonpath.New("id"))},
				Check:             testAccTagStoreID(accountAddr, &accountID),
			},
			{
				PreConfig: testAccMailDelete(t, api.MailAccountsPath, &accountID),
				Config:    config,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate),
						plancheck.ExpectResourceAction(accountAddr, plancheck.ResourceActionCreate),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					idDiffers.AddStateValue(addr, tfjsonpath.New("id")),
					statecheck.CompareValuePairs(addr, tfjsonpath.New("account"), accountAddr, tfjsonpath.New("id"), compare.ValuesSame()),
				},
			},
		},
	})
}

// TestAccMailRuleResource_validation covers errors reported at plan time.
func TestAccMailRuleResource_validation(t *testing.T) {
	rule := func(body string) string {
		return testAccProviderConfig + `
resource "paperless_mail_rule" "test" {
  name    = "invalid"
  account = 1
` + body + "\n}\n"
	}
	steps := []struct {
		config string
		err    *regexp.Regexp
	}{
		{rule(`action = "move"`), testAccTagErrorRegexp("Missing action parameter", "The `move` action needs `action_parameter`")},
		{rule(`action = "tag"
  action_parameter = ""`), testAccTagErrorRegexp("Missing action parameter", "The `tag` action needs")},
		{rule(`action = "delete"
  action_parameter = "INBOX.Done"`), testAccTagErrorRegexp("Action parameter not used")},
		{rule(`action_parameter = "INBOX.Done"`), testAccTagErrorRegexp("Action parameter not used", "not by `mark_read`")},
		{rule(`action = "tag"
  action_parameter = "apple:pink"`), testAccTagErrorRegexp("Invalid Apple Mail tag")},
		{rule(`assign_correspondent_from = "custom"`), testAccTagErrorRegexp("Missing correspondent")},
		{rule(`assign_correspondent = 3`), testAccTagErrorRegexp("Correspondent not used")},
		{rule(`maximum_age = 40000`), regexp.MustCompile(`maximum_age value must be between 0 and 32767`)},
		{rule(`order = 40000`), regexp.MustCompile(`order value must be between -32768 and 32767`)},
		{rule(`action = "archive"`), regexp.MustCompile(`value must be one of`)},
		{rule(`pdf_layout = "default"`), regexp.MustCompile(`value must be one of`)},
		{rule(`folder = ""`), regexp.MustCompile(`string length must be between 1 and 256`)},
		{rule(`assign_tags = [0]`), regexp.MustCompile(`must be at least 1`)},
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
