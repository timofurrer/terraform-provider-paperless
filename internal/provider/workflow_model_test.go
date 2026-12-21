// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// workflowServerResponse is a workflow as Paperless-ngx 3.6.2 returns it
// when only the trigger and action types were given.
const workflowServerResponse = `{
  "id": 7, "name": "wf", "order": 0, "enabled": true,
  "triggers": [{
    "id": 11, "sources": [], "type": 2, "filter_path": null, "filter_filename": null,
    "filter_mailrule": null, "matching_algorithm": 0, "match": "", "is_insensitive": true,
    "filter_has_tags": [], "filter_has_all_tags": [], "filter_has_not_tags": [],
    "filter_custom_field_query": null, "filter_has_any_correspondents": [],
    "filter_has_not_correspondents": [], "filter_has_any_document_types": [],
    "filter_has_not_document_types": [], "filter_has_any_storage_paths": [],
    "filter_has_not_storage_paths": [], "filter_has_correspondent": null,
    "filter_has_document_type": null, "filter_has_storage_path": null,
    "schedule_offset_days": 0, "schedule_is_recurring": false,
    "schedule_recurring_interval_days": 1, "schedule_date_field": "added",
    "schedule_date_custom_field": null
  }],
  "actions": [{
    "id": 12, "type": 1, "assign_title": null, "assign_tags": [], "assign_correspondent": null,
    "assign_document_type": null, "assign_storage_path": null, "assign_owner": null,
    "assign_view_users": [], "assign_view_groups": [], "assign_change_users": [],
    "assign_change_groups": [], "assign_custom_fields": [], "assign_custom_fields_values": {},
    "remove_all_tags": false, "remove_tags": [], "remove_all_correspondents": false,
    "remove_correspondents": [], "remove_all_document_types": false, "remove_document_types": [],
    "remove_all_storage_paths": false, "remove_storage_paths": [], "remove_custom_fields": [],
    "remove_all_custom_fields": false, "remove_all_owners": false, "remove_owners": [],
    "remove_all_permissions": false, "remove_view_users": [], "remove_view_groups": [],
    "remove_change_users": [], "remove_change_groups": [], "email": null, "webhook": null,
    "passwords": null, "ai_suggestion_fields": null, "ai_create_missing": false,
    "ai_overwrite_existing": false
  }]
}`

func TestWorkflowResourceSchema(t *testing.T) {
	var resp resource.SchemaResponse
	NewWorkflowResource().Schema(t.Context(), resource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("schema diagnostics: %v", resp.Diagnostics)
	}
	if diags := resp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
		t.Fatalf("schema implementation: %v", diags)
	}

	// The model attribute types must match the schema.
	action := resp.Schema.Blocks["action"].GetNestedObject()
	for name, want := range map[string]map[string]attr.Type{"email": workflowEmailAttrTypes, "webhook": workflowWebhookAttrTypes} {
		got, ok := action.GetBlocks()[name].Type().(types.ObjectType)
		if !ok || !reflect.DeepEqual(got.AttrTypes, want) {
			t.Errorf("%s attribute types = %v, want %v", name, got, want)
		}
	}

	// Every trigger and action attribute is described, and every optional
	// one is covered by the type validation.
	trigger := resp.Schema.Blocks["trigger"].GetNestedObject()
	validated := map[string]bool{"type": true}
	for _, a := range (workflowTriggerModel{}).attrs() {
		validated[a.name] = true
	}
	for name, a := range trigger.GetAttributes() {
		if a.GetMarkdownDescription() == "" {
			t.Errorf("trigger.%s has no description", name)
		}
		if !validated[name] {
			t.Errorf("trigger.%s is not in workflowTriggerModel.attrs()", name)
		}
	}
	validated = map[string]bool{"type": true}
	for _, a := range (workflowActionModel{}).attrs() {
		validated[a.name] = true
		if workflowActionAttrType(a.name) == "" {
			t.Errorf("action.%s belongs to no action type", a.name)
		}
	}
	for name, a := range action.GetAttributes() {
		if a.GetMarkdownDescription() == "" {
			t.Errorf("action.%s has no description", name)
		}
		if !validated[name] {
			t.Errorf("action.%s is not in workflowActionModel.attrs()", name)
		}
	}
}

