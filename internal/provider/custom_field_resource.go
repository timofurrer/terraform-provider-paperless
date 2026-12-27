// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ resource.Resource                   = (*customFieldResource)(nil)
	_ resource.ResourceWithConfigure      = (*customFieldResource)(nil)
	_ resource.ResourceWithImportState    = (*customFieldResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*customFieldResource)(nil)
	_ resource.ResourceWithValidateConfig = (*customFieldResource)(nil)
)

// customFieldCurrencyRegexp matches the currency codes Paperless-ngx accepts
// in monetary values, e.g. EUR12.30. The API does not check the case of
// default_currency, but values with a lower-case currency are rejected.
var customFieldCurrencyRegexp = regexp.MustCompile(`^[A-Z]{3}$`)

type customFieldResource struct {
	client *api.Client
}

// NewCustomFieldResource returns the paperless_custom_field resource.
func NewCustomFieldResource() resource.Resource { return &customFieldResource{} }

func (r *customFieldResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_field"
}

func (r *customFieldResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a [custom field](https://docs.paperless-ngx.com/usage/#custom-fields) in Paperless-ngx.\n\n" +
			"Custom fields add typed data to documents, such as a due date, an amount or a status. Workflows can add and " +
			"remove them (`paperless_workflow`), and saved views can filter by and show them (`paperless_saved_view`).\n\n" +
			"Custom fields have no owner: users need the global custom field permissions to use them, see " +
			"`paperless_group` and `paperless_user`.\n\n" +
			"~> **Warning:** Deleting a custom field, which includes replacing it, also deletes its values on all documents. " +
			"Consider [`prevent_destroy`](https://developer.hashicorp.com/terraform/language/meta-arguments/lifecycle) for " +
			"fields that are in use.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "Numeric ID of the custom field, used to reference it in other resources.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the custom field. Names are case-sensitive and unique.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 128)},
			},
			"data_type": schema.StringAttribute{
				MarkdownDescription: "Type of the values: one of " + savedViewMarkdownList(customFieldDataTypes) + ". " +
					"`string` holds up to 128 characters, `longtext` any length; `documentlink` links to other documents. " +
					"Changing it replaces the custom field, which deletes its values on all documents: Paperless-ngx does " +
					"not convert values between types.",
				Required:   true,
				Validators: []validator.String{stringvalidator.OneOf(customFieldDataTypes...)},
				// The API can change the type in place, but each type stores
				// its values separately: the field would silently become
				// empty on all documents.
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"select_options": schema.ListNestedAttribute{
				MarkdownDescription: "The options to choose from, in the order the web UI shows them. Required if `data_type` is " +
					"`select`, not allowed otherwise.\n\n" +
					"Documents store the `id` of an option, and removing an option clears the field on the documents that have " +
					"it. An option is recognized by its `label` when options are added, removed or reordered. To rename an " +
					"option, set `id` to its current ID along with the new `label`; otherwise it is removed and a new one added.",
				Optional:   true,
				Validators: []validator.List{listvalidator.SizeAtLeast(1), listvalidator.NoNullValues()},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							MarkdownDescription: "ID of the option, at most 16 characters and unique within the custom field. " +
								"Generated by Paperless-ngx when omitted. Set your own to be able to change the `label` freely.",
							Optional:   true,
							Computed:   true,
							Validators: []validator.String{stringvalidator.LengthBetween(1, 16)},
						},
						"label": schema.StringAttribute{
							MarkdownDescription: "Text shown for the option.",
							Required:            true,
							Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
						},
					},
				},
			},
			"default_currency": schema.StringAttribute{
				MarkdownDescription: "Currency preselected in the web UI, as a three-letter code such as `EUR`. Only allowed if " +
					"`data_type` is `monetary`. When omitted, the web UI picks one based on the user's language.",
				Optional:   true,
				Validators: []validator.String{stringvalidator.RegexMatches(customFieldCurrencyRegexp, "must be a three-letter upper-case currency code")},
			},
		},
	}
}

func (r *customFieldResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = client
}

