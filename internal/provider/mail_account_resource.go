// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ resource.Resource                = (*mailAccountResource)(nil)
	_ resource.ResourceWithConfigure   = (*mailAccountResource)(nil)
	_ resource.ResourceWithImportState = (*mailAccountResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*mailAccountResource)(nil)
)

const (
	mailAccountDefaultIMAPSecurity = "ssl"
	mailAccountDefaultCharacterSet = "UTF-8"
)

// mailPasswordRegexp matches passwords the API stores on update: the server
// takes an empty value or one made only of "*" for the mask it returns on
// read ("**********") and keeps the stored password instead.
var mailPasswordRegexp = regexp.MustCompile(`[^*]`)

// mailAccountModel holds the attributes of a mail account shared by the
// resource and the data source.
type mailAccountModel struct {
	ID           types.Int64  `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	IMAPServer   types.String `tfsdk:"imap_server"`
	IMAPPort     types.Int64  `tfsdk:"imap_port"`
	IMAPSecurity types.String `tfsdk:"imap_security"`
	Username     types.String `tfsdk:"username"`
	CharacterSet types.String `tfsdk:"character_set"`
	IsToken      types.Bool   `tfsdk:"is_token"`
	ownerPermissionsModel
}

// mailAccountResourceModel adds the write-only password arguments.
type mailAccountResourceModel struct {
	mailAccountModel
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
}

// toRequest converts the model into the request body for creating or
// updating the mail account, without the password.
func (m mailAccountModel) toRequest(ctx context.Context) (api.MailAccountRequest, diag.Diagnostics) {
	var diags diag.Diagnostics

	security, d := mailIMAPSecurityEnum.ToAPI(m.IMAPSecurity)
	diags.Append(d...)
	ownership, d := m.toAPI(ctx)
	diags.Append(d...)

	return api.MailAccountRequest{
		Name:             m.Name.ValueString(),
		IMAPServer:       m.IMAPServer.ValueString(),
		IMAPPort:         m.IMAPPort.ValueInt64(),
		IMAPSecurity:     security,
		Username:         m.Username.ValueString(),
		CharacterSet:     m.CharacterSet.ValueString(),
		IsToken:          m.IsToken.ValueBool(),
		OwnershipRequest: ownership,
	}, diags
}

// fromAPI sets the model from a mail account read with ?full_perms=true.
// prior is passed on to ownerPermissionsModel.fromAPI.
func (m *mailAccountModel) fromAPI(ctx context.Context, a api.MailAccount, prior ownerPermissionsModel) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.Int64Value(a.ID)
	m.Name = types.StringValue(a.Name)
	m.IMAPServer = types.StringValue(a.IMAPServer)
	m.IMAPPort = types.Int64PointerValue(a.IMAPPort)
	security, d := mailIMAPSecurityEnum.FromAPI(a.IMAPSecurity)
	diags.Append(d...)
	m.IMAPSecurity = security
	m.Username = types.StringValue(a.Username)
	m.CharacterSet = types.StringValue(a.CharacterSet)
	m.IsToken = types.BoolValue(a.IsToken)
	diags.Append(m.ownerPermissionsModel.fromAPI(ctx, a.Ownership, prior)...)
	return diags
}

// getMailAccount reads a mail account with its full permissions.
func getMailAccount(ctx context.Context, c *api.Client, id int64) (*api.MailAccount, error) {
	var a api.MailAccount
	if err := c.Get(ctx, objectPath(api.MailAccountsPath, id), api.FullPerms(), &a); err != nil {
		return nil, err
	}
	return &a, nil
}

type mailAccountResource struct {
	client *api.Client
}

// NewMailAccountResource returns the paperless_mail_account resource.
func NewMailAccountResource() resource.Resource { return &mailAccountResource{} }

func (r *mailAccountResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mail_account"
}

func (r *mailAccountResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a [mail account](https://docs.paperless-ngx.com/usage/#incoming-mail) in Paperless-ngx: " +
			"an IMAP mailbox that Paperless-ngx checks for new mail. What it does with the mails is decided by the " +
			"`paperless_mail_rule` resources of the account.\n\n" +
			"Only IMAP accounts (with a password or a token) can be managed. Gmail and Outlook accounts that sign in with " +
			"OAuth are set up through the web UI; use the `paperless_mail_account` data source to reference them in mail rules.\n\n" +
			"The password is a write-only argument and never stored in the state; see `password_wo`. Creating or changing " +
			"an account does not connect to the mail server: Paperless-ngx only logs in when it fetches mail.\n\n" +
			"`owner` and the `view_*`/`change_*` attributes decide who can see and edit the account: its owner, superusers, " +
			"and the users and groups listed there (who also need the global mail account permissions). " +
			"Only users who may change an account can add mail rules to it.",
		Attributes: mergeAttributes(
			map[string]schema.Attribute{
				"id": schema.Int64Attribute{
					MarkdownDescription: "Numeric ID of the mail account, used as `account` of mail rules.",
					Computed:            true,
					PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
				},
				"name": schema.StringAttribute{
					MarkdownDescription: "Name of the mail account. Unlike most other names in Paperless-ngx, it must be " +
						"unique across all mail accounts, not only per owner.",
					Required:   true,
					Validators: []validator.String{stringvalidator.LengthBetween(1, 256)},
				},
				"imap_server": schema.StringAttribute{
					MarkdownDescription: "Host name of the IMAP server, e.g. `imap.example.com`.",
					Required:            true,
					Validators:          []validator.String{stringvalidator.LengthBetween(1, 256)},
				},
				"imap_port": schema.Int64Attribute{
					MarkdownDescription: "Port of the IMAP server: usually `993` with `imap_security = \"ssl\"` and `143` otherwise.",
					Required:            true,
					// The API accepts any non-negative number.
					Validators: []validator.Int64{int64validator.Between(1, 65535)},
				},
				"imap_security": schema.StringAttribute{
					MarkdownDescription: "Encryption of the IMAP connection: `ssl` (implicit TLS, usually port 993), `starttls` " +
						"(upgrade a plain connection, usually port 143) or `none` (unencrypted). Defaults to `" + mailAccountDefaultIMAPSecurity + "`.",
					Optional:   true,
					Computed:   true,
					Default:    stringdefault.StaticString(mailAccountDefaultIMAPSecurity),
					Validators: []validator.String{mailIMAPSecurityEnum.Validator()},
				},
				"username": schema.StringAttribute{
					MarkdownDescription: "User name to log in to the IMAP server, often the e-mail address.",
					Required:            true,
					Validators:          []validator.String{stringvalidator.LengthBetween(1, 256)},
				},
				"character_set": schema.StringAttribute{
					MarkdownDescription: "Character set used to talk to the mail server, e.g. in search criteria of mail rule filters, " +
						"such as `UTF-8` or `US-ASCII`. Set `US-ASCII` if the server rejects searches with `UTF-8`. " +
						"Defaults to `" + mailAccountDefaultCharacterSet + "`.",
					Optional:   true,
					Computed:   true,
					Default:    stringdefault.StaticString(mailAccountDefaultCharacterSet),
					Validators: []validator.String{stringvalidator.LengthBetween(1, 256)},
				},
				"is_token": schema.BoolAttribute{
					MarkdownDescription: "Whether `password_wo` is an OAuth 2.0 access token rather than a password: Paperless-ngx " +
						"then logs in with `XOAUTH2`. Paperless-ngx cannot refresh such a token for IMAP accounts, so it must not " +
						"expire. Defaults to `false`.",
					Optional: true,
					Computed: true,
					Default:  booldefault.StaticBool(false),
				},
				"password_wo": schema.StringAttribute{
					MarkdownDescription: "Password (or token, see `is_token`) to log in to the IMAP server, as a " +
						"[write-only argument](https://developer.hashicorp.com/terraform/language/manage-sensitive-data/write-only): " +
						"it is sent to Paperless-ngx but never stored in the plan or state (requires Terraform or OpenTofu 1.11 or later). " +
						"Required to create the account. The password is sent on create, and on update only when " +
						"`password_wo_version` changes; changing only `password_wo` has no effect. The API never returns the " +
						"password, so changes made in the web UI are not detected.\n\n" +
						"When importing an existing account, leave `password_wo_version` unset to keep the stored password; " +
						"set it later to send `password_wo`.",
					Optional:   true,
					Sensitive:  true,
					WriteOnly:  true,
					Validators: []validator.String{stringvalidator.RegexMatches(mailPasswordRegexp, "must contain a character other than `*`")},
				},
				"password_wo_version": schema.Int64Attribute{
					MarkdownDescription: "Version of `password_wo`. Write-only values are not tracked by Terraform, so " +
						"change (for example increment) this number to send the current `password_wo` to Paperless-ngx on the next apply.",
					Optional: true,
				},
			},
			ownerPermissionsResourceAttributes("mail account"),
		),
	}
}

