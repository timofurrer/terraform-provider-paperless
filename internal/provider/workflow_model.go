// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// Null handling in trigger and action blocks
//
// Paperless-ngx returns every field of a trigger or action, most of them at
// their default: empty lists, null IDs, false, "". Keeping all of these in
// the state would fill plans (and configuration generated on import) with
// dozens of empty attributes per block. Instead, every optional attribute in
// a trigger or action block is null when it holds the Paperless-ngx default,
// and an unset attribute is sent as that default.
//
// A value the configuration sets explicitly to the default (`= []`, `= false`)
// stays in the state as long as the server still returns the default: the
// wfNested* helpers below get the prior value (from the plan after create and
// update, from the state on refresh) and keep it in that case. The prior
// value of a block is the block at the same index in the prior list.

// workflowResourceModel is the paperless_workflow resource.
type workflowResourceModel struct {
	ID       types.Int64            `tfsdk:"id"`
	Name     types.String           `tfsdk:"name"`
	Order    types.Int64            `tfsdk:"order"`
	Enabled  types.Bool             `tfsdk:"enabled"`
	Triggers []workflowTriggerModel `tfsdk:"trigger"`
	Actions  []workflowActionModel  `tfsdk:"action"`
}

// workflowTriggerModel is one trigger block.
type workflowTriggerModel struct {
	Type                          types.String `tfsdk:"type"`
	Sources                       types.Set    `tfsdk:"sources"`
	FilterFilename                types.String `tfsdk:"filter_filename"`
	FilterPath                    types.String `tfsdk:"filter_path"`
	FilterMailrule                types.Int64  `tfsdk:"filter_mailrule"`
	MatchingAlgorithm             types.String `tfsdk:"matching_algorithm"`
	Match                         types.String `tfsdk:"match"`
	IsInsensitive                 types.Bool   `tfsdk:"is_insensitive"`
	FilterHasTags                 types.Set    `tfsdk:"filter_has_tags"`
	FilterHasAllTags              types.Set    `tfsdk:"filter_has_all_tags"`
	FilterHasNotTags              types.Set    `tfsdk:"filter_has_not_tags"`
	FilterHasCorrespondent        types.Int64  `tfsdk:"filter_has_correspondent"`
	FilterHasAnyCorrespondents    types.Set    `tfsdk:"filter_has_any_correspondents"`
	FilterHasNotCorrespondents    types.Set    `tfsdk:"filter_has_not_correspondents"`
	FilterHasDocumentType         types.Int64  `tfsdk:"filter_has_document_type"`
	FilterHasAnyDocumentTypes     types.Set    `tfsdk:"filter_has_any_document_types"`
	FilterHasNotDocumentTypes     types.Set    `tfsdk:"filter_has_not_document_types"`
	FilterHasStoragePath          types.Int64  `tfsdk:"filter_has_storage_path"`
	FilterHasAnyStoragePaths      types.Set    `tfsdk:"filter_has_any_storage_paths"`
	FilterHasNotStoragePaths      types.Set    `tfsdk:"filter_has_not_storage_paths"`
	FilterCustomFieldQuery        types.String `tfsdk:"filter_custom_field_query"`
	ScheduleOffsetDays            types.Int64  `tfsdk:"schedule_offset_days"`
	ScheduleIsRecurring           types.Bool   `tfsdk:"schedule_is_recurring"`
	ScheduleRecurringIntervalDays types.Int64  `tfsdk:"schedule_recurring_interval_days"`
	ScheduleDateField             types.String `tfsdk:"schedule_date_field"`
	ScheduleDateCustomField       types.Int64  `tfsdk:"schedule_date_custom_field"`
}

