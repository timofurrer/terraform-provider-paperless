// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

const testAccSavedViewAddr = "paperless_saved_view.test"

func testAccSavedViewConfig(body string) string {
	return testAccProviderConfig + "\nresource \"paperless_saved_view\" \"test\" {\n" + body + "\n}\n"
}

// testAccSavedViewRule is a state check value for one filter_rule block; an
// empty value stands for null.
func testAccSavedViewRule(ruleType, value string) knownvalue.Check {
	var v knownvalue.Check = knownvalue.StringExact(value)
	if value == "" {
		v = knownvalue.Null()
	}
	return knownvalue.ObjectExact(map[string]knownvalue.Check{
		"rule_type": knownvalue.StringExact(ruleType),
		"value":     v,
	})
}

// testAccSavedViewRules is a state check value for the filter_rule set.
func testAccSavedViewRules(rules ...knownvalue.Check) knownvalue.Check {
	return knownvalue.SetExact(rules)
}

// testAccSavedViewStrings is a state check value for a list of strings.
func testAccSavedViewStrings(values ...string) knownvalue.Check {
	checks := make([]knownvalue.Check, 0, len(values))
	for _, v := range values {
		checks = append(checks, knownvalue.StringExact(v))
	}
	return knownvalue.ListExact(checks)
}

// testAccSavedViewCheckAPI reads paperless_saved_view.test from the API and
// runs check on it, to verify what the server stores.
func testAccSavedViewCheckAPI(t *testing.T, check func(api.SavedView) error) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := testAccTagStateID(s, testAccSavedViewAddr)
		if err != nil {
			return err
		}
		v, err := getSavedView(t.Context(), testAccClient(t), id)
		if err != nil {
			return err
		}
		return check(*v)
	}
}

// testAccSavedViewAPIRules returns the filter rules as "rule_type=value"
// (value "<null>" for null), sorted.
func testAccSavedViewAPIRules(v api.SavedView) []string {
	out := []string{}
	for _, r := range v.FilterRules {
		value := "<null>"
		if r.Value != nil {
			value = *r.Value
		}
		out = append(out, fmt.Sprintf("%d=%s", r.RuleType, value))
	}
	slices.Sort(out)
	return out
}

// testAccSavedViewExpectRules checks the filter rules the API stores,
// regardless of their order.
func testAccSavedViewExpectRules(want ...string) func(api.SavedView) error {
	return func(v api.SavedView) error {
		w := slices.Sorted(slices.Values(want))
		if got := testAccSavedViewAPIRules(v); !slices.Equal(got, w) {
			return fmt.Errorf("API filter rules = %v, want %v", got, w)
		}
		return nil
	}
}

// testAccSavedViewPatch changes a saved view through the API, outside of
// Terraform.
func testAccSavedViewPatch(t *testing.T, id *int64, body map[string]any) func() {
	return func() {
		if err := testAccClient(t).Patch(t.Context(), objectPath(api.SavedViewsPath, *id), body, nil); err != nil {
			t.Fatalf("changing saved view %d outside of Terraform: %s", *id, err)
		}
	}
}

// testAccSavedViewCreate creates a saved view through the API and deletes
// it after the test unless Terraform did already.
func testAccSavedViewCreate(t *testing.T, c *api.Client, body map[string]any) int64 {
	t.Helper()
	var v api.SavedView
	if err := c.Post(t.Context(), api.SavedViewsPath, body, &v); err != nil {
		t.Fatalf("creating saved view: %s", err)
	}
	t.Cleanup(func() {
		_ = c.Delete(context.WithoutCancel(t.Context()), objectPath(api.SavedViewsPath, v.ID))
	})
	return v.ID
}