func (r *mailAccountResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = client
}

// ModifyPlan requires password_wo where it would be sent: on create (the API
// rejects accounts without a password) and when password_wo_version changes
// to a new value. Removing both password_wo and password_wo_version is fine:
// nothing is sent. Unknown values pass; the API rejects a missing password on
// create.
func (r *mailAccountResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var password types.String
	var planVersion types.Int64
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &password)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("password_wo_version"), &planVersion)...)
	if resp.Diagnostics.HasError() || !password.IsNull() {
		return
	}

	if req.State.Raw.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("password_wo"), "Missing mail account password",
			"Paperless-ngx needs a password to create a mail account: set `password_wo`.")
		return
	}
	var stateVersion types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("password_wo_version"), &stateVersion)...)
	if !planVersion.IsNull() && !planVersion.IsUnknown() && !planVersion.Equal(stateVersion) {
		resp.Diagnostics.AddAttributeError(path.Root("password_wo"), "Missing mail account password",
			"`password_wo_version` changed, which sends `password_wo` to Paperless-ngx, but `password_wo` is not set.")
	}
}

func (r *mailAccountResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan mailAccountResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	// Write-only values are null in the plan; read them from the config.
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &plan.PasswordWO)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, diags := plan.toRequest(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	body.Password = plan.PasswordWO.ValueString()

	var created api.MailAccount
	if err := r.client.Post(ctx, api.MailAccountsPath, body, &created); err != nil {
		resp.Diagnostics.AddError("Error creating mail account", fmt.Sprintf("Could not create mail account %q: %s", plan.Name.ValueString(), err))
		return
	}
	// Record the ID first, so the account is tracked (as tainted) if reading
	// it back fails.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.ID)...)

	// The create response has no permissions; read the account back with them.
	account, err := getMailAccount(ctx, r.client, created.ID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading mail account", fmt.Sprintf("Could not read mail account %d after creating it: %s", created.ID, err))
		return
	}
	state := mailAccountResourceModel{PasswordWOVersion: plan.PasswordWOVersion}
	state.mailAccountModel = plan.mailAccountModel
	resp.Diagnostics.Append(state.fromAPI(ctx, *account, plan.ownerPermissionsModel)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *mailAccountResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state mailAccountResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueInt64()
	account, err := getMailAccount(ctx, r.client, id)
	if api.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading mail account", fmt.Sprintf("Could not read mail account %d: %s", id, err))
		return
	}
	// OAuth accounts (Gmail, Outlook) depend on a refresh token that only the
	// OAuth sign-in in the web UI stores; the API neither returns nor accepts
	// it, so such accounts cannot be created through the API, and the sign-in
	// leaves fields empty that the API requires (the Gmail username). Only
	// reachable by importing one.
	if account.AccountType != api.MailAccountTypeIMAP {
		accountType, _ := mailAccountTypeEnum.Name(account.AccountType)
		resp.Diagnostics.AddError("Unsupported mail account type",
			fmt.Sprintf("Mail account %d (%q) is of type %q. paperless_mail_account only manages IMAP accounts; "+
				"OAuth accounts are set up by signing in through the Paperless-ngx web UI. "+
				"Reference it with the paperless_mail_account data source instead.", id, account.Name, accountType))
		return
	}
	resp.Diagnostics.Append(state.fromAPI(ctx, *account, state.ownerPermissionsModel)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *mailAccountResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state mailAccountResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &plan.PasswordWO)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, diags := plan.toRequest(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Without a version change the password is left out of the request,
	// which keeps the stored one (also after an import, where the state has
	// no version).
	if !plan.PasswordWOVersion.Equal(state.PasswordWOVersion) {
		body.Password = plan.PasswordWO.ValueString()
	}

	id := state.ID.ValueInt64()
	if err := r.client.Patch(ctx, objectPath(api.MailAccountsPath, id), body, nil); err != nil {
		resp.Diagnostics.AddError("Error updating mail account", fmt.Sprintf("Could not update mail account %d: %s", id, err))
		return
	}

	account, err := getMailAccount(ctx, r.client, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading mail account", fmt.Sprintf("Could not read mail account %d after updating it: %s", id, err))
		return
	}
	newState := mailAccountResourceModel{PasswordWOVersion: plan.PasswordWOVersion}
	newState.mailAccountModel = plan.mailAccountModel
	resp.Diagnostics.Append(newState.fromAPI(ctx, *account, plan.ownerPermissionsModel)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

func (r *mailAccountResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state mailAccountResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Paperless-ngx deletes the rules of the account with it.
	id := state.ID.ValueInt64()
	if err := r.client.Delete(ctx, objectPath(api.MailAccountsPath, id)); err != nil && !api.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting mail account", fmt.Sprintf("Could not delete mail account %d: %s", id, err))
	}
}

func (r *mailAccountResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := parseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
