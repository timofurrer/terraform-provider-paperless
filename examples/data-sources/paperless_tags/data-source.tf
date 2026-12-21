data "paperless_tags" "all" {}

locals {
  # Tags managed by this configuration, e.g. resource "paperless_tag" "these" { for_each = ... }.
  managed_tag_names = toset([for t in paperless_tag.these : t.name])
}

# Warn on every plan when someone created a tag outside of Terraform (e.g. in
# the web UI), so it gets added to the configuration.
check "all_tags_managed" {
  assert {
    condition = length(setsubtract([for t in data.paperless_tags.all.tags : t.name], local.managed_tag_names)) == 0
    error_message = format("Tags not managed by Terraform: %s",
    join(", ", setsubtract([for t in data.paperless_tags.all.tags : t.name], local.managed_tag_names)))
  }
}
