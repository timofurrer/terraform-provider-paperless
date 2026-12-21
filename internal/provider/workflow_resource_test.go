// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

const testAccWorkflowAddr = "paperless_workflow.test"

// testAccWorkflowPreCheck skips the test unless TF_ACC is set: the tests
// create objects through the API before resource.ParallelTest would skip.
func testAccWorkflowPreCheck(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test, set TF_ACC=1")
	}
	testAccPreCheck(t)
}

// testAccWorkflowObject creates an object through the API (for references
// from workflows: groups, tags, ...) and deletes it when the test ends.
func testAccWorkflowObject(t *testing.T, collection string, body map[string]any) int64 {
	t.Helper()
	client := testAccClient(t)
	var created struct {
		ID int64 `json:"id"`
	}
	if err := client.Post(t.Context(), collection, body, &created); err != nil {
		t.Fatalf("creating %s: %v", collection, err)
	}
	t.Cleanup(func() {
		ctx := context.WithoutCancel(t.Context())
		if err := client.Delete(ctx, objectPath(collection, created.ID)); err != nil && !api.IsNotFound(err) {
			t.Errorf("deleting %s%d: %v", collection, created.ID, err)
		}
	})
	return created.ID
}

func testAccWorkflowGroup(t *testing.T) int64 {
	return testAccWorkflowObject(t, "/groups/", map[string]any{"name": testAccName(t, "wf-group"), "permissions": []string{}})
}

func testAccWorkflowUser(t *testing.T) int64 {
	return testAccWorkflowObject(t, "/users/", map[string]any{"username": testAccName(t, "wf-user"), "password": testAccName(t, "pw")})
}

// testAccWorkflowMatchingObject creates a tag, correspondent, document type
// or storage path that is never assigned automatically.
func testAccWorkflowMatchingObject(t *testing.T, collection string) int64 {
	body := map[string]any{"name": testAccName(t, "wf"), "matching_algorithm": 0}
	if collection == "/storage_paths/" {
		body["path"] = "{{ title }}"
	}
	return testAccWorkflowObject(t, collection, body)
}

func testAccWorkflowCustomField(t *testing.T) int64 {
	return testAccWorkflowObject(t, "/custom_fields/", map[string]any{"name": testAccName(t, "wf-cf"), "data_type": "date"})
}

func testAccWorkflowMailRule(t *testing.T) int64 {
	account := testAccWorkflowObject(t, "/mail_accounts/", map[string]any{
		"name": testAccName(t, "wf-account"), "imap_server": "imap.example.com", "imap_port": 993,
		"imap_security": 2, "username": "user", "password": "not-a-secret",
	})
	return testAccWorkflowObject(t, "/mail_rules/", map[string]any{"name": testAccName(t, "wf-rule"), "account": account})
}

// testAccWorkflowConfig fills @key@ placeholders in an HCL template (Jinja
// templates in workflows use {{ }}, HCL uses ${}), given as key-value pairs.
func testAccWorkflowConfig(tpl string, kv ...any) string {
	pairs := make([]string, 0, len(kv))
	for i := 0; i < len(kv); i += 2 {
		pairs = append(pairs, fmt.Sprintf("@%v@", kv[i]), fmt.Sprint(kv[i+1]))
	}
	return testAccProviderConfig + strings.NewReplacer(pairs...).Replace(tpl)
}

func testAccWorkflowID(s *terraform.State, addr string) (int64, error) {
	rs, ok := s.RootModule().Resources[addr]
	if !ok {
		return 0, fmt.Errorf("%s not found in state", addr)
	}
	return strconv.ParseInt(rs.Primary.ID, 10, 64)
}

// testAccCheckWorkflowAPI reads the workflow through the API and runs check.
func testAccCheckWorkflowAPI(t *testing.T, addr string, check func(*api.Workflow) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := testAccWorkflowID(s, addr)
		if err != nil {
			return err
		}
		wf, err := testAccClient(t).GetWorkflow(t.Context(), id)
		if err != nil {
			return err
		}
		return check(wf)
	}
}

// testAccWorkflowNested holds the API paths of the triggers and actions of a
// workflow as of the last check, to verify that an update replaces them.
type testAccWorkflowNested struct {
	paths []string
}

// replaced checks that the previously recorded triggers and actions no
// longer exist (Paperless-ngx pruned them) and records the current ones.
func (n *testAccWorkflowNested) replaced(t *testing.T, addr string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if err := n.gone(t); err != nil {
			return err
		}
		id, err := testAccWorkflowID(s, addr)
		if err != nil {
			return err
		}
		wf, err := testAccClient(t).GetWorkflow(t.Context(), id)
		if err != nil {
			return err
		}
		n.paths = nil
		for _, tr := range wf.Triggers {
			n.paths = append(n.paths, objectPath("/workflow_triggers/", tr.ID))
		}
		for _, a := range wf.Actions {
			n.paths = append(n.paths, objectPath("/workflow_actions/", a.ID))
		}
		return nil
	}
}

// gone checks that none of the recorded triggers and actions exist.
func (n *testAccWorkflowNested) gone(t *testing.T) error {
	client := testAccClient(t)
	for _, p := range n.paths {
		err := client.Get(t.Context(), p, nil, nil)
		switch {
		case err == nil:
			return fmt.Errorf("%s still exists (orphaned trigger or action)", p)
		case !api.IsNotFound(err):
			return err
		}
	}
	return nil
}

func testAccWorkflowCheckDestroy(t *testing.T, nested *testAccWorkflowNested) resource.TestCheckFunc {
	destroyed := testAccCheckDestroyed(t, "paperless_workflow", api.WorkflowsPath)
	return func(s *terraform.State) error {
		if err := destroyed(s); err != nil {
			return err
		}
		if nested != nil {
			return nested.gone(t)
		}
		return nil
	}
}

