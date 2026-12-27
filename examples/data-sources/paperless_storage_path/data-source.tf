data "paperless_storage_path" "taxes" {
  name = "Taxes"
}

# Store new documents with "tax" in their file name under this storage path.
resource "paperless_workflow" "taxes" {
  name = "Store tax documents"

  trigger {
    type            = "document_added"
    filter_filename = "*tax*"
  }

  action {
    type                = "assignment"
    assign_storage_path = data.paperless_storage_path.taxes.id
  }
}

# Storage path names are unique per owner: pick the storage path of one user
# when several users have one with the same name.
data "paperless_user" "daily" {
  username = "daily-user"
}

data "paperless_storage_path" "daily_taxes" {
  name  = "Taxes"
  owner = data.paperless_user.daily.id
}
