// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// Defaults of a new mail rule in Paperless-ngx (paperless_mail/models.py).
const (
	mailRuleDefaultFolder                  = "INBOX"
	mailRuleDefaultMaximumAge              = 30
	mailRuleDefaultAction                  = mailActionMarkRead
	mailRuleDefaultAssignTitleFrom         = "subject"
	mailRuleDefaultAssignCorrespondentFrom = "nothing"
	mailRuleDefaultAttachmentType          = "attachments_only"
	mailRuleDefaultConsumptionScope        = "attachments_only"
	mailRuleDefaultPdfLayout               = "system_default"
	mailRuleDefaultOrder                   = 0
	mailRuleDefaultEnabled                 = true
	mailRuleDefaultAssignOwnerFromRule     = true
	mailRuleDefaultStopProcessing          = false
)

// mailRuleModel is the paperless_mail_rule resource.
//
// The filters and action_parameter are nullable strings in Paperless-ngx,
// which treats null and "" alike ("not set"). Rules created through the API
// without them hold null (action_parameter: ""), clients that send empty
// form fields store "". Both read back as null, so an attribute missing from
// the configuration never shows a diff; a configuration that sets ""
// explicitly keeps "" in the state (see mailOptionalString).
type mailRuleModel struct {
	ID                              types.Int64  `tfsdk:"id"`
	Name                            types.String `tfsdk:"name"`
	Account                         types.Int64  `tfsdk:"account"`
	Enabled                         types.Bool   `tfsdk:"enabled"`
	Folder                          types.String `tfsdk:"folder"`
	FilterFrom                      types.String `tfsdk:"filter_from"`
	FilterTo                        types.String `tfsdk:"filter_to"`
	FilterSubject                   types.String `tfsdk:"filter_subject"`
	FilterBody                      types.String `tfsdk:"filter_body"`
	FilterAttachmentFilenameInclude types.String `tfsdk:"filter_attachment_filename_include"`
	FilterAttachmentFilenameExclude types.String `tfsdk:"filter_attachment_filename_exclude"`
	MaximumAge                      types.Int64  `tfsdk:"maximum_age"`
	Action                          types.String `tfsdk:"action"`
	ActionParameter                 types.String `tfsdk:"action_parameter"`
	AssignTitleFrom                 types.String `tfsdk:"assign_title_from"`
	AssignTags                      types.Set    `tfsdk:"assign_tags"`
	AssignCorrespondentFrom         types.String `tfsdk:"assign_correspondent_from"`
	AssignCorrespondent             types.Int64  `tfsdk:"assign_correspondent"`
	AssignDocumentType              types.Int64  `tfsdk:"assign_document_type"`
	AssignOwnerFromRule             types.Bool   `tfsdk:"assign_owner_from_rule"`
	Order                           types.Int64  `tfsdk:"order"`
	AttachmentType                  types.String `tfsdk:"attachment_type"`
	ConsumptionScope                types.String `tfsdk:"consumption_scope"`
	PdfLayout                       types.String `tfsdk:"pdf_layout"`
	StopProcessing                  types.Bool   `tfsdk:"stop_processing"`
	ownerPermissionsModel
}

