data "paperless_mail_rule" "scans" {
  name = "Scanner"
}

# Tag the documents fetched by a mail rule that is managed in the web UI.
resource "paperless_workflow" "scans" {
  name = "Scanned documents"

  trigger {
    type            = "consumption_started"
    sources         = ["mail_fetch"]
    filter_mailrule = data.paperless_mail_rule.scans.id
  }

  action {
    type        = "assignment"
    assign_tags = [paperless_tag.scan.id]
  }
}

# Mail rule names are unique per owner: pick the mail rule of one user when
# several users have one with the same name.
data "paperless_user" "daily" {
  username = "daily-user"
}

data "paperless_mail_rule" "daily_scans" {
  name  = "Scanner"
  owner = data.paperless_user.daily.id
}
