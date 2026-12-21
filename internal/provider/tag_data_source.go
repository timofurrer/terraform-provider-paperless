// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

// PLACEHOLDER: replace this file with the real paperless_tag data source.

var _ datasource.DataSource = (*tagDataSource)(nil)

type tagDataSource struct{}

func NewTagDataSource() datasource.DataSource { return &tagDataSource{} }

func (d *tagDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tag"
}

func (d *tagDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Not implemented yet.",
		Attributes:          map[string]schema.Attribute{"id": schema.Int64Attribute{Computed: true}},
	}
}

func (d *tagDataSource) Read(_ context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	resp.Diagnostics.AddError("Not implemented", "data source paperless_tag is not implemented yet.")
}
