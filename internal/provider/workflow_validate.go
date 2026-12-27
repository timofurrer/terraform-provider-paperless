// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// Validation of trigger and action blocks against their type.
//
// Paperless-ngx stores every field for every trigger and action type but only
// evaluates the fields that belong to the type (documents/matching.py,
// documents/workflows/). A filter that is ignored for the trigger type would
// make the workflow run on more documents than intended, so attributes that
// do not apply to the type are rejected when they hold a value other than
// the default. The checks the server itself makes (documents/serialisers.py)
// are mirrored, so they fail at plan time instead of during apply.

// workflowAttr is an attribute of a trigger or action block with its
// Paperless-ngx default (nil for "null, empty or false").
type workflowAttr struct {
	name  string
	value attr.Value
	def   attr.Value
}

// hasValue reports whether the attribute is known and holds something other
// than its default. Unknown values are not reported: they are validated
// again once they are known.
func (a workflowAttr) hasValue() bool {
	v := a.value
	if v == nil || v.IsNull() || v.IsUnknown() {
		return false
	}
	if a.def != nil {
		return !v.Equal(a.def)
	}
	switch v := v.(type) {
	case types.Set:
		return len(v.Elements()) > 0
	case types.List:
		return len(v.Elements()) > 0
	case types.Map:
		return len(v.Elements()) > 0
	case types.String:
		return v.ValueString() != ""
	case types.Bool:
		return v.ValueBool()
	}
	return true
}

func (t workflowTriggerModel) attrs() []workflowAttr {
	return []workflowAttr{
		{"sources", t.Sources, nil},
		{"filter_filename", t.FilterFilename, nil},
		{"filter_path", t.FilterPath, nil},
		{"filter_mailrule", t.FilterMailrule, nil},
		{"matching_algorithm", t.MatchingAlgorithm, types.StringValue(workflowDefaultMatchingAlgorithm)},
		{"match", t.Match, nil},
		{"is_insensitive", t.IsInsensitive, types.BoolValue(workflowDefaultIsInsensitive)},
		{"filter_has_tags", t.FilterHasTags, nil},
		{"filter_has_all_tags", t.FilterHasAllTags, nil},
		{"filter_has_not_tags", t.FilterHasNotTags, nil},
		{"filter_has_correspondent", t.FilterHasCorrespondent, nil},
		{"filter_has_any_correspondents", t.FilterHasAnyCorrespondents, nil},
		{"filter_has_not_correspondents", t.FilterHasNotCorrespondents, nil},
		{"filter_has_document_type", t.FilterHasDocumentType, nil},
		{"filter_has_any_document_types", t.FilterHasAnyDocumentTypes, nil},
		{"filter_has_not_document_types", t.FilterHasNotDocumentTypes, nil},
		{"filter_has_storage_path", t.FilterHasStoragePath, nil},
		{"filter_has_any_storage_paths", t.FilterHasAnyStoragePaths, nil},
		{"filter_has_not_storage_paths", t.FilterHasNotStoragePaths, nil},
		{"filter_custom_field_query", t.FilterCustomFieldQuery, nil},
		{"schedule_date_field", t.ScheduleDateField, types.StringValue(workflowDefaultScheduleDateField)},
		{"schedule_date_custom_field", t.ScheduleDateCustomField, nil},
		{"schedule_offset_days", t.ScheduleOffsetDays, types.Int64Value(workflowDefaultScheduleOffsetDays)},
		{"schedule_is_recurring", t.ScheduleIsRecurring, types.BoolValue(workflowDefaultScheduleIsRecurring)},
		{"schedule_recurring_interval_days", t.ScheduleRecurringIntervalDays, types.Int64Value(workflowDefaultScheduleRecurringIntervalDays)},
	}
}

// workflowTriggerAttrTypes lists the trigger types each trigger attribute
// applies to; attributes not listed apply to every type.
var workflowTriggerAttrTypes = func() map[string][]string {
	consumption := []string{workflowTriggerConsumptionStarted}
	scheduled := []string{workflowTriggerScheduled}
	m := map[string][]string{
		"sources":         consumption,
		"filter_path":     consumption,
		"filter_mailrule": consumption,
	}
	for _, name := range []string{
		"matching_algorithm", "match", "is_insensitive",
		"filter_has_tags", "filter_has_all_tags", "filter_has_not_tags",
		"filter_has_correspondent", "filter_has_any_correspondents", "filter_has_not_correspondents",
		"filter_has_document_type", "filter_has_any_document_types", "filter_has_not_document_types",
		"filter_has_storage_path", "filter_has_any_storage_paths", "filter_has_not_storage_paths",
		"filter_custom_field_query",
	} {
		m[name] = workflowDocumentTriggerTypes
	}
	for _, name := range []string{
		"schedule_date_field", "schedule_date_custom_field", "schedule_offset_days",
		"schedule_is_recurring", "schedule_recurring_interval_days",
	} {
		m[name] = scheduled
	}
	return m
}()

