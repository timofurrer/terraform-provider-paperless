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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ resource.Resource                = (*userResource)(nil)
	_ resource.ResourceWithConfigure   = (*userResource)(nil)
	_ resource.ResourceWithImportState = (*userResource)(nil)
)

type userResource struct {
	client *api.Client
}

// userModel is the Terraform model of the user data source and the common part
// of the resource.
type userModel struct {
	ID              types.Int64  `tfsdk:"id"`
	Username        types.String `tfsdk:"username"`
	Email           types.String `tfsdk:"email"`
	FirstName       types.String `tfsdk:"first_name"`
	LastName        types.String `tfsdk:"last_name"`
	IsActive        types.Bool   `tfsdk:"is_active"`
	IsStaff         types.Bool   `tfsdk:"is_staff"`
	IsSuperuser     types.Bool   `tfsdk:"is_superuser"`
	Groups          types.Set    `tfsdk:"groups"`
	UserPermissions types.Set    `tfsdk:"user_permissions"`
}

// userResourceModel adds the write-only password arguments.
type userResourceModel struct {
	userModel
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
}

// NewUserResource returns the paperless_user resource.
func NewUserResource() resource.Resource { return &userResource{} }

func (r *userResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (r *userResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A user account in Paperless-ngx. Users own documents and other objects, belong to groups and " +
			"have global permissions (directly and through their groups).\n\n" +
			"Managing users needs a superuser API token. The password is a write-only argument and never stored in the " +
			"state; see `password_wo`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "ID of the user in Paperless-ngx. Use it to reference the user, e.g. as `owner` of other objects.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"username": schema.StringAttribute{
				MarkdownDescription: "Login name (up to 150 characters: letters, digits and `@ . + - _`). Usernames are unique.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 150)},
			},
			"email": schema.StringAttribute{
				MarkdownDescription: "E-mail address of the user. Defaults to empty.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
			},
			"first_name": schema.StringAttribute{
				MarkdownDescription: "First name of the user. Defaults to empty.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
			},
			"last_name": schema.StringAttribute{
				MarkdownDescription: "Last name of the user. Defaults to empty.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
			},
			"is_active": schema.BoolAttribute{
				MarkdownDescription: "Whether the user can log in. Deactivate instead of deleting to keep the user's objects. Defaults to `true`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"is_staff": schema.BoolAttribute{
				MarkdownDescription: "Staff status: whether the user can log into the Django admin site. Defaults to `false`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"is_superuser": schema.BoolAttribute{
				MarkdownDescription: "Superuser status: the user has all permissions on everything, including managing users and groups. Defaults to `false`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"groups": schema.SetAttribute{
				MarkdownDescription: "IDs of the groups the user is a member of (`paperless_group.<name>.id`). The user gets all permissions of these groups. Defaults to no groups.",
				ElementType:         types.Int64Type,
				Optional:            true,
				Computed:            true,
				Default:             setdefault.StaticValue(int64SetValue(nil)),
			},
			"user_permissions": schema.SetAttribute{
				MarkdownDescription: "Global permissions granted to the user directly (not through a group), as Django permission " +
					"codenames such as `view_document` or `add_tag`. Defaults to none. " +
					"Permissions inherited from groups are not included.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     setdefault.StaticValue(stringSetValue(nil)),
			},
			"password_wo": schema.StringAttribute{
				MarkdownDescription: "Password of the user, as a [write-only argument](https://developer.hashicorp.com/terraform/language/manage-sensitive-data/write-only): " +
					"it is sent to Paperless-ngx but never stored in the plan or state (requires Terraform or OpenTofu 1.11 or later). " +
					"The password is sent on create, and on update only when `password_wo_version` changes. " +
					"Paperless-ngx applies its password validators (at least 8 characters, not too common, not all numeric).\n\n" +
					"If it is not set, Paperless-ngx creates the user with an unusable password: the user cannot log in until a " +
					"password is set, either by changing it with this argument or by a superuser in the web UI. " +
					"Because the password can be changed in Paperless-ngx afterwards (for example by the user), changes made " +
					"there are not detected and never reverted.",
				Optional:  true,
				Sensitive: true,
				WriteOnly: true,
			},
			"password_wo_version": schema.Int64Attribute{
				MarkdownDescription: "Version of `password_wo`. Write-only values are not tracked by Terraform, so " +
					"change (for example increment) this number to send the current `password_wo` to Paperless-ngx on the next apply.",
				Optional: true,
			},
		},
	}
}