// minimalWorkflow is a workflow with a document_added trigger and an
// assignment action that only set their type; every other nested attribute
// is null.
func minimalWorkflow() workflowResourceModel {
	return workflowResourceModel{
		Name:     types.StringValue("wf"),
		Order:    types.Int64Value(0),
		Enabled:  types.BoolValue(true),
		Triggers: []workflowTriggerModel{{Type: types.StringValue(workflowTriggerDocumentAdded)}},
		Actions:  []workflowActionModel{{Type: types.StringValue(workflowActionAssignment)}},
	}
}

func TestWorkflowToAPIDefaults(t *testing.T) {
	wf, diags := minimalWorkflow().toAPI(t.Context())
	if diags.HasError() {
		t.Fatal(diags)
	}
	b, err := json.Marshal(wf)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Triggers []map[string]any `json:"triggers"`
		Actions  []map[string]any `json:"actions"`
	}
	if err := json.Unmarshal(b, &body); err != nil {
		t.Fatal(err)
	}
	trigger, action := body.Triggers[0], body.Actions[0]

	// Server defaults are sent explicitly; sources must always be sent,
	// otherwise create and update apply different defaults.
	for key, want := range map[string]any{
		"type": 2.0, "sources": []any{}, "matching_algorithm": 0.0, "match": "", "is_insensitive": true,
		"filter_has_tags": []any{}, "filter_has_not_storage_paths": []any{},
		"schedule_offset_days": 0.0, "schedule_is_recurring": false,
		"schedule_recurring_interval_days": 1.0, "schedule_date_field": "added",
	} {
		if got, ok := trigger[key]; !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("trigger[%q] = %#v (present: %v), want %#v", key, got, ok, want)
		}
	}
	// Null fields are omitted, so the server applies its own validation.
	for _, key := range []string{"id", "filter_path", "filter_filename", "filter_mailrule", "filter_custom_field_query",
		"filter_has_correspondent", "filter_has_document_type", "filter_has_storage_path", "schedule_date_custom_field"} {
		if _, ok := trigger[key]; ok {
			t.Errorf("trigger[%q] should be omitted, got %#v", key, trigger[key])
		}
	}

	for key, want := range map[string]any{
		"type": 1.0, "assign_tags": []any{}, "assign_change_groups": []any{}, "remove_all_tags": false,
		"remove_owners": []any{}, "ai_create_missing": false,
	} {
		if got, ok := action[key]; !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("action[%q] = %#v (present: %v), want %#v", key, got, ok, want)
		}
	}
	for _, key := range []string{"id", "assign_title", "assign_owner", "email", "webhook", "passwords",
		"ai_suggestion_fields", "assign_custom_fields_values"} {
		if _, ok := action[key]; ok {
			t.Errorf("action[%q] should be omitted, got %#v", key, action[key])
		}
	}
}

func TestWorkflowFromAPIDefaultsAreNull(t *testing.T) {
	var wf api.Workflow
	if err := json.Unmarshal([]byte(workflowServerResponse), &wf); err != nil {
		t.Fatal(err)
	}
	var m workflowResourceModel
	if diags := m.fromAPI(t.Context(), &wf, workflowResourceModel{}); diags.HasError() {
		t.Fatal(diags)
	}
	want := minimalWorkflow()
	want.ID = types.Int64Value(7)
	assertAttrValuesEqual(t, "", want, m)
}

