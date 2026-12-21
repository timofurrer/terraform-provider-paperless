// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ resource.Resource                = (*savedViewResource)(nil)
	_ resource.ResourceWithConfigure   = (*savedViewResource)(nil)
	_ resource.ResourceWithImportState = (*savedViewResource)(nil)
)

// The dashboard and sidebar flags (show_on_dashboard, show_in_sidebar) are
// not attributes of paperless_saved_view: since API version 10 they no longer
// belong to the saved view but are personal web UI settings of each user (the
// IDs of the views the user shows, in /api/ui_settings/). The API neither
// returns nor stores them for a saved view, and a token can only change the
// UI settings of its own user, not those of the users a view is shared with.

// savedViewIcons are the values of IconEnum (SavedView.Icon in
// documents/models.py): names of Bootstrap icons.
var savedViewIcons = []string{
	"archive", "bank", "basket", "bell", "bookmark", "boxes", "briefcase", "building", "calculator", "calendar",
	"camera", "card-checklist", "cash", "chat-left-text", "check-circle", "clipboard", "clock-history", "credit-card",
	"download", "envelope", "exclamation-triangle", "file-earmark", "file-earmark-check", "file-earmark-lock",
	"file-earmark-medical", "file-earmark-person", "file-earmark-spreadsheet", "file-text", "files", "folder", "funnel",
	"gear", "globe2", "hash", "heart", "house", "inbox", "journals", "list-task", "newspaper", "paperclip", "people",
	"person", "printer", "receipt", "safe", "search", "send", "shop", "stack", "stars", "tag", "tags", "telephone",
	"truck", "upc-scan", "wallet2",
}

// savedViewDefaultIcon is the icon Paperless-ngx gives a new saved view.
const savedViewDefaultIcon = "funnel"

// savedViewDisplayModes are the values of DisplayModeEnum; the API uses these
// strings directly. The web UI shows a view without display mode as small
// cards.
var savedViewDisplayModes = []string{"table", "smallCards", "largeCards"}

// savedViewDisplayFields are the values of SavedView.DisplayFields, except
// custom fields (savedViewCustomFieldRegexp). The server rejects other values
// and custom fields that do not exist; deleting a custom field removes it
// from the display fields of all saved views.
var savedViewDisplayFields = []string{
	"title", "created", "added", "tag", "correspondent", "documenttype", "storagepath", "note", "owner", "shared",
	"asn", "pagecount",
}

// savedViewSortFields are the fields the document list can be sorted by:
// ordering_fields of DocumentViewSet, plus score for full text searches,
// except custom fields (savedViewCustomFieldRegexp). The API stores any
// string as sort_field, and the document list ignores unknown ones.
var savedViewSortFields = []string{
	"created", "added", "modified", "title", "correspondent__name", "document_type__name", "storage_path__name",
	"archive_serial_number", "num_notes", "owner", "page_count", "score", "id",
}

// savedViewCustomFieldRegexp matches custom fields in display_fields and
// sort_field: custom_field_<id>.
var savedViewCustomFieldRegexp = regexp.MustCompile(`^custom_field_[0-9]+$`)

// savedViewMarkdownList formats values as "`a`, `b`, `c`".
func savedViewMarkdownList(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, v := range values {
		quoted = append(quoted, "`"+v+"`")
	}
	return strings.Join(quoted, ", ")
}

