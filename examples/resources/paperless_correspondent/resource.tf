data "paperless_user" "daily" {
  username = "daily-user"
}

resource "paperless_group" "family" {
  name        = "family"
  permissions = ["view_correspondent", "add_correspondent", "change_correspondent"]
}

# Assigned automatically to documents that contain the phrase. Owned by the
# daily user and visible to the family, so members of the family group also see
# the correspondent on documents shared with them.
resource "paperless_correspondent" "tax_office" {
  name               = "Tax office"
  match              = "Tax Office"
  matching_algorithm = "exact"
  is_insensitive     = true
  owner              = data.paperless_user.daily.id
  view_groups        = [paperless_group.family.id]
}

# Never assigned by matching: set by hand or by a workflow.
resource "paperless_correspondent" "bank" {
  name  = "Bank"
  owner = data.paperless_user.daily.id
}
