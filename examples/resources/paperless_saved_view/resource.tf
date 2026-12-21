data "paperless_user" "daily" {
  username = "daily-user"
}

resource "paperless_group" "family" {
  name        = "family"
  permissions = ["view_document", "view_tag", "view_savedview"]
}

resource "paperless_tag" "taxes" {
  name  = "Taxes"
  owner = data.paperless_user.daily.id
}

# Documents with the tag, newest first. Owned by the daily user and shared
# with the family: its members can open the view and edit it.
resource "paperless_saved_view" "taxes" {
  name           = "Taxes"
  icon           = "receipt"
  sort_field     = "created"
  sort_reverse   = true
  display_mode   = "smallCards"
  display_fields = ["title", "created", "tag", "correspondent", "documenttype"]
  owner          = data.paperless_user.daily.id
  change_groups  = [paperless_group.family.id]

  filter_rule {
    rule_type = "has_tags_all"
    value     = paperless_tag.taxes.id
  }
}

# A tax year: documents with the tag created in 2025, oldest first, as a
# table. The family may open it, but not change it.
resource "paperless_saved_view" "tax_year_2025" {
  name         = "Taxes 2025"
  icon         = "calculator"
  sort_field   = "created"
  display_mode = "table"
  page_size    = 100
  owner        = data.paperless_user.daily.id
  view_groups  = [paperless_group.family.id]

  filter_rule {
    rule_type = "has_tags_all"
    value     = paperless_tag.taxes.id
  }
  filter_rule {
    rule_type = "created_from"
    value     = "2025-01-01"
  }
  filter_rule {
    rule_type = "created_to"
    value     = "2025-12-31"
  }
}

# New documents still waiting for a correspondent: in the inbox and
# without a correspondent (no value).
resource "paperless_saved_view" "to_do" {
  name  = "To do"
  icon  = "inbox"
  owner = data.paperless_user.daily.id

  filter_rule {
    rule_type = "is_in_inbox"
    value     = "true"
  }
  filter_rule {
    rule_type = "correspondent"
  }
}
