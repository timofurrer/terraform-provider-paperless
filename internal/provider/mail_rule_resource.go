// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ resource.Resource                   = (*mailRuleResource)(nil)
	_ resource.ResourceWithConfigure      = (*mailRuleResource)(nil)
	_ resource.ResourceWithImportState    = (*mailRuleResource)(nil)
	_ resource.ResourceWithValidateConfig = (*mailRuleResource)(nil)
)

// getMailRule reads a mail rule with its full permissions.
func getMailRule(ctx context.Context, c *api.Client, id int64) (*api.MailRule, error) {
	var r api.MailRule
	if err := c.Get(ctx, objectPath(api.MailRulesPath, id), api.FullPerms(), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// mailRuleResource manages a mail rule (/api/mail_rules/). The conversion
// from and to the API and the validation are in mail_rule_model.go.
type mailRuleResource struct {
	client *api.Client
}

// NewMailRuleResource returns the paperless_mail_rule resource.
func NewMailRuleResource() resource.Resource { return &mailRuleResource{} }

func (r *mailRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mail_rule"
}

// mailFilterAttribute returns the schema of a filter attribute.
func mailFilterAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: description + " Omit for no filter.",
		Optional:            true,
		Validators:          []validator.String{stringvalidator.LengthAtMost(256)},
	}
}

// mailEnumAttribute returns the schema of an enum attribute with a default.
func mailEnumAttribute(e intEnum, def, description string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: fmt.Sprintf("%s Defaults to `%s`.", description, def),
		Optional:            true,
		Computed:            true,
		Default:             stringdefault.StaticString(def),
		Validators:          []validator.String{e.Validator()},
	}
}

