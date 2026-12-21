# A Gmail account set up in the web UI (OAuth sign-in), referenced by name.
data "paperless_mail_account" "gmail" {
  name = "Gmail"
}

resource "paperless_mail_rule" "gmail_receipts" {
  name             = "Receipts"
  account          = data.paperless_mail_account.gmail.id
  filter_subject   = "receipt"
  action           = "tag"
  action_parameter = "paperless"
}