func TestAccSavedViewResource_basic(t *testing.T) {
	c := testAccClient(t)
	admin := testAccTagCallerID(t, c)
	tag := testAccTagCreateTag(t, c, map[string]any{"name": testAccName(t, "sv-tag")})
	correspondent := testAccWorkflowObject(t, "/correspondents/", map[string]any{"name": testAccName(t, "sv-corr"), "matching_algorithm": 0})
	cf := testAccWorkflowObject(t, "/custom_fields/", map[string]any{"name": testAccName(t, "sv-cf"), "data_type": "monetary"})
	cfField := fmt.Sprintf("custom_field_%d", cf)
	name := testAccName(t, "view")
	const addr = testAccSavedViewAddr
	idSame := statecheck.CompareValue(compare.ValuesSame())
	str := func(s *string) string {
		if s == nil {
			return "<null>"
		}
		return *s
	}

	minimal := testAccSavedViewConfig(fmt.Sprintf(`name = %q`, name))
	// A function: each AddStateValue adds a value to compare, once per step.
	minimalState := func() []statecheck.StateCheck {
		return []statecheck.StateCheck{
			idSame.AddStateValue(addr, tfjsonpath.New("id")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("icon"), knownvalue.StringExact("funnel")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("sort_field"), knownvalue.Null()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("sort_reverse"), knownvalue.Bool(false)),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("page_size"), knownvalue.Null()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("display_mode"), knownvalue.Null()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("display_fields"), knownvalue.Null()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_rule"), testAccSavedViewRules()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(admin)),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet()),
		}
	}
	minimalAPI := testAccSavedViewCheckAPI(t, func(v api.SavedView) error {
		if v.Icon != "funnel" || v.SortField != nil || v.SortReverse || v.PageSize != nil || v.DisplayMode != nil ||
			v.DisplayFields != nil || len(v.FilterRules) != 0 {
			return fmt.Errorf("API saved view not minimal: sort_field=%s display_mode=%s display_fields=%v page_size=%v rules=%v",
				str(v.SortField), str(v.DisplayMode), v.DisplayFields, v.PageSize, testAccSavedViewAPIRules(v))
		}
		return testAccTagPerms{owner: admin}.check(api.Tag{Ownership: v.Ownership})
	})

	// Step 4 and 5: every attribute changed, then the same with the
	// filter_rule blocks and attributes in another order.
	updated := fmt.Sprintf(`
  name           = %[1]q
  icon           = "bank"
  sort_field     = %[2]q
  sort_reverse   = false
  page_size      = 100
  display_mode   = "largeCards"
  display_fields = [%[2]q, "title"]

  filter_rule {
    rule_type = "has_tags_any"
    value     = "%[3]d"
  }
  filter_rule {
    rule_type = "simple_text"
    value     = "receipt"
  }
  filter_rule {
    rule_type = "asn_gt"
    value     = "100"
  }
  filter_rule {
    rule_type = "correspondent"
    value     = "%[4]d"
  }
`, name, cfField, tag, correspondent)
	reordered := fmt.Sprintf(`
  filter_rule {
    value     = "%[4]d"
    rule_type = "correspondent"
  }
  filter_rule {
    rule_type = "asn_gt"
    value     = "100"
  }
  filter_rule {
    rule_type = "simple_text"
    value     = "receipt"
  }
  filter_rule {
    rule_type = "has_tags_any"
    value     = "%[3]d"
  }

  display_fields = [%[2]q, "title"]
  display_mode   = "largeCards"
  page_size      = 100
  sort_reverse   = false
  sort_field     = %[2]q
  icon           = "bank"
  name           = %[1]q
`, name, cfField, tag, correspondent)

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_saved_view", api.SavedViewsPath),
		Steps: []tfresource.TestStep{
			{
				// 1: minimal configuration: Paperless-ngx defaults, owned by
				// the calling user, no filter rules.
				Config:            minimal,
				ConfigStateChecks: minimalState(),
				Check:             minimalAPI,
			},
			{
				// 2: every attribute, filter rules with text, ID, date,
				// boolean, null and "-1" values.
				Config: testAccSavedViewConfig(fmt.Sprintf(`
  name           = "%[1]s-full"
  icon           = "receipt"
  sort_field     = "created"
  sort_reverse   = true
  page_size      = 25
  display_mode   = "table"
  display_fields = ["title", "created", "tag", %[2]q]

  filter_rule {
    rule_type = "has_tags_all"
    value     = "%[3]d"
  }
  filter_rule {
    rule_type = "simple_text"
    value     = "invoice"
  }
  filter_rule {
    rule_type = "created_from"
    value     = "2025-01-01"
  }
  filter_rule {
    rule_type = "is_in_inbox"
    value     = "false"
  }
  filter_rule {
    rule_type = "correspondent"
  }
  filter_rule {
    rule_type = "document_type"
    value     = "-1"
  }
`, name, cfField, tag)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					idSame.AddStateValue(addr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("name"), knownvalue.StringExact(name+"-full")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("icon"), knownvalue.StringExact("receipt")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("sort_field"), knownvalue.StringExact("created")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("sort_reverse"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("page_size"), knownvalue.Int64Exact(25)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("display_mode"), knownvalue.StringExact("table")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("display_fields"), testAccSavedViewStrings("title", "created", "tag", cfField)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_rule"), testAccSavedViewRules(
						testAccSavedViewRule("has_tags_all", fmt.Sprint(tag)),
						testAccSavedViewRule("simple_text", "invoice"),
						testAccSavedViewRule("created_from", "2025-01-01"),
						testAccSavedViewRule("is_in_inbox", "false"),
						testAccSavedViewRule("correspondent", ""),
						testAccSavedViewRule("document_type", "-1"),
					)),
				},
				Check: testAccSavedViewCheckAPI(t, func(v api.SavedView) error {
					if v.Name != name+"-full" || v.Icon != "receipt" || str(v.SortField) != "created" || !v.SortReverse ||
						v.PageSize == nil || *v.PageSize != 25 || str(v.DisplayMode) != "table" ||
						!slices.Equal(v.DisplayFields, []string{"title", "created", "tag", cfField}) {
						return fmt.Errorf("API saved view not updated: %+v", v)
					}
					return testAccSavedViewExpectRules(
						fmt.Sprintf("6=%d", tag), "49=invoice", "44=2025-01-01", "5=false", "3=<null>", "4=-1",
					)(v)
				}),
			},
			{
				// 3: import of the full saved view.
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// 4: every attribute changed; filter rules added, removed
				// and changed; custom field as sort field.
				Config: testAccSavedViewConfig(updated),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					idSame.AddStateValue(addr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("icon"), knownvalue.StringExact("bank")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("sort_field"), knownvalue.StringExact(cfField)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("sort_reverse"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("page_size"), knownvalue.Int64Exact(100)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("display_mode"), knownvalue.StringExact("largeCards")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("display_fields"), testAccSavedViewStrings(cfField, "title")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_rule"), testAccSavedViewRules(
						testAccSavedViewRule("has_tags_any", fmt.Sprint(tag)),
						testAccSavedViewRule("simple_text", "receipt"),
						testAccSavedViewRule("asn_gt", "100"),
						testAccSavedViewRule("correspondent", fmt.Sprint(correspondent)),
					)),
				},
				Check: testAccSavedViewCheckAPI(t, func(v api.SavedView) error {
					if v.Name != name || v.Icon != "bank" || str(v.SortField) != cfField || v.SortReverse ||
						v.PageSize == nil || *v.PageSize != 100 || str(v.DisplayMode) != "largeCards" ||
						!slices.Equal(v.DisplayFields, []string{cfField, "title"}) {
						return fmt.Errorf("API saved view not updated: %+v", v)
					}
					return testAccSavedViewExpectRules(
						fmt.Sprintf("22=%d", tag), "49=receipt", "23=100", fmt.Sprintf("3=%d", correspondent),
					)(v)
				}),
			},
			{
				// 5: the order of filter_rule blocks does not matter.
				Config: testAccSavedViewConfig(reordered),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// 6: back to the minimal configuration: everything optional
				// is cleared, the defaults apply again.
				Config: minimal,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: minimalState(),
				Check:             minimalAPI,
			},
		},
	})
}