// workflowActionModel is one action block.
type workflowActionModel struct {
	Type                     types.String `tfsdk:"type"`
	AssignTitle              types.String `tfsdk:"assign_title"`
	AssignTags               types.Set    `tfsdk:"assign_tags"`
	AssignCorrespondent      types.Int64  `tfsdk:"assign_correspondent"`
	AssignDocumentType       types.Int64  `tfsdk:"assign_document_type"`
	AssignStoragePath        types.Int64  `tfsdk:"assign_storage_path"`
	AssignOwner              types.Int64  `tfsdk:"assign_owner"`
	AssignViewUsers          types.Set    `tfsdk:"assign_view_users"`
	AssignViewGroups         types.Set    `tfsdk:"assign_view_groups"`
	AssignChangeUsers        types.Set    `tfsdk:"assign_change_users"`
	AssignChangeGroups       types.Set    `tfsdk:"assign_change_groups"`
	AssignCustomFields       types.Set    `tfsdk:"assign_custom_fields"`
	AssignCustomFieldsValues types.Map    `tfsdk:"assign_custom_fields_values"`
	RemoveAllTags            types.Bool   `tfsdk:"remove_all_tags"`
	RemoveTags               types.Set    `tfsdk:"remove_tags"`
	RemoveAllCorrespondents  types.Bool   `tfsdk:"remove_all_correspondents"`
	RemoveCorrespondents     types.Set    `tfsdk:"remove_correspondents"`
	RemoveAllDocumentTypes   types.Bool   `tfsdk:"remove_all_document_types"`
	RemoveDocumentTypes      types.Set    `tfsdk:"remove_document_types"`
	RemoveAllStoragePaths    types.Bool   `tfsdk:"remove_all_storage_paths"`
	RemoveStoragePaths       types.Set    `tfsdk:"remove_storage_paths"`
	RemoveAllCustomFields    types.Bool   `tfsdk:"remove_all_custom_fields"`
	RemoveCustomFields       types.Set    `tfsdk:"remove_custom_fields"`
	RemoveAllOwners          types.Bool   `tfsdk:"remove_all_owners"`
	RemoveOwners             types.Set    `tfsdk:"remove_owners"`
	RemoveAllPermissions     types.Bool   `tfsdk:"remove_all_permissions"`
	RemoveViewUsers          types.Set    `tfsdk:"remove_view_users"`
	RemoveViewGroups         types.Set    `tfsdk:"remove_view_groups"`
	RemoveChangeUsers        types.Set    `tfsdk:"remove_change_users"`
	RemoveChangeGroups       types.Set    `tfsdk:"remove_change_groups"`
	Email                    types.Object `tfsdk:"email"`
	Webhook                  types.Object `tfsdk:"webhook"`
	Passwords                types.List   `tfsdk:"passwords"`
	AISuggestionFields       types.Set    `tfsdk:"ai_suggestion_fields"`
	AICreateMissing          types.Bool   `tfsdk:"ai_create_missing"`
	AIOverwriteExisting      types.Bool   `tfsdk:"ai_overwrite_existing"`
}

// workflowEmailModel is the email block of an email action.
type workflowEmailModel struct {
	Subject         types.String `tfsdk:"subject"`
	Body            types.String `tfsdk:"body"`
	To              types.String `tfsdk:"to"`
	IncludeDocument types.Bool   `tfsdk:"include_document"`
}

var workflowEmailAttrTypes = map[string]attr.Type{
	"subject":          types.StringType,
	"body":             types.StringType,
	"to":               types.StringType,
	"include_document": types.BoolType,
}

// workflowWebhookModel is the webhook block of a webhook action.
type workflowWebhookModel struct {
	URL             types.String `tfsdk:"url"`
	UseParams       types.Bool   `tfsdk:"use_params"`
	AsJSON          types.Bool   `tfsdk:"as_json"`
	Params          types.Map    `tfsdk:"params"`
	Body            types.String `tfsdk:"body"`
	Headers         types.Map    `tfsdk:"headers"`
	IncludeDocument types.Bool   `tfsdk:"include_document"`
}

var workflowWebhookAttrTypes = map[string]attr.Type{
	"url":              types.StringType,
	"use_params":       types.BoolType,
	"as_json":          types.BoolType,
	"params":           types.MapType{ElemType: types.StringType},
	"body":             types.StringType,
	"headers":          types.MapType{ElemType: types.StringType},
	"include_document": types.BoolType,
}