// savedViewModel is the model of the paperless_saved_view resource.
type savedViewModel struct {
	ID            types.Int64  `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Icon          types.String `tfsdk:"icon"`
	SortField     types.String `tfsdk:"sort_field"`
	SortReverse   types.Bool   `tfsdk:"sort_reverse"`
	PageSize      types.Int64  `tfsdk:"page_size"`
	DisplayMode   types.String `tfsdk:"display_mode"`
	DisplayFields types.List   `tfsdk:"display_fields"`
	FilterRules   types.Set    `tfsdk:"filter_rule"`
	ownerPermissionsModel
}

// savedViewFilterRuleModel is one filter_rule block.
type savedViewFilterRuleModel struct {
	RuleType types.String `tfsdk:"rule_type"`
	Value    types.String `tfsdk:"value"`
}

// savedViewFilterRuleType is the object type of a filter_rule block.
var savedViewFilterRuleType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"rule_type": types.StringType,
	"value":     types.StringType,
}}

// toRequest converts the model into the request body for creating or
// updating the saved view. Unset attributes are sent as null, so removing
// them from the configuration clears them.
func (m savedViewModel) toRequest(ctx context.Context) (api.SavedViewRequest, diag.Diagnostics) {
	var diags diag.Diagnostics

	rules, d := savedViewFilterRulesToAPI(ctx, m.FilterRules)
	diags.Append(d...)
	ownership, d := m.toAPI(ctx)
	diags.Append(d...)

	req := api.SavedViewRequest{
		Name:             m.Name.ValueString(),
		Icon:             m.Icon.ValueString(),
		SortField:        m.SortField.ValueStringPointer(),
		SortReverse:      m.SortReverse.ValueBool(),
		FilterRules:      rules,
		PageSize:         m.PageSize.ValueInt64Pointer(),
		DisplayMode:      m.DisplayMode.ValueStringPointer(),
		OwnershipRequest: ownership,
	}
	if !m.DisplayFields.IsNull() && !m.DisplayFields.IsUnknown() {
		diags.Append(m.DisplayFields.ElementsAs(ctx, &req.DisplayFields, false)...)
	}
	return req, diags
}

// fromSavedView sets the model from a saved view read with ?full_perms=true.
// prior is passed on to ownerPermissionsModel.fromAPI.
//
// An empty sort_field or display_mode (stored by other clients) means the
// same as null to the web UI and is read as null. So are empty
// display_fields, which the API keeps on create but turns into null on
// update.
func (m *savedViewModel) fromSavedView(ctx context.Context, v api.SavedView, prior ownerPermissionsModel) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.Int64Value(v.ID)
	m.Name = types.StringValue(v.Name)
	m.Icon = types.StringValue(v.Icon)
	m.SortField = nonEmptyStringValue(v.SortField)
	m.SortReverse = types.BoolValue(v.SortReverse)
	m.PageSize = types.Int64PointerValue(v.PageSize)
	m.DisplayMode = nonEmptyStringValue(v.DisplayMode)
	if len(v.DisplayFields) == 0 {
		m.DisplayFields = types.ListNull(types.StringType)
	} else {
		fields, d := types.ListValueFrom(ctx, types.StringType, v.DisplayFields)
		diags.Append(d...)
		m.DisplayFields = fields
	}
	rules, d := savedViewFilterRulesFromAPI(v.FilterRules)
	diags.Append(d...)
	m.FilterRules = rules
	diags.Append(m.fromAPI(ctx, v.Ownership, prior)...)
	return diags
}

// nonEmptyStringValue returns null for nil and "".
func nonEmptyStringValue(s *string) types.String {
	if s == nil || *s == "" {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// savedViewFilterRulesToAPI converts the filter_rule blocks into API filter
// rules. The result is never nil: the API requires filter_rules.
func savedViewFilterRulesToAPI(ctx context.Context, set types.Set) ([]api.SavedViewFilterRule, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := []api.SavedViewFilterRule{}
	if set.IsNull() || set.IsUnknown() {
		return out, diags
	}
	var rules []savedViewFilterRuleModel
	diags.Append(set.ElementsAs(ctx, &rules, false)...)
	for _, r := range rules {
		ruleType, d := savedViewRuleTypeEnum.ToAPI(r.RuleType)
		diags.Append(d...)
		out = append(out, api.SavedViewFilterRule{RuleType: ruleType, Value: r.Value.ValueStringPointer()})
	}
	return out, diags
}

// savedViewFilterRulesFromAPI converts API filter rules into the set of
// filter_rule blocks.
//
// The filter rules are a set because their order means nothing to the web UI
// (it turns them into query parameters) and the API does not promise one:
// filter rules are returned without ORDER BY, and an update deletes them and
// inserts new rows. Rules the API returns twice (possible through the API,
// not the web UI) are one element. Unknown rule types are an error: the
// provider could neither show them nor send them back unchanged.
func savedViewFilterRulesFromAPI(rules []api.SavedViewFilterRule) (types.Set, diag.Diagnostics) {
	var diags diag.Diagnostics
	type key struct {
		ruleType int64
		value    string
		null     bool
	}
	seen := map[key]bool{}
	elems := make([]attr.Value, 0, len(rules))
	for _, r := range rules {
		ruleType, d := savedViewRuleTypeEnum.FromAPI(r.RuleType)
		diags.Append(d...)
		if d.HasError() {
			continue
		}
		k := key{ruleType: r.RuleType, null: r.Value == nil}
		if r.Value != nil {
			k.value = *r.Value
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		elems = append(elems, types.ObjectValueMust(savedViewFilterRuleType.AttrTypes, map[string]attr.Value{
			"rule_type": ruleType,
			"value":     types.StringPointerValue(r.Value),
		}))
	}
	if diags.HasError() {
		return types.SetNull(savedViewFilterRuleType), diags
	}
	set, d := types.SetValue(savedViewFilterRuleType, elems)
	diags.Append(d...)
	return set, diags
}

// getSavedView reads a saved view with its full permissions.
func getSavedView(ctx context.Context, c *api.Client, id int64) (*api.SavedView, error) {
	var v api.SavedView
	if err := c.Get(ctx, objectPath(api.SavedViewsPath, id), api.FullPerms(), &v); err != nil {
		return nil, err
	}
	return &v, nil
}

type savedViewResource struct {
	client *api.Client
}

// NewSavedViewResource returns the paperless_saved_view resource.
func NewSavedViewResource() resource.Resource { return &savedViewResource{} }

func (r *savedViewResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_saved_view"
}

const savedViewResourceDescription = `Manages a saved view in Paperless-ngx.

A saved view is a named, stored document list: its ` + "`filter_rule`" + ` blocks select the documents,
` + "`sort_field`" + ` and ` + "`sort_reverse`" + ` decide their order, and ` + "`display_mode`" + `, ` + "`display_fields`" + `
and ` + "`page_size`" + ` how the list is shown. Users open saved views from the *Views* menu of the document list, and
from their dashboard and sidebar.

` + "`owner`" + ` and the ` + "`view_*`" + `/` + "`change_*`" + ` attributes decide who can open and edit the saved view: its
owner, superusers, and the users and groups listed there (who also need the global saved view permissions such as
` + "`view_savedview`" + `, see ` + "`paperless_group`" + ` and ` + "`paperless_user`" + `). Sharing a saved view is how
other users get to open it: with view permission it is listed in their saved views, with change permission they may
edit it, too. Whether a saved view appears on a user's dashboard or in their sidebar is a personal setting of that user
in the web UI (on the saved views settings page), not part of the saved view, so this resource does not manage it.

## Filter rules

Each ` + "`filter_rule`" + ` is one condition, given by its ` + "`rule_type`" + ` and its ` + "`value`" + `, which
Paperless-ngx stores as a string. The web UI combines the rules like its filter bar does: rules of different types all
have to match. Rule types that take IDs may be used several times, the table says how their values combine:
` + "`has_tags_any`" + ` with two tags, for example, shows documents with either tag. Other rule types may only be used
once. The order of the blocks does not matter.

IDs such as ` + "`paperless_tag.example.id`" + ` can be used as ` + "`value`" + ` directly, they are converted to
strings. A value that does not fit the rule type is rejected when planning.

`

func (r *savedViewResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: savedViewResourceDescription + savedViewRuleTypesMarkdown(),
		Attributes: mergeAttributes(
			map[string]schema.Attribute{
				"id": schema.Int64Attribute{
					MarkdownDescription: "Numeric ID of the saved view.",
					Computed:            true,
					PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
				},
				"name": schema.StringAttribute{
					MarkdownDescription: "Name of the saved view, shown in the web UI (also as the title of its dashboard widget).",
					Required:            true,
					Validators:          []validator.String{stringvalidator.LengthBetween(1, 128)},
				},
				"icon": schema.StringAttribute{
					MarkdownDescription: "Icon shown next to the name in the sidebar: the name of a [Bootstrap icon](https://icons.getbootstrap.com), " +
						"one of " + savedViewMarkdownList(savedViewIcons) + ". Defaults to `" + savedViewDefaultIcon + "`.",
					Optional:   true,
					Computed:   true,
					Default:    stringdefault.StaticString(savedViewDefaultIcon),
					Validators: []validator.String{stringvalidator.OneOf(savedViewIcons...)},
				},
				"sort_field": schema.StringAttribute{
					MarkdownDescription: "Document field the list is sorted by: one of " + savedViewMarkdownList(savedViewSortFields) +
						", or `custom_field_<id>` for the value of the custom field with that ID. `score` (relevance) only applies to " +
						"full text searches. Omit to use the default order of the document list.",
					Optional: true,
					Validators: []validator.String{stringvalidator.Any(
						stringvalidator.OneOf(savedViewSortFields...),
						stringvalidator.RegexMatches(savedViewCustomFieldRegexp, "must be custom_field_<id>"),
					)},
				},
				"sort_reverse": schema.BoolAttribute{
					MarkdownDescription: "Whether to sort in descending order (newest, largest or last first). Defaults to `false`.",
					Optional:            true,
					Computed:            true,
					Default:             booldefault.StaticBool(false),
				},
				"page_size": schema.Int64Attribute{
					MarkdownDescription: "Number of documents per page. Omit to use the page size from the settings of the user who opens the view.",
					Optional:            true,
					Validators:          []validator.Int64{int64validator.Between(1, 2147483647)},
				},
				"display_mode": schema.StringAttribute{
					MarkdownDescription: "How the documents are shown: one of " + savedViewMarkdownList(savedViewDisplayModes) +
						". Omit for the default of the web UI (small cards).",
					Optional:   true,
					Validators: []validator.String{stringvalidator.OneOf(savedViewDisplayModes...)},
				},
				"display_fields": schema.ListAttribute{
					MarkdownDescription: "Document fields shown in the list and in the dashboard widget, in this order: " +
						savedViewMarkdownList(savedViewDisplayFields) + ", or `custom_field_<id>` for the custom field with that ID " +
						"(e.g. `custom_field_7`). Omit to show the default fields of the web UI.",
					ElementType: types.StringType,
					Optional:    true,
					Validators: []validator.List{
						listvalidator.SizeAtLeast(1),
						listvalidator.UniqueValues(),
						listvalidator.ValueStringsAre(stringvalidator.Any(
							stringvalidator.OneOf(savedViewDisplayFields...),
							stringvalidator.RegexMatches(savedViewCustomFieldRegexp, "must be custom_field_<id>"),
						)),
					},
				},
			},
			ownerPermissionsResourceAttributes("saved view"),
		),
		Blocks: map[string]schema.Block{
			"filter_rule": schema.SetNestedBlock{
				MarkdownDescription: "A condition documents must meet to be shown, see [filter rules](#filter-rules). " +
					"Without filter rules, the saved view shows all documents the user may see.",
				Validators: []validator.Set{savedViewFilterRulesValidator{}},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"rule_type": schema.StringAttribute{
							MarkdownDescription: "Type of the condition, one of the rule types in the table above, e.g. `has_tags_all`.",
							Required:            true,
							Validators:          []validator.String{savedViewRuleTypeEnum.Validator()},
						},
						"value": schema.StringAttribute{
							MarkdownDescription: "Value of the condition, as a string: text, a number, an ID, `\"true\"`/`\"false\"` or a " +
								"date (`YYYY-MM-DD`), depending on `rule_type`. Only `correspondent`, `document_type` and " +
								"`storage_path` may omit it, to select documents without one.",
							Optional:   true,
							Validators: []validator.String{stringvalidator.LengthAtMost(255)},
						},
					},
				},
			},
		},
	}
}

