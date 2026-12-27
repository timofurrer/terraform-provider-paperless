// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

func TestMailRuleDataSourceSchemas(t *testing.T) {
	var rresp resource.SchemaResponse
	NewMailRuleResource().Schema(t.Context(), resource.SchemaRequest{}, &rresp)
	for _, d := range []datasource.DataSource{NewMailRuleDataSource(), NewMailRulesDataSource()} {
		var dresp datasource.SchemaResponse
		d.Schema(t.Context(), datasource.SchemaRequest{}, &dresp)
		if diags := dresp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
			t.Error(diags)
		}
	}
	// The data sources return every attribute of the resource.
	got := slices.Sorted(maps.Keys(mailRuleDataSourceAttributes()))
	if want := slices.Sorted(maps.Keys(rresp.Schema.Attributes)); !slices.Equal(got, want) {
		t.Errorf("data source attributes %v, resource attributes %v", got, want)
	}
}

// testAccMailRuleAccount creates a mail account for rules created outside of
// Terraform.
func testAccMailRuleAccount(t *testing.T, c *api.Client) int64 {
	t.Helper()
	return testAccMailCreate(t, c, api.MailAccountsPath, map[string]any{
		"name": testAccName(t, "mail-account"), "imap_server": "imap.example.com", "imap_port": 993, "username": "u", "password": "secret",
	})
}

// TestAccMailRuleDataSource_basic looks up a managed rule by name, compares all
// attributes and uses it in a workflow.
func TestAccMailRuleDataSource_basic(t *testing.T) {
	c := testAccClient(t)
	account := testAccMailRuleAccount(t, c)
	daily := testAccTagCreateUser(t, c)
	family := testAccTagCreateGroup(t, c)
	name := testAccName(t, "mail-rule")
	const res = "paperless_mail_rule.test"
	const ds = "data.paperless_mail_rule.test"

	checks := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(ds, tfjsonpath.New("action"), knownvalue.StringExact("move")),
		statecheck.ExpectKnownValue(ds, tfjsonpath.New("filter_to"), knownvalue.Null()),
		statecheck.ExpectKnownValue(ds, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
	}
	for attr := range mailRuleDataSourceAttributes() {
		checks = append(checks, statecheck.CompareValuePairs(res, tfjsonpath.New(attr), ds, tfjsonpath.New(attr), compare.ValuesSame()))
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_mail_rule", api.MailRulesPath),
		Steps: []tfresource.TestStep{{
			Config: testAccProviderConfig + fmt.Sprintf(`
resource "paperless_mail_rule" "test" {
  name              = %[1]q
  account           = %[2]d
  filter_from       = "billing@example.com"
  action            = "move"
  action_parameter  = "INBOX.Done"
  consumption_scope = "everything"
  pdf_layout        = "html_only"
  order             = 7
  owner             = %[3]d
  change_groups     = [%[4]d]
}

data "paperless_mail_rule" "test" {
  name = paperless_mail_rule.test.name
}

resource "paperless_workflow" "test" {
  name = %[1]q
  trigger {
    type            = "consumption_started"
    filter_mailrule = data.paperless_mail_rule.test.id
  }
  action {
    type         = "assignment"
    assign_title = "from mail"
  }
}
`, name, account, daily, family),
			ConfigStateChecks: checks,
		}},
	})
}

// TestAccMailRuleDataSource_owner looks up rules with the same name owned by
// different users, and lists them.
func TestAccMailRuleDataSource_owner(t *testing.T) {
	c := testAccClient(t)
	account := testAccMailRuleAccount(t, c)
	daily := testAccTagCreateUser(t, c)
	other := testAccTagCreateUser(t, c)
	name := testAccName(t, "mail-rule")
	create := func(owner int64) int64 {
		return testAccMailCreate(t, c, api.MailRulesPath, map[string]any{
			"name": name, "account": account, "folder": "INBOX", "action": 3, "assign_title_from": 1,
			"assign_correspondent_from": 1, "attachment_type": 1, "consumption_scope": 1, "maximum_age": 30, "order": 1,
			"owner": owner,
		})
	}
	dailyRule, otherRule := create(daily), create(other)
	config := func(args string) string {
		return testAccProviderConfig + fmt.Sprintf("\ndata \"paperless_mail_rule\" \"test\" {\n%s\n}\n", args)
	}
	const list = "data.paperless_mail_rules.all"
	listed := func(id, owner int64) tfresource.TestCheckFunc {
		return tfresource.TestCheckTypeSetElemNestedAttrs(list, "mail_rules.*", map[string]string{
			"id":      strconv.FormatInt(id, 10),
			"name":    name,
			"account": strconv.FormatInt(account, 10),
			"action":  "mark_read",
			"owner":   strconv.FormatInt(owner, 10),
		})
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config:      config(fmt.Sprintf("name = %q", name)),
				ExpectError: testAccTagErrorRegexp(fmt.Sprintf("More than one mail rule named %q found", name), "Set owner"),
			},
			{
				Config: config(fmt.Sprintf("name = %q\nowner = %d", name, daily)),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.paperless_mail_rule.test", tfjsonpath.New("id"), knownvalue.Int64Exact(dailyRule)),
				},
			},
			{
				Config:      config(fmt.Sprintf("name = %q", strings.ToUpper(name))),
				ExpectError: testAccTagErrorRegexp(fmt.Sprintf("No mail rule named %q found", strings.ToUpper(name))),
			},
			{
				Config: testAccProviderConfig + `data "paperless_mail_rules" "all" {}`,
				Check: tfresource.ComposeAggregateTestCheckFunc(
					listed(dailyRule, daily),
					listed(otherRule, other),
					testAccCheckSorted(list, "mail_rules", "name"),
				),
			},
		},
	})
}
