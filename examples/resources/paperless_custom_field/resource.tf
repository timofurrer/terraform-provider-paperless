resource "paperless_custom_field" "due_date" {
  name      = "Due date"
  data_type = "date"
}

resource "paperless_custom_field" "amount" {
  name             = "Amount"
  data_type        = "monetary"
  default_currency = "EUR"
}

# Documents store the ID of an option. With IDs of your own, labels can be
# changed without touching the documents.
resource "paperless_custom_field" "payment_status" {
  name      = "Payment status"
  data_type = "select"
  select_options = [
    { id = "open", label = "Open" },
    { id = "paid", label = "Paid" },
  ]

  # Destroying a custom field deletes its values on all documents.
  lifecycle {
    prevent_destroy = true
  }
}

# Add the fields to every new invoice, as not paid yet.
resource "paperless_document_type" "invoice" {
  name = "Invoice"
}

resource "paperless_workflow" "invoice_fields" {
  name = "Add payment fields to invoices"

  trigger {
    type                     = "document_added"
    filter_has_document_type = paperless_document_type.invoice.id
  }

  action {
    type = "assignment"
    assign_custom_fields = [
      paperless_custom_field.due_date.id,
      paperless_custom_field.amount.id,
      paperless_custom_field.payment_status.id,
    ]
    assign_custom_fields_values = {
      (paperless_custom_field.payment_status.id) = "open"
    }
  }
}
