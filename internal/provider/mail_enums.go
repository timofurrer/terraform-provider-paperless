// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

// Enums of paperless_mail_account and paperless_mail_rule, from the *Enum
// descriptions in the OpenAPI schema and paperless_mail/models.py of
// Paperless-ngx. The names follow the choice names in models.py.

// mailIMAPSecurityEnum is ImapSecurityEnum.
var mailIMAPSecurityEnum = newIntEnum("IMAP security",
	enumValue{"none", 1},
	enumValue{"ssl", 2},
	enumValue{"starttls", 3},
)

// mailAccountTypeEnum is AccountTypeEnum. Only the data source exposes it;
// the resource manages IMAP accounts only.
var mailAccountTypeEnum = newIntEnum("mail account type",
	enumValue{"imap", 1},
	enumValue{"gmail_oauth", 2},
	enumValue{"outlook_oauth", 3},
)

const (
	mailActionDelete   = "delete"
	mailActionMove     = "move"
	mailActionMarkRead = "mark_read"
	mailActionFlag     = "flag"
	mailActionTag      = "tag"
)

// mailRuleActionEnum is MailRuleActionEnum: what happens to a processed mail.
var mailRuleActionEnum = newIntEnum("mail rule action",
	enumValue{mailActionDelete, 1},
	enumValue{mailActionMove, 2},
	enumValue{mailActionMarkRead, 3},
	enumValue{mailActionFlag, 4},
	enumValue{mailActionTag, 5},
)

// mailAssignTitleFromEnum is AssignTitleFromEnum.
var mailAssignTitleFromEnum = newIntEnum("title source",
	enumValue{"subject", 1},
	enumValue{"attachment_filename", 2},
	enumValue{"none", 3},
)

const mailCorrespondentFromCustom = "custom"

// mailAssignCorrespondentFromEnum is AssignCorrespondentFromEnum.
var mailAssignCorrespondentFromEnum = newIntEnum("correspondent source",
	enumValue{"nothing", 1},
	enumValue{"email", 2},
	enumValue{"name", 3},
	enumValue{mailCorrespondentFromCustom, 4},
)

// mailAttachmentTypeEnum is AttachmentTypeEnum.
var mailAttachmentTypeEnum = newIntEnum("attachment type",
	enumValue{"attachments_only", 1},
	enumValue{"everything", 2},
)

// mailConsumptionScopeEnum is ConsumptionScopeEnum.
var mailConsumptionScopeEnum = newIntEnum("consumption scope",
	enumValue{"attachments_only", 1},
	enumValue{"eml_only", 2},
	enumValue{"everything", 3},
)

// mailPdfLayoutEnum is PdfLayoutEnum.
var mailPdfLayoutEnum = newIntEnum("PDF layout",
	enumValue{"system_default", 0},
	enumValue{"text_html", 1},
	enumValue{"html_text", 2},
	enumValue{"html_only", 3},
	enumValue{"text_only", 4},
)

// mailAppleTagColors are the colors of the Apple Mail tag action parameter
// "apple:<color>" (APPLE_MAIL_TAG_COLORS in paperless_mail/mail.py).
var mailAppleTagColors = []string{"red", "orange", "yellow", "blue", "green", "violet", "grey"}