// TestAccSavedViewResource_filterRules adds, removes and reorders filter
// rules, uses IDs only known after apply, and checks that rules the server
// returns in another order or twice cause no diff.
func TestAccSavedViewResource_filterRules(t *testing.T) {
	c := testAccClient(t)
	excluded := testAccTagCreateTag(t, c, map[string]any{"name": testAccName(t, "sv-tag")})
	user1 := testAccTagCreateUser(t, c)
	user2 := testAccTagCreateUser(t, c)
	cf := testAccWorkflowObject(t, "/custom_fields/", map[string]any{"name": testAccName(t, "sv-cf"), "data_type": "string"})
	name := testAccName(t, "view")
	const addr = testAccSavedViewAddr
	var id, tagA, tagB int64

	tags := fmt.Sprintf(`
resource "paperless_tag" "a" {
  name = "%[1]s-a"
}

resource "paperless_tag" "b" {
  name = "%[1]s-b"
}
`, name)
	config := func(rules string) string {
		return testAccProviderConfig + tags + fmt.Sprintf(`
resource "paperless_saved_view" "test" {
  name = %q
%s
}
`, name, rules)
	}
	tagRules := fmt.Sprintf(`
  filter_rule {
    rule_type = "has_tags_any"
    value     = paperless_tag.a.id
  }
  filter_rule {
    rule_type = "has_tags_any"
    value     = paperless_tag.b.id
  }
  filter_rule {
    rule_type = "does_not_have_tag"
    value     = %d
  }
`, excluded)
	moreRules := fmt.Sprintf(`
  filter_rule {
    rule_type = "owner_any"
    value     = "%d,%d"
  }
  filter_rule {
    rule_type = "custom_fields_query"
    value     = jsonencode(["OR", [[%d, "exists", true]]])
  }
  filter_rule {
    rule_type = "asn_isnull"
    value     = "false"
  }
  filter_rule {
    rule_type = "mime_type"
    value     = "application/pdf"
  }
`, user1, user2, cf)
	query := fmt.Sprintf(`["OR",[[%d,"exists",true]]]`, cf)
	// Step 3 on: one tag rule and mime_type removed.
	reducedRules := fmt.Sprintf(`
  filter_rule {
    rule_type = "has_tags_any"
    value     = paperless_tag.b.id
  }
  filter_rule {
    rule_type = "does_not_have_tag"
    value     = %d
  }
  filter_rule {
    rule_type = "owner_any"
    value     = "%d,%d"
  }
  filter_rule {
    rule_type = "custom_fields_query"
    value     = jsonencode(["OR", [[%d, "exists", true]]])
  }
  filter_rule {
    rule_type = "asn_isnull"
    value     = "false"
  }
`, excluded, user1, user2, cf)
	reducedReordered := fmt.Sprintf(`
  filter_rule {
    rule_type = "asn_isnull"
    value     = "false"
  }
  filter_rule {
    rule_type = "custom_fields_query"
    value     = jsonencode(["OR", [[%d, "exists", true]]])
  }
  filter_rule {
    rule_type = "owner_any"
    value     = "%d,%d"
  }
  filter_rule {
    rule_type = "does_not_have_tag"
    value     = %d
  }
  filter_rule {
    rule_type = "has_tags_any"
    value     = paperless_tag.b.id
  }
`, cf, user1, user2, excluded)
	reducedAPI := func() func(api.SavedView) error {
		return func(v api.SavedView) error {
			return testAccSavedViewExpectRules(
				fmt.Sprintf("22=%d", tagB), fmt.Sprintf("17=%d", excluded), fmt.Sprintf("33=%d,%d", user1, user2),
				"42="+query, "18=false",
			)(v)
		}
	}
	reducedState := func() []statecheck.StateCheck {
		return []statecheck.StateCheck{statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_rule"), testAccSavedViewRules(
			testAccSavedViewRule("does_not_have_tag", fmt.Sprint(excluded)),
			testAccSavedViewRule("owner_any", fmt.Sprintf("%d,%d", user1, user2)),
			testAccSavedViewRule("custom_fields_query", query),
			testAccSavedViewRule("asn_isnull", "false"),
			knownvalue.ObjectExact(map[string]knownvalue.Check{
				"rule_type": knownvalue.StringExact("has_tags_any"),
				"value":     knownvalue.NotNull(),
			}),
		))}
	}
	str := func(s string) *string { return &s }

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_saved_view", api.SavedViewsPath),
		Steps: []tfresource.TestStep{
			{
				// 1: rules with tag IDs that are only known after apply.
				Config: config(tagRules),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate)},
				},
				Check: tfresource.ComposeTestCheckFunc(
					testAccTagStoreID(addr, &id),
					testAccTagStoreID("paperless_tag.a", &tagA),
					testAccTagStoreID("paperless_tag.b", &tagB),
					testAccSavedViewCheckAPI(t, func(v api.SavedView) error {
						return testAccSavedViewExpectRules(
							fmt.Sprintf("22=%d", tagA), fmt.Sprintf("22=%d", tagB), fmt.Sprintf("17=%d", excluded),
						)(v)
					}),
				),
			},
			{
				// 2: more rules with other kinds of values: comma-separated
				// IDs, JSON, boolean, text.
				Config: config(tagRules + moreRules),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				Check: testAccSavedViewCheckAPI(t, func(v api.SavedView) error {
					return testAccSavedViewExpectRules(
						fmt.Sprintf("22=%d", tagA), fmt.Sprintf("22=%d", tagB), fmt.Sprintf("17=%d", excluded),
						fmt.Sprintf("33=%d,%d", user1, user2), "42="+query, "18=false", "47=application/pdf",
					)(v)
				}),
			},
			{
				// 3: rules removed.
				Config: config(reducedRules),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: reducedState(),
				Check:             testAccSavedViewCheckAPI(t, reducedAPI()),
			},
			{
				// 4: rules reordered: no diff.
				Config: config(reducedReordered),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// 5: rules changed outside of Terraform show up as drift
				// and are replaced.
				PreConfig: testAccSavedViewPatch(t, &id, map[string]any{"filter_rules": []api.SavedViewFilterRule{
					{RuleType: 22, Value: str(fmt.Sprint(tagB))},
					{RuleType: 49, Value: str("added outside")},
				}}),
				Config: config(reducedReordered),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: reducedState(),
				Check:             testAccSavedViewCheckAPI(t, reducedAPI()),
			},
			{
				// 6: the same rules in another order and twice, as another
				// client might store them: no diff.
				PreConfig: func() {
					rules := []api.SavedViewFilterRule{
						{RuleType: 18, Value: str("false")},
						{RuleType: 42, Value: str(query)},
						{RuleType: 33, Value: str(fmt.Sprintf("%d,%d", user1, user2))},
						{RuleType: 17, Value: str(fmt.Sprint(excluded))},
						{RuleType: 22, Value: str(fmt.Sprint(tagB))},
					}
					testAccSavedViewPatch(t, &id, map[string]any{"filter_rules": append(slices.Clone(rules), rules[3], rules[0])})()
				},
				Config: config(reducedRules),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: reducedState(),
			},
			{
				// 7: all rules removed.
				Config: config(""),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_rule"), testAccSavedViewRules()),
				},
				Check: testAccSavedViewCheckAPI(t, testAccSavedViewExpectRules()),
			},
		},
	})
}

