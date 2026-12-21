// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ datasource.DataSource              = (*tagDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*tagDataSource)(nil)
)

type tagDataSource struct {
	client *api.Client
}

// NewTagDataSource returns the paperless_tag data source.
func NewTagDataSource() datasource.DataSource { return &tagDataSource{} }

func (d *tagDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tag"
}

func (d *tagDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := tagDataSourceAttributes()
	attrs["name"] = schema.StringAttribute{
		MarkdownDescription: "Exact name of the tag (case-sensitive).",
		Required:            true,
		Validators:          []validator.String{stringvalidator.LengthBetween(1, 128)},
	}
	// owner is also an optional argument here, to pick one of several tags
	// with the same name.
	attrs["owner"] = schema.Int64Attribute{
		MarkdownDescription: "ID of the user who owns the tag. Tag names are only unique per owner: set `owner` to pick " +
			"one of several tags with the same name owned by different users.",
		Optional:   true,
		Computed:   true,
		Validators: []validator.Int64{int64validator.AtLeast(1)},
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a [tag](https://docs.paperless-ngx.com/usage/#terms-and-definitions) in Paperless-ngx " +
			"by its exact, case-sensitive name, e.g. to use a tag managed in the web UI in a workflow or mail rule.\n\n" +
			"Only tags the provider's user may view are found. Names are unique per owner, so when several users have a " +
			"tag with the same name, set `owner` as well.",
		Attributes: attrs,
	}
}

// tagDataSourceAttributes returns the computed attributes of a tag, shared by
// the paperless_tag and paperless_tags data sources.
func tagDataSourceAttributes() map[string]schema.Attribute {
	return mergeAttributes(
		map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "Numeric ID of the tag.",
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the tag.",
				Computed:            true,
			},
			"color": schema.StringAttribute{
				MarkdownDescription: "Background color of the tag in the web UI, as `#rrggbb`.",
				Computed:            true,
			},
			"text_color": schema.StringAttribute{
				MarkdownDescription: "Text color Paperless-ngx picks so the tag name stays readable on `color`: " +
					"`#000000` or `#ffffff`.",
				Computed: true,
			},
			"match": schema.StringAttribute{
				MarkdownDescription: "Words, phrase or regular expression matched against the content of new documents, " +
					"depending on `matching_algorithm`.",
				Computed: true,
			},
			"matching_algorithm": schema.StringAttribute{
				MarkdownDescription: matchingAlgorithmDescription("tag"),
				Computed:            true,
			},
			"is_insensitive": schema.BoolAttribute{
				MarkdownDescription: "Whether `match` ignores upper and lower case.",
				Computed:            true,
			},
			"is_inbox_tag": schema.BoolAttribute{
				MarkdownDescription: "Whether this is an inbox tag, added to every newly consumed document.",
				Computed:            true,
			},
			"parent": schema.Int64Attribute{
				MarkdownDescription: "ID of the parent tag, null for a top-level tag.",
				Computed:            true,
			},
		},
		ownerPermissionsDataSourceAttributes("tag"),
	)
}

func (d *tagDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = client
}

func (d *tagDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config tagModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := config.Name.ValueString()
	query := api.FullPerms()
	query.Set("name__iexact", name)
	ownerSet := !config.Owner.IsNull() && !config.Owner.IsUnknown()
	owner := config.Owner.ValueInt64()

	// name__iexact is case-insensitive; names are case-sensitive.
	tag, err := api.FindOne(ctx, d.client, api.TagsPath, query, func(t api.Tag) bool {
		if t.Name != name {
			return false
		}
		return !ownerSet || (t.Owner != nil && *t.Owner == owner)
	})
	if err != nil {
		resp.Diagnostics.AddError("Error looking up tag", tagLookupError(name, ownerSet, owner, err))
		return
	}

	var state tagModel
	resp.Diagnostics.Append(state.fromTag(ctx, *tag, ownerPermissionsModel{})...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// tagLookupError explains why the data source found no single tag.
func tagLookupError(name string, ownerSet bool, owner int64, err error) string {
	what := fmt.Sprintf("tag named %q", name)
	if ownerSet {
		what += fmt.Sprintf(" owned by user %d", owner)
	}
	switch {
	case errors.Is(err, api.ErrNotFound):
		return fmt.Sprintf("No %s found. Names are case-sensitive, and only tags the provider's user may view are found.", what)
	case errors.Is(err, api.ErrMultipleFound):
		return fmt.Sprintf("More than one %s found: tag names are only unique per owner. Set owner to the ID of the user who owns the tag.", what)
	default:
		return fmt.Sprintf("Could not look up %s: %s", what, err)
	}
}