func (r *userResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client, resp.Diagnostics = clientFromProviderData(req.ProviderData)
}

func userRequestFromModel(ctx context.Context, m userModel) (api.UserRequest, error) {
	groups, diags := int64SetToSlice(ctx, m.Groups)
	if diags.HasError() {
		return api.UserRequest{}, fmt.Errorf("reading groups: %v", diags)
	}
	perms, diags := stringSetToSlice(ctx, m.UserPermissions)
	if diags.HasError() {
		return api.UserRequest{}, fmt.Errorf("reading user_permissions: %v", diags)
	}
	return api.UserRequest{
		Username:        m.Username.ValueString(),
		Email:           m.Email.ValueString(),
		FirstName:       m.FirstName.ValueString(),
		LastName:        m.LastName.ValueString(),
		IsActive:        m.IsActive.ValueBool(),
		IsStaff:         m.IsStaff.ValueBool(),
		IsSuperuser:     m.IsSuperuser.ValueBool(),
		Groups:          groups,
		UserPermissions: perms,
	}, nil
}

func userModelFromAPI(u *api.User) userModel {
	perms := slices.Clone(u.UserPermissions)
	slices.Sort(perms)
	return userModel{
		ID:              types.Int64Value(u.ID),
		Username:        types.StringValue(u.Username),
		Email:           types.StringValue(u.Email),
		FirstName:       types.StringValue(u.FirstName),
		LastName:        types.StringValue(u.LastName),
		IsActive:        types.BoolValue(u.IsActive),
		IsStaff:         types.BoolValue(u.IsStaff),
		IsSuperuser:     types.BoolValue(u.IsSuperuser),
		Groups:          int64SetValue(u.Groups),
		UserPermissions: stringSetValue(slices.Compact(perms)),
	}
}

func (r *userResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	// Write-only values are null in the plan; read them from the config.
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &plan.PasswordWO)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, err := userRequestFromModel(ctx, plan.userModel)
	if err != nil {
		resp.Diagnostics.AddError("Invalid user", err.Error())
		return
	}
	body.Password = plan.PasswordWO.ValueString()
	u, err := api.CreateUser(ctx, r.client, body)
	if err != nil {
		resp.Diagnostics.AddError("Error creating user", err.Error())
		return
	}
	state := userResourceModel{userModel: userModelFromAPI(u), PasswordWOVersion: plan.PasswordWOVersion}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *userResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	u, err := api.GetUser(ctx, r.client, state.ID.ValueInt64())
	if api.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading user", err.Error())
		return
	}
	state.userModel = userModelFromAPI(u)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *userResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &plan.PasswordWO)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, err := userRequestFromModel(ctx, plan.userModel)
	if err != nil {
		resp.Diagnostics.AddError("Invalid user", err.Error())
		return
	}
	if !plan.PasswordWOVersion.Equal(state.PasswordWOVersion) {
		body.Password = plan.PasswordWO.ValueString()
	}
	u, err := api.UpdateUser(ctx, r.client, state.ID.ValueInt64(), body)
	if err != nil {
		resp.Diagnostics.AddError("Error updating user", err.Error())
		return
	}
	newState := userResourceModel{userModel: userModelFromAPI(u), PasswordWOVersion: plan.PasswordWOVersion}
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

func (r *userResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state userResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := api.DeleteUser(ctx, r.client, state.ID.ValueInt64()); err != nil && !api.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting user", err.Error())
	}
}

func (r *userResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := parseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
