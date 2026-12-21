variable "scans_mail_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

data "paperless_user" "daily" {
  username = "daily-user"
}

# The mailbox the scanner sends its PDFs to, owned by the daily user.
resource "paperless_mail_account" "scans" {
  name          = "Scans"
  imap_server   = "imap.example.com"
  imap_port     = 993
  imap_security = "ssl"
  username      = "scans@example.com"
  owner         = data.paperless_user.daily.id

  # Write-only: sent to Paperless-ngx, never stored in the state. Change the
  # version to send a new password.
  password_wo         = var.scans_mail_password
  password_wo_version = 1
}