// testAccSavedViewVisibleTo checks which users see paperless_saved_view.test
// in their list of saved views, as the web UI lists them. tokens maps API
// tokens of users to whether they should see it.
func testAccSavedViewVisibleTo(t *testing.T, tokens map[string]bool) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := testAccTagStateID(s, testAccSavedViewAddr)
		if err != nil {
			return err
		}
		for token, want := range tokens {
			views, err := api.ListAll[api.SavedView](t.Context(), api.NewClient(os.Getenv("PAPERLESS_URL"), token), api.SavedViewsPath, nil)
			if err != nil {
				return err
			}
			got := slices.ContainsFunc(views, func(v api.SavedView) bool { return v.ID == id })
			if got != want {
				return fmt.Errorf("saved view %d visible to user with token %.6s…: %v, want %v", id, token, got, want)
			}
		}
		return nil
	}
}

// TestAccSavedViewResource_ownerAndPermissions covers the target use case:
// saved views owned by a daily (non-admin) user that filter by a tag and are
// shared with the family group, which lets the group members open them.
func TestAccSavedViewResource_ownerAndPermissions(t *testing.T) {
	c := testAccClient(t)
	daily := testAccTagCreateUser(t, c)
	other := testAccTagCreateUser(t, c)
	family := testAccWorkflowObject(t, "/groups/", map[string]any{"name": testAccName(t, "family"), "permissions": []string{"view_savedview"}})
	friends := testAccTagCreateGroup(t, c)
	tag := testAccTagCreateTag(t, c, map[string]any{"name": testAccName(t, "sv-tag"), "owner": daily})

	// A member of the family group and an outsider, both allowed to view
	// saved views in general, log in as the web UI would.
	memberName, memberPassword := testAccName(t, "member"), testAccName(t, "pw")
	testAccWorkflowObject(t, "/users/", map[string]any{"username": memberName, "password": memberPassword, "groups": []int64{family}})
	outsiderName, outsiderPassword := testAccName(t, "outsider"), testAccName(t, "pw")
	outsider := testAccWorkflowObject(t, "/users/", map[string]any{
		"username": outsiderName, "password": outsiderPassword, "user_permissions": []string{"view_savedview"},
	})
	memberToken, err := testAccLogin(t.Context(), memberName, memberPassword)
	if err != nil {
		t.Fatal(err)
	}
	outsiderToken, err := testAccLogin(t.Context(), outsiderName, outsiderPassword)
	if err != nil {
		t.Fatal(err)
	}

	name := testAccName(t, "view")
	const addr = testAccSavedViewAddr
	var id int64
	displayFields := []string{"title", "created", "tag", "correspondent", "documenttype", "storagepath", "note", "owner", "shared", "asn", "pagecount"}
	view := func(extra string) string {
		return testAccSavedViewConfig(fmt.Sprintf(`
  name           = %q
  sort_field     = "created"
  sort_reverse   = true
  display_mode   = "smallCards"
  display_fields = ["title", "created", "tag", "correspondent", "documenttype", "storagepath", "note", "owner", "shared", "asn", "pagecount"]

  filter_rule {
    rule_type = "has_tags_all"
    value     = %d
  }
%s`, name, tag, extra))
	}
	withOwner := func(owner int64, checks ...statecheck.StateCheck) []statecheck.StateCheck {
		return append(slices.Clone(checks), statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(owner)))
	}
	perms := func(p testAccTagPerms) tfresource.TestCheckFunc {
		return testAccSavedViewCheckAPI(t, func(v api.SavedView) error { return p.check(api.Tag{Ownership: v.Ownership}) })
	}
	familyOnly := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet()),
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
	}
	sharedConfig := view(fmt.Sprintf(`
  owner         = %d
  view_users    = [%d]
  view_groups   = [%d]
  change_groups = [%d]
`, other, outsider, friends, family))
	sharedState := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet(outsider)),
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet(friends)),
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
	}
	sharedAPI := testAccTagPerms{
		owner:        other,
		viewUsers:    []int64{outsider},
		viewGroups:   []int64{family, friends},
		changeGroups: []int64{family},
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_saved_view", api.SavedViewsPath),
		Steps: []tfresource.TestStep{
			{
				// 1: owned by the daily user, changeable by the family:
				// family members see it, others do not.
				Config: view(fmt.Sprintf(`
  owner         = %d
  change_groups = [%d]
`, daily, family)),
				ConfigStateChecks: withOwner(daily, append(slices.Clone(familyOnly),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("page_size"), knownvalue.Null()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("display_fields"), testAccSavedViewStrings(displayFields...)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("filter_rule"), testAccSavedViewRules(
						testAccSavedViewRule("has_tags_all", fmt.Sprint(tag)),
					)),
				)...),
				Check: tfresource.ComposeTestCheckFunc(
					testAccTagStoreID(addr, &id),
					perms(testAccTagPerms{owner: daily, viewGroups: []int64{family}, changeGroups: []int64{family}}),
					testAccSavedViewVisibleTo(t, map[string]bool{memberToken: true, outsiderToken: false}),
				),
			},
			{
				// 2: owner changed, shared with a user (view only) and
				// another group as well.
				Config: sharedConfig,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: withOwner(other, sharedState...),
				Check: tfresource.ComposeTestCheckFunc(
					perms(sharedAPI),
					testAccSavedViewVisibleTo(t, map[string]bool{memberToken: true, outsiderToken: true}),
				),
			},
			{
				// 3: grants added outside of Terraform show up as drift and
				// are removed.
				PreConfig: testAccSavedViewPatch(t, &id, map[string]any{"set_permissions": map[string]any{
					"view":   map[string]any{"users": []int64{outsider, daily}, "groups": []int64{family, friends}},
					"change": map[string]any{"users": []int64{daily}, "groups": []int64{family, friends}},
				}}),
				Config: sharedConfig,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
					},
				},
				ConfigStateChecks: withOwner(other, sharedState...),
				Check:             perms(sharedAPI),
			},
			{
				// 4: owner removed from the configuration: the owner stays.
				Config: view(fmt.Sprintf(`
  view_users    = [%d]
  view_groups   = [%d]
  change_groups = [%d]
`, outsider, friends, family)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: withOwner(other, sharedState...),
			},
			{
				// 5: all grants removed: only the owner sees it.
				Config: view(fmt.Sprintf(`owner = %d`, daily)),
				ConfigStateChecks: withOwner(daily,
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet()),
				),
				Check: tfresource.ComposeTestCheckFunc(
					perms(testAccTagPerms{owner: daily}),
					testAccSavedViewVisibleTo(t, map[string]bool{memberToken: false, outsiderToken: false}),
				),
			},
		},
	})
}

