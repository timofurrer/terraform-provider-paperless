variable "partner_initial_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "paperless_user" "partner" {
  username   = "partner"
  email      = "partner@example.com"
  first_name = "Pat"
  groups     = [paperless_group.family.id]

  # Write-only: sent to Paperless-ngx, never stored in the state. Change the
  # version to send a new password.
  password_wo         = var.partner_initial_password
  password_wo_version = 1
}
