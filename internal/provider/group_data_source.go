// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ datasource.DataSource              = (*groupDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*groupDataSource)(nil)
)

type groupDataSource struct {
	client *api.Client
}

// NewGroupDataSource returns the paperless_group data source.
func NewGroupDataSource() datasource.DataSource { return &groupDataSource{} }

func (d *groupDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group"
}

func (d *groupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up an existing user group in Paperless-ngx by its exact name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "ID of the group in Paperless-ngx.",
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Exact name of the group to look up (case-sensitive).",
				Required:            true,
			},
			"permissions": schema.SetAttribute{
				MarkdownDescription: "Global permissions of the group, as Django permission codenames such as `view_document`.",
				ElementType:         types.StringType,
				Computed:            true,
			},
		},
	}
}

func (d *groupDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client, resp.Diagnostics = clientFromProviderData(req.ProviderData)
}

func (d *groupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config groupModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	g, err := api.FindGroupByName(ctx, d.client, config.Name.ValueString())
	switch {
	case errors.Is(err, api.ErrNotFound):
		resp.Diagnostics.AddError("Group not found", "No group named \""+config.Name.ValueString()+"\" exists in Paperless-ngx.")
		return
	case err != nil:
		resp.Diagnostics.AddError("Error looking up group", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, groupModelFromAPI(g))...)
}