// Server-side defaults of trigger and action fields (documents/models.py).
const (
	workflowDefaultMatchingAlgorithm             = "none"
	workflowDefaultIsInsensitive                 = true
	workflowDefaultScheduleOffsetDays            = 0
	workflowDefaultScheduleIsRecurring           = false
	workflowDefaultScheduleRecurringIntervalDays = 1
	workflowDefaultScheduleDateField             = "added"
	workflowDefaultWebhookUseParams              = true
	workflowDefaultOrder                         = 0
	workflowDefaultEnabled                       = true
)

// toAPI converts the model into the request body for create and update.
func (m workflowResourceModel) toAPI(ctx context.Context) (api.Workflow, diag.Diagnostics) {
	var diags diag.Diagnostics
	wf := api.Workflow{
		Name:     m.Name.ValueString(),
		Order:    wfInt64Or(m.Order, workflowDefaultOrder),
		Enabled:  wfBoolOr(m.Enabled, workflowDefaultEnabled),
		Triggers: make([]api.WorkflowTrigger, 0, len(m.Triggers)),
		Actions:  make([]api.WorkflowAction, 0, len(m.Actions)),
	}
	for _, t := range m.Triggers {
		at, d := t.toAPI(ctx)
		diags.Append(d...)
		wf.Triggers = append(wf.Triggers, at)
	}
	for _, a := range m.Actions {
		aa, d := a.toAPI(ctx)
		diags.Append(d...)
		wf.Actions = append(wf.Actions, aa)
	}
	return wf, diags
}

func (t workflowTriggerModel) toAPI(ctx context.Context) (api.WorkflowTrigger, diag.Diagnostics) {
	var diags diag.Diagnostics
	ids := func(s types.Set) []int64 {
		v, d := int64SetToSlice(ctx, s)
		diags.Append(d...)
		return v
	}

	typ, d := workflowTriggerTypeEnum.ToAPI(t.Type)
	diags.Append(d...)

	sourceNames, d := stringSetToSlice(ctx, t.Sources)
	diags.Append(d...)
	sources := make([]int64, 0, len(sourceNames))
	for _, name := range sourceNames {
		v, d := workflowTriggerSourceEnum.ToAPI(types.StringValue(name))
		diags.Append(d...)
		sources = append(sources, v)
	}
	slices.Sort(sources)

	matchingAlgorithm := types.StringValue(workflowDefaultMatchingAlgorithm)
	if wfIsSet(t.MatchingAlgorithm) {
		matchingAlgorithm = t.MatchingAlgorithm
	}
	algo, d := workflowTriggerMatchingAlgorithmEnum.ToAPI(matchingAlgorithm)
	diags.Append(d...)

	return api.WorkflowTrigger{
		Type:                          typ,
		Sources:                       sources,
		FilterPath:                    wfStringPtr(t.FilterPath),
		FilterFilename:                wfStringPtr(t.FilterFilename),
		FilterMailrule:                wfInt64Ptr(t.FilterMailrule),
		MatchingAlgorithm:             algo,
		Match:                         t.Match.ValueString(),
		IsInsensitive:                 wfBoolOr(t.IsInsensitive, workflowDefaultIsInsensitive),
		FilterHasTags:                 ids(t.FilterHasTags),
		FilterHasAllTags:              ids(t.FilterHasAllTags),
		FilterHasNotTags:              ids(t.FilterHasNotTags),
		FilterCustomFieldQuery:        wfStringPtr(t.FilterCustomFieldQuery),
		FilterHasAnyCorrespondents:    ids(t.FilterHasAnyCorrespondents),
		FilterHasNotCorrespondents:    ids(t.FilterHasNotCorrespondents),
		FilterHasAnyDocumentTypes:     ids(t.FilterHasAnyDocumentTypes),
		FilterHasNotDocumentTypes:     ids(t.FilterHasNotDocumentTypes),
		FilterHasAnyStoragePaths:      ids(t.FilterHasAnyStoragePaths),
		FilterHasNotStoragePaths:      ids(t.FilterHasNotStoragePaths),
		FilterHasCorrespondent:        wfInt64Ptr(t.FilterHasCorrespondent),
		FilterHasDocumentType:         wfInt64Ptr(t.FilterHasDocumentType),
		FilterHasStoragePath:          wfInt64Ptr(t.FilterHasStoragePath),
		ScheduleOffsetDays:            wfInt64Or(t.ScheduleOffsetDays, workflowDefaultScheduleOffsetDays),
		ScheduleIsRecurring:           wfBoolOr(t.ScheduleIsRecurring, workflowDefaultScheduleIsRecurring),
		ScheduleRecurringIntervalDays: wfInt64Or(t.ScheduleRecurringIntervalDays, workflowDefaultScheduleRecurringIntervalDays),
		ScheduleDateField:             wfStringOr(t.ScheduleDateField, workflowDefaultScheduleDateField),
		ScheduleDateCustomField:       wfInt64Ptr(t.ScheduleDateCustomField),
	}, diags
}