func expectInt64s(what string, got []int64, want ...int64) error {
	got = slices.Clone(got)
	slices.Sort(got)
	if want == nil {
		want = []int64{}
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		return fmt.Errorf("%s = %v, want %v", what, got, want)
	}
	return nil
}

func workflowAttrPath(block string, index int, name string) tfjsonpath.Path {
	return tfjsonpath.New(block).AtSliceIndex(index).AtMapKey(name)
}

// The target use case: share every new document with a group.
func TestAccWorkflow_shareNewDocuments(t *testing.T) {
	testAccWorkflowPreCheck(t)
	group := testAccWorkflowGroup(t)
	name := testAccName(t, "wf")

	config := testAccWorkflowConfig(`
resource "paperless_workflow" "share_new_documents" {
  name = "@name@"
  trigger {
    type    = "document_added"
    sources = ["consume_folder", "api_upload", "mail_fetch", "web_ui"]
  }
  action {
    type                 = "assignment"
    assign_change_groups = [@group@]
  }
}
`, "name", name, "group", group)
	addr := "paperless_workflow.share_new_documents"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccWorkflowCheckDestroy(t, nil),
		Steps: []resource.TestStep{
			{
				Config: config,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("order"), knownvalue.Int64Exact(0)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("enabled"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("trigger"), knownvalue.ListSizeExact(1)),
					statecheck.ExpectKnownValue(addr, workflowAttrPath("trigger", 0, "type"), knownvalue.StringExact("document_added")),
					statecheck.ExpectKnownValue(addr, workflowAttrPath("trigger", 0, "sources"), knownvalue.SetExact([]knownvalue.Check{
						knownvalue.StringExact("consume_folder"), knownvalue.StringExact("api_upload"),
						knownvalue.StringExact("mail_fetch"), knownvalue.StringExact("web_ui"),
					})),
					statecheck.ExpectKnownValue(addr, workflowAttrPath("trigger", 0, "matching_algorithm"), knownvalue.Null()),
					statecheck.ExpectKnownValue(addr, workflowAttrPath("trigger", 0, "filter_has_tags"), knownvalue.Null()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("action"), knownvalue.ListSizeExact(1)),
					statecheck.ExpectKnownValue(addr, workflowAttrPath("action", 0, "type"), knownvalue.StringExact("assignment")),
					statecheck.ExpectKnownValue(addr, workflowAttrPath("action", 0, "assign_change_groups"),
						knownvalue.SetExact([]knownvalue.Check{knownvalue.Int64Exact(group)})),
					statecheck.ExpectKnownValue(addr, workflowAttrPath("action", 0, "assign_view_groups"), knownvalue.Null()),
					statecheck.ExpectKnownValue(addr, workflowAttrPath("action", 0, "remove_all_tags"), knownvalue.Null()),
				},
				Check: testAccCheckWorkflowAPI(t, addr, func(wf *api.Workflow) error {
					if len(wf.Triggers) != 1 || wf.Triggers[0].Type != 2 || len(wf.Actions) != 1 || wf.Actions[0].Type != 1 {
						return fmt.Errorf("unexpected triggers/actions: %+v", wf)
					}
					if err := expectInt64s("sources", wf.Triggers[0].Sources, 1, 2, 3, 4); err != nil {
						return err
					}
					if !wf.Enabled || wf.Order != 0 || !wf.Triggers[0].IsInsensitive {
						return fmt.Errorf("unexpected defaults: %+v", wf)
					}
					return expectInt64s("assign_change_groups", wf.Actions[0].AssignChangeGroups, group)
				}),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccWorkflow_update(t *testing.T) {
	testAccWorkflowPreCheck(t)
	tag1 := testAccWorkflowMatchingObject(t, "/tags/")
	tag2 := testAccWorkflowMatchingObject(t, "/tags/")
	name := testAccName(t, "wf")
	nested := &testAccWorkflowNested{}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccWorkflowCheckDestroy(t, nested),
		Steps: []resource.TestStep{
			{
				Config: testAccWorkflowConfig(`
resource "paperless_workflow" "test" {
  name = "@name@"
  trigger {
    type            = "consumption_started"
    sources         = ["consume_folder", "mail_fetch"]
    filter_filename = "*.pdf"
  }
  action {
    type         = "assignment"
    assign_title = "{{ correspondent }} {{ added_year }}"
    assign_tags  = [@tag1@]
  }
  action {
    type        = "removal"
    remove_tags = [@tag2@]
  }
}
`, "name", name, "tag1", tag1, "tag2", tag2),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testAccWorkflowAddr, "action.0.assign_title", "{{ correspondent }} {{ added_year }}"),
					testAccCheckWorkflowAPI(t, testAccWorkflowAddr, func(wf *api.Workflow) error {
						if wf.Name != name || wf.Order != 0 || !wf.Enabled {
							return fmt.Errorf("unexpected workflow: %+v", wf)
						}
						if got := workflowActionTypes(wf); !slices.Equal(got, []int64{1, 2}) {
							return fmt.Errorf("action types = %v", got)
						}
						return expectInt64s("sources", wf.Triggers[0].Sources, 1, 3)
					}),
					nested.replaced(t, testAccWorkflowAddr),
				),
			},
			{
				// Rename, reorder, disable; change the trigger and add one;
				// reorder the actions and add one.
				Config: testAccWorkflowConfig(`
resource "paperless_workflow" "test" {
  name    = "@name@-renamed"
  order   = 5
  enabled = false
  trigger {
    type               = "document_updated"
    filter_has_tags    = [@tag1@]
    matching_algorithm = "any"
    match              = "invoice bill"
  }
  trigger {
    type = "manual"
  }
  action {
    type        = "removal"
    remove_tags = [@tag2@]
  }
  action {
    type         = "assignment"
    assign_title = "{{ correspondent }} {{ added_year }}"
    assign_tags  = [@tag1@, @tag2@]
  }
  action {
    type = "move_to_trash"
  }
}
`, "name", name, "tag1", tag1, "tag2", tag2),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testAccWorkflowAddr, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testAccWorkflowAddr, "name", name+"-renamed"),
					resource.TestCheckResourceAttr(testAccWorkflowAddr, "trigger.#", "2"),
					resource.TestCheckResourceAttr(testAccWorkflowAddr, "action.#", "3"),
					resource.TestCheckResourceAttr(testAccWorkflowAddr, "action.2.type", "move_to_trash"),
					testAccCheckWorkflowAPI(t, testAccWorkflowAddr, func(wf *api.Workflow) error {
						if wf.Name != name+"-renamed" || wf.Order != 5 || wf.Enabled {
							return fmt.Errorf("unexpected workflow: %+v", wf)
						}
						if got := workflowTriggerTypes(wf); !slices.Equal(got, []int64{3, 5}) {
							return fmt.Errorf("trigger types = %v", got)
						}
						if got := workflowActionTypes(wf); !slices.Equal(got, []int64{2, 1, 6}) {
							return fmt.Errorf("action types = %v", got)
						}
						tr := wf.Triggers[0]
						if tr.MatchingAlgorithm != 1 || tr.Match != "invoice bill" || len(tr.Sources) != 0 || tr.FilterFilename != nil {
							return fmt.Errorf("unexpected trigger: %+v", tr)
						}
						return expectInt64s("assign_tags", wf.Actions[1].AssignTags, tag1, tag2)
					}),
					nested.replaced(t, testAccWorkflowAddr),
				),
			},
			{
				// Remove actions and a trigger; back to the default order
				// and enabled.
				Config: testAccWorkflowConfig(`
resource "paperless_workflow" "test" {
  name = "@name@-renamed"
  trigger {
    type = "manual"
  }
  action {
    type        = "assignment"
    assign_tags = [@tag2@]
  }
}
`, "name", name, "tag2", tag2),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testAccWorkflowAddr, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testAccWorkflowAddr, "order", "0"),
					resource.TestCheckResourceAttr(testAccWorkflowAddr, "enabled", "true"),
					testAccCheckWorkflowAPI(t, testAccWorkflowAddr, func(wf *api.Workflow) error {
						if wf.Order != 0 || !wf.Enabled {
							return fmt.Errorf("unexpected workflow: %+v", wf)
						}
						if got := workflowTriggerTypes(wf); !slices.Equal(got, []int64{5}) {
							return fmt.Errorf("trigger types = %v", got)
						}
						if got := workflowActionTypes(wf); !slices.Equal(got, []int64{1}) {
							return fmt.Errorf("action types = %v", got)
						}
						if wf.Actions[0].AssignTitle != nil {
							return fmt.Errorf("assign_title = %q, want null", *wf.Actions[0].AssignTitle)
						}
						return expectInt64s("assign_tags", wf.Actions[0].AssignTags, tag2)
					}),
					nested.replaced(t, testAccWorkflowAddr),
				),
			},
		},
	})
}

