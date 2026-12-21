data "paperless_tag" "inbox" {
  name = "Inbox"
}

# Tag names are unique per owner: pick the tag of one user when several users
# have a tag with the same name.
data "paperless_user" "daily" {
  username = "daily-user"
}

data "paperless_tag" "daily_inbox" {
  name  = "Inbox"
  owner = data.paperless_user.daily.id
}

output "inbox_tag_id" {
  value = data.paperless_tag.daily_inbox.id
}
