// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// Ensure paperlessProvider satisfies the provider interface.
var (
	_ provider.Provider                  = (*paperlessProvider)(nil)
	_ provider.ProviderWithListResources = (*paperlessProvider)(nil)
)

// paperlessProvider defines the provider implementation.
type paperlessProvider struct {
	// version is set to the provider version on release, "dev" when the
	// provider is built and ran locally, and "test" when running acceptance
	// testing.
	version string
}

// paperlessProviderModel describes the provider data model.
type paperlessProviderModel struct {
	URL        types.String `tfsdk:"url"`
	Token      types.String `tfsdk:"token"`
	MaxRetries types.Int64  `tfsdk:"max_retries"`
}

func (p *paperlessProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "paperless"
	resp.Version = p.version
}

func (p *paperlessProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: `The [Paperless-ngx](https://docs.paperless-ngx.com) provider manages the configuration of a Paperless-ngx instance through its [REST API](https://docs.paperless-ngx.com/api/): users, groups, permissions, tags, workflows, mail rules and the like.

It does not manage documents themselves.

The provider speaks API version ` + "`" + api.APIVersion + "`" + ` (Paperless-ngx 3.x).`,
		Attributes: map[string]schema.Attribute{
			"url": schema.StringAttribute{
				MarkdownDescription: "URL of the Paperless-ngx instance, without the `/api` suffix, e.g. `https://paperless.example.com`. Can also be set via the `PAPERLESS_URL` environment variable.",
				Optional:            true,
			},
			"token": schema.StringAttribute{
				MarkdownDescription: "API token of the user the provider acts as (Settings > My Profile > API Auth Token). Managing users, groups and other users' objects needs a superuser. Can also be set via the `PAPERLESS_TOKEN` environment variable.",
				Optional:            true,
				Sensitive:           true,
			},
			"max_retries": schema.Int64Attribute{
				MarkdownDescription: "Maximum number of times a request that receives an HTTP 429 response is retried. Defaults to `5`.",
				Optional:            true,
			},
		},
	}
}

func (p *paperlessProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data paperlessProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// If url or token are unknown at plan time (e.g. from a resource that does
	// not exist yet), defer configuration to apply time. Resources guard
	// against a nil client in their own Configure methods.
	if data.URL.IsUnknown() || data.Token.IsUnknown() {
		return
	}

	url := os.Getenv("PAPERLESS_URL")
	if !data.URL.IsNull() {
		url = data.URL.ValueString()
	}
	if url == "" {
		resp.Diagnostics.AddError(
			"Missing Paperless-ngx URL",
			"Set the `url` provider attribute or the `PAPERLESS_URL` environment variable.",
		)
	}

	token := os.Getenv("PAPERLESS_TOKEN")
	if !data.Token.IsNull() {
		token = data.Token.ValueString()
	}
	if token == "" {
		resp.Diagnostics.AddError(
			"Missing Paperless-ngx API token",
			"Set the `token` provider attribute or the `PAPERLESS_TOKEN` environment variable.",
		)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	var opts []api.ClientOption
	if !data.MaxRetries.IsNull() && !data.MaxRetries.IsUnknown() {
		opts = append(opts, api.WithMaxRetries(int(data.MaxRetries.ValueInt64())))
	}

	client := api.NewClient(url, token, opts...)
	resp.DataSourceData = client
	resp.ResourceData = client
	resp.ListResourceData = client
}

func (p *paperlessProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewConfigResource,
		NewCorrespondentResource,
		NewCustomFieldResource,
		NewDocumentTypeResource,
		NewGroupResource,
		NewMailAccountResource,
		NewMailRuleResource,
		NewOcrTemplateResource,
		NewSavedViewResource,
		NewStoragePathResource,
		NewTagResource,
		NewUISettingsResource,
		NewUserResource,
		NewWorkflowResource,
	}
}

func (p *paperlessProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewCorrespondentDataSource,
		NewCorrespondentsDataSource,
		NewCustomFieldDataSource,
		NewCustomFieldsDataSource,
		NewDocumentTypeDataSource,
		NewDocumentTypesDataSource,
		NewGroupDataSource,
		NewMailAccountDataSource,
		NewMailRuleDataSource,
		NewMailRulesDataSource,
		NewStoragePathDataSource,
		NewStoragePathsDataSource,
		NewTagDataSource,
		NewTagsDataSource,
		NewUserDataSource,
		NewWorkflowsDataSource,
	}
}

func (p *paperlessProvider) ListResources(_ context.Context) []func() list.ListResource {
	return []func() list.ListResource{
		NewCorrespondentListResource,
		NewCustomFieldListResource,
		NewDocumentTypeListResource,
		NewGroupListResource,
		NewMailAccountListResource,
		NewMailRuleListResource,
		NewOcrTemplateListResource,
		NewSavedViewListResource,
		NewStoragePathListResource,
		NewTagListResource,
		NewUserListResource,
		NewWorkflowListResource,
	}
}

// New returns a function that creates the Paperless-ngx provider.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &paperlessProvider{
			version: version,
		}
	}
}
