data "paperless_user" "daily" {
  username = "daily-user"
}

resource "paperless_group" "family" {
  name        = "family"
  permissions = ["view_documenttype", "add_documenttype", "change_documenttype"]
}

# Assigned automatically to documents that match the regular expression. Owned
# by the daily user and changeable by the family.
resource "paperless_document_type" "invoice" {
  name               = "Invoice"
  match              = "invoice\\s+(no|number)"
  matching_algorithm = "regex"
  owner              = data.paperless_user.daily.id
  change_groups      = [paperless_group.family.id]
}

# Never assigned by matching.
resource "paperless_document_type" "contract" {
  name  = "Contract"
  owner = data.paperless_user.daily.id
}