func workflowTriggerTypes(wf *api.Workflow) []int64 {
	var out []int64
	for _, tr := range wf.Triggers {
		out = append(out, tr.Type)
	}
	return out
}

func workflowActionTypes(wf *api.Workflow) []int64 {
	var out []int64
	for _, a := range wf.Actions {
		out = append(out, a.Type)
	}
	return out
}

// Every trigger type with its filters, plus a remote OCR action (which needs
// a consumption_started trigger).
func TestAccWorkflow_triggerTypes(t *testing.T) {
	testAccWorkflowPreCheck(t)
	tag1 := testAccWorkflowMatchingObject(t, "/tags/")
	tag2 := testAccWorkflowMatchingObject(t, "/tags/")
	tag3 := testAccWorkflowMatchingObject(t, "/tags/")
	corr1 := testAccWorkflowMatchingObject(t, "/correspondents/")
	corr2 := testAccWorkflowMatchingObject(t, "/correspondents/")
	type1 := testAccWorkflowMatchingObject(t, "/document_types/")
	type2 := testAccWorkflowMatchingObject(t, "/document_types/")
	path1 := testAccWorkflowMatchingObject(t, "/storage_paths/")
	path2 := testAccWorkflowMatchingObject(t, "/storage_paths/")
	field := testAccWorkflowCustomField(t)
	rule := testAccWorkflowMailRule(t)
	name := testAccName(t, "wf")

	config := testAccWorkflowConfig(`
resource "paperless_workflow" "test" {
  name = "@name@"
  trigger {
    type            = "consumption_started"
    sources         = ["api_upload", "web_ui"]
    filter_filename = "*.pdf"
    filter_path     = "/usr/src/paperless/consume/scans/*"
    filter_mailrule = @rule@
  }
  trigger {
    type                          = "document_added"
    matching_algorithm            = "exact"
    match                         = "Invoice"
    is_insensitive                = false
    filter_filename               = "scan_*"
    filter_has_tags               = [@tag1@, @tag2@]
    filter_has_all_tags           = [@tag1@]
    filter_has_not_tags           = [@tag3@]
    filter_has_correspondent      = @corr1@
    filter_has_not_correspondents = [@corr2@]
    filter_has_document_type      = @type1@
    filter_has_not_document_types = [@type2@]
    filter_has_storage_path       = @path1@
    filter_has_not_storage_paths  = [@path2@]
  }
  trigger {
    type                          = "document_updated"
    filter_has_any_correspondents = [@corr1@, @corr2@]
    filter_has_any_document_types = [@type1@]
    filter_has_any_storage_paths  = [@path1@]
    filter_custom_field_query     = jsonencode([@field@, "exists", true])
  }
  trigger {
    type                             = "scheduled"
    schedule_date_field              = "custom_field"
    schedule_date_custom_field       = @field@
    schedule_offset_days             = -14
    schedule_is_recurring            = true
    schedule_recurring_interval_days = 365
  }
  trigger {
    type               = "manual"
    matching_algorithm = "fuzzy"
    match              = "receipt"
  }
  action {
    type        = "assignment"
    assign_tags = [@tag3@]
  }
  action {
    type = "remote_ocr"
  }
}
`, "name", name, "rule", rule, "tag1", tag1, "tag2", tag2, "tag3", tag3, "corr1", corr1, "corr2", corr2,
		"type1", type1, "type2", type2, "path1", path1, "path2", path2, "field", field)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccWorkflowCheckDestroy(t, nil),
		Steps: []resource.TestStep{
			{
				Config: config,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("trigger", 0, "filter_mailrule"), knownvalue.Int64Exact(rule)),
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("trigger", 1, "is_insensitive"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("trigger", 3, "schedule_offset_days"), knownvalue.Int64Exact(-14)),
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("trigger", 4, "schedule_offset_days"), knownvalue.Null()),
				},
				Check: testAccCheckWorkflowAPI(t, testAccWorkflowAddr, func(wf *api.Workflow) error {
					if got := workflowTriggerTypes(wf); !slices.Equal(got, []int64{1, 2, 3, 4, 5}) {
						return fmt.Errorf("trigger types = %v", got)
					}
					if got := workflowActionTypes(wf); !slices.Equal(got, []int64{1, 7}) {
						return fmt.Errorf("action types = %v", got)
					}
					consumption, added, updated, scheduled, manual := wf.Triggers[0], wf.Triggers[1], wf.Triggers[2], wf.Triggers[3], wf.Triggers[4]
					var errs []string
					check := func(ok bool, format string, args ...any) {
						if !ok {
							errs = append(errs, fmt.Sprintf(format, args...))
						}
					}
					check(expectInt64s("sources", consumption.Sources, 2, 4) == nil, "sources = %v", consumption.Sources)
					check(consumption.FilterMailrule != nil && *consumption.FilterMailrule == rule, "filter_mailrule = %v", consumption.FilterMailrule)
					check(consumption.FilterPath != nil && *consumption.FilterPath == "/usr/src/paperless/consume/scans/*", "filter_path = %v", consumption.FilterPath)
					check(added.MatchingAlgorithm == 3 && added.Match == "Invoice" && !added.IsInsensitive, "matching = %+v", added)
					check(expectInt64s("filter_has_tags", added.FilterHasTags, tag1, tag2) == nil, "filter_has_tags = %v", added.FilterHasTags)
					check(added.FilterHasStoragePath != nil && *added.FilterHasStoragePath == path1, "filter_has_storage_path = %v", added.FilterHasStoragePath)
					check(expectInt64s("filter_has_not_document_types", added.FilterHasNotDocumentTypes, type2) == nil, "filter_has_not_document_types = %v", added.FilterHasNotDocumentTypes)
					check(expectInt64s("filter_has_any_correspondents", updated.FilterHasAnyCorrespondents, corr1, corr2) == nil, "filter_has_any_correspondents = %v", updated.FilterHasAnyCorrespondents)
					check(updated.FilterCustomFieldQuery != nil && *updated.FilterCustomFieldQuery == fmt.Sprintf(`[%d,"exists",true]`, field),
						"filter_custom_field_query = %v", updated.FilterCustomFieldQuery)
					check(scheduled.ScheduleDateField == "custom_field" && scheduled.ScheduleDateCustomField != nil && *scheduled.ScheduleDateCustomField == field &&
						scheduled.ScheduleOffsetDays == -14 && scheduled.ScheduleIsRecurring && scheduled.ScheduleRecurringIntervalDays == 365, "schedule = %+v", scheduled)
					check(manual.MatchingAlgorithm == 5 && manual.Match == "receipt", "manual = %+v", manual)
					if len(errs) > 0 {
						return fmt.Errorf("%s", strings.Join(errs, "; "))
					}
					return nil
				}),
			},
			{
				ResourceName:      testAccWorkflowAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// Every action type with its attributes except apply_ai_suggestions (see
// TestAccWorkflow_applyAISuggestions) and remote_ocr (TestAccWorkflow_triggerTypes).
func TestAccWorkflow_actionTypes(t *testing.T) {
	testAccWorkflowPreCheck(t)
	user := testAccWorkflowUser(t)
	group1 := testAccWorkflowGroup(t)
	group2 := testAccWorkflowGroup(t)
	tag1 := testAccWorkflowMatchingObject(t, "/tags/")
	tag2 := testAccWorkflowMatchingObject(t, "/tags/")
	corr := testAccWorkflowMatchingObject(t, "/correspondents/")
	docType := testAccWorkflowMatchingObject(t, "/document_types/")
	storagePath := testAccWorkflowMatchingObject(t, "/storage_paths/")
	field := testAccWorkflowCustomField(t)
	name := testAccName(t, "wf")

	config := testAccWorkflowConfig(`
resource "paperless_workflow" "test" {
  name = "@name@"
  trigger {
    type = "document_added"
  }
  action {
    type                 = "assignment"
    assign_title         = "{{ correspondent }}: {{ original_filename }}"
    assign_tags          = [@tag1@, @tag2@]
    assign_correspondent = @corr@
    assign_document_type = @type@
    assign_storage_path  = @path@
    assign_owner         = @user@
    assign_view_users    = [@user@]
    assign_view_groups   = [@group1@]
    assign_change_users  = [@user@]
    assign_change_groups = [@group2@]
    assign_custom_fields = [@field@]
  }
  action {
    type                  = "removal"
    remove_tags           = [@tag1@]
    remove_correspondents = [@corr@]
    remove_document_types = [@type@]
    remove_storage_paths  = [@path@]
    remove_custom_fields  = [@field@]
    remove_owners         = [@user@]
    remove_view_users     = [@user@]
    remove_view_groups    = [@group1@]
    remove_change_users   = [@user@]
    remove_change_groups  = [@group2@]
  }
  action {
    type                      = "removal"
    remove_all_tags           = true
    remove_all_correspondents = true
    remove_all_document_types = true
    remove_all_storage_paths  = true
    remove_all_custom_fields  = true
    remove_all_owners         = true
    remove_all_permissions    = true
  }
  action {
    type = "email"
    email {
      subject          = "New document: {{ doc_title }}"
      body             = "{{ doc_url }}"
      to               = "family@example.com, archive@example.com"
      include_document = true
    }
  }
  action {
    type = "webhook"
    webhook {
      url     = "https://hooks.example.com/paperless"
      params  = { title = "{{ doc_title }}", id = "{{ doc_id }}" }
      headers = { "X-Token" = "not-a-secret" }
    }
  }
  action {
    type = "webhook"
    webhook {
      url              = "https://hooks.example.com/raw"
      use_params       = false
      as_json          = true
      body             = jsonencode({ id = "{{ doc_id }}" })
      include_document = true
    }
  }
  action {
    type      = "password_removal"
    passwords = ["first", "second, with comma"]
  }
  action {
    type = "move_to_trash"
  }
}
`, "name", name, "user", user, "group1", group1, "group2", group2, "tag1", tag1, "tag2", tag2,
		"corr", corr, "type", docType, "path", storagePath, "field", field)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccWorkflowCheckDestroy(t, nil),
		Steps: []resource.TestStep{
			{
				Config: config,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("action", 4, "webhook").AtMapKey("use_params"), knownvalue.Null()),
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("action", 4, "email"), knownvalue.Null()),
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("action", 5, "webhook").AtMapKey("use_params"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("action", 3, "email").AtMapKey("include_document"), knownvalue.Bool(true)),
				},
				Check: testAccCheckWorkflowAPI(t, testAccWorkflowAddr, func(wf *api.Workflow) error {
					if got := workflowActionTypes(wf); !slices.Equal(got, []int64{1, 2, 2, 3, 4, 4, 5, 6}) {
						return fmt.Errorf("action types = %v", got)
					}
					assign, remove, removeAll, email, hook, rawHook, passwords := wf.Actions[0], wf.Actions[1], wf.Actions[2], wf.Actions[3], wf.Actions[4], wf.Actions[5], wf.Actions[6]
					var errs []string
					check := func(err error) {
						if err != nil {
							errs = append(errs, err.Error())
						}
					}
					check(expectInt64s("assign_tags", assign.AssignTags, tag1, tag2))
					check(expectInt64s("assign_change_groups", assign.AssignChangeGroups, group2))
					check(expectInt64s("assign_custom_fields", assign.AssignCustomFields, field))
					if assign.AssignOwner == nil || *assign.AssignOwner != user || assign.AssignStoragePath == nil || *assign.AssignStoragePath != storagePath {
						errs = append(errs, fmt.Sprintf("assignment = %+v", assign))
					}
					check(expectInt64s("remove_view_groups", remove.RemoveViewGroups, group1))
					check(expectInt64s("remove_owners", remove.RemoveOwners, user))
					if remove.RemoveAllTags || !removeAll.RemoveAllTags || !removeAll.RemoveAllPermissions || !removeAll.RemoveAllCustomFields {
						errs = append(errs, fmt.Sprintf("remove_all_* = %+v / %+v", remove, removeAll))
					}
					if email.Email == nil || email.Email.To != "family@example.com, archive@example.com" || !email.Email.IncludeDocument {
						errs = append(errs, fmt.Sprintf("email = %+v", email.Email))
					}
					if hook.Webhook == nil || !hook.Webhook.UseParams || hook.Webhook.Params["id"] != "{{ doc_id }}" || hook.Webhook.Headers["X-Token"] != "not-a-secret" {
						errs = append(errs, fmt.Sprintf("webhook = %+v", hook.Webhook))
					}
					if rawHook.Webhook == nil || rawHook.Webhook.UseParams || !rawHook.Webhook.AsJSON || rawHook.Webhook.Body == nil ||
						*rawHook.Webhook.Body != `{"id":"{{ doc_id }}"}` || len(rawHook.Webhook.Params) != 0 {
						errs = append(errs, fmt.Sprintf("raw webhook = %+v", rawHook.Webhook))
					}
					if !slices.Equal(passwords.Passwords, []string{"first", "second, with comma"}) {
						errs = append(errs, fmt.Sprintf("passwords = %v", passwords.Passwords))
					}
					if len(errs) > 0 {
						return fmt.Errorf("%s", strings.Join(errs, "; "))
					}
					return nil
				}),
			},
			{
				ResourceName:      testAccWorkflowAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// The second use case: let the AI service fill in metadata of new documents.
// Paperless-ngx accepts the action without AI features configured (the test
// instance has none); it then logs an error when the workflow runs.
func TestAccWorkflow_applyAISuggestions(t *testing.T) {
	testAccWorkflowPreCheck(t)
	name := testAccName(t, "wf")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccWorkflowCheckDestroy(t, nil),
		Steps: []resource.TestStep{
			{
				Config: testAccWorkflowConfig(`
resource "paperless_workflow" "test" {
  name = "@name@"
  trigger {
    type = "document_added"
  }
  action {
    type                 = "apply_ai_suggestions"
    ai_suggestion_fields = ["title", "tags", "correspondent", "document_type"]
  }
}
`, "name", name),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("action", 0, "ai_create_missing"), knownvalue.Null()),
				},
				Check: testAccCheckWorkflowAPI(t, testAccWorkflowAddr, func(wf *api.Workflow) error {
					a := wf.Actions[0]
					fields := slices.Sorted(slices.Values(a.AISuggestionFields))
					if a.Type != 8 || !slices.Equal(fields, []string{"correspondent", "document_type", "tags", "title"}) || a.AICreateMissing || a.AIOverwriteExisting {
						return fmt.Errorf("unexpected action: %+v", a)
					}
					return nil
				}),
			},
			{
				Config: testAccWorkflowConfig(`
resource "paperless_workflow" "test" {
  name = "@name@"
  trigger {
    type = "document_added"
  }
  trigger {
    type = "manual"
  }
  action {
    type                  = "apply_ai_suggestions"
    ai_suggestion_fields  = ["title", "tags", "correspondent", "document_type", "storage_path", "created"]
    ai_create_missing     = true
    ai_overwrite_existing = true
  }
}
`, "name", name),
				Check: testAccCheckWorkflowAPI(t, testAccWorkflowAddr, func(wf *api.Workflow) error {
					a := wf.Actions[0]
					if len(a.AISuggestionFields) != 6 || !a.AICreateMissing || !a.AIOverwriteExisting {
						return fmt.Errorf("unexpected action: %+v", a)
					}
					return nil
				}),
			},
			{
				ResourceName:      testAccWorkflowAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// A workflow created outside of Terraform (as the web UI would) is imported
// with an import block, then with terraform import.
func TestAccWorkflow_importExisting(t *testing.T) {
	testAccWorkflowPreCheck(t)
	group := testAccWorkflowGroup(t)
	tag := testAccWorkflowMatchingObject(t, "/tags/")
	name := testAccName(t, "wf")

	// Complete trigger and action objects, as the web UI sends them, with
	// some values the server normalizes ("" becomes null).
	empty := ""
	consumption := testAccWorkflowAPITrigger(t, workflowTriggerModel{Type: types.StringValue("consumption_started")})
	consumption.Sources = []int64{1, 2, 3}
	consumption.FilterFilename = new(string)
	*consumption.FilterFilename = "*.pdf"
	consumption.FilterPath = &empty
	added := testAccWorkflowAPITrigger(t, workflowTriggerModel{Type: types.StringValue("document_added")})
	added.FilterHasTags = []int64{tag}
	assignment := testAccWorkflowAPIAction(t, workflowActionModel{Type: types.StringValue("assignment")})
	assignment.AssignTitle = &empty
	assignment.AssignChangeGroups = []int64{group}
	removal := testAccWorkflowAPIAction(t, workflowActionModel{Type: types.StringValue("removal")})
	removal.RemoveAllTags = true

	client := testAccClient(t)
	createdID, err := client.CreateWorkflow(t.Context(), api.Workflow{
		Name: name, Order: 3, Enabled: true,
		Triggers: []api.WorkflowTrigger{consumption, added},
		Actions:  []api.WorkflowAction{assignment, removal},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.DeleteWorkflow(context.WithoutCancel(t.Context()), createdID) })
	id := strconv.FormatInt(createdID, 10)

	// The test harness only adds the required_providers block to configs of
	// apply steps, not of import steps; OpenTofu (TF_ACC_PROVIDER_NAMESPACE
	// set) then looks for hashicorp/paperless.
	config := testAccWorkflowRequiredProviders() + testAccWorkflowConfig(`
resource "paperless_workflow" "test" {
  name  = "@name@"
  order = 3
  trigger {
    type            = "consumption_started"
    sources         = ["consume_folder", "api_upload", "mail_fetch"]
    filter_filename = "*.pdf"
  }
  trigger {
    type            = "document_added"
    filter_has_tags = [@tag@]
  }
  action {
    type                 = "assignment"
    assign_change_groups = [@group@]
  }
  action {
    type            = "removal"
    remove_all_tags = true
  }
}
`, "name", name, "tag", tag, "group", group)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccWorkflowCheckDestroy(t, nil),
		Steps: []resource.TestStep{
			{
				// import block: the plan must be a no-op import.
				Config:          config,
				ResourceName:    testAccWorkflowAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportStateId:   id,
			},
			{
				Config:             config,
				ResourceName:       testAccWorkflowAddr,
				ImportState:        true,
				ImportStateId:      id,
				ImportStatePersist: true,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].ID != id || states[0].Attributes["action.1.remove_all_tags"] != "true" {
						return fmt.Errorf("unexpected imported state: %+v", states)
					}
					return nil
				},
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:      testAccWorkflowAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// Default values set explicitly stay in the state as configured; removing
// them again leaves no diff either.
func TestAccWorkflow_explicitDefaults(t *testing.T) {
	testAccWorkflowPreCheck(t)
	name := testAccName(t, "wf")

	explicit := testAccWorkflowConfig(`
resource "paperless_workflow" "test" {
  name    = "@name@"
  order   = 0
  enabled = true
  trigger {
    type                             = "scheduled"
    sources                          = []
    matching_algorithm               = "none"
    match                            = ""
    is_insensitive                   = true
    filter_filename                  = ""
    filter_has_tags                  = []
    schedule_date_field              = "added"
    schedule_offset_days             = 0
    schedule_is_recurring            = false
    schedule_recurring_interval_days = 1
  }
  action {
    type                 = "assignment"
    assign_title         = ""
    assign_tags          = []
    assign_change_groups = []
    remove_all_tags      = false
    ai_create_missing    = false
  }
  action {
    type = "webhook"
    webhook {
      url        = "https://hooks.example.com/paperless"
      use_params = true
      as_json    = false
      params     = {}
    }
  }
}
`, "name", name)
	implicit := testAccWorkflowConfig(`
resource "paperless_workflow" "test" {
  name = "@name@"
  trigger {
    type = "scheduled"
  }
  action {
    type = "assignment"
  }
  action {
    type = "webhook"
    webhook {
      url = "https://hooks.example.com/paperless"
    }
  }
}
`, "name", name)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccWorkflowCheckDestroy(t, nil),
		Steps: []resource.TestStep{
			{
				Config: explicit,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("trigger", 0, "filter_has_tags"), knownvalue.SetSizeExact(0)),
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("trigger", 0, "is_insensitive"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("trigger", 0, "match"), knownvalue.StringExact("")),
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("action", 0, "remove_all_tags"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("action", 1, "webhook").AtMapKey("params"), knownvalue.MapSizeExact(0)),
				},
			},
			{
				Config: implicit,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("trigger", 0, "filter_has_tags"), knownvalue.Null()),
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("trigger", 0, "is_insensitive"), knownvalue.Null()),
					statecheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("action", 1, "webhook").AtMapKey("use_params"), knownvalue.Null()),
				},
				Check: testAccCheckWorkflowAPI(t, testAccWorkflowAddr, func(wf *api.Workflow) error {
					tr, hook := wf.Triggers[0], wf.Actions[1].Webhook
					if !tr.IsInsensitive || tr.ScheduleRecurringIntervalDays != 1 || tr.ScheduleDateField != "added" || hook == nil || !hook.UseParams {
						return fmt.Errorf("server defaults not applied: %+v, %+v", tr, hook)
					}
					return nil
				}),
			},
			{
				Config: explicit,
			},
		},
	})
}

