data "paperless_workflows" "all" {}

locals {
  # Workflows managed by this configuration, e.g. resource "paperless_workflow" "these" { for_each = ... }.
  managed_workflow_names = toset([for w in paperless_workflow.these : w.name])
}

# Warn on every plan when someone created a workflow outside of Terraform
# (e.g. in the web UI), so it gets added to the configuration.
check "all_workflows_managed" {
  assert {
    condition = length(setsubtract([for w in data.paperless_workflows.all.workflows : w.name], local.managed_workflow_names)) == 0
    error_message = format("Workflows not managed by Terraform: %s",
    join(", ", setsubtract([for w in data.paperless_workflows.all.workflows : w.name], local.managed_workflow_names)))
  }
}
