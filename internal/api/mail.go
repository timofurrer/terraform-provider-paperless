// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

// MailAccountsPath is the collection path of mail accounts.
const MailAccountsPath = "/mail_accounts/"

// MailRulesPath is the collection path of mail rules.
const MailRulesPath = "/mail_rules/"

// MailAccountTypeIMAP is the account_type of accounts that log in with a
// username and password (or token). The other types (2: Gmail OAuth,
// 3: Outlook OAuth) are created by the OAuth sign-in in the web UI, which also
// stores a refresh token that the API neither returns nor accepts.
const MailAccountTypeIMAP = 1

// MailAccount is a mail account as returned by /api/mail_accounts/ (read with
// ?full_perms=true for the permissions). Mail accounts are owned objects with
// object permissions, like tags.
//
// The API returns the password masked ("**********"), so it is not decoded.
// user_can_change is not decoded either.
type MailAccount struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	IMAPServer string `json:"imap_server"`
	// IMAPPort is required by the API but nullable in the database (accounts
	// created in the Django admin can lack it).
	IMAPPort     *int64 `json:"imap_port"`
	IMAPSecurity int64  `json:"imap_security"`
	Username     string `json:"username"`
	CharacterSet string `json:"character_set"`
	IsToken      bool   `json:"is_token"`
	AccountType  int64  `json:"account_type"`
	// Expiration is when the OAuth access token in the password expires
	// (refreshed by Paperless-ngx with the stored refresh token). Only set
	// for OAuth accounts.
	Expiration *string `json:"expiration"`
	Ownership
}

// MailAccountRequest is the body to create (POST) or update (PATCH) a mail
// account.
//
// Password is omitted when empty, and a PATCH without it keeps the stored
// password. The server also ignores an empty password or one made only of
// "*" on update (it takes it for the mask it returns), but rejects an empty
// one on create. account_type and expiration are never sent: the server
// default for new accounts is IMAP, and OAuth accounts keep theirs.
type MailAccountRequest struct {
	Name         string `json:"name"`
	IMAPServer   string `json:"imap_server"`
	IMAPPort     int64  `json:"imap_port"`
	IMAPSecurity int64  `json:"imap_security"`
	Username     string `json:"username"`
	Password     string `json:"password,omitempty"`
	CharacterSet string `json:"character_set"`
	IsToken      bool   `json:"is_token"`
	OwnershipRequest
}

// MailRule is a mail rule as returned by /api/mail_rules/ (read with
// ?full_perms=true for the permissions).
//
// The filters and action_parameter are nullable strings that also accept "";
// Paperless-ngx treats null and "" alike ("not set"). action_parameter is ""
// when it was not sent on create.
type MailRule struct {
	ID                              int64   `json:"id"`
	Name                            string  `json:"name"`
	Account                         int64   `json:"account"`
	Enabled                         bool    `json:"enabled"`
	Folder                          string  `json:"folder"`
	FilterFrom                      *string `json:"filter_from"`
	FilterTo                        *string `json:"filter_to"`
	FilterSubject                   *string `json:"filter_subject"`
	FilterBody                      *string `json:"filter_body"`
	FilterAttachmentFilenameInclude *string `json:"filter_attachment_filename_include"`
	FilterAttachmentFilenameExclude *string `json:"filter_attachment_filename_exclude"`
	MaximumAge                      int64   `json:"maximum_age"`
	Action                          int64   `json:"action"`
	ActionParameter                 *string `json:"action_parameter"`
	AssignTitleFrom                 int64   `json:"assign_title_from"`
	AssignTags                      []int64 `json:"assign_tags"`
	AssignCorrespondentFrom         int64   `json:"assign_correspondent_from"`
	AssignCorrespondent             *int64  `json:"assign_correspondent"`
	AssignDocumentType              *int64  `json:"assign_document_type"`
	AssignOwnerFromRule             bool    `json:"assign_owner_from_rule"`
	Order                           int64   `json:"order"`
	AttachmentType                  int64   `json:"attachment_type"`
	ConsumptionScope                int64   `json:"consumption_scope"`
	PdfLayout                       int64   `json:"pdf_layout"`
	StopProcessing                  bool    `json:"stop_processing"`
	Ownership
}

// MailRuleRequest is the body to create (POST) or update (PATCH) a mail
// rule. Every field is sent: nil pointers as null, so removing a filter or an
// assignment clears it, and assign_tags as a (possibly empty) list.
type MailRuleRequest struct {
	Name                            string  `json:"name"`
	Account                         int64   `json:"account"`
	Enabled                         bool    `json:"enabled"`
	Folder                          string  `json:"folder"`
	FilterFrom                      *string `json:"filter_from"`
	FilterTo                        *string `json:"filter_to"`
	FilterSubject                   *string `json:"filter_subject"`
	FilterBody                      *string `json:"filter_body"`
	FilterAttachmentFilenameInclude *string `json:"filter_attachment_filename_include"`
	FilterAttachmentFilenameExclude *string `json:"filter_attachment_filename_exclude"`
	MaximumAge                      int64   `json:"maximum_age"`
	Action                          int64   `json:"action"`
	ActionParameter                 *string `json:"action_parameter"`
	AssignTitleFrom                 int64   `json:"assign_title_from"`
	AssignTags                      []int64 `json:"assign_tags"`
	AssignCorrespondentFrom         int64   `json:"assign_correspondent_from"`
	AssignCorrespondent             *int64  `json:"assign_correspondent"`
	AssignDocumentType              *int64  `json:"assign_document_type"`
	AssignOwnerFromRule             bool    `json:"assign_owner_from_rule"`
	Order                           int64   `json:"order"`
	AttachmentType                  int64   `json:"attachment_type"`
	ConsumptionScope                int64   `json:"consumption_scope"`
	PdfLayout                       int64   `json:"pdf_layout"`
	StopProcessing                  bool    `json:"stop_processing"`
	OwnershipRequest
}