// testAccWorkflowRequiredProviders returns a terraform block with the
// provider address the test harness serves the provider under (see
// TF_ACC_PROVIDER_HOST and TF_ACC_PROVIDER_NAMESPACE).
func testAccWorkflowRequiredProviders() string {
	host, namespace := "registry.terraform.io", "hashicorp"
	if v := os.Getenv("TF_ACC_PROVIDER_HOST"); v != "" {
		host = v
	}
	if v := os.Getenv("TF_ACC_PROVIDER_NAMESPACE"); v != "" {
		namespace = v
	}
	return fmt.Sprintf(`
terraform {
  required_providers {
    paperless = {
      source = "%s/%s/paperless"
    }
  }
}
`, host, namespace)
}

// Changes made outside of Terraform show up in the plan and are reverted.
func TestAccWorkflow_drift(t *testing.T) {
	testAccWorkflowPreCheck(t)
	tag1 := testAccWorkflowMatchingObject(t, "/tags/")
	tag2 := testAccWorkflowMatchingObject(t, "/tags/")
	name := testAccName(t, "wf")
	client := testAccClient(t)
	var id int64

	config := testAccWorkflowConfig(`
resource "paperless_workflow" "test" {
  name = "@name@"
  trigger {
    type            = "document_added"
    filter_has_tags = [@tag1@]
  }
  action {
    type        = "assignment"
    assign_tags = [@tag1@]
  }
}
`, "name", name, "tag1", tag1)

	// editOutside changes the workflow the way the web UI does: nested
	// objects are sent with their IDs and updated in place.
	editOutside := func(edit func(*api.Workflow)) func() {
		return func() {
			wf, err := client.GetWorkflow(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			edit(wf)
			if err := client.UpdateWorkflow(t.Context(), id, *wf); err != nil {
				t.Fatal(err)
			}
		}
	}
	expectReverted := testAccCheckWorkflowAPI(t, testAccWorkflowAddr, func(wf *api.Workflow) error {
		if len(wf.Triggers) != 1 || len(wf.Actions) != 1 || wf.Actions[0].AssignTitle != nil || !wf.Triggers[0].IsInsensitive {
			return fmt.Errorf("drift not reverted: %+v", wf)
		}
		if err := expectInt64s("filter_has_tags", wf.Triggers[0].FilterHasTags, tag1); err != nil {
			return err
		}
		return expectInt64s("assign_tags", wf.Actions[0].AssignTags, tag1)
	})
	expectUpdate := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testAccWorkflowAddr, plancheck.ResourceActionUpdate)},
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccWorkflowCheckDestroy(t, nil),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					var err error
					id, err = testAccWorkflowID(s, testAccWorkflowAddr)
					return err
				},
			},
			{
				// Nested attributes changed in place.
				PreConfig: editOutside(func(wf *api.Workflow) {
					wf.Triggers[0].FilterHasTags = []int64{tag2}
					wf.Triggers[0].IsInsensitive = false
					wf.Actions[0].AssignTags = []int64{tag1, tag2}
					title := "changed in the web UI"
					wf.Actions[0].AssignTitle = &title
				}),
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccWorkflowAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("action", 0, "assign_title"), knownvalue.Null()),
						plancheck.ExpectKnownValue(testAccWorkflowAddr, workflowAttrPath("trigger", 0, "is_insensitive"), knownvalue.Null()),
					},
				},
				Check: expectReverted,
			},
			{
				// A trigger and an action added.
				PreConfig: editOutside(func(wf *api.Workflow) {
					wf.Triggers = append(wf.Triggers, testAccWorkflowAPITrigger(t, workflowTriggerModel{Type: types.StringValue("manual")}))
					wf.Actions = append(wf.Actions, testAccWorkflowAPIAction(t, workflowActionModel{Type: types.StringValue("move_to_trash")}))
				}),
				Config:           config,
				ConfigPlanChecks: expectUpdate,
				Check:            expectReverted,
			},
			{
				// The action replaced by one of another type.
				PreConfig: editOutside(func(wf *api.Workflow) {
					wf.Actions = []api.WorkflowAction{testAccWorkflowAPIAction(t, workflowActionModel{
						Type: types.StringValue("removal"), RemoveAllTags: types.BoolValue(true),
					})}
				}),
				Config:           config,
				ConfigPlanChecks: expectUpdate,
				Check:            expectReverted,
			},
		},
	})
}