// toRequest converts the model into the request body for creating or
// updating the mail rule.
func (m mailRuleModel) toRequest(ctx context.Context) (api.MailRuleRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	enum := func(e intEnum, v types.String) int64 {
		i, d := e.ToAPI(v)
		diags.Append(d...)
		return i
	}

	tags, d := int64SetToSlice(ctx, m.AssignTags)
	diags.Append(d...)
	ownership, d := m.toAPI(ctx)
	diags.Append(d...)

	return api.MailRuleRequest{
		Name:                            m.Name.ValueString(),
		Account:                         m.Account.ValueInt64(),
		Enabled:                         m.Enabled.ValueBool(),
		Folder:                          m.Folder.ValueString(),
		FilterFrom:                      m.FilterFrom.ValueStringPointer(),
		FilterTo:                        m.FilterTo.ValueStringPointer(),
		FilterSubject:                   m.FilterSubject.ValueStringPointer(),
		FilterBody:                      m.FilterBody.ValueStringPointer(),
		FilterAttachmentFilenameInclude: m.FilterAttachmentFilenameInclude.ValueStringPointer(),
		FilterAttachmentFilenameExclude: m.FilterAttachmentFilenameExclude.ValueStringPointer(),
		MaximumAge:                      m.MaximumAge.ValueInt64(),
		Action:                          enum(mailRuleActionEnum, m.Action),
		ActionParameter:                 m.ActionParameter.ValueStringPointer(),
		AssignTitleFrom:                 enum(mailAssignTitleFromEnum, m.AssignTitleFrom),
		AssignTags:                      tags,
		AssignCorrespondentFrom:         enum(mailAssignCorrespondentFromEnum, m.AssignCorrespondentFrom),
		AssignCorrespondent:             m.AssignCorrespondent.ValueInt64Pointer(),
		AssignDocumentType:              m.AssignDocumentType.ValueInt64Pointer(),
		AssignOwnerFromRule:             m.AssignOwnerFromRule.ValueBool(),
		Order:                           m.Order.ValueInt64(),
		AttachmentType:                  enum(mailAttachmentTypeEnum, m.AttachmentType),
		ConsumptionScope:                enum(mailConsumptionScopeEnum, m.ConsumptionScope),
		PdfLayout:                       enum(mailPdfLayoutEnum, m.PdfLayout),
		StopProcessing:                  m.StopProcessing.ValueBool(),
		OwnershipRequest:                ownership,
	}, diags
}

// fromAPI sets the model from a mail rule read with ?full_perms=true. prior
// is the model from the plan (after create and update) or the state (on
// read); pass a zero mailRuleModel on import.
func (m *mailRuleModel) fromAPI(ctx context.Context, r api.MailRule, prior mailRuleModel) diag.Diagnostics {
	var diags diag.Diagnostics
	enum := func(e intEnum, v int64) types.String {
		s, d := e.FromAPI(v)
		diags.Append(d...)
		return s
	}

	m.ID = types.Int64Value(r.ID)
	m.Name = types.StringValue(r.Name)
	m.Account = types.Int64Value(r.Account)
	m.Enabled = types.BoolValue(r.Enabled)
	m.Folder = types.StringValue(r.Folder)
	m.FilterFrom = mailOptionalString(r.FilterFrom, prior.FilterFrom)
	m.FilterTo = mailOptionalString(r.FilterTo, prior.FilterTo)
	m.FilterSubject = mailOptionalString(r.FilterSubject, prior.FilterSubject)
	m.FilterBody = mailOptionalString(r.FilterBody, prior.FilterBody)
	m.FilterAttachmentFilenameInclude = mailOptionalString(r.FilterAttachmentFilenameInclude, prior.FilterAttachmentFilenameInclude)
	m.FilterAttachmentFilenameExclude = mailOptionalString(r.FilterAttachmentFilenameExclude, prior.FilterAttachmentFilenameExclude)
	m.MaximumAge = types.Int64Value(r.MaximumAge)
	m.Action = enum(mailRuleActionEnum, r.Action)
	m.ActionParameter = mailOptionalString(r.ActionParameter, prior.ActionParameter)
	m.AssignTitleFrom = enum(mailAssignTitleFromEnum, r.AssignTitleFrom)
	m.AssignTags = int64SetValue(r.AssignTags)
	m.AssignCorrespondentFrom = enum(mailAssignCorrespondentFromEnum, r.AssignCorrespondentFrom)
	m.AssignCorrespondent = types.Int64PointerValue(r.AssignCorrespondent)
	m.AssignDocumentType = types.Int64PointerValue(r.AssignDocumentType)
	m.AssignOwnerFromRule = types.BoolValue(r.AssignOwnerFromRule)
	m.Order = types.Int64Value(r.Order)
	m.AttachmentType = enum(mailAttachmentTypeEnum, r.AttachmentType)
	m.ConsumptionScope = enum(mailConsumptionScopeEnum, r.ConsumptionScope)
	m.PdfLayout = enum(mailPdfLayoutEnum, r.PdfLayout)
	m.StopProcessing = types.BoolValue(r.StopProcessing)
	diags.Append(m.ownerPermissionsModel.fromAPI(ctx, r.Ownership, prior.ownerPermissionsModel)...)
	return diags
}

