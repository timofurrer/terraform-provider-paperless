data "paperless_custom_fields" "all" {}

# IDs by name, e.g. to import custom fields that were created in the web UI.
output "custom_field_ids" {
  value = { for f in data.paperless_custom_fields.all.custom_fields : f.name => f.id }
}