// toAPI converts the action into the request. It leaves out
// assign_custom_fields_values, see workflowCustomFieldValues.
func (a workflowActionModel) toAPI(ctx context.Context) (api.WorkflowAction, diag.Diagnostics) {
	var diags diag.Diagnostics
	ids := func(s types.Set) []int64 {
		v, d := int64SetToSlice(ctx, s)
		diags.Append(d...)
		return v
	}

	typ, d := workflowActionTypeEnum.ToAPI(a.Type)
	diags.Append(d...)

	out := api.WorkflowAction{
		Type:                    typ,
		AssignTitle:             wfStringPtr(a.AssignTitle),
		AssignTags:              ids(a.AssignTags),
		AssignCorrespondent:     wfInt64Ptr(a.AssignCorrespondent),
		AssignDocumentType:      wfInt64Ptr(a.AssignDocumentType),
		AssignStoragePath:       wfInt64Ptr(a.AssignStoragePath),
		AssignOwner:             wfInt64Ptr(a.AssignOwner),
		AssignViewUsers:         ids(a.AssignViewUsers),
		AssignViewGroups:        ids(a.AssignViewGroups),
		AssignChangeUsers:       ids(a.AssignChangeUsers),
		AssignChangeGroups:      ids(a.AssignChangeGroups),
		AssignCustomFields:      ids(a.AssignCustomFields),
		RemoveAllTags:           a.RemoveAllTags.ValueBool(),
		RemoveTags:              ids(a.RemoveTags),
		RemoveAllCorrespondents: a.RemoveAllCorrespondents.ValueBool(),
		RemoveCorrespondents:    ids(a.RemoveCorrespondents),
		RemoveAllDocumentTypes:  a.RemoveAllDocumentTypes.ValueBool(),
		RemoveDocumentTypes:     ids(a.RemoveDocumentTypes),
		RemoveAllStoragePaths:   a.RemoveAllStoragePaths.ValueBool(),
		RemoveStoragePaths:      ids(a.RemoveStoragePaths),
		RemoveCustomFields:      ids(a.RemoveCustomFields),
		RemoveAllCustomFields:   a.RemoveAllCustomFields.ValueBool(),
		RemoveAllOwners:         a.RemoveAllOwners.ValueBool(),
		RemoveOwners:            ids(a.RemoveOwners),
		RemoveAllPermissions:    a.RemoveAllPermissions.ValueBool(),
		RemoveViewUsers:         ids(a.RemoveViewUsers),
		RemoveViewGroups:        ids(a.RemoveViewGroups),
		RemoveChangeUsers:       ids(a.RemoveChangeUsers),
		RemoveChangeGroups:      ids(a.RemoveChangeGroups),
		AICreateMissing:         a.AICreateMissing.ValueBool(),
		AIOverwriteExisting:     a.AIOverwriteExisting.ValueBool(),
	}

	if wfIsSet(a.Passwords) {
		diags.Append(a.Passwords.ElementsAs(ctx, &out.Passwords, false)...)
	}
	if wfIsSet(a.AISuggestionFields) {
		fields, d := stringSetToSlice(ctx, a.AISuggestionFields)
		diags.Append(d...)
		out.AISuggestionFields = fields
	}

	if wfIsSet(a.Email) {
		var e workflowEmailModel
		diags.Append(a.Email.As(ctx, &e, basetypes.ObjectAsOptions{})...)
		out.Email = &api.WorkflowActionEmail{
			Subject:         e.Subject.ValueString(),
			Body:            e.Body.ValueString(),
			To:              e.To.ValueString(),
			IncludeDocument: e.IncludeDocument.ValueBool(),
		}
	}
	if wfIsSet(a.Webhook) {
		var w workflowWebhookModel
		diags.Append(a.Webhook.As(ctx, &w, basetypes.ObjectAsOptions{})...)
		out.Webhook = &api.WorkflowActionWebhook{
			URL:             w.URL.ValueString(),
			UseParams:       wfBoolOr(w.UseParams, workflowDefaultWebhookUseParams),
			AsJSON:          w.AsJSON.ValueBool(),
			Body:            wfStringPtr(w.Body),
			IncludeDocument: w.IncludeDocument.ValueBool(),
		}
		if wfIsSet(w.Params) {
			diags.Append(w.Params.ElementsAs(ctx, &out.Webhook.Params, false)...)
		}
		if wfIsSet(w.Headers) {
			diags.Append(w.Headers.ElementsAs(ctx, &out.Webhook.Headers, false)...)
		}
	}
	return out, diags
}