// ValidateConfig checks that the type-specific attributes fit data_type, and
// that option IDs are unique (which the API does not check).
func (r *customFieldResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config customFieldModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !config.DataType.IsUnknown() && !config.DataType.IsNull() {
		dataType := config.DataType.ValueString()
		isSelect := dataType == api.CustomFieldTypeSelect
		if isSelect && config.SelectOptions.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("select_options"), "Missing select options",
				"`select_options` is required when `data_type` is `select`.")
		}
		// An unknown value may turn out to be null.
		if !isSelect && !config.SelectOptions.IsNull() && !config.SelectOptions.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root("select_options"), "Select options not allowed",
				fmt.Sprintf("`select_options` is only allowed when `data_type` is `select`, not `%s`.", dataType))
		}
		if dataType != api.CustomFieldTypeMonetary && !config.DefaultCurrency.IsNull() && !config.DefaultCurrency.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root("default_currency"), "Default currency not allowed",
				fmt.Sprintf("`default_currency` is only allowed when `data_type` is `monetary`, not `%s`.", dataType))
		}
	}

	options, _ := customFieldOptions(config.SelectOptions)
	seen := map[string]bool{}
	for i, o := range options {
		if o.ID.IsNull() || o.ID.IsUnknown() {
			continue
		}
		if seen[o.ID.ValueString()] {
			resp.Diagnostics.AddAttributeError(path.Root("select_options").AtListIndex(i).AtName("id"), "Duplicate select option ID",
				fmt.Sprintf("More than one option has the ID %q.", o.ID.ValueString()))
		}
		seen[o.ID.ValueString()] = true
	}
}

// ModifyPlan keeps the IDs of existing select options and warns about options
// that will be removed, because that changes documents.
func (r *customFieldResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var config, plan, state customFieldModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Another data type replaces the custom field and all its options.
	if config.SelectOptions.IsNull() || !plan.DataType.Equal(state.DataType) {
		return
	}
	options, ok := customFieldOptions(config.SelectOptions)
	if !ok {
		return
	}
	prior, _ := customFieldOptions(state.SelectOptions)

	planned := keepCustomFieldOptionIDs(options, prior)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("select_options"), customFieldOptionsValue(planned))...)

	for _, o := range removedCustomFieldOptions(options, planned, prior) {
		resp.Diagnostics.AddAttributeWarning(path.Root("select_options"), "Select option will be removed",
			fmt.Sprintf("The option %[1]q (ID %[2]q) of the custom field %[3]q will be removed, which clears the field on all "+
				"documents that have this option.\n\nTo rename the option instead, set id = %[2]q on the option with the new label.",
				o.Label.ValueString(), o.ID.ValueString(), state.Name.ValueString()))
	}
}

func (r *customFieldResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan customFieldModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var field api.CustomField
	if err := r.client.Post(ctx, api.CustomFieldsPath, plan.toRequest(nil), &field); err != nil {
		resp.Diagnostics.AddError("Error creating custom field",
			fmt.Sprintf("Could not create custom field %q: %s", plan.Name.ValueString(), err))
		return
	}
	plan.fromCustomField(field)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *customFieldResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state customFieldModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueInt64()
	var field api.CustomField
	err := r.client.Get(ctx, objectPath(api.CustomFieldsPath, id), nil, &field)
	if api.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading custom field", fmt.Sprintf("Could not read custom field %d: %s", id, err))
		return
	}
	state.fromCustomField(field)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *customFieldResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state customFieldModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueInt64()
	prior, _ := customFieldOptions(state.SelectOptions)
	var field api.CustomField
	if err := r.client.Patch(ctx, objectPath(api.CustomFieldsPath, id), plan.toRequest(prior), &field); err != nil {
		resp.Diagnostics.AddError("Error updating custom field", fmt.Sprintf("Could not update custom field %d: %s", id, err))
		return
	}
	plan.fromCustomField(field)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *customFieldResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Delete(ctx, objectPath(api.CustomFieldsPath, id.ValueInt64())); err != nil && !api.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting custom field", fmt.Sprintf("Could not delete custom field %d: %s", id.ValueInt64(), err))
	}
}

func (r *customFieldResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := parseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
