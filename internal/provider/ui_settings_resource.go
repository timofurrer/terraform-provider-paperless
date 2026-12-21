// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ resource.Resource               = (*uiSettingsResource)(nil)
	_ resource.ResourceWithConfigure  = (*uiSettingsResource)(nil)
	_ resource.ResourceWithModifyPlan = (*uiSettingsResource)(nil)
)

type uiSettingsResource struct {
	client *api.Client
}

// NewUISettingsResource returns the paperless_ui_settings resource.
func NewUISettingsResource() resource.Resource { return &uiSettingsResource{} }

type uiSettingsModel struct {
	ID       types.Int64  `tfsdk:"id"`
	Username types.String `tfsdk:"username"`
	Settings types.String `tfsdk:"settings"`
}

func (r *uiSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ui_settings"
}

func (r *uiSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Settings of the web UI for one user: the **Settings** page of the web UI (for example whether " +
			"suggestions are requested automatically when an inbox document is opened) and what the web UI remembers per user.\n\n" +
			"Paperless-ngx stores these settings per user, and its API only reads and writes the settings of the user the API " +
			"token belongs to; not even a superuser can change another user's. **This resource therefore needs a provider " +
			"configured with that user's own API token**, usually a second provider configuration with an `alias` (see the " +
			"example). `username` guards against the wrong token: plan and apply fail when the token belongs to another user.\n\n" +
			"Only the settings in `settings` are managed. All other settings of the user stay as they are, and the user can " +
			"keep changing them in the web UI. A managed setting changed in the web UI shows up as a difference in the next " +
			"plan, and the apply reverts it.\n\n" +
			"- **Create** writes the managed settings into the user's existing ones; no import needed (or possible).\n" +
			"- **Settings removed from `settings`** and, on **destroy**, all managed settings are removed from the user's " +
			"settings, so the web UI uses its defaults for them again.\n" +
			"- The API has no partial update: the provider reads all settings and writes them back with the managed ones " +
			"changed, as the web UI does. A change the user saves in the web UI between the two requests is lost.\n\n" +
			"The keys are those of the web UI's settings (`SETTINGS_KEYS` in `src-ui/src/app/data/ui-settings.ts` of " +
			"Paperless-ngx) as nested objects: without the `general-settings:` prefix, split at `:`, with `-` replaced by `_`. " +
			"For example `general-settings:document-editing:auto-suggest` is `document_editing.auto_suggest`.\n\n" +
			"The user needs the permissions `view_uisettings` (read) and `add_uisettings` (write: the API saves with POST, " +
			"also when the user already has settings), as for using the web UI.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "ID of the user.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"username": schema.StringAttribute{
				MarkdownDescription: "Username of the user whose settings these are. Must be the user the provider's API token " +
					"belongs to: the API always changes the settings of the token's user, so without this check a resource that " +
					"lacks its `provider` alias would change the settings of the provider's default user. Changing it replaces " +
					"the resource.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.LengthBetween(1, 150)},
			},
			"settings": schema.StringAttribute{
				MarkdownDescription: "The settings to manage, as a JSON-encoded object, for example " +
					"`jsonencode({ document_editing = { auto_suggest = false } })`. Nested objects are merged into the user's " +
					"settings key by key; any other value, lists and `null` included, replaces the stored value. The formatting " +
					"and key order of Paperless-ngx's response are ignored. Values the server computes on every read from its own " +
					"configuration (such as `app_title`, `ai_enabled` or `version`) cannot be set.",
				Required:   true,
				Validators: []validator.String{uiSettingsValidator{}},
			},
		},
	}
}

func (r *uiSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = client
}

// checkUser reports an error unless the settings read belong to username.
func checkUser(s *api.UISettings, username string) diag.Diagnostics {
	var diags diag.Diagnostics
	if s.User.Username != username {
		diags.AddAttributeError(path.Root("username"), "API token of another user",
			fmt.Sprintf("The provider's API token belongs to the user %q, but this resource manages the settings of %q. "+
				"Paperless-ngx only lets a user read and change their own UI settings: configure a provider with %q's API "+
				"token (a provider block with an alias) and set `provider` on this resource.",
				s.User.Username, username, username))
	}
	return diags
}