// fromAPI sets the model from a workflow read from the API. prior is the
// plan (after create and update) or the state (on refresh, zero on import);
// see "Null handling" above.
func (m *workflowResourceModel) fromAPI(ctx context.Context, wf *api.Workflow, prior workflowResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.Int64Value(wf.ID)
	m.Name = types.StringValue(wf.Name)
	m.Order = types.Int64Value(wf.Order)
	m.Enabled = types.BoolValue(wf.Enabled)

	m.Triggers = make([]workflowTriggerModel, 0, len(wf.Triggers))
	for i, t := range wf.Triggers {
		var p workflowTriggerModel
		if i < len(prior.Triggers) {
			p = prior.Triggers[i]
		}
		var tm workflowTriggerModel
		diags.Append(tm.fromAPI(t, p)...)
		m.Triggers = append(m.Triggers, tm)
	}

	m.Actions = make([]workflowActionModel, 0, len(wf.Actions))
	for i, a := range wf.Actions {
		var p workflowActionModel
		if i < len(prior.Actions) {
			p = prior.Actions[i]
		}
		var am workflowActionModel
		diags.Append(am.fromAPI(ctx, a, p)...)
		m.Actions = append(m.Actions, am)
	}
	return diags
}

func (t *workflowTriggerModel) fromAPI(in api.WorkflowTrigger, p workflowTriggerModel) diag.Diagnostics {
	var diags diag.Diagnostics

	typ, d := workflowTriggerTypeEnum.FromAPI(in.Type)
	diags.Append(d...)
	t.Type = typ

	sources := make([]string, 0, len(in.Sources))
	for _, s := range in.Sources {
		name, d := workflowTriggerSourceEnum.FromAPI(s)
		diags.Append(d...)
		sources = append(sources, name.ValueString())
	}
	t.Sources = wfNestedStringSet(sources, p.Sources)

	algo, d := workflowTriggerMatchingAlgorithmEnum.FromAPI(in.MatchingAlgorithm)
	diags.Append(d...)
	t.MatchingAlgorithm = wfNestedStringDefault(algo.ValueString(), workflowDefaultMatchingAlgorithm, p.MatchingAlgorithm)

	t.FilterFilename = wfNestedString(in.FilterFilename, p.FilterFilename)
	t.FilterPath = wfNestedString(in.FilterPath, p.FilterPath)
	t.FilterMailrule = wfNestedInt64(in.FilterMailrule)
	t.Match = wfNestedString(&in.Match, p.Match)
	t.IsInsensitive = wfNestedBool(in.IsInsensitive, workflowDefaultIsInsensitive, p.IsInsensitive)
	t.FilterHasTags = wfNestedInt64Set(in.FilterHasTags, p.FilterHasTags)
	t.FilterHasAllTags = wfNestedInt64Set(in.FilterHasAllTags, p.FilterHasAllTags)
	t.FilterHasNotTags = wfNestedInt64Set(in.FilterHasNotTags, p.FilterHasNotTags)
	t.FilterHasCorrespondent = wfNestedInt64(in.FilterHasCorrespondent)
	t.FilterHasAnyCorrespondents = wfNestedInt64Set(in.FilterHasAnyCorrespondents, p.FilterHasAnyCorrespondents)
	t.FilterHasNotCorrespondents = wfNestedInt64Set(in.FilterHasNotCorrespondents, p.FilterHasNotCorrespondents)
	t.FilterHasDocumentType = wfNestedInt64(in.FilterHasDocumentType)
	t.FilterHasAnyDocumentTypes = wfNestedInt64Set(in.FilterHasAnyDocumentTypes, p.FilterHasAnyDocumentTypes)
	t.FilterHasNotDocumentTypes = wfNestedInt64Set(in.FilterHasNotDocumentTypes, p.FilterHasNotDocumentTypes)
	t.FilterHasStoragePath = wfNestedInt64(in.FilterHasStoragePath)
	t.FilterHasAnyStoragePaths = wfNestedInt64Set(in.FilterHasAnyStoragePaths, p.FilterHasAnyStoragePaths)
	t.FilterHasNotStoragePaths = wfNestedInt64Set(in.FilterHasNotStoragePaths, p.FilterHasNotStoragePaths)
	t.FilterCustomFieldQuery = wfNestedString(in.FilterCustomFieldQuery, p.FilterCustomFieldQuery)
	t.ScheduleOffsetDays = wfNestedInt64Default(in.ScheduleOffsetDays, workflowDefaultScheduleOffsetDays, p.ScheduleOffsetDays)
	t.ScheduleIsRecurring = wfNestedBool(in.ScheduleIsRecurring, workflowDefaultScheduleIsRecurring, p.ScheduleIsRecurring)
	t.ScheduleRecurringIntervalDays = wfNestedInt64Default(in.ScheduleRecurringIntervalDays, workflowDefaultScheduleRecurringIntervalDays, p.ScheduleRecurringIntervalDays)
	t.ScheduleDateField = wfNestedStringDefault(in.ScheduleDateField, workflowDefaultScheduleDateField, p.ScheduleDateField)
	t.ScheduleDateCustomField = wfNestedInt64(in.ScheduleDateCustomField)
	return diags
}