func TestWorkflowFromAPIKeepsExplicitDefaults(t *testing.T) {
	var wf api.Workflow
	if err := json.Unmarshal([]byte(workflowServerResponse), &wf); err != nil {
		t.Fatal(err)
	}
	prior := minimalWorkflow()
	prior.ID = types.Int64Value(7)
	prior.Triggers[0].Sources = types.SetValueMust(types.StringType, nil)
	prior.Triggers[0].Match = types.StringValue("")
	prior.Triggers[0].MatchingAlgorithm = types.StringValue("none")
	prior.Triggers[0].IsInsensitive = types.BoolValue(true)
	prior.Triggers[0].ScheduleRecurringIntervalDays = types.Int64Value(1)
	prior.Triggers[0].FilterHasTags = types.SetValueMust(types.Int64Type, nil)
	prior.Actions[0].AssignChangeGroups = types.SetValueMust(types.Int64Type, nil)
	prior.Actions[0].RemoveAllTags = types.BoolValue(false)
	prior.Actions[0].AssignTitle = types.StringValue("")

	var m workflowResourceModel
	if diags := m.fromAPI(t.Context(), &wf, prior); diags.HasError() {
		t.Fatal(diags)
	}
	assertAttrValuesEqual(t, "", prior, m)
}

func TestWorkflowFromAPIDrift(t *testing.T) {
	var wf api.Workflow
	if err := json.Unmarshal([]byte(workflowServerResponse), &wf); err != nil {
		t.Fatal(err)
	}
	// Changed outside of Terraform: not the default any more.
	wf.Triggers[0].IsInsensitive = false
	wf.Actions[0].AssignTags = []int64{3}

	prior := minimalWorkflow()
	prior.Actions[0].AssignChangeGroups = int64SetValue([]int64{5}) // removed outside of Terraform

	var m workflowResourceModel
	if diags := m.fromAPI(t.Context(), &wf, prior); diags.HasError() {
		t.Fatal(diags)
	}
	if got := m.Triggers[0].IsInsensitive; !got.Equal(types.BoolValue(false)) {
		t.Errorf("is_insensitive = %v, want false", got)
	}
	if got := m.Actions[0].AssignTags; !got.Equal(int64SetValue([]int64{3})) {
		t.Errorf("assign_tags = %v, want [3]", got)
	}
	if got := m.Actions[0].AssignChangeGroups; !got.IsNull() {
		t.Errorf("assign_change_groups = %v, want null", got)
	}
}

