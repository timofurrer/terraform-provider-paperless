data "paperless_mail_rules" "all" {}

locals {
  # Mail rules managed by this configuration, e.g. resource "paperless_mail_rule" "these" { for_each = ... }.
  managed_mail_rule_names = toset([for r in paperless_mail_rule.these : r.name])
}

# Warn on every plan when someone created a mail rule outside of Terraform
# (e.g. in the web UI), so it gets added to the configuration.
check "all_mail_rules_managed" {
  assert {
    condition = length(setsubtract([for r in data.paperless_mail_rules.all.mail_rules : r.name], local.managed_mail_rule_names)) == 0
    error_message = format("Mail rules not managed by Terraform: %s",
    join(", ", setsubtract([for r in data.paperless_mail_rules.all.mail_rules : r.name], local.managed_mail_rule_names)))
  }
}