func (a *workflowActionModel) fromAPI(ctx context.Context, in api.WorkflowAction, p workflowActionModel) diag.Diagnostics {
	var diags diag.Diagnostics

	typ, d := workflowActionTypeEnum.FromAPI(in.Type)
	diags.Append(d...)
	a.Type = typ

	a.AssignTitle = wfNestedString(in.AssignTitle, p.AssignTitle)
	a.AssignTags = wfNestedInt64Set(in.AssignTags, p.AssignTags)
	a.AssignCorrespondent = wfNestedInt64(in.AssignCorrespondent)
	a.AssignDocumentType = wfNestedInt64(in.AssignDocumentType)
	a.AssignStoragePath = wfNestedInt64(in.AssignStoragePath)
	a.AssignOwner = wfNestedInt64(in.AssignOwner)
	a.AssignViewUsers = wfNestedInt64Set(in.AssignViewUsers, p.AssignViewUsers)
	a.AssignViewGroups = wfNestedInt64Set(in.AssignViewGroups, p.AssignViewGroups)
	a.AssignChangeUsers = wfNestedInt64Set(in.AssignChangeUsers, p.AssignChangeUsers)
	a.AssignChangeGroups = wfNestedInt64Set(in.AssignChangeGroups, p.AssignChangeGroups)
	a.AssignCustomFields = wfNestedInt64Set(in.AssignCustomFields, p.AssignCustomFields)
	a.AssignCustomFieldsValues = workflowCustomFieldValuesFromAPI(in.AssignCustomFieldsValues, in.AssignCustomFields, p.AssignCustomFieldsValues)
	a.RemoveAllTags = wfNestedBool(in.RemoveAllTags, false, p.RemoveAllTags)
	a.RemoveTags = wfNestedInt64Set(in.RemoveTags, p.RemoveTags)
	a.RemoveAllCorrespondents = wfNestedBool(in.RemoveAllCorrespondents, false, p.RemoveAllCorrespondents)
	a.RemoveCorrespondents = wfNestedInt64Set(in.RemoveCorrespondents, p.RemoveCorrespondents)
	a.RemoveAllDocumentTypes = wfNestedBool(in.RemoveAllDocumentTypes, false, p.RemoveAllDocumentTypes)
	a.RemoveDocumentTypes = wfNestedInt64Set(in.RemoveDocumentTypes, p.RemoveDocumentTypes)
	a.RemoveAllStoragePaths = wfNestedBool(in.RemoveAllStoragePaths, false, p.RemoveAllStoragePaths)
	a.RemoveStoragePaths = wfNestedInt64Set(in.RemoveStoragePaths, p.RemoveStoragePaths)
	a.RemoveAllCustomFields = wfNestedBool(in.RemoveAllCustomFields, false, p.RemoveAllCustomFields)
	a.RemoveCustomFields = wfNestedInt64Set(in.RemoveCustomFields, p.RemoveCustomFields)
	a.RemoveAllOwners = wfNestedBool(in.RemoveAllOwners, false, p.RemoveAllOwners)
	a.RemoveOwners = wfNestedInt64Set(in.RemoveOwners, p.RemoveOwners)
	a.RemoveAllPermissions = wfNestedBool(in.RemoveAllPermissions, false, p.RemoveAllPermissions)
	a.RemoveViewUsers = wfNestedInt64Set(in.RemoveViewUsers, p.RemoveViewUsers)
	a.RemoveViewGroups = wfNestedInt64Set(in.RemoveViewGroups, p.RemoveViewGroups)
	a.RemoveChangeUsers = wfNestedInt64Set(in.RemoveChangeUsers, p.RemoveChangeUsers)
	a.RemoveChangeGroups = wfNestedInt64Set(in.RemoveChangeGroups, p.RemoveChangeGroups)
	a.AISuggestionFields = wfNestedStringSet(in.AISuggestionFields, p.AISuggestionFields)
	a.AICreateMissing = wfNestedBool(in.AICreateMissing, false, p.AICreateMissing)
	a.AIOverwriteExisting = wfNestedBool(in.AIOverwriteExisting, false, p.AIOverwriteExisting)

	a.Passwords = types.ListNull(types.StringType)
	if len(in.Passwords) > 0 || wfIsEmpty(p.Passwords) {
		v, d := types.ListValueFrom(ctx, types.StringType, in.Passwords)
		diags.Append(d...)
		a.Passwords = v
	}

	a.Email = types.ObjectNull(workflowEmailAttrTypes)
	if in.Email != nil {
		var pe workflowEmailModel
		if wfIsSet(p.Email) {
			diags.Append(p.Email.As(ctx, &pe, basetypes.ObjectAsOptions{})...)
		}
		v, d := types.ObjectValueFrom(ctx, workflowEmailAttrTypes, workflowEmailModel{
			Subject:         types.StringValue(in.Email.Subject),
			Body:            types.StringValue(in.Email.Body),
			To:              types.StringValue(in.Email.To),
			IncludeDocument: wfNestedBool(in.Email.IncludeDocument, false, pe.IncludeDocument),
		})
		diags.Append(d...)
		a.Email = v
	}

	a.Webhook = types.ObjectNull(workflowWebhookAttrTypes)
	if in.Webhook != nil {
		var pw workflowWebhookModel
		if wfIsSet(p.Webhook) {
			diags.Append(p.Webhook.As(ctx, &pw, basetypes.ObjectAsOptions{})...)
		}
		v, d := types.ObjectValueFrom(ctx, workflowWebhookAttrTypes, workflowWebhookModel{
			URL:             types.StringValue(in.Webhook.URL),
			UseParams:       wfNestedBool(in.Webhook.UseParams, workflowDefaultWebhookUseParams, pw.UseParams),
			AsJSON:          wfNestedBool(in.Webhook.AsJSON, false, pw.AsJSON),
			Params:          wfNestedStringMap(in.Webhook.Params, pw.Params),
			Body:            wfNestedString(in.Webhook.Body, pw.Body),
			Headers:         wfNestedStringMap(in.Webhook.Headers, pw.Headers),
			IncludeDocument: wfNestedBool(in.Webhook.IncludeDocument, false, pw.IncludeDocument),
		})
		diags.Append(d...)
		a.Webhook = v
	}
	return diags
}