// mailOptionalString converts a nullable string of the API: null and "" both
// become null, unless prior is "" (set so in the configuration).
func mailOptionalString(v *string, prior types.String) types.String {
	if v != nil && *v != "" {
		return types.StringValue(*v)
	}
	if !prior.IsNull() && !prior.IsUnknown() && prior.ValueString() == "" {
		return prior
	}
	return types.StringNull()
}

// mailKnown reports whether s is known and not null.
func mailKnown(s types.String) bool { return !s.IsNull() && !s.IsUnknown() }

// validate checks the combinations of attributes that Paperless-ngx rejects
// (action_parameter for move and tag, in MailRuleSerializer.validate) or
// ignores without telling: an action_parameter for other actions, an
// assign_correspondent without assign_correspondent_from = "custom" and
// invalid Apple Mail tag colors, which only fail when mail is fetched.
// Null enums count as their default; unknown values are skipped.
func (m mailRuleModel) validate() diag.Diagnostics {
	var diags diag.Diagnostics

	action := m.Action
	if action.IsNull() {
		action = types.StringValue(mailRuleDefaultAction)
	}
	param := m.ActionParameter
	paramSet := mailKnown(param) && param.ValueString() != ""
	if mailKnown(action) && !param.IsUnknown() {
		switch a := action.ValueString(); a {
		case mailActionMove, mailActionTag:
			if !paramSet {
				what := "the folder to move processed mails to"
				if a == mailActionTag {
					what = "the keyword (IMAP flag or Gmail label) to tag processed mails with, or `apple:<color>`"
				}
				diags.AddAttributeError(path.Root("action_parameter"), "Missing action parameter",
					fmt.Sprintf("The `%s` action needs `action_parameter`: %s.", a, what))
			}
		default:
			if paramSet {
				diags.AddAttributeError(path.Root("action_parameter"), "Action parameter not used",
					fmt.Sprintf("`action_parameter` is only used by the `%s` and `%s` actions, not by `%s`.", mailActionMove, mailActionTag, a))
			}
		}
		if a := action.ValueString(); a == mailActionTag && paramSet {
			if err := validateMailAppleTag(param.ValueString()); err != "" {
				diags.AddAttributeError(path.Root("action_parameter"), "Invalid Apple Mail tag", err)
			}
		}
	}

	from := m.AssignCorrespondentFrom
	if from.IsNull() {
		from = types.StringValue(mailRuleDefaultAssignCorrespondentFrom)
	}
	correspondent := m.AssignCorrespondent
	if mailKnown(from) && !correspondent.IsUnknown() {
		isCustom := from.ValueString() == mailCorrespondentFromCustom
		switch {
		case isCustom && correspondent.IsNull():
			diags.AddAttributeError(path.Root("assign_correspondent"), "Missing correspondent",
				fmt.Sprintf("`assign_correspondent_from = %q` needs `assign_correspondent`.", mailCorrespondentFromCustom))
		case !isCustom && !correspondent.IsNull():
			diags.AddAttributeError(path.Root("assign_correspondent"), "Correspondent not used",
				fmt.Sprintf("`assign_correspondent` only has an effect with `assign_correspondent_from = %q`, not %q.",
					mailCorrespondentFromCustom, from.ValueString()))
		}
	}
	return diags
}

// validateMailAppleTag checks a tag action parameter the way
// paperless_mail/mail.py (TagMailAction) parses it: one that contains
// "apple:" must be "apple:<color>". It returns an error message or "".
func validateMailAppleTag(param string) string {
	if !strings.Contains(strings.ToLower(param), "apple:") {
		return ""
	}
	parts := strings.Split(param, ":")
	if len(parts) == 2 && slices.Contains(mailAppleTagColors, strings.ToLower(strings.TrimSpace(parts[1]))) {
		return ""
	}
	return fmt.Sprintf("An `action_parameter` with `apple:` sets an Apple Mail flag color and must be `apple:<color>` "+
		"with one of the colors %s, got %q.", workflowMarkdownList(mailAppleTagColors), param)
}