func (a workflowActionModel) attrs() []workflowAttr {
	return []workflowAttr{
		{"assign_title", a.AssignTitle, nil},
		{"assign_tags", a.AssignTags, nil},
		{"assign_correspondent", a.AssignCorrespondent, nil},
		{"assign_document_type", a.AssignDocumentType, nil},
		{"assign_storage_path", a.AssignStoragePath, nil},
		{"assign_owner", a.AssignOwner, nil},
		{"assign_view_users", a.AssignViewUsers, nil},
		{"assign_view_groups", a.AssignViewGroups, nil},
		{"assign_change_users", a.AssignChangeUsers, nil},
		{"assign_change_groups", a.AssignChangeGroups, nil},
		{"assign_custom_fields", a.AssignCustomFields, nil},
		{"assign_custom_fields_values", a.AssignCustomFieldsValues, nil},
		{"remove_all_tags", a.RemoveAllTags, nil},
		{"remove_tags", a.RemoveTags, nil},
		{"remove_all_correspondents", a.RemoveAllCorrespondents, nil},
		{"remove_correspondents", a.RemoveCorrespondents, nil},
		{"remove_all_document_types", a.RemoveAllDocumentTypes, nil},
		{"remove_document_types", a.RemoveDocumentTypes, nil},
		{"remove_all_storage_paths", a.RemoveAllStoragePaths, nil},
		{"remove_storage_paths", a.RemoveStoragePaths, nil},
		{"remove_all_custom_fields", a.RemoveAllCustomFields, nil},
		{"remove_custom_fields", a.RemoveCustomFields, nil},
		{"remove_all_owners", a.RemoveAllOwners, nil},
		{"remove_owners", a.RemoveOwners, nil},
		{"remove_all_permissions", a.RemoveAllPermissions, nil},
		{"remove_view_users", a.RemoveViewUsers, nil},
		{"remove_view_groups", a.RemoveViewGroups, nil},
		{"remove_change_users", a.RemoveChangeUsers, nil},
		{"remove_change_groups", a.RemoveChangeGroups, nil},
		{"email", a.Email, nil},
		{"webhook", a.Webhook, nil},
		{"passwords", a.Passwords, nil},
		{"ai_suggestion_fields", a.AISuggestionFields, nil},
		{"ai_create_missing", a.AICreateMissing, nil},
		{"ai_overwrite_existing", a.AIOverwriteExisting, nil},
	}
}

// workflowActionAttrType returns the action type an action attribute
// belongs to.
func workflowActionAttrType(name string) string {
	switch {
	case strings.HasPrefix(name, "assign_"):
		return workflowActionAssignment
	case strings.HasPrefix(name, "remove_"):
		return workflowActionRemoval
	case strings.HasPrefix(name, "ai_"):
		return workflowActionApplyAISuggestions
	case name == "email":
		return workflowActionEmail
	case name == "webhook":
		return workflowActionWebhook
	case name == "passwords":
		return workflowActionPasswordRemoval
	}
	return ""
}

// workflowRequiredActionAttr is the attribute each action type requires.
var workflowRequiredActionAttr = map[string]string{
	workflowActionEmail:              "email",
	workflowActionWebhook:            "webhook",
	workflowActionPasswordRemoval:    "passwords",
	workflowActionApplyAISuggestions: "ai_suggestion_fields",
}

// workflowRemoveAllConflicts maps each remove_all_* attribute to the
// attributes it makes pointless.
var workflowRemoveAllConflicts = []struct {
	all       string
	conflicts []string
}{
	{"remove_all_tags", []string{"remove_tags"}},
	{"remove_all_correspondents", []string{"remove_correspondents"}},
	{"remove_all_document_types", []string{"remove_document_types"}},
	{"remove_all_storage_paths", []string{"remove_storage_paths"}},
	{"remove_all_custom_fields", []string{"remove_custom_fields"}},
	{"remove_all_owners", []string{"remove_owners"}},
	{"remove_all_permissions", []string{"remove_view_users", "remove_view_groups", "remove_change_users", "remove_change_groups"}},
}