func TestWorkflowRoundTrip(t *testing.T) {
	ctx := t.Context()
	ids := func(v ...int64) types.Set { return int64SetValue(v) }
	strs := func(v ...string) types.Set { return stringSetValue(v) }
	email, _ := types.ObjectValueFrom(ctx, workflowEmailAttrTypes, workflowEmailModel{
		Subject: types.StringValue("New: {{ doc_title }}"), Body: types.StringValue("See {{ doc_url }}"),
		To: types.StringValue("a@example.com,b@example.com"), IncludeDocument: types.BoolValue(true),
	})
	webhook, _ := types.ObjectValueFrom(ctx, workflowWebhookAttrTypes, workflowWebhookModel{
		URL: types.StringValue("https://hooks.example.com/paperless"), UseParams: types.BoolValue(false),
		AsJSON: types.BoolValue(true), Params: types.MapNull(types.StringType), Body: types.StringValue(`{"id": "{{ doc_id }}"}`),
		Headers:         types.MapValueMust(types.StringType, map[string]attr.Value{"Authorization": types.StringValue("Bearer x")}),
		IncludeDocument: types.BoolNull(),
	})
	webhookDefaults, _ := types.ObjectValueFrom(ctx, workflowWebhookAttrTypes, workflowWebhookModel{
		URL: types.StringValue("https://hooks.example.com/other"), UseParams: types.BoolNull(), AsJSON: types.BoolNull(),
		Params:  types.MapValueMust(types.StringType, map[string]attr.Value{"title": types.StringValue("{{ doc_title }}")}),
		Body:    types.StringNull(),
		Headers: types.MapNull(types.StringType), IncludeDocument: types.BoolValue(false),
	})

	model := workflowResourceModel{
		ID: types.Int64Value(3), Name: types.StringValue("round trip"), Order: types.Int64Value(-2), Enabled: types.BoolValue(false),
		Triggers: []workflowTriggerModel{
			{Type: types.StringValue(workflowTriggerConsumptionStarted), Sources: strs("web_ui", "consume_folder"),
				FilterFilename: types.StringValue("*.pdf"), FilterPath: types.StringValue("/inbox/*"), FilterMailrule: types.Int64Value(4)},
			{Type: types.StringValue(workflowTriggerDocumentUpdated), MatchingAlgorithm: types.StringValue("regex"),
				Match: types.StringValue("^invoice"), IsInsensitive: types.BoolValue(false),
				FilterHasTags: ids(1, 2), FilterHasAllTags: ids(3), FilterHasNotTags: ids(4),
				FilterHasCorrespondent: types.Int64Value(5), FilterHasAnyCorrespondents: ids(6), FilterHasNotCorrespondents: ids(7),
				FilterHasDocumentType: types.Int64Value(8), FilterHasAnyDocumentTypes: ids(9), FilterHasNotDocumentTypes: ids(10),
				FilterHasStoragePath: types.Int64Value(11), FilterHasAnyStoragePaths: ids(12), FilterHasNotStoragePaths: ids(13),
				FilterCustomFieldQuery: types.StringValue(`["due","exists",true]`)},
			{Type: types.StringValue(workflowTriggerScheduled), ScheduleDateField: types.StringValue("custom_field"),
				ScheduleDateCustomField: types.Int64Value(2), ScheduleOffsetDays: types.Int64Value(-7),
				ScheduleIsRecurring: types.BoolValue(true), ScheduleRecurringIntervalDays: types.Int64Value(30)},
		},
		Actions: []workflowActionModel{
			{Type: types.StringValue(workflowActionAssignment), AssignTitle: types.StringValue("{{ correspondent }}"),
				AssignTags: ids(1), AssignCorrespondent: types.Int64Value(2), AssignDocumentType: types.Int64Value(3),
				AssignStoragePath: types.Int64Value(4), AssignOwner: types.Int64Value(5), AssignViewUsers: ids(6),
				AssignViewGroups: ids(7), AssignChangeUsers: ids(8), AssignChangeGroups: ids(9, 10), AssignCustomFields: ids(11)},
			{Type: types.StringValue(workflowActionRemoval), RemoveAllTags: types.BoolValue(true), RemoveCorrespondents: ids(1),
				RemoveAllDocumentTypes: types.BoolValue(true), RemoveStoragePaths: ids(2), RemoveCustomFields: ids(3),
				RemoveOwners: ids(4), RemoveViewUsers: ids(5), RemoveViewGroups: ids(6), RemoveChangeUsers: ids(7), RemoveChangeGroups: ids(8)},
			{Type: types.StringValue(workflowActionRemoval), RemoveAllCorrespondents: types.BoolValue(true),
				RemoveAllStoragePaths: types.BoolValue(true), RemoveAllCustomFields: types.BoolValue(true),
				RemoveAllOwners: types.BoolValue(true), RemoveAllPermissions: types.BoolValue(true), RemoveTags: ids(9)},
			{Type: types.StringValue(workflowActionEmail), Email: email},
			{Type: types.StringValue(workflowActionWebhook), Webhook: webhook},
			{Type: types.StringValue(workflowActionWebhook), Webhook: webhookDefaults},
			{Type: types.StringValue(workflowActionPasswordRemoval),
				Passwords: types.ListValueMust(types.StringType, []attr.Value{types.StringValue("b"), types.StringValue("a")})},
			{Type: types.StringValue(workflowActionApplyAISuggestions), AISuggestionFields: strs("title", "tags", "correspondent", "document_type"),
				AICreateMissing: types.BoolValue(true), AIOverwriteExisting: types.BoolValue(false)},
			{Type: types.StringValue(workflowActionMoveToTrash)},
			{Type: types.StringValue(workflowActionRemoteOCR)},
		},
	}
	for i := range model.Actions {
		if model.Actions[i].Email.IsNull() {
			model.Actions[i].Email = types.ObjectNull(workflowEmailAttrTypes)
		}
		if model.Actions[i].Webhook.IsNull() {
			model.Actions[i].Webhook = types.ObjectNull(workflowWebhookAttrTypes)
		}
	}

	body, diags := model.toAPI(ctx)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if got := body.Triggers[0].Sources; !reflect.DeepEqual(got, []int64{1, 4}) {
		t.Errorf("sources = %v, want [1 4]", got)
	}
	if got := body.Actions[6].Passwords; !reflect.DeepEqual(got, []string{"b", "a"}) {
		t.Errorf("passwords = %v, want the configured order", got)
	}
	if body.Actions[5].Webhook == nil || !body.Actions[5].Webhook.UseParams {
		t.Errorf("webhook use_params should default to true: %+v", body.Actions[5].Webhook)
	}

	// Simulate the server: echo the request, with IDs.
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	var echoed api.Workflow
	if err := json.Unmarshal(b, &echoed); err != nil {
		t.Fatal(err)
	}
	echoed.ID = 3

	var got workflowResourceModel
	if diags := got.fromAPI(ctx, &echoed, model); diags.HasError() {
		t.Fatal(diags)
	}
	assertAttrValuesEqual(t, "", model, got)
}

