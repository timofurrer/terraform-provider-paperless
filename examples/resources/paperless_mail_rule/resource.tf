# Consume the attachments of every mail the scanner sends, tag them and
# delete the mail afterwards.
resource "paperless_mail_rule" "scans" {
  name                   = "Scanner"
  account                = paperless_mail_account.scans.id
  folder                 = "INBOX"
  maximum_age            = 7
  action                 = "delete"
  assign_title_from      = "subject"
  assign_tags            = [paperless_tag.inbox.id]
  assign_owner_from_rule = true
  order                  = 1
  owner                  = data.paperless_user.daily.id
}

# Invoices from one sender: only PDF attachments, the sender as
# correspondent, and the mail moved to another folder once processed.
resource "paperless_mail_rule" "invoices" {
  name                               = "Invoices"
  account                            = paperless_mail_account.personal.id
  folder                             = "INBOX"
  filter_from                        = "billing@example.com"
  filter_attachment_filename_include = "*.pdf"
  action                             = "move"
  action_parameter                   = "INBOX.Invoices"
  assign_title_from                  = "attachment_filename"
  assign_correspondent_from          = "name"
  assign_tags                        = [paperless_tag.invoice.id]
  order                              = 10
}

# Newsletters as a whole: the mail itself becomes a PDF document. Processed
# mails are marked as read (the default action), so unread ones are picked up.
resource "paperless_mail_rule" "newsletters" {
  name              = "Newsletters"
  account           = paperless_mail_account.personal.id
  folder            = "INBOX.Newsletters"
  consumption_scope = "eml_only"
  pdf_layout        = "html_only"
  order             = 20
  stop_processing   = true
}
