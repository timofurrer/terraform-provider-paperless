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
	_ datasource.DataSource              = (*userDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*userDataSource)(nil)
)

type userDataSource struct {
	client *api.Client
}

// NewUserDataSource returns the paperless_user data source.
func NewUserDataSource() datasource.DataSource { return &userDataSource{} }

func (d *userDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (d *userDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up an existing user in Paperless-ngx by its exact username, for example to use the user's ID as `owner` of other objects. " +
			"Reading users needs a superuser API token. The password is never exposed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "ID of the user in Paperless-ngx.",
				Computed:            true,
			},
			"username": schema.StringAttribute{
				MarkdownDescription: "Exact username of the user to look up (case-sensitive).",
				Required:            true,
			},
			"email": schema.StringAttribute{
				MarkdownDescription: "E-mail address of the user.",
				Computed:            true,
			},
			"first_name": schema.StringAttribute{
				MarkdownDescription: "First name of the user.",
				Computed:            true,
			},
			"last_name": schema.StringAttribute{
				MarkdownDescription: "Last name of the user.",
				Computed:            true,
			},
			"is_active": schema.BoolAttribute{
				MarkdownDescription: "Whether the user can log in.",
				Computed:            true,
			},
			"is_staff": schema.BoolAttribute{
				MarkdownDescription: "Whether the user has staff status (can log into the Django admin site).",
				Computed:            true,
			},
			"is_superuser": schema.BoolAttribute{
				MarkdownDescription: "Whether the user is a superuser with all permissions.",
				Computed:            true,
			},
			"groups": schema.SetAttribute{
				MarkdownDescription: "IDs of the groups the user is a member of.",
				ElementType:         types.Int64Type,
				Computed:            true,
			},
			"user_permissions": schema.SetAttribute{
				MarkdownDescription: "Global permissions granted to the user directly (not through a group), as Django permission codenames.",
				ElementType:         types.StringType,
				Computed:            true,
			},
		},
	}
}

func (d *userDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client, resp.Diagnostics = clientFromProviderData(req.ProviderData)
}

func (d *userDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config userModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	u, err := api.FindUserByUsername(ctx, d.client, config.Username.ValueString())
	switch {
	case errors.Is(err, api.ErrNotFound):
		resp.Diagnostics.AddError("User not found", "No user with username \""+config.Username.ValueString()+"\" exists in Paperless-ngx.")
		return
	case err != nil:
		resp.Diagnostics.AddError("Error looking up user", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, userModelFromAPI(u))...)
}