func TestWorkflowFromAPIUnknownEnum(t *testing.T) {
	wf := api.Workflow{ID: 1, Triggers: []api.WorkflowTrigger{{Type: 99}}, Actions: []api.WorkflowAction{{Type: 1}}}
	var m workflowResourceModel
	diags := m.fromAPI(t.Context(), &wf, workflowResourceModel{})
	if !diags.HasError() || !strings.Contains(diags[0].Detail(), "99") {
		t.Errorf("expected an error for an unknown trigger type, got %v", diags)
	}
}

func TestWorkflowTriggerMatchingAlgorithmEnum(t *testing.T) {
	if got := workflowTriggerMatchingAlgorithmEnum.Markdown(); got != "`none`, `any`, `all`, `exact`, `regex`, `fuzzy`" {
		t.Errorf("Markdown() = %s", got)
	}
	if v, ok := workflowTriggerMatchingAlgorithmEnum.Int("fuzzy"); !ok || v != 5 {
		t.Errorf("fuzzy = %d, %v", v, ok)
	}
}

// assertAttrValuesEqual compares two structs field by field, using Equal
// for framework values (reflect.DeepEqual is too strict for sets).
func assertAttrValuesEqual(t *testing.T, prefix string, want, got any) {
	t.Helper()
	wv, gv := reflect.ValueOf(want), reflect.ValueOf(got)
	switch wv.Kind() {
	case reflect.Struct:
		if av, ok := want.(attr.Value); ok {
			gav, ok := got.(attr.Value)
			if !ok {
				t.Fatalf("%s: got %T, want an attr.Value", prefix, got)
			}
			// Zero values in test models are untyped nulls.
			if av.IsNull() && gav.IsNull() {
				return
			}
			if !av.Equal(gav) {
				t.Errorf("%s = %v, want %v", prefix, got, want)
			}
			return
		}
		for i := range wv.NumField() {
			name := wv.Type().Field(i).Tag.Get("tfsdk")
			assertAttrValuesEqual(t, strings.TrimPrefix(prefix+"."+name, "."), wv.Field(i).Interface(), gv.Field(i).Interface())
		}
	case reflect.Slice:
		if wv.Len() != gv.Len() {
			t.Errorf("%s has %d elements, want %d", prefix, gv.Len(), wv.Len())
			return
		}
		for i := range wv.Len() {
			assertAttrValuesEqual(t, fmt.Sprintf("%s[%d]", prefix, i), wv.Index(i).Interface(), gv.Index(i).Interface())
		}
	default:
		if !reflect.DeepEqual(want, got) {
			t.Errorf("%s = %v, want %v", prefix, got, want)
		}
	}
}