func (r *mailRuleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a [mail rule](https://docs.paperless-ngx.com/usage/#incoming-mail) in Paperless-ngx.\n\n" +
			"A mail rule tells Paperless-ngx which mails of a `paperless_mail_account` to process (folder, filters, " +
			"maximum age), what to consume from them (attachments and/or the mail itself), which metadata to assign to " +
			"the new documents, and what to do with the mail afterwards (`action`). Paperless-ngx checks all enabled rules " +
			"of all accounts regularly (`PAPERLESS_EMAIL_TASK_CRON`, every 10 minutes by default), in `order`. Paperless-ngx " +
			"remembers the mails a rule processed and never processes them with that rule again.\n\n" +
			"`owner` and the `view_*`/`change_*` attributes decide who can see and edit the rule. With " +
			"`assign_owner_from_rule`, the owner of the rule also becomes the owner of the documents it consumes.",
		Attributes: mergeAttributes(
			map[string]schema.Attribute{
				"id": schema.Int64Attribute{
					MarkdownDescription: "Numeric ID of the mail rule, e.g. for the `filter_mailrule` of a workflow trigger.",
					Computed:            true,
					PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
				},
				"name": schema.StringAttribute{
					MarkdownDescription: "Name of the mail rule. Names are unique per owner.",
					Required:            true,
					Validators:          []validator.String{stringvalidator.LengthBetween(1, 256)},
				},
				"account": schema.Int64Attribute{
					MarkdownDescription: "ID of the mail account the rule fetches mail from (`paperless_mail_account.<name>.id`). " +
						"The provider's user must be allowed to change the account. Deleting the account in Paperless-ngx " +
						"deletes its rules as well.",
					Required:   true,
					Validators: []validator.Int64{int64validator.AtLeast(1)},
				},
				"enabled": schema.BoolAttribute{
					MarkdownDescription: "Whether Paperless-ngx processes the rule when it fetches mail. Defaults to `true`.",
					Optional:            true,
					Computed:            true,
					Default:             booldefault.StaticBool(mailRuleDefaultEnabled),
				},
				"folder": schema.StringAttribute{
					MarkdownDescription: "IMAP folder to process. Subfolders are separated by a delimiter that depends on the mail " +
						"server, often `.` or `/`, e.g. `INBOX.Invoices`. Defaults to `" + mailRuleDefaultFolder + "`.",
					Optional:   true,
					Computed:   true,
					Default:    stringdefault.StaticString(mailRuleDefaultFolder),
					Validators: []validator.String{stringvalidator.LengthBetween(1, 256)},
				},
				"filter_from": mailFilterAttribute("Only process mails whose sender contains this text " +
					"(an IMAP `FROM` search, e.g. `billing@example.com` or `example.com`)."),
				"filter_to": mailFilterAttribute("Only process mails whose recipients contain this text (an IMAP `TO` search)."),
				"filter_subject": mailFilterAttribute("Only process mails whose subject contains this text " +
					"(an IMAP `SUBJECT` search)."),
				"filter_body": mailFilterAttribute("Only process mails whose body contains this text (an IMAP `BODY` search)."),
				"filter_attachment_filename_include": mailFilterAttribute("Only consume attachments whose file name matches " +
					"one of these comma-separated wildcard patterns, e.g. `*.pdf` or `*invoice*,*receipt*` (case-insensitive, " +
					"matching the whole file name)."),
				"filter_attachment_filename_exclude": mailFilterAttribute("Do not consume attachments whose file name matches " +
					"one of these comma-separated wildcard patterns, e.g. `*.png,logo*` (case-insensitive, matching the whole " +
					"file name)."),
				"maximum_age": schema.Int64Attribute{
					MarkdownDescription: fmt.Sprintf("Only process mails received in the last this many days; `0` processes "+
						"mails of any age. Defaults to `%d`.", mailRuleDefaultMaximumAge),
					Optional: true,
					Computed: true,
					Default:  int64default.StaticInt64(mailRuleDefaultMaximumAge),
					// The serializer allows up to 36500, but the column is a
					// smallint: PostgreSQL rejects larger values.
					Validators: []validator.Int64{int64validator.Between(0, 32767)},
				},
				"action": mailEnumAttribute(mailRuleActionEnum, mailRuleDefaultAction,
					"What Paperless-ngx does with a mail after consuming documents from it: `delete` deletes it, `move` "+
						"moves it to the folder in `action_parameter`, `mark_read` marks it as read, `flag` flags it, and `tag` "+
						"adds the keyword (or Gmail label) in `action_parameter`. With `mark_read`, `flag` and `tag`, mails that are "+
						"already read, flagged or tagged are not processed at all."),
				"action_parameter": schema.StringAttribute{
					MarkdownDescription: "Parameter of the action, required for `move` and `tag` and not allowed otherwise: the " +
						"folder to move mails to (with the server's delimiter, e.g. `INBOX.Processed`), or the keyword to tag " +
						"mails with (a Gmail label on Gmail). For Apple Mail, `apple:<color>` sets a colored flag instead, with " +
						"one of the colors " + workflowMarkdownList(mailAppleTagColors) + ".",
					Optional:   true,
					Validators: []validator.String{stringvalidator.LengthAtMost(256)},
				},
				"assign_title_from": mailEnumAttribute(mailAssignTitleFromEnum, mailRuleDefaultAssignTitleFrom,
					"Where the title of the consumed documents comes from: the mail `subject`, the `attachment_filename` "+
						"(without extension), or `none` to let Paperless-ngx decide as for other documents."),
				"assign_tags": schema.SetAttribute{
					MarkdownDescription: "IDs of tags to assign to the consumed documents (`paperless_tag.<name>.id`). Defaults to none.",
					ElementType:         types.Int64Type,
					Optional:            true,
					Computed:            true,
					Default:             setdefault.StaticValue(emptyInt64Set()),
					Validators:          idSetValidators(),
				},
				"assign_correspondent_from": mailEnumAttribute(mailAssignCorrespondentFromEnum, mailRuleDefaultAssignCorrespondentFrom,
					"How the correspondent of the consumed documents is set: `nothing` leaves it to Paperless-ngx's "+
						"matching, `email` uses the sender's address and `name` the sender's name (or address) as correspondent, "+
						"creating it if needed, and `custom` assigns `assign_correspondent`."),
				"assign_correspondent": schema.Int64Attribute{
					MarkdownDescription: "ID of the correspondent to assign to the consumed documents. Required with " +
						"`assign_correspondent_from = \"custom\"` and not allowed otherwise.",
					Optional:   true,
					Validators: []validator.Int64{int64validator.AtLeast(1)},
				},
				"assign_document_type": schema.Int64Attribute{
					MarkdownDescription: "ID of the document type to assign to the consumed documents. Omit to leave it to " +
						"Paperless-ngx's matching.",
					Optional:   true,
					Validators: []validator.Int64{int64validator.AtLeast(1)},
				},
				"assign_owner_from_rule": schema.BoolAttribute{
					MarkdownDescription: "Whether the owner of the rule (`owner`) becomes the owner of the consumed documents. " +
						"Defaults to `true`.",
					Optional: true,
					Computed: true,
					Default:  booldefault.StaticBool(mailRuleDefaultAssignOwnerFromRule),
				},
				"order": schema.Int64Attribute{
					MarkdownDescription: fmt.Sprintf("Position of the rule: Paperless-ngx processes the rules of an account in "+
						"ascending order. Defaults to `%d`.", mailRuleDefaultOrder),
					Optional: true,
					Computed: true,
					Default:  int64default.StaticInt64(mailRuleDefaultOrder),
					// A smallint column; the API itself does not check the range.
					Validators: []validator.Int64{int64validator.Between(-32768, 32767)},
				},
				"attachment_type": mailEnumAttribute(mailAttachmentTypeEnum, mailRuleDefaultAttachmentType,
					"Which attachments are consumed: `attachments_only` takes only regular attachments, `everything` "+
						"also inline ones, which include embedded images (best combined with "+
						"`filter_attachment_filename_include`)."),
				"consumption_scope": mailEnumAttribute(mailConsumptionScopeEnum, mailRuleDefaultConsumptionScope,
					"What becomes a document: `attachments_only` consumes each attachment as a document (mails without "+
						"attachments are skipped), `eml_only` the whole mail as a `.eml` file (attachments included), "+
						"`everything` both."),
				"pdf_layout": mailEnumAttribute(mailPdfLayoutEnum, mailRuleDefaultPdfLayout,
					"Layout of the PDF Paperless-ngx renders from a consumed `.eml` mail (`consumption_scope` `eml_only` or "+
						"`everything`): `text_html` (text part, then HTML part), `html_text`, `html_only`, `text_only`, or "+
						"`system_default` for `PAPERLESS_EMAIL_PARSE_DEFAULT_LAYOUT`."),
				"stop_processing": schema.BoolAttribute{
					MarkdownDescription: "Whether Paperless-ngx stops processing the remaining rules of the account (higher `order`) in a " +
						"mail check once this rule, or one before it, queued documents for consumption. Defaults to `false`.",
					Optional: true,
					Computed: true,
					Default:  booldefault.StaticBool(mailRuleDefaultStopProcessing),
				},
			},
			ownerPermissionsResourceAttributes("mail rule"),
		),
	}
}