// ValidateConfig checks trigger and action blocks against their type.
func (r *workflowResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	triggers, triggersKnown, d := workflowBlocks[workflowTriggerModel](ctx, req.Config, "trigger")
	resp.Diagnostics.Append(d...)
	actions, _, d := workflowBlocks[workflowActionModel](ctx, req.Config, "action")
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Trigger types, if all are known.
	var triggerTypes []string
	for i, t := range triggers {
		p := path.Root("trigger").AtListIndex(i)
		if t == nil || !wfIsSet(t.Type) {
			triggersKnown = false
			continue
		}
		triggerTypes = append(triggerTypes, t.Type.ValueString())
		resp.Diagnostics.Append(validateWorkflowTrigger(*t, p)...)
	}

	for i, a := range actions {
		p := path.Root("action").AtListIndex(i)
		if a == nil || !wfIsSet(a.Type) {
			continue
		}
		resp.Diagnostics.Append(validateWorkflowAction(*a, p)...)
		if !triggersKnown {
			continue
		}
		switch a.Type.ValueString() {
		case workflowActionRemoteOCR:
			if !slices.Contains(triggerTypes, workflowTriggerConsumptionStarted) {
				resp.Diagnostics.AddAttributeError(p.AtName("type"), "Invalid workflow action",
					fmt.Sprintf("A `%s` action needs a `%s` trigger in the same workflow.", workflowActionRemoteOCR, workflowTriggerConsumptionStarted))
			}
		case workflowActionApplyAISuggestions:
			if !slices.ContainsFunc(triggerTypes, func(t string) bool { return t != workflowTriggerConsumptionStarted }) {
				resp.Diagnostics.AddAttributeError(p.AtName("type"), "Invalid workflow action",
					fmt.Sprintf("An `%s` action needs a trigger other than `%s` in the same workflow: "+
						"suggestions are made from the document content, which does not exist before consumption.",
						workflowActionApplyAISuggestions, workflowTriggerConsumptionStarted))
			}
		}
	}
}

// workflowBlocks reads the list block name from the configuration. Unknown
// blocks (e.g. from a dynamic block over an unknown value) are nil; known
// reports whether the list itself and all its elements are known.
func workflowBlocks[T any](ctx context.Context, config tfsdk.Config, name string) ([]*T, bool, diag.Diagnostics) {
	var list types.List
	diags := config.GetAttribute(ctx, path.Root(name), &list)
	if diags.HasError() || list.IsNull() || list.IsUnknown() {
		return nil, false, diags
	}
	known := true
	out := make([]*T, 0, len(list.Elements()))
	for _, elem := range list.Elements() {
		obj, ok := elem.(types.Object)
		if !ok || obj.IsNull() || obj.IsUnknown() {
			known = false
			out = append(out, nil)
			continue
		}
		var m T
		diags.Append(obj.As(ctx, &m, basetypes.ObjectAsOptions{})...)
		out = append(out, &m)
	}
	return out, known, diags
}