func TestValidateWorkflowTrigger(t *testing.T) {
	str := types.StringValue
	tests := map[string]struct {
		trigger  workflowTriggerModel
		errors   []string // attribute names with an error
		warnings []string // attribute names with a warning
	}{
		"document_added without filters": {
			trigger: workflowTriggerModel{Type: str(workflowTriggerDocumentAdded)},
		},
		"sources on document_added": {
			trigger:  workflowTriggerModel{Type: str(workflowTriggerDocumentAdded), Sources: stringSetValue([]string{"web_ui"})},
			warnings: []string{"sources"},
		},
		"empty sources on document_added": {
			trigger: workflowTriggerModel{Type: str(workflowTriggerDocumentAdded), Sources: stringSetValue(nil)},
		},
		"unknown sources on document_added": {
			trigger: workflowTriggerModel{Type: str(workflowTriggerDocumentAdded), Sources: types.SetUnknown(types.StringType)},
		},
		"consumption without filters": {
			trigger: workflowTriggerModel{Type: str(workflowTriggerConsumptionStarted), Sources: stringSetValue([]string{"web_ui"})},
			errors:  []string{"type"},
		},
		"consumption with unknown mail rule": {
			trigger: workflowTriggerModel{Type: str(workflowTriggerConsumptionStarted), FilterMailrule: types.Int64Unknown()},
		},
		"consumption with document filters": {
			trigger: workflowTriggerModel{
				Type: str(workflowTriggerConsumptionStarted), FilterPath: str("/x/*"),
				FilterHasTags: int64SetValue([]int64{1}), IsInsensitive: types.BoolValue(false),
				MatchingAlgorithm: str("none"), FilterHasCorrespondent: types.Int64Value(2),
			},
			errors: []string{"is_insensitive", "filter_has_tags", "filter_has_correspondent"},
		},
		"schedule on manual": {
			trigger: workflowTriggerModel{Type: str(workflowTriggerManual), ScheduleOffsetDays: types.Int64Value(3), ScheduleDateField: str("added")},
			errors:  []string{"schedule_offset_days"},
		},
		"custom field date without field": {
			trigger: workflowTriggerModel{Type: str(workflowTriggerScheduled), ScheduleDateField: str("custom_field")},
			errors:  []string{"schedule_date_custom_field"},
		},
		"custom field without custom_field date": {
			trigger: workflowTriggerModel{Type: str(workflowTriggerScheduled), ScheduleDateCustomField: types.Int64Value(1)},
			errors:  []string{"schedule_date_custom_field"},
		},
		"algorithm without match": {
			trigger: workflowTriggerModel{Type: str(workflowTriggerDocumentUpdated), MatchingAlgorithm: str("any")},
			errors:  []string{"match"},
		},
		"match without algorithm": {
			trigger: workflowTriggerModel{Type: str(workflowTriggerDocumentUpdated), Match: str("invoice")},
			errors:  []string{"matching_algorithm"},
		},
		"match with algorithm": {
			trigger: workflowTriggerModel{Type: str(workflowTriggerDocumentUpdated), Match: str("invoice"), MatchingAlgorithm: str("exact")},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			p := path.Root("trigger").AtListIndex(0)
			diags := validateWorkflowTrigger(tc.trigger, p)
			assertErrorPaths(t, diags.Errors(), p, tc.errors)
			assertErrorPaths(t, diags.Warnings(), p, tc.warnings)
		})
	}
}

