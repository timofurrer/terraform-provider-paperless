// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ resource.Resource                = (*tagResource)(nil)
	_ resource.ResourceWithConfigure   = (*tagResource)(nil)
	_ resource.ResourceWithImportState = (*tagResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*tagResource)(nil)
)

// tagColorRegexp matches the colors Paperless-ngx accepts: #rrggbb.
var tagColorRegexp = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// tagModel is the model of the paperless_tag resource and data source.
type tagModel struct {
	ID                types.Int64  `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Color             types.String `tfsdk:"color"`
	TextColor         types.String `tfsdk:"text_color"`
	Match             types.String `tfsdk:"match"`
	MatchingAlgorithm types.String `tfsdk:"matching_algorithm"`
	IsInsensitive     types.Bool   `tfsdk:"is_insensitive"`
	IsInboxTag        types.Bool   `tfsdk:"is_inbox_tag"`
	Parent            types.Int64  `tfsdk:"parent"`
	ownerPermissionsModel
}

// toRequest converts the model into the request body for creating or
// updating the tag.
func (m tagModel) toRequest(ctx context.Context) (api.TagRequest, diag.Diagnostics) {
	var diags diag.Diagnostics

	algorithm, d := matchingAlgorithmEnum.ToAPI(m.MatchingAlgorithm)
	diags.Append(d...)
	ownership, d := m.toAPI(ctx)
	diags.Append(d...)

	req := api.TagRequest{
		Name:              m.Name.ValueString(),
		Match:             m.Match.ValueString(),
		MatchingAlgorithm: algorithm,
		IsInsensitive:     m.IsInsensitive.ValueBool(),
		IsInboxTag:        m.IsInboxTag.ValueBool(),
		OwnershipRequest:  ownership,
	}
	if !m.Color.IsNull() && !m.Color.IsUnknown() {
		req.Color = m.Color.ValueString()
	}
	if !m.Parent.IsNull() && !m.Parent.IsUnknown() {
		parent := m.Parent.ValueInt64()
		req.Parent = &parent
	}
	return req, diags
}

// fromTag sets the model from a tag read with ?full_perms=true. prior is
// passed on to ownerPermissionsModel.fromAPI.
func (m *tagModel) fromTag(ctx context.Context, t api.Tag, prior ownerPermissionsModel) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.Int64Value(t.ID)
	m.Name = types.StringValue(t.Name)
	m.Color = types.StringValue(t.Color)
	m.TextColor = types.StringValue(t.TextColor)
	m.Match = types.StringValue(t.Match)
	algorithm, d := matchingAlgorithmEnum.FromAPI(t.MatchingAlgorithm)
	diags.Append(d...)
	m.MatchingAlgorithm = algorithm
	m.IsInsensitive = types.BoolValue(t.IsInsensitive)
	m.IsInboxTag = types.BoolValue(t.IsInboxTag)
	if t.Parent != nil {
		m.Parent = types.Int64Value(*t.Parent)
	} else {
		m.Parent = types.Int64Null()
	}
	diags.Append(m.fromAPI(ctx, t.Ownership, prior)...)
	return diags
}

// getTag reads a tag with its full permissions.
func getTag(ctx context.Context, c *api.Client, id int64) (*api.Tag, error) {
	var t api.Tag
	if err := c.Get(ctx, objectPath(api.TagsPath, id), api.FullPerms(), &t); err != nil {
		return nil, err
	}
	return &t, nil
}

type tagResource struct {
	client *api.Client
}

// NewTagResource returns the paperless_tag resource.
func NewTagResource() resource.Resource { return &tagResource{} }

func (r *tagResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tag"
}

func (r *tagResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a [tag](https://docs.paperless-ngx.com/usage/#terms-and-definitions) in Paperless-ngx.\n\n" +
			"Tags label documents; a document can have any number of them. Paperless-ngx assigns a tag to new documents " +
			"automatically according to `matching_algorithm` and `match`. This provider defaults to `none`, so a managed tag " +
			"is only assigned automatically when you ask for it. Tags can be nested with `parent`.\n\n" +
			"An *inbox tag* (`is_inbox_tag = true`) is added to every newly consumed document, marking it as not yet " +
			"processed; documents that still carry an inbox tag are left out when the automatic classifier is trained.\n\n" +
			"`owner` and the `view_*`/`change_*` attributes decide who can see and edit the tag: its owner, superusers, " +
			"and the users and groups listed there (who also need the global tag permissions, see `paperless_group` " +
			"and `paperless_user`). Other users do not see the tag at all.",
		Attributes: mergeAttributes(
			map[string]schema.Attribute{
				"id": schema.Int64Attribute{
					MarkdownDescription: "Numeric ID of the tag, used to reference it in other resources.",
					Computed:            true,
					PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
				},
				"name": schema.StringAttribute{
					MarkdownDescription: "Name of the tag. Names are case-sensitive and unique per owner.",
					Required:            true,
					Validators:          []validator.String{stringvalidator.LengthBetween(1, 128)},
				},
				"color": schema.StringAttribute{
					MarkdownDescription: "Background color of the tag in the web UI, as `#rrggbb`. When omitted, Paperless-ngx " +
						"assigns its default color on creation, and removing the attribute later keeps the current color.",
					Optional:      true,
					Computed:      true,
					Validators:    []validator.String{stringvalidator.RegexMatches(tagColorRegexp, "must be a color in the form #rrggbb")},
					PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				},
				"text_color": schema.StringAttribute{
					MarkdownDescription: "Text color Paperless-ngx picks so the tag name stays readable on `color`: " +
						"`#000000` or `#ffffff`.",
					Computed: true,
				},
				"match": schema.StringAttribute{
					MarkdownDescription: "Words, phrase or regular expression matched against the content of new documents, " +
						"depending on `matching_algorithm`. Defaults to empty.",
					Optional:   true,
					Computed:   true,
					Default:    stringdefault.StaticString(""),
					Validators: []validator.String{stringvalidator.LengthAtMost(256)},
				},
				"matching_algorithm": schema.StringAttribute{
					MarkdownDescription: matchingAlgorithmDescription("tag") + " Defaults to `none` (the Paperless-ngx API " +
						"and web UI default to `any`).",
					Optional:   true,
					Computed:   true,
					Default:    stringdefault.StaticString("none"),
					Validators: []validator.String{matchingAlgorithmEnum.Validator()},
				},
				"is_insensitive": schema.BoolAttribute{
					MarkdownDescription: "Whether `match` ignores upper and lower case. Defaults to `true`.",
					Optional:            true,
					Computed:            true,
					Default:             booldefault.StaticBool(true),
				},
				"is_inbox_tag": schema.BoolAttribute{
					MarkdownDescription: "Whether this is an inbox tag: Paperless-ngx adds inbox tags to every newly " +
						"consumed document and leaves documents with an inbox tag out of classifier training. Defaults to `false`.",
					Optional: true,
					Computed: true,
					Default:  booldefault.StaticBool(false),
				},
				"parent": schema.Int64Attribute{
					MarkdownDescription: "ID of the parent tag, to nest this tag below it (at most five levels deep). " +
						"Assigning a nested tag to a document assigns its parent tags as well, and deleting a tag in " +
						"Paperless-ngx also deletes the tags nested below it. Omit for a top-level tag.",
					Optional:   true,
					Validators: []validator.Int64{int64validator.AtLeast(1)},
				},
			},
			ownerPermissionsResourceAttributes("tag"),
		),
	}
}

