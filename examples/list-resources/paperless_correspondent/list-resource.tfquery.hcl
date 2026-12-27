# In a file such as existing.tfquery.hcl, then run:
#   terraform query -generate-config-out=generated.tf
list "paperless_correspondent" "all" {
  provider = paperless

  # Terraform returns at most 100 results by default.
  limit = 1000
}