// testAccWorkflowAPITrigger returns the complete API representation of a
// trigger, as the web UI sends it.
func testAccWorkflowAPITrigger(t *testing.T, m workflowTriggerModel) api.WorkflowTrigger {
	t.Helper()
	out, diags := m.toAPI(t.Context())
	if diags.HasError() {
		t.Fatal(diags)
	}
	return out
}

// testAccWorkflowAPIAction returns the complete API representation of an
// action, as the web UI sends it.
func testAccWorkflowAPIAction(t *testing.T, m workflowActionModel) api.WorkflowAction {
	t.Helper()
	out, diags := m.toAPI(t.Context())
	if diags.HasError() {
		t.Fatal(diags)
	}
	return out
}

// A workflow deleted outside of Terraform is removed from the state and
// created again.
func TestAccWorkflow_disappears(t *testing.T) {
	testAccWorkflowPreCheck(t)
	name := testAccName(t, "wf")
	client := testAccClient(t)
	var id int64

	config := testAccWorkflowConfig(`
resource "paperless_workflow" "test" {
  name = "@name@"
  trigger {
    type = "manual"
  }
  action {
    type = "move_to_trash"
  }
}
`, "name", name)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccWorkflowCheckDestroy(t, nil),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					var err error
					id, err = testAccWorkflowID(s, testAccWorkflowAddr)
					return err
				},
			},
			{
				PreConfig: func() {
					if err := client.DeleteWorkflow(t.Context(), id); err != nil {
						t.Fatal(err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testAccWorkflowAddr, plancheck.ResourceActionCreate)},
				},
				Check: func(s *terraform.State) error {
					newID, err := testAccWorkflowID(s, testAccWorkflowAddr)
					if err != nil {
						return err
					}
					if newID == id {
						return fmt.Errorf("workflow %d was not recreated", id)
					}
					return nil
				},
			},
		},
	})
}

