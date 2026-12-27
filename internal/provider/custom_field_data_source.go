// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ datasource.DataSource              = (*customFieldDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*customFieldDataSource)(nil)
	_ datasource.DataSource              = (*customFieldsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*customFieldsDataSource)(nil)
)

// customFieldDataSourceAttributes returns the computed attributes of a custom
// field, shared by the paperless_custom_field and paperless_custom_fields data
// sources.
func customFieldDataSourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.Int64Attribute{
			MarkdownDescription: "Numeric ID of the custom field.",
			Computed:            true,
		},
		"name": schema.StringAttribute{
			MarkdownDescription: "Name of the custom field.",
			Computed:            true,
		},
		"data_type": schema.StringAttribute{
			MarkdownDescription: "Type of the values: one of " + savedViewMarkdownList(customFieldDataTypes) + ".",
			Computed:            true,
		},
		"select_options": schema.ListNestedAttribute{
			MarkdownDescription: "The options to choose from, in the order the web UI shows them. Null unless `data_type` is `select`.",
			Computed:            true,
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"id": schema.StringAttribute{
						MarkdownDescription: "ID of the option, which documents store as the value.",
						Computed:            true,
					},
					"label": schema.StringAttribute{
						MarkdownDescription: "Text shown for the option.",
						Computed:            true,
					},
				},
			},
		},
		"default_currency": schema.StringAttribute{
			MarkdownDescription: "Currency preselected in the web UI, if `data_type` is `monetary` and one is set.",
			Computed:            true,
		},
	}
}

type customFieldDataSource struct {
	client *api.Client
}

// NewCustomFieldDataSource returns the paperless_custom_field data source.
func NewCustomFieldDataSource() datasource.DataSource { return &customFieldDataSource{} }

func (d *customFieldDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_field"
}

func (d *customFieldDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := customFieldDataSourceAttributes()
	attrs["name"] = schema.StringAttribute{
		MarkdownDescription: "Exact name of the custom field (case-sensitive).",
		Required:            true,
		Validators:          []validator.String{stringvalidator.LengthBetween(1, 128)},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a [custom field](https://docs.paperless-ngx.com/usage/#custom-fields) in Paperless-ngx " +
			"by its exact, case-sensitive name, e.g. to use a custom field managed in the web UI in a workflow or saved view.",
		Attributes: attrs,
	}
}

func (d *customFieldDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = client
}

func (d *customFieldDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var configName types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("name"), &configName)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// name__iexact is case-insensitive; names are case-sensitive.
	name := configName.ValueString()
	field, err := api.FindOne(ctx, d.client, api.CustomFieldsPath, url.Values{"name__iexact": {name}}, func(f api.CustomField) bool {
		return f.Name == name
	})
	if errors.Is(err, api.ErrNotFound) {
		resp.Diagnostics.AddError("Error looking up custom field",
			fmt.Sprintf("No custom field named %q found. Names are case-sensitive.", name))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error looking up custom field", fmt.Sprintf("Could not look up custom field %q: %s", name, err))
		return
	}

	var state customFieldModel
	state.fromCustomField(*field)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

type customFieldsDataSource struct {
	client *api.Client
}

type customFieldsDataSourceModel struct {
	CustomFields []customFieldModel `tfsdk:"custom_fields"`
}

// NewCustomFieldsDataSource returns the paperless_custom_fields data source.
func NewCustomFieldsDataSource() datasource.DataSource { return &customFieldsDataSource{} }

func (d *customFieldsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_fields"
}

func (d *customFieldsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists all [custom fields](https://docs.paperless-ngx.com/usage/#custom-fields) in Paperless-ngx.\n\n" +
			"Use it to find the IDs of existing custom fields to import, or in a `check` block to notice custom fields that " +
			"were created outside of Terraform, e.g. in the web UI.",
		Attributes: map[string]schema.Attribute{
			"custom_fields": schema.ListNestedAttribute{
				MarkdownDescription: "The custom fields, sorted by name.",
				Computed:            true,
				NestedObject:        schema.NestedAttributeObject{Attributes: customFieldDataSourceAttributes()},
			},
		},
	}
}

func (d *customFieldsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = client
}

func (d *customFieldsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	fields, err := api.ListAll[api.CustomField](ctx, d.client, api.CustomFieldsPath, nil)
	if err != nil {
		resp.Diagnostics.AddError("Error listing custom fields", err.Error())
		return
	}
	slices.SortFunc(fields, func(a, b api.CustomField) int { return cmp.Compare(a.Name, b.Name) })

	state := customFieldsDataSourceModel{CustomFields: make([]customFieldModel, len(fields))}
	for i, f := range fields {
		state.CustomFields[i].fromCustomField(f)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
