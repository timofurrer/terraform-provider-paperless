// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"cmp"
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ datasource.DataSource              = (*tagsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*tagsDataSource)(nil)
)

type tagsDataSource struct {
	client *api.Client
}

type tagsDataSourceModel struct {
	Tags []tagModel `tfsdk:"tags"`
}

// NewTagsDataSource returns the paperless_tags data source.
func NewTagsDataSource() datasource.DataSource { return &tagsDataSource{} }

func (d *tagsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tags"
}

func (d *tagsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists all [tags](https://docs.paperless-ngx.com/usage/#terms-and-definitions) in Paperless-ngx " +
			"that the provider's user may view (all of them for a superuser).\n\n" +
			"Use it to find the IDs of existing tags to import, or in a `check` block to notice tags that were created " +
			"outside of Terraform, e.g. in the web UI.",
		Attributes: map[string]schema.Attribute{
			"tags": schema.ListNestedAttribute{
				MarkdownDescription: "The tags, sorted by name (then ID).",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: tagDataSourceAttributes(),
				},
			},
		},
	}
}

func (d *tagsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = client
}

func (d *tagsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tags, err := api.ListAll[api.Tag](ctx, d.client, api.TagsPath, api.FullPerms())
	if err != nil {
		resp.Diagnostics.AddError("Error listing tags", err.Error())
		return
	}
	slices.SortFunc(tags, func(a, b api.Tag) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})

	state := tagsDataSourceModel{Tags: make([]tagModel, len(tags))}
	for i, t := range tags {
		resp.Diagnostics.Append(state.Tags[i].fromTag(ctx, t, ownerPermissionsModel{})...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