// TestAccSavedViewResource_import brings saved views created through the API
// under management: one as in the target use case, one with values other
// clients store (empty strings and lists, duplicate rules).
func TestAccSavedViewResource_import(t *testing.T) {
	c := testAccClient(t)
	daily := testAccTagCreateUser(t, c)
	family := testAccTagCreateGroup(t, c)
	tag := testAccTagCreateTag(t, c, map[string]any{"name": testAccName(t, "sv-tag"), "owner": daily})
	name := testAccName(t, "view")
	displayFields := []string{"title", "created", "tag", "correspondent", "documenttype", "storagepath", "note", "owner", "shared", "asn", "pagecount"}
	tagValue := fmt.Sprint(tag)
	id := testAccSavedViewCreate(t, c, map[string]any{
		"name":           name,
		"sort_field":     "created",
		"sort_reverse":   true,
		"display_mode":   "smallCards",
		"display_fields": displayFields,
		"page_size":      nil,
		"filter_rules":   []api.SavedViewFilterRule{{RuleType: 6, Value: &tagValue}},
		"owner":          daily,
		"set_permissions": map[string]any{
			"view":   map[string]any{"users": []int64{}, "groups": []int64{family}},
			"change": map[string]any{"users": []int64{}, "groups": []int64{family}},
		},
	})
	text := "invoice"
	blankID := testAccSavedViewCreate(t, c, map[string]any{
		"name":           name + "-blank",
		"sort_field":     "",
		"display_mode":   "",
		"display_fields": []string{},
		"filter_rules": []api.SavedViewFilterRule{
			{RuleType: 6, Value: &tagValue}, {RuleType: 49, Value: &text}, {RuleType: 6, Value: &tagValue}, {RuleType: 3},
		},
	})
	const addr = testAccSavedViewAddr
	const blankAddr = "paperless_saved_view.blank"

	resourceConfig := testAccSavedViewConfig(fmt.Sprintf(`
  name           = %q
  sort_field     = "created"
  sort_reverse   = true
  display_mode   = "smallCards"
  display_fields = ["title", "created", "tag", "correspondent", "documenttype", "storagepath", "note", "owner", "shared", "asn", "pagecount"]
  owner          = %d
  change_groups  = [%d]

  filter_rule {
    rule_type = "has_tags_all"
    value     = %d
  }
`, name, daily, family, tag)) + fmt.Sprintf(`
resource "paperless_saved_view" "blank" {
  name = "%s-blank"

  filter_rule {
    rule_type = "correspondent"
  }
  filter_rule {
    rule_type = "simple_text"
    value     = "invoice"
  }
  filter_rule {
    rule_type = "has_tags_all"
    value     = %d
  }
}
`, name, tag)

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_saved_view", api.SavedViewsPath),
		Steps: []tfresource.TestStep{
			{
				Config: resourceConfig + fmt.Sprintf(`
import {
  to = %s
  id = "%d"
}

import {
  to = %s
  id = "%d"
}
`, addr, id, blankAddr, blankID),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionNoop),
						plancheck.ExpectResourceAction(blankAddr, plancheck.ResourceActionNoop),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("id"), knownvalue.Int64Exact(id)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("icon"), knownvalue.StringExact("funnel")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("page_size"), knownvalue.Null()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(daily)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
					statecheck.ExpectKnownValue(blankAddr, tfjsonpath.New("sort_field"), knownvalue.Null()),
					statecheck.ExpectKnownValue(blankAddr, tfjsonpath.New("display_mode"), knownvalue.Null()),
					statecheck.ExpectKnownValue(blankAddr, tfjsonpath.New("display_fields"), knownvalue.Null()),
					statecheck.ExpectKnownValue(blankAddr, tfjsonpath.New("filter_rule"), testAccSavedViewRules(
						testAccSavedViewRule("has_tags_all", tagValue),
						testAccSavedViewRule("simple_text", "invoice"),
						testAccSavedViewRule("correspondent", ""),
					)),
				},
			},
			{
				// The import blocks can go once the saved views are in the
				// state.
				Config: resourceConfig,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			// Import steps take the configuration of the previous step: only
			// that one carries the required_providers block the test
			// framework generates, which OpenTofu needs to find the provider.
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      blankAddr,
				ImportState:       true,
				ImportStateVerify: true,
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

// TestAccSavedViewResource_disappears deletes the saved view outside of
// Terraform: it is removed from the state and created again.
func TestAccSavedViewResource_disappears(t *testing.T) {
	name := testAccName(t, "view")
	const addr = testAccSavedViewAddr
	var id int64
	idDiffers := statecheck.CompareValue(compare.ValuesDiffer())
	config := testAccSavedViewConfig(fmt.Sprintf(`
  name = %q

  filter_rule {
    rule_type = "is_in_inbox"
    value     = "true"
  }
`, name))

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_saved_view", api.SavedViewsPath),
		Steps: []tfresource.TestStep{
			{
				Config:            config,
				ConfigStateChecks: []statecheck.StateCheck{idDiffers.AddStateValue(addr, tfjsonpath.New("id"))},
				Check:             testAccTagStoreID(addr, &id),
			},
			{
				PreConfig: func() {
					if err := testAccClient(t).Delete(t.Context(), objectPath(api.SavedViewsPath, id)); err != nil {
						t.Fatalf("deleting saved view outside of Terraform: %s", err)
					}
				},
				Config: config,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{idDiffers.AddStateValue(addr, tfjsonpath.New("id"))},
			},
		},
	})
}