// readUISettings reads the settings of the token's user and checks that it is
// username.
func (r *uiSettingsResource) readUISettings(ctx context.Context, username string) (*api.UISettings, diag.Diagnostics) {
	var diags diag.Diagnostics
	s, err := api.GetUISettings(ctx, r.client)
	if err != nil {
		diags.AddError("Error reading UI settings", fmt.Sprintf("Could not read the UI settings of %q: %s", username, err))
		return nil, diags
	}
	diags.Append(checkUser(s, username)...)
	return s, diags
}

// decodeSettingsAttribute decodes the settings attribute of a plan or state.
func decodeSettingsAttribute(v types.String) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics
	m, err := decodeUISettings(v.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("settings"), "Invalid settings", fmt.Sprintf("Could not decode settings: %s", err))
	}
	return m, diags
}

// store writes settings for the user and reports errors.
func (r *uiSettingsResource) store(ctx context.Context, username string, settings map[string]any) diag.Diagnostics {
	var diags diag.Diagnostics
	if err := api.StoreUISettings(ctx, r.client, settings); err != nil {
		diags.AddError("Error writing UI settings", fmt.Sprintf("Could not write the UI settings of %q: %s", username, err))
	}
	return diags
}

// ModifyPlan checks at plan time that the provider's token belongs to the
// user, when the resource is created or moves to another user (for existing
// resources, Read checks it on every refresh). Best effort: if the settings
// cannot be read, Create reports the error.
func (r *uiSettingsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.client == nil {
		return
	}
	var plan uiSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || plan.Username.IsUnknown() || plan.Username.IsNull() {
		return
	}
	if !req.State.Raw.IsNull() {
		var state uiSettingsModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() || state.Username.Equal(plan.Username) {
			return
		}
	}
	s, err := api.GetUISettings(ctx, r.client)
	if err != nil {
		tflog.Debug(ctx, "reading the UI settings to check the token's user", map[string]any{"error": err.Error()})
		return
	}
	resp.Diagnostics.Append(checkUser(s, plan.Username.ValueString())...)
}

func (r *uiSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan uiSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	username := plan.Username.ValueString()
	managed, diags := decodeSettingsAttribute(plan.Settings)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, diags := r.readUISettings(ctx, username)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.store(ctx, username, uiSettingsMerge(s.Settings, managed))...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.Int64Value(s.User.ID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read sets settings to the values the user has at the managed paths: the
// state keeps its formatting when they are unchanged, and a path changed or
// removed outside of Terraform shows up as a difference.
func (r *uiSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state uiSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	managed, diags := decodeSettingsAttribute(state.Settings)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, diags := r.readUISettings(ctx, state.Username.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := encodeUISettings(uiSettingsSubset(s.Settings, managed))
	if err != nil {
		resp.Diagnostics.AddError("Error encoding UI settings", err.Error())
		return
	}
	if !jsonEqual(current, state.Settings.ValueString()) {
		state.Settings = types.StringValue(current)
	}
	state.ID = types.Int64Value(s.User.ID)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update removes the paths that are no longer managed, then writes the
// managed ones.
func (r *uiSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state uiSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	username := plan.Username.ValueString()
	prior, diags := decodeSettingsAttribute(state.Settings)
	resp.Diagnostics.Append(diags...)
	next, diags := decodeSettingsAttribute(plan.Settings)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, diags := r.readUISettings(ctx, username)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	settings := uiSettingsMerge(uiSettingsRemove(s.Settings, uiSettingsDropped(prior, next)), next)
	resp.Diagnostics.Append(r.store(ctx, username, settings)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.Int64Value(s.User.ID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the managed paths, so the web UI uses its defaults for them.
func (r *uiSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state uiSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	username := state.Username.ValueString()
	managed, diags := decodeSettingsAttribute(state.Settings)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, diags := r.readUISettings(ctx, username)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.store(ctx, username, uiSettingsRemove(s.Settings, managed))...)
}
