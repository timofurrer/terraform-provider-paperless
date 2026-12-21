// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ resource.Resource                = (*groupResource)(nil)
	_ resource.ResourceWithConfigure   = (*groupResource)(nil)
	_ resource.ResourceWithImportState = (*groupResource)(nil)
)

type groupResource struct {
	client *api.Client
}

// groupModel is the Terraform model shared by the group resource and data source.
type groupModel struct {
	ID          types.Int64  `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Permissions types.Set    `tfsdk:"permissions"`
}

// NewGroupResource returns the paperless_group resource.
func NewGroupResource() resource.Resource { return &groupResource{} }

func (r *groupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group"
}

func (r *groupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A user group in Paperless-ngx. Users that are members of a group get the group's global permissions " +
			"(for example `view_document` or `add_tag`), and objects can be shared with a group " +
			"(view or change access on a tag, a document and so on).\n\n" +
			"Managing groups needs a superuser API token.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "ID of the group in Paperless-ngx. Use it to reference the group, e.g. in `paperless_user.groups`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the group (up to 150 characters). Group names are unique.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 150)},
			},
			"permissions": schema.SetAttribute{
				MarkdownDescription: "Global permissions granted to the members of the group, as Django permission codenames such as " +
					"`view_document`, `add_document`, `change_document`, `delete_document`, `view_tag` or `add_tag`. " +
					"An unknown codename is rejected by Paperless-ngx. Defaults to no permissions.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     setdefault.StaticValue(stringSetValue(nil)),
			},
		},
	}
}

func (r *groupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client, resp.Diagnostics = clientFromProviderData(req.ProviderData)
}

func groupRequestFromModel(ctx context.Context, m groupModel) (api.GroupRequest, error) {
	perms, diags := stringSetToSlice(ctx, m.Permissions)
	if diags.HasError() {
		return api.GroupRequest{}, fmt.Errorf("reading permissions: %v", diags)
	}
	return api.GroupRequest{Name: m.Name.ValueString(), Permissions: perms}, nil
}

func groupModelFromAPI(g *api.Group) groupModel {
	perms := slices.Clone(g.Permissions)
	slices.Sort(perms)
	return groupModel{
		ID:          types.Int64Value(g.ID),
		Name:        types.StringValue(g.Name),
		Permissions: stringSetValue(slices.Compact(perms)),
	}
}

func (r *groupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan groupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, err := groupRequestFromModel(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid group", err.Error())
		return
	}
	g, err := api.CreateGroup(ctx, r.client, body)
	if err != nil {
		resp.Diagnostics.AddError("Error creating group", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, groupModelFromAPI(g))...)
}

func (r *groupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state groupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	g, err := api.GetGroup(ctx, r.client, state.ID.ValueInt64())
	if api.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading group", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, groupModelFromAPI(g))...)
}

func (r *groupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state groupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, err := groupRequestFromModel(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid group", err.Error())
		return
	}
	g, err := api.UpdateGroup(ctx, r.client, state.ID.ValueInt64(), body)
	if err != nil {
		resp.Diagnostics.AddError("Error updating group", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, groupModelFromAPI(g))...)
}

func (r *groupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state groupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := api.DeleteGroup(ctx, r.client, state.ID.ValueInt64()); err != nil && !api.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting group", err.Error())
	}
}

func (r *groupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := parseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
