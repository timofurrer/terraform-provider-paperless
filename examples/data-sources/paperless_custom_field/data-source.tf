data "paperless_custom_field" "payment_status" {
  name = "Payment status"
}

locals {
  # IDs of the options of a select field by label.
  payment_status_ids = { for o in data.paperless_custom_field.payment_status.select_options : o.label => o.id }
}

# Documents that still have to be paid.
resource "paperless_saved_view" "unpaid" {
  name           = "Unpaid"
  display_mode   = "table"
  display_fields = ["title", "correspondent", "custom_field_${data.paperless_custom_field.payment_status.id}"]

  filter_rule {
    rule_type = "custom_fields_query"
    value     = jsonencode([data.paperless_custom_field.payment_status.id, "exact", local.payment_status_ids["Open"]])
  }
}
