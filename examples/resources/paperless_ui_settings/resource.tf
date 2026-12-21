# Paperless-ngx only lets a user change their own UI settings, so each user's
# settings need a provider configuration with that user's API token.
variable "jane_token" {
  type      = string
  sensitive = true
}

provider "paperless" {
  alias = "jane"
  token = var.jane_token
}

resource "paperless_ui_settings" "jane" {
  provider = paperless.jane
  username = "jane"

  settings = jsonencode({
    # Suggestions only when the suggestions button is clicked, not every time
    # an inbox document is opened (with AI enabled, each one is an LLM request).
    document_editing = { auto_suggest = false }
    # Ask before leaving a saved view with unsaved changes.
    saved_views = { warn_on_unsaved_change = true }
  })
}
