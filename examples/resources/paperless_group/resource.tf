resource "paperless_group" "family" {
  name = "family"
  permissions = [
    "view_document", "add_document", "change_document", "delete_document",
    "view_tag", "add_tag", "change_tag",
  ]
}
