// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ datasource.DataSource              = (*mailAccountDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*mailAccountDataSource)(nil)
)

// mailAccountDataSourceModel adds the account type, which the resource does
// not have (it only manages IMAP accounts).
type mailAccountDataSourceModel struct {
	mailAccountModel
	AccountType types.String `tfsdk:"account_type"`
}

type mailAccountDataSource struct {
	client *api.Client
}

// NewMailAccountDataSource returns the paperless_mail_account data source.
func NewMailAccountDataSource() datasource.DataSource { return &mailAccountDataSource{} }

func (d *mailAccountDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mail_account"
}

func (d *mailAccountDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a [mail account](https://docs.paperless-ngx.com/usage/#incoming-mail) in Paperless-ngx " +
			"by its exact, case-sensitive name, e.g. to add mail rules to an account set up in the web UI " +
			"(such as a Gmail or Outlook account that signs in with OAuth).\n\n" +
			"Only accounts the provider's user may view are found. The password is never returned by the API.",
		Attributes: mergeAttributes(
			map[string]schema.Attribute{
				"id": schema.Int64Attribute{
					MarkdownDescription: "Numeric ID of the mail account, used as `account` of mail rules.",
					Computed:            true,
				},
				"name": schema.StringAttribute{
					MarkdownDescription: "Exact name of the mail account (case-sensitive). Mail account names are unique.",
					Required:            true,
					Validators:          []validator.String{stringvalidator.LengthBetween(1, 256)},
				},
				"imap_server": schema.StringAttribute{
					MarkdownDescription: "Host name of the IMAP server.",
					Computed:            true,
				},
				"imap_port": schema.Int64Attribute{
					MarkdownDescription: "Port of the IMAP server.",
					Computed:            true,
				},
				"imap_security": schema.StringAttribute{
					MarkdownDescription: "Encryption of the IMAP connection: one of " + mailIMAPSecurityEnum.Markdown() + ".",
					Computed:            true,
				},
				"username": schema.StringAttribute{
					MarkdownDescription: "User name to log in to the IMAP server (empty for some OAuth accounts).",
					Computed:            true,
				},
				"character_set": schema.StringAttribute{
					MarkdownDescription: "Character set used to talk to the mail server, such as `UTF-8`.",
					Computed:            true,
				},
				"is_token": schema.BoolAttribute{
					MarkdownDescription: "Whether the account logs in with an OAuth 2.0 access token (`XOAUTH2`) instead of a password.",
					Computed:            true,
				},
				"account_type": schema.StringAttribute{
					MarkdownDescription: "Type of the account: one of " + mailAccountTypeEnum.Markdown() + ". `gmail_oauth` and " +
						"`outlook_oauth` accounts are set up by signing in through the web UI; Paperless-ngx refreshes their token.",
					Computed: true,
				},
			},
			ownerPermissionsDataSourceAttributes("mail account"),
		),
	}
}

func (d *mailAccountDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = client
}

func (d *mailAccountDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config mailAccountDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// /api/mail_accounts/ has no name filter; FindOne lists all accounts the
	// user may view and matches the name exactly.
	name := config.Name.ValueString()
	account, err := api.FindOne(ctx, d.client, api.MailAccountsPath, api.FullPerms(), func(a api.MailAccount) bool {
		return a.Name == name
	})
	if err != nil {
		resp.Diagnostics.AddError("Error looking up mail account", mailAccountLookupError(name, err))
		return
	}

	var state mailAccountDataSourceModel
	resp.Diagnostics.Append(state.fromAPI(ctx, *account, ownerPermissionsModel{})...)
	accountType, diags := mailAccountTypeEnum.FromAPI(account.AccountType)
	resp.Diagnostics.Append(diags...)
	state.AccountType = accountType
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// mailAccountLookupError explains why the data source found no single
// account.
func mailAccountLookupError(name string, err error) string {
	switch {
	case errors.Is(err, api.ErrNotFound):
		return fmt.Sprintf("No mail account named %q found. Names are case-sensitive, and only accounts the provider's user may view are found.", name)
	default:
		return fmt.Sprintf("Could not look up mail account %q: %s", name, err)
	}
}