func TestValidateWorkflowAction(t *testing.T) {
	str := types.StringValue
	email := types.ObjectValueMust(workflowEmailAttrTypes, map[string]attr.Value{
		"subject": str("s"), "body": str("b"), "to": str("a@example.com"), "include_document": types.BoolNull(),
	})
	tests := map[string]struct {
		action workflowActionModel
		errors []string
	}{
		"assignment": {
			action: workflowActionModel{Type: str(workflowActionAssignment), AssignChangeGroups: types.SetUnknown(types.Int64Type), AssignTitle: str("x")},
		},
		"assignment with default-valued removal attributes": {
			action: workflowActionModel{Type: str(workflowActionAssignment), RemoveAllTags: types.BoolValue(false), RemoveTags: int64SetValue(nil)},
		},
		"assignment with removal attributes": {
			action: workflowActionModel{Type: str(workflowActionAssignment), RemoveAllTags: types.BoolValue(true), RemoveTags: int64SetValue([]int64{1})},
			errors: []string{"remove_all_tags", "remove_tags"},
		},
		"removal with assignment attributes": {
			action: workflowActionModel{Type: str(workflowActionRemoval), AssignTags: int64SetValue([]int64{1}), AssignOwner: types.Int64Value(1)},
			errors: []string{"assign_tags", "assign_owner"},
		},
		"removal with conflicting attributes": {
			action: workflowActionModel{
				Type: str(workflowActionRemoval), RemoveAllTags: types.BoolValue(true), RemoveTags: int64SetValue([]int64{1}),
				RemoveAllPermissions: types.BoolValue(true), RemoveViewGroups: int64SetValue([]int64{2}),
				RemoveAllOwners: types.BoolValue(false), RemoveOwners: int64SetValue([]int64{3}),
			},
			errors: []string{"remove_tags", "remove_view_groups"},
		},
		"email without block": {
			action: workflowActionModel{Type: str(workflowActionEmail)},
			errors: []string{"email"},
		},
		"email": {
			action: workflowActionModel{Type: str(workflowActionEmail), Email: email},
		},
		"email without recipients": {
			action: workflowActionModel{Type: str(workflowActionEmail), Email: types.ObjectValueMust(workflowEmailAttrTypes, map[string]attr.Value{
				"subject": str("s"), "body": str("b"), "to": types.StringNull(), "include_document": types.BoolNull(),
			})},
			errors: []string{"email.to"},
		},
		"email block on webhook action": {
			action: workflowActionModel{Type: str(workflowActionWebhook), Email: email},
			errors: []string{"email", "webhook"},
		},
		"password removal without passwords": {
			action: workflowActionModel{Type: str(workflowActionPasswordRemoval)},
			errors: []string{"passwords"},
		},
		"ai without fields": {
			action: workflowActionModel{Type: str(workflowActionApplyAISuggestions), AICreateMissing: types.BoolValue(true)},
			errors: []string{"ai_suggestion_fields"},
		},
		"ai options on assignment": {
			action: workflowActionModel{Type: str(workflowActionAssignment), AIOverwriteExisting: types.BoolValue(true)},
			errors: []string{"ai_overwrite_existing"},
		},
		"move to trash with title": {
			action: workflowActionModel{Type: str(workflowActionMoveToTrash), AssignTitle: str("x")},
			errors: []string{"assign_title"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			p := path.Root("action").AtListIndex(0)
			diags := validateWorkflowAction(tc.action, p)
			assertErrorPaths(t, diags.Errors(), p, tc.errors)
			assertErrorPaths(t, diags.Warnings(), p, nil)
		})
	}
}

// assertErrorPaths checks that diags has exactly one diagnostic for each
// attribute name in want, below p.
func assertErrorPaths(t *testing.T, diags diag.Diagnostics, p path.Path, want []string) {
	t.Helper()
	var got []string
	for _, d := range diags {
		dp, ok := d.(diag.DiagnosticWithPath)
		if !ok {
			t.Errorf("diagnostic without attribute path: %s: %s", d.Summary(), d.Detail())
			continue
		}
		got = append(got, strings.TrimPrefix(dp.Path().String(), p.String()+"."))
	}
	slices.Sort(got)
	want = slices.Clone(want)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("diagnostics on %v, want %v: %v", got, want, diags)
	}
}