func (r *tagResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = client
}

// ModifyPlan keeps text_color from the state while color does not change, so
// updates of other attributes do not show it as "known after apply". It runs
// after the attribute plan modifiers, so color already holds the value kept
// by UseStateForUnknown.
func (r *tagResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var planColor, stateColor, planTextColor, stateTextColor types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("color"), &planColor)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("color"), &stateColor)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("text_color"), &planTextColor)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("text_color"), &stateTextColor)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if planTextColor.IsUnknown() && !planColor.IsUnknown() && planColor.Equal(stateColor) && !stateTextColor.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("text_color"), stateTextColor)...)
	}
}

func (r *tagResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan tagModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, diags := plan.toRequest(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var created api.Tag
	if err := r.client.Post(ctx, api.TagsPath, body, &created); err != nil {
		resp.Diagnostics.AddError("Error creating tag", fmt.Sprintf("Could not create tag %q: %s", plan.Name.ValueString(), err))
		return
	}
	// Record the ID first, so the tag is tracked (as tainted) if reading it
	// back fails.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.ID)...)

	// The create response has no permissions; read the tag back with them.
	tag, err := getTag(ctx, r.client, created.ID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading tag", fmt.Sprintf("Could not read tag %d after creating it: %s", created.ID, err))
		return
	}
	resp.Diagnostics.Append(plan.fromTag(ctx, *tag, plan.ownerPermissionsModel)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *tagResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state tagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tag, err := getTag(ctx, r.client, state.ID.ValueInt64())
	if api.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading tag", fmt.Sprintf("Could not read tag %d: %s", state.ID.ValueInt64(), err))
		return
	}
	resp.Diagnostics.Append(state.fromTag(ctx, *tag, state.ownerPermissionsModel)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *tagResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state tagModel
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
	if err := r.client.Patch(ctx, objectPath(api.TagsPath, id), body, nil); err != nil {
		resp.Diagnostics.AddError("Error updating tag", fmt.Sprintf("Could not update tag %d: %s", id, err))
		return
	}

	tag, err := getTag(ctx, r.client, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading tag", fmt.Sprintf("Could not read tag %d after updating it: %s", id, err))
		return
	}
	resp.Diagnostics.Append(plan.fromTag(ctx, *tag, plan.ownerPermissionsModel)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *tagResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state tagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueInt64()
	if err := r.client.Delete(ctx, objectPath(api.TagsPath, id)); err != nil && !api.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting tag", fmt.Sprintf("Could not delete tag %d: %s", id, err))
	}
}

func (r *tagResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := parseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