// TestAccSavedViewResource_drift changes every attribute outside of
// Terraform: the next plan reverts it.
func TestAccSavedViewResource_drift(t *testing.T) {
	name := testAccName(t, "view")
	const addr = testAccSavedViewAddr
	var id int64
	config := testAccSavedViewConfig(fmt.Sprintf(`
  name         = %q
  sort_field   = "title"
  display_mode = "table"

  filter_rule {
    rule_type = "simple_title"
    value     = "contract"
  }
`, name))

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_saved_view", api.SavedViewsPath),
		Steps: []tfresource.TestStep{
			{
				Config: config,
				Check:  testAccTagStoreID(addr, &id),
			},
			{
				PreConfig: testAccSavedViewPatch(t, &id, map[string]any{
					"name": name + "-renamed", "icon": "heart", "sort_field": "added", "sort_reverse": true, "page_size": 10,
					"display_mode": "largeCards", "display_fields": []string{"title"},
					"filter_rules": []map[string]any{{"rule_type": 48, "value": "lease"}},
				}),
				Config: config,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("icon"), knownvalue.StringExact("funnel")),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("page_size"), knownvalue.Null()),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("display_fields"), knownvalue.Null()),
					},
				},
				Check: testAccSavedViewCheckAPI(t, func(v api.SavedView) error {
					if v.Name != name || v.Icon != "funnel" || v.SortField == nil || *v.SortField != "title" || v.SortReverse ||
						v.PageSize != nil || v.DisplayMode == nil || *v.DisplayMode != "table" || v.DisplayFields != nil {
						return fmt.Errorf("API saved view not reverted: %+v", v)
					}
					return testAccSavedViewExpectRules("48=contract")(v)
				}),
			},
		},
	})
}

