data "paperless_document_types" "all" {}

locals {
  # Document types managed by this configuration, e.g. resource "paperless_document_type" "these" { for_each = ... }.
  managed_document_type_names = toset([for d in paperless_document_type.these : d.name])
}

# Warn on every plan when someone created a document type outside of Terraform
# (e.g. in the web UI), so it gets added to the configuration.
check "all_document_types_managed" {
  assert {
    condition = length(setsubtract([for d in data.paperless_document_types.all.document_types : d.name], local.managed_document_type_names)) == 0
    error_message = format("Document types not managed by Terraform: %s",
    join(", ", setsubtract([for d in data.paperless_document_types.all.document_types : d.name], local.managed_document_type_names)))
  }
}