// savedViewFilterRulesValidator checks the filter_rule blocks: the value
// must fit the rule type, and rule types that take a single value may only
// be used once, as the web UI applies only one of them.
type savedViewFilterRulesValidator struct{}

func (savedViewFilterRulesValidator) Description(_ context.Context) string {
	return "values must fit the rule type; rule types that take a single value may only be used once"
}

func (v savedViewFilterRulesValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (savedViewFilterRulesValidator) ValidateSet(ctx context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	resp.Diagnostics.Append(validateSavedViewFilterRules(ctx, req.Path, req.ConfigValue)...)
}

// validateSavedViewFilterRules validates the filter_rule set at p. Unknown
// rule types and values are skipped: they are validated once known.
func validateSavedViewFilterRules(ctx context.Context, p path.Path, set types.Set) diag.Diagnostics {
	var diags diag.Diagnostics
	used := map[string]bool{}
	for _, elem := range set.Elements() {
		obj, ok := elem.(types.Object)
		if !ok || obj.IsNull() || obj.IsUnknown() {
			continue
		}
		var rule savedViewFilterRuleModel
		diags.Append(obj.As(ctx, &rule, basetypes.ObjectAsOptions{})...)
		if rule.RuleType.IsNull() || rule.RuleType.IsUnknown() {
			continue
		}
		rt, ok := savedViewRuleTypeByName(rule.RuleType.ValueString())
		if !ok {
			continue // reported by the OneOf validator of rule_type
		}
		if rt.kind != savedViewRuleIDs {
			if used[rt.name] {
				diags.AddAttributeError(p.AtSetValue(elem).AtName("rule_type"), "Repeated filter rule type",
					fmt.Sprintf("Filter rule type %q may only be used once: the web UI applies only one of its values. "+
						"Rule types that take IDs, such as has_tags_any, may be repeated.", rt.name))
			}
			used[rt.name] = true
		}
		if rule.Value.IsUnknown() {
			continue
		}
		if msg := rt.checkValue(rule.Value.ValueStringPointer()); msg != "" {
			diags.AddAttributeError(p.AtSetValue(elem).AtName("value"), "Invalid filter rule value", msg)
		}
	}
	return diags
}

func (r *savedViewResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = client
}

func (r *savedViewResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan savedViewModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, diags := plan.toRequest(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var created api.SavedView
	if err := r.client.Post(ctx, api.SavedViewsPath, body, &created); err != nil {
		resp.Diagnostics.AddError("Error creating saved view", fmt.Sprintf("Could not create saved view %q: %s", plan.Name.ValueString(), err))
		return
	}
	// Record the ID first, so the saved view is tracked (as tainted) if
	// reading it back fails.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.ID)...)

	// The create response has no permissions; read the saved view back with
	// them.
	view, err := getSavedView(ctx, r.client, created.ID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading saved view", fmt.Sprintf("Could not read saved view %d after creating it: %s", created.ID, err))
		return
	}
	resp.Diagnostics.Append(plan.fromSavedView(ctx, *view, plan.ownerPermissionsModel)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *savedViewResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state savedViewModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	view, err := getSavedView(ctx, r.client, state.ID.ValueInt64())
	if api.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading saved view", fmt.Sprintf("Could not read saved view %d: %s", state.ID.ValueInt64(), err))
		return
	}
	resp.Diagnostics.Append(state.fromSavedView(ctx, *view, state.ownerPermissionsModel)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *savedViewResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state savedViewModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, diags := plan.toRequest(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueInt64()
	if err := r.client.Patch(ctx, objectPath(api.SavedViewsPath, id), body, nil); err != nil {
		resp.Diagnostics.AddError("Error updating saved view", fmt.Sprintf("Could not update saved view %d: %s", id, err))
		return
	}

	view, err := getSavedView(ctx, r.client, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading saved view", fmt.Sprintf("Could not read saved view %d after updating it: %s", id, err))
		return
	}
	resp.Diagnostics.Append(plan.fromSavedView(ctx, *view, plan.ownerPermissionsModel)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *savedViewResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state savedViewModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueInt64()
	if err := r.client.Delete(ctx, objectPath(api.SavedViewsPath, id)); err != nil && !api.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting saved view", fmt.Sprintf("Could not delete saved view %d: %s", id, err))
	}
}

func (r *savedViewResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := parseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
