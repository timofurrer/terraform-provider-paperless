data "paperless_correspondents" "all" {}

locals {
  # Correspondents managed by this configuration, e.g. resource "paperless_correspondent" "these" { for_each = ... }.
  managed_correspondent_names = toset([for c in paperless_correspondent.these : c.name])
}

# Warn on every plan when someone created a correspondent outside of Terraform
# (e.g. in the web UI), so it gets added to the configuration.
check "all_correspondents_managed" {
  assert {
    condition = length(setsubtract([for c in data.paperless_correspondents.all.correspondents : c.name], local.managed_correspondent_names)) == 0
    error_message = format("Correspondents not managed by Terraform: %s",
    join(", ", setsubtract([for c in data.paperless_correspondents.all.correspondents : c.name], local.managed_correspondent_names)))
  }
}
