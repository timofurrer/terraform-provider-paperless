data "paperless_document_type" "invoice" {
  name = "Invoice"
}

# Document type names are unique per owner: pick the document type of one user
# when several users have one with the same name.
data "paperless_user" "daily" {
  username = "daily-user"
}

data "paperless_document_type" "daily_invoice" {
  name  = "Invoice"
  owner = data.paperless_user.daily.id
}

output "invoice_document_type_id" {
  value = data.paperless_document_type.daily_invoice.id
}
