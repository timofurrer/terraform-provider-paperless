data "paperless_user" "daily" {
  username = "daily-user"
}

resource "paperless_group" "family" {
  name        = "family"
  permissions = ["view_storagepath"]
}

# Stores e.g. taxes/2026/Tax return.pdf. Only used for documents it is
# assigned to by hand or by a workflow.
resource "paperless_storage_path" "taxes" {
  name        = "Taxes"
  path        = "taxes/{{ created_year }}/{{ title }}"
  owner       = data.paperless_user.daily.id
  view_groups = [paperless_group.family.id]
}

# Assigned automatically to documents that match the regular expression. A
# heredoc keeps templates with conditions readable: Paperless-ngx removes the
# line breaks and the spaces around them.
resource "paperless_storage_path" "invoices" {
  name               = "Invoices"
  match              = "invoice\\s+(no|number)"
  matching_algorithm = "regex"
  path               = <<-EOT
    invoices/
    {% if correspondent %}
      {{ correspondent }}/
    {% endif %}
    {{ created }} {{ title }}
  EOT
}