// Attributes that do not fit the trigger or action type fail the plan.
func TestAccWorkflow_validation(t *testing.T) {
	testAccWorkflowPreCheck(t)
	wf := func(blocks string) string {
		return testAccProviderConfig + `
resource "paperless_workflow" "test" {
  name = "tf-acc-wf-validation"
` + blocks + `
}
`
	}
	manual := `
  trigger {
    type = "manual"
  }`
	trash := `
  action {
    type = "move_to_trash"
  }`

	steps := []struct {
		config string
		err    string
	}{
		{wf(manual + `
  action {
    type        = "removal"
    assign_tags = [1]
  }`), `Attribute not supported by the action type`},
		{wf(manual + `
  action {
    type         = "assignment"
    remove_tags  = [1]
  }`), `Attribute not supported by the action type`},
		{wf(manual + `
  action {
    type = "assignment"
    email {
      subject = "s"
      body    = "b"
      to      = "a@example.com"
    }
  }`), `Attribute not supported by the action type`},
		{wf(manual + `
  action {
    type = "email"
  }`), `Missing attribute for the action type`},
		{wf(manual + `
  action {
    type = "password_removal"
  }`), `Missing attribute for the action type`},
		{wf(manual + `
  action {
    type            = "removal"
    remove_all_tags = true
    remove_tags     = [1]
  }`), `Conflicting attributes`},
		{wf(`
  trigger {
    type    = "consumption_started"
    sources = ["web_ui"]
  }` + trash), `Missing trigger filter`},
		{wf(`
  trigger {
    type            = "consumption_started"
    filter_filename = "*.pdf"
    filter_has_tags = [1]
  }` + trash), `Attribute not supported by the trigger type`},
		{wf(`
  trigger {
    type                 = "document_added"
    schedule_offset_days = 3
  }` + trash), `Attribute not supported by the trigger type`},
		{wf(`
  trigger {
    type        = "document_added"
    filter_path = "/x/*"
  }` + trash), `Attribute not supported by the trigger type`},
		{wf(`
  trigger {
    type               = "document_added"
    matching_algorithm = "any"
  }` + trash), `Missing match`},
		{wf(manual + `
  action {
    type = "remote_ocr"
  }`), `Invalid workflow action`},
		{wf(`
  trigger {
    type            = "consumption_started"
    filter_filename = "*.pdf"
  }
  action {
    type                 = "apply_ai_suggestions"
    ai_suggestion_fields = ["title"]
  }`), `Invalid workflow action`},
		{wf(manual + `
  action {
    type                 = "apply_ai_suggestions"
    ai_suggestion_fields = ["summary"]
  }`), `value must be one\s+of`},
		{wf(`
  trigger {
    type               = "manual"
    matching_algorithm = "auto"
    match              = "x"
  }` + trash), `value must be one\s+of`},
		{wf(`
  trigger {
    type = "document_deleted"
  }` + trash), `value must be one\s+of`},
		{wf(manual), `(?i)action`},
	}

	var testSteps []resource.TestStep
	for _, s := range steps {
		testSteps = append(testSteps, resource.TestStep{
			Config:      s.config,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(s.err),
		})
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    testSteps,
	})
}