// wfIsSet reports whether v is known and not null.
func wfIsSet(v attr.Value) bool {
	return v != nil && !v.IsNull() && !v.IsUnknown()
}

// wfIsEmpty reports whether v is a known, empty list or set.
func wfIsEmpty(v interface {
	attr.Value
	Elements() []attr.Value
}) bool {
	return wfIsSet(v) && len(v.Elements()) == 0
}

func wfStringPtr(v types.String) *string {
	if !wfIsSet(v) {
		return nil
	}
	s := v.ValueString()
	return &s
}

func wfInt64Ptr(v types.Int64) *int64 {
	if !wfIsSet(v) {
		return nil
	}
	i := v.ValueInt64()
	return &i
}

func wfInt64Or(v types.Int64, def int64) int64 {
	if !wfIsSet(v) {
		return def
	}
	return v.ValueInt64()
}

func wfBoolOr(v types.Bool, def bool) bool {
	if !wfIsSet(v) {
		return def
	}
	return v.ValueBool()
}

func wfStringOr(v types.String, def string) string {
	if !wfIsSet(v) {
		return def
	}
	return v.ValueString()
}

// wfNestedString returns v, or null when v is nil or empty, unless prior is "".
func wfNestedString(v *string, prior types.String) types.String {
	if v == nil || *v == "" {
		if wfIsSet(prior) && prior.ValueString() == "" {
			return prior
		}
		return types.StringNull()
	}
	return types.StringValue(*v)
}

