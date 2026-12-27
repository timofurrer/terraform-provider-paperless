// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"cmp"
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ datasource.DataSource              = (*mailRuleDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*mailRuleDataSource)(nil)
	_ datasource.DataSource              = (*mailRulesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*mailRulesDataSource)(nil)
)

// mailRuleDataSourceAttributes returns the computed attributes of a mail rule,
// shared by the paperless_mail_rule and paperless_mail_rules data sources.
func mailRuleDataSourceAttributes() map[string]schema.Attribute {
	str := func(description string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: description, Computed: true}
	}
	enum := func(e intEnum, description string) schema.StringAttribute {
		return str(description + ": one of " + e.Markdown() + ".")
	}
	integer := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{MarkdownDescription: description, Computed: true}
	}
	boolean := func(description string) schema.BoolAttribute {
		return schema.BoolAttribute{MarkdownDescription: description, Computed: true}
	}
	return mergeAttributes(
		map[string]schema.Attribute{
			"id":             integer("Numeric ID of the mail rule, e.g. for the `filter_mailrule` of a workflow trigger."),
			"name":           str("Name of the mail rule."),
			"account":        integer("ID of the mail account the rule fetches mail from."),
			"enabled":        boolean("Whether Paperless-ngx processes the rule when it fetches mail."),
			"folder":         str("IMAP folder to process."),
			"filter_from":    str("Only mails whose sender contains this text are processed. Null for no filter."),
			"filter_to":      str("Only mails whose recipients contain this text are processed. Null for no filter."),
			"filter_subject": str("Only mails whose subject contains this text are processed. Null for no filter."),
			"filter_body":    str("Only mails whose body contains this text are processed. Null for no filter."),
			"filter_attachment_filename_include": str("Only attachments whose file name matches one of these comma-separated " +
				"wildcard patterns are consumed. Null for no filter."),
			"filter_attachment_filename_exclude": str("Attachments whose file name matches one of these comma-separated " +
				"wildcard patterns are not consumed. Null for no filter."),
			"maximum_age":       integer("Only mails received in the last this many days are processed; `0` for mails of any age."),
			"action":            enum(mailRuleActionEnum, "What Paperless-ngx does with a mail after consuming documents from it"),
			"action_parameter":  str("Folder for the `move` action, or keyword for the `tag` action. Null for other actions."),
			"assign_title_from": enum(mailAssignTitleFromEnum, "Where the title of the consumed documents comes from"),
			"assign_tags": schema.SetAttribute{
				MarkdownDescription: "IDs of the tags assigned to the consumed documents.",
				ElementType:         types.Int64Type,
				Computed:            true,
			},
			"assign_correspondent_from": enum(mailAssignCorrespondentFromEnum, "How the correspondent of the consumed documents is set"),
			"assign_correspondent":      integer("ID of the correspondent assigned to the consumed documents, if any."),
			"assign_document_type":      integer("ID of the document type assigned to the consumed documents, if any."),
			"assign_owner_from_rule":    boolean("Whether the owner of the rule becomes the owner of the consumed documents."),
			"order":                     integer("Position of the rule: the rules of an account are processed in ascending order."),
			"attachment_type":           enum(mailAttachmentTypeEnum, "Which attachments are consumed"),
			"consumption_scope":         enum(mailConsumptionScopeEnum, "What becomes a document"),
			"pdf_layout":                enum(mailPdfLayoutEnum, "Layout of the PDF rendered from a consumed `.eml` mail"),
			"stop_processing": boolean("Whether the remaining rules of the account are skipped once this rule queued " +
				"documents for consumption."),
		},
		ownerPermissionsDataSourceAttributes("mail rule"),
	)
}

type mailRuleDataSource struct {
	client *api.Client
}

// NewMailRuleDataSource returns the paperless_mail_rule data source.
func NewMailRuleDataSource() datasource.DataSource { return &mailRuleDataSource{} }

func (d *mailRuleDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mail_rule"
}

func (d *mailRuleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := mailRuleDataSourceAttributes()
	attrs["name"] = schema.StringAttribute{
		MarkdownDescription: "Exact name of the mail rule (case-sensitive).",
		Required:            true,
		Validators:          []validator.String{stringvalidator.LengthBetween(1, 256)},
	}
	// owner is also an optional argument here, to pick one of several rules
	// with the same name.
	attrs["owner"] = schema.Int64Attribute{
		MarkdownDescription: "ID of the user who owns the mail rule. Mail rule names are only unique per owner: set `owner` to " +
			"pick one of several mail rules with the same name owned by different users.",
		Optional:   true,
		Computed:   true,
		Validators: []validator.Int64{int64validator.AtLeast(1)},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a [mail rule](https://docs.paperless-ngx.com/usage/#incoming-mail) in Paperless-ngx " +
			"by its exact, case-sensitive name, e.g. to run a workflow only for documents fetched by a mail rule " +
			"managed in the web UI.\n\n" +
			"Only mail rules the provider's user may view are found. Names are unique per owner, so when several users " +
			"have a mail rule with the same name, set `owner` as well.",
		Attributes: attrs,
	}
}

func (d *mailRuleDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = client
}

func (d *mailRuleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config mailRuleModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := config.Name.ValueString()
	ownerSet := !config.Owner.IsNull() && !config.Owner.IsUnknown()
	owner := config.Owner.ValueInt64()

	// /api/mail_rules/ has no name filter; FindOne lists all rules the user
	// may view and matches the name exactly.
	rule, err := api.FindOne(ctx, d.client, api.MailRulesPath, api.FullPerms(), func(r api.MailRule) bool {
		return r.Name == name && (!ownerSet || (r.Owner != nil && *r.Owner == owner))
	})
	if err != nil {
		resp.Diagnostics.AddError("Error looking up mail rule", ownedLookupError("mail rule", name, ownerSet, owner, err))
		return
	}

	var state mailRuleModel
	resp.Diagnostics.Append(state.fromAPI(ctx, *rule, mailRuleModel{})...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

type mailRulesDataSource struct {
	client *api.Client
}

type mailRulesDataSourceModel struct {
	MailRules []mailRuleModel `tfsdk:"mail_rules"`
}

// NewMailRulesDataSource returns the paperless_mail_rules data source.
func NewMailRulesDataSource() datasource.DataSource { return &mailRulesDataSource{} }

func (d *mailRulesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mail_rules"
}

func (d *mailRulesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists all [mail rules](https://docs.paperless-ngx.com/usage/#incoming-mail) in Paperless-ngx " +
			"that the provider's user may view (all of them for a superuser).\n\n" +
			"Use it to find the IDs of existing mail rules to import, or in a `check` block to notice mail rules that were " +
			"created outside of Terraform, e.g. in the web UI.",
		Attributes: map[string]schema.Attribute{
			"mail_rules": schema.ListNestedAttribute{
				MarkdownDescription: "The mail rules, sorted by name (then ID).",
				Computed:            true,
				NestedObject:        schema.NestedAttributeObject{Attributes: mailRuleDataSourceAttributes()},
			},
		},
	}
}

func (d *mailRulesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = client
}

func (d *mailRulesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	rules, err := api.ListAll[api.MailRule](ctx, d.client, api.MailRulesPath, api.FullPerms())
	if err != nil {
		resp.Diagnostics.AddError("Error listing mail rules", err.Error())
		return
	}
	slices.SortFunc(rules, func(a, b api.MailRule) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})

	state := mailRulesDataSourceModel{MailRules: make([]mailRuleModel, len(rules))}
	for i, r := range rules {
		resp.Diagnostics.Append(state.MailRules[i].fromAPI(ctx, r, mailRuleModel{})...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