// TestAccSavedViewResource_validation checks the plan-time validation.
func TestAccSavedViewResource_validation(t *testing.T) {
	name := testAccName(t, "view")
	step := func(body, wantErr string) tfresource.TestStep {
		return tfresource.TestStep{
			Config:      testAccSavedViewConfig(fmt.Sprintf("  name = %q\n", name) + body),
			PlanOnly:    true,
			ExpectError: testAccTagErrorRegexp(wantErr),
		}
	}
	rule := func(ruleType, value string) string {
		return fmt.Sprintf("  filter_rule {\n    rule_type = %q\n    value     = %q\n  }\n", ruleType, value)
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			step(rule("has_tag", "1"), `value must be one of`),
			step("  filter_rule {\n    rule_type = \"has_tags_all\"\n  }\n", `Filter rule type "has_tags_all" needs a value.`),
			step(rule("asn", "A-12"), `The value of filter rule type "asn" must be a non-negative integer`),
			step(rule("has_tags_any", "1;2"), `must be an ID or a comma-separated list of IDs`),
			step(rule("correspondent", "none"), `must be an ID, "-1" (set to anything) or null (not set)`),
			step(rule("is_in_inbox", "yes"), `must be "true" or "false"`),
			step(rule("created_from", "01.01.2025"), `must be a date in the form YYYY-MM-DD`),
			step(rule("simple_text", "a")+rule("simple_text", "b"), `Filter rule type "simple_text" may only be used once`),
			step(`  icon = "star"`, `Attribute icon value must be one of`),
			step(`  sort_field = "date"`, `Attribute sort_field`),
			step(`  display_mode = "cards"`, `Attribute display_mode value must be one of`),
			step(`  display_fields = []`, `Attribute display_fields list must contain at least 1 elements`),
			step(`  display_fields = ["title", "title"]`, `This attribute contains duplicate values`),
			step(`  display_fields = ["custom_field_x"]`, `Attribute display_fields[0]`),
			step(`  page_size = 0`, `Attribute page_size value must be between 1 and 2147483647`),
			step(`  owner = 0`, `Attribute owner value must be at least 1`),
		},
	})
}