func (r *mailRuleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = client
}

// ValidateConfig mirrors the checks of the server, see mailRuleModel.validate.
func (r *mailRuleResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config mailRuleModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(config.validate()...)
}

func (r *mailRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan mailRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, diags := plan.toRequest(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var created api.MailRule
	if err := r.client.Post(ctx, api.MailRulesPath, body, &created); err != nil {
		resp.Diagnostics.AddError("Error creating mail rule", fmt.Sprintf("Could not create mail rule %q: %s", plan.Name.ValueString(), err))
		return
	}
	// Record the ID first, so the rule is tracked (as tainted) if reading it
	// back fails.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.ID)...)

	// The create response has no permissions; read the rule back with them.
	rule, err := getMailRule(ctx, r.client, created.ID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading mail rule", fmt.Sprintf("Could not read mail rule %d after creating it: %s", created.ID, err))
		return
	}
	var state mailRuleModel
	resp.Diagnostics.Append(state.fromAPI(ctx, *rule, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *mailRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior mailRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := prior.ID.ValueInt64()
	rule, err := getMailRule(ctx, r.client, id)
	if api.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading mail rule", fmt.Sprintf("Could not read mail rule %d: %s", id, err))
		return
	}
	var state mailRuleModel
	resp.Diagnostics.Append(state.fromAPI(ctx, *rule, prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *mailRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior mailRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, diags := plan.toRequest(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := prior.ID.ValueInt64()
	if err := r.client.Patch(ctx, objectPath(api.MailRulesPath, id), body, nil); err != nil {
		resp.Diagnostics.AddError("Error updating mail rule", fmt.Sprintf("Could not update mail rule %d: %s", id, err))
		return
	}

	rule, err := getMailRule(ctx, r.client, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading mail rule", fmt.Sprintf("Could not read mail rule %d after updating it: %s", id, err))
		return
	}
	var state mailRuleModel
	resp.Diagnostics.Append(state.fromAPI(ctx, *rule, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *mailRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state mailRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A 404 is fine: deleting the account deletes its rules as well.
	id := state.ID.ValueInt64()
	if err := r.client.Delete(ctx, objectPath(api.MailRulesPath, id)); err != nil && !api.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting mail rule", fmt.Sprintf("Could not delete mail rule %d: %s", id, err))
	}
}

func (r *mailRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := parseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