func validateWorkflowTrigger(t workflowTriggerModel, p path.Path) diag.Diagnostics {
	var diags diag.Diagnostics
	typ := t.Type.ValueString()
	attrs := map[string]workflowAttr{}

	for _, a := range t.attrs() {
		attrs[a.name] = a
		allowed, restricted := workflowTriggerAttrTypes[a.name]
		if !restricted || slices.Contains(allowed, typ) || !a.hasValue() {
			continue
		}
		detail := fmt.Sprintf("`%s` has no effect on `%s` triggers; Paperless-ngx only evaluates it for %s triggers.",
			a.name, typ, workflowMarkdownList(allowed))
		if a.name == "sources" {
			// Only a warning: the API itself gives every new trigger the
			// sources consume_folder, api_upload and mail_fetch when none
			// are sent, whatever its type, so many existing triggers have
			// sources that Paperless-ngx ignores; configurations that copy
			// them (e.g. after an import) still plan.
			diags.AddAttributeWarning(p.AtName(a.name), "Attribute has no effect for the trigger type",
				detail+" Remove it to silence this warning.")
			continue
		}
		diags.AddAttributeError(p.AtName(a.name), "Attribute not supported by the trigger type", detail)
	}

	switch typ {
	case workflowTriggerConsumptionStarted:
		// documents/serialisers.py: WorkflowTriggerSerializer.validate
		filters := []workflowAttr{attrs["filter_filename"], attrs["filter_path"], attrs["filter_mailrule"]}
		if !slices.ContainsFunc(filters, func(a workflowAttr) bool { return a.hasValue() || a.value.IsUnknown() }) {
			diags.AddAttributeError(p.AtName("type"), "Missing trigger filter",
				fmt.Sprintf("A `%s` trigger needs at least one of `filter_filename`, `filter_path` and `filter_mailrule`.", workflowTriggerConsumptionStarted))
		}
	case workflowTriggerScheduled:
		field := attrs["schedule_date_field"].value
		customField := attrs["schedule_date_custom_field"]
		isCustom := wfIsSet(field) && field.Equal(types.StringValue("custom_field"))
		if isCustom && !customField.hasValue() && !customField.value.IsUnknown() {
			diags.AddAttributeError(p.AtName("schedule_date_custom_field"), "Missing schedule date custom field",
				"`schedule_date_custom_field` is required when `schedule_date_field` is `custom_field`.")
		}
		if !isCustom && !field.IsUnknown() && customField.hasValue() {
			diags.AddAttributeError(p.AtName("schedule_date_custom_field"), "Schedule date custom field not used",
				"`schedule_date_custom_field` only has an effect when `schedule_date_field` is `custom_field`.")
		}
	}

	if slices.Contains(workflowDocumentTriggerTypes, typ) {
		algo, match := attrs["matching_algorithm"], attrs["match"]
		switch {
		case algo.hasValue() && !match.hasValue() && !match.value.IsUnknown():
			diags.AddAttributeError(p.AtName("match"), "Missing match",
				"A `matching_algorithm` other than `none` needs `match`; without it the trigger never matches.")
		case match.hasValue() && !algo.hasValue() && !algo.value.IsUnknown():
			diags.AddAttributeError(p.AtName("matching_algorithm"), "Missing matching algorithm",
				"`match` only has an effect with a `matching_algorithm` other than `none`.")
		}
	}
	return diags
}

func validateWorkflowAction(a workflowActionModel, p path.Path) diag.Diagnostics {
	var diags diag.Diagnostics
	typ := a.Type.ValueString()
	attrs := map[string]workflowAttr{}

	for _, at := range a.attrs() {
		attrs[at.name] = at
		belongs := workflowActionAttrType(at.name)
		if belongs == typ || !at.hasValue() {
			continue
		}
		diags.AddAttributeError(p.AtName(at.name), "Attribute not supported by the action type",
			fmt.Sprintf("`%s` can only be used in `%s` actions, not in `%s` actions.", at.name, belongs, typ))
	}

	if required, ok := workflowRequiredActionAttr[typ]; ok {
		if at := attrs[required]; !at.hasValue() && !at.value.IsUnknown() {
			diags.AddAttributeError(p.AtName(required), "Missing attribute for the action type",
				fmt.Sprintf("`%s` actions need `%s`.", typ, required))
		}
	}

	// Required attributes of the email and webhook blocks (the framework
	// would also require them when the block is absent).
	for _, block := range []struct {
		name     string
		value    types.Object
		required []string
	}{
		{"email", a.Email, []string{"subject", "body", "to"}},
		{"webhook", a.Webhook, []string{"url"}},
	} {
		if !wfIsSet(block.value) {
			continue
		}
		blockAttrs := block.value.Attributes()
		for _, name := range block.required {
			if v := blockAttrs[name]; v == nil || v.IsNull() {
				diags.AddAttributeError(p.AtName(block.name).AtName(name), "Missing required attribute",
					fmt.Sprintf("The `%s` block needs `%s`.", block.name, name))
			}
		}
	}

	if typ == workflowActionAssignment {
		diags.Append(validateWorkflowCustomFieldValues(a, p)...)
	}

	if typ == workflowActionRemoval {
		for _, c := range workflowRemoveAllConflicts {
			if !attrs[c.all].hasValue() {
				continue
			}
			for _, name := range c.conflicts {
				if attrs[name].hasValue() {
					diags.AddAttributeError(p.AtName(name), "Conflicting attributes",
						fmt.Sprintf("`%s` conflicts with `%s = true`, which already removes all of them.", name, c.all))
				}
			}
		}
	}
	return diags
}