// wfNestedStringDefault returns v, or null when v is the default def and prior
// does not hold a value.
func wfNestedStringDefault(v, def string, prior types.String) types.String {
	if v == def && !wfIsSet(prior) {
		return types.StringNull()
	}
	return types.StringValue(v)
}

// wfNestedInt64 returns v, or null when v is nil.
func wfNestedInt64(v *int64) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(*v)
}

// wfNestedInt64Default returns v, or null when v is the default def and prior
// does not hold a value.
func wfNestedInt64Default(v, def int64, prior types.Int64) types.Int64 {
	if v == def && !wfIsSet(prior) {
		return types.Int64Null()
	}
	return types.Int64Value(v)
}

// wfNestedBool returns v, or null when v is the default def and prior does not
// hold a value.
func wfNestedBool(v, def bool, prior types.Bool) types.Bool {
	if v == def && !wfIsSet(prior) {
		return types.BoolNull()
	}
	return types.BoolValue(v)
}

// wfNestedInt64Set returns the IDs as a set, or null when there are none and
// prior is not an empty set.
func wfNestedInt64Set(ids []int64, prior types.Set) types.Set {
	if len(ids) == 0 && !wfIsEmpty(prior) {
		return types.SetNull(types.Int64Type)
	}
	return int64SetValue(ids)
}

// wfNestedStringSet returns the strings as a set, or null when there are none
// and prior is not an empty set.
func wfNestedStringSet(values []string, prior types.Set) types.Set {
	if len(values) == 0 && !wfIsEmpty(prior) {
		return types.SetNull(types.StringType)
	}
	return stringSetValue(values)
}

// wfNestedStringMap returns the map, or null when it is empty and prior is not
// an empty map.
func wfNestedStringMap(m map[string]string, prior types.Map) types.Map {
	priorEmpty := wfIsSet(prior) && len(prior.Elements()) == 0
	if len(m) == 0 && !priorEmpty {
		return types.MapNull(types.StringType)
	}
	elems := make(map[string]attr.Value, len(m))
	for k, v := range m {
		elems[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, elems)
}
