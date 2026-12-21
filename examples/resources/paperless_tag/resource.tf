data "paperless_user" "daily" {
  username = "daily-user"
}

resource "paperless_group" "family" {
  name        = "family"
  permissions = ["view_tag", "add_tag", "change_tag"]
}

# Inbox tag: added to every new document, owned by the daily user and
# changeable by the family. Never assigned by matching.
resource "paperless_tag" "inbox" {
  name               = "Inbox"
  color              = "#1f78b4"
  is_inbox_tag       = true
  matching_algorithm = "none"
  owner              = data.paperless_user.daily.id
  change_groups      = [paperless_group.family.id]
}

# Assigned automatically to documents that contain one of the words.
resource "paperless_tag" "insurance" {
  name               = "Insurance"
  match              = "insurance policy premium"
  matching_algorithm = "any"
  owner              = data.paperless_user.daily.id
  view_groups        = [paperless_group.family.id]
}

# Nested below the insurance tag.
resource "paperless_tag" "car_insurance" {
  name   = "Car insurance"
  parent = paperless_tag.insurance.id
  owner  = data.paperless_user.daily.id
}
