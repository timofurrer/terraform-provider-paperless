data "paperless_storage_paths" "all" {}

locals {
  # Storage paths managed by this configuration, e.g. resource "paperless_storage_path" "these" { for_each = ... }.
  managed_storage_path_names = toset([for d in paperless_storage_path.these : d.name])
}

# Warn on every plan when someone created a storage path outside of Terraform
# (e.g. in the web UI), so it gets added to the configuration.
check "all_storage_paths_managed" {
  assert {
    condition = length(setsubtract([for d in data.paperless_storage_paths.all.storage_paths : d.name], local.managed_storage_path_names)) == 0
    error_message = format("Storage paths not managed by Terraform: %s",
    join(", ", setsubtract([for d in data.paperless_storage_paths.all.storage_paths : d.name], local.managed_storage_path_names)))
  }
}
