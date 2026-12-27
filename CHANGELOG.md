## Unreleased

- New resource `paperless_custom_field`: all data types, with the options of
  select fields and the default currency of monetary fields. Select options keep
  their IDs when others are added, removed or reordered, so documents keep their
  values.
- New resource `paperless_storage_path`: path template, matching, owner and
  object permissions, like `paperless_document_type`. Placeholders in the old
  syntax (`{title}`) are rejected, because Paperless-ngx rewrites them.
- New resource `paperless_ocr_template`: zones to read from documents with the
  same layout into custom fields, the title, archive serial number or created
  date, with matching, owner and object permissions.
- New data sources: `paperless_custom_field`, `paperless_custom_fields`,
  `paperless_storage_path`, `paperless_storage_paths`, `paperless_mail_rule`,
  `paperless_mail_rules`, `paperless_workflows` (without their
  triggers and actions).
- New list resources for every resource except the settings
  (`paperless_config`, `paperless_ui_settings`): `terraform query` finds
  existing objects and generates `import` blocks and configuration for them
  (Terraform 1.14 or later). These resources can now also be imported by
  `identity`.
- `paperless_workflow`: new attribute `assign_custom_fields_values` to give the
  assigned custom fields a value. Values are checked against the type of the
  field, because Paperless-ngx fails to consume documents if they do not fit.
  Values set in the web UI, which the provider used to drop when it updated a
  workflow, now show up in the plan.

## 0.4.0

- New resource `paperless_ui_settings`: settings of the web UI for one user
  (for example whether suggestions are requested automatically for inbox
  documents). Manages only the settings it declares; needs a provider
  configuration with that user's API token.

## 0.3.0

- New resources:
  - `paperless_correspondent`, `paperless_document_type` (owner and object
    permissions, like `paperless_tag`).
  - `paperless_mail_account` (IMAP, write-only password) and
    `paperless_mail_rule`.
  - `paperless_saved_view` (filter rules, owner and object permissions).
  - `paperless_config`: the instance settings Paperless-ngx keeps in its
    database (the web UI's Configuration page), with write-only API keys.
- New data sources: `paperless_correspondent`, `paperless_correspondents`,
  `paperless_document_type`, `paperless_document_types`,
  `paperless_mail_account`.

## 0.2.0

- New data source `paperless_tags`: all tags, e.g. to find IDs to import or to
  warn in a `check` block about tags created outside of Terraform.

## 0.1.0

- Provider configuration: `url`, `token`, `max_retries` (or `PAPERLESS_URL`,
  `PAPERLESS_TOKEN`). Targets Paperless-ngx 3.6 (API version 10).
- New resources: `paperless_group`, `paperless_user` (write-only password),
  `paperless_tag` (owner and object permissions), `paperless_workflow`.
- New data sources: `paperless_group`, `paperless_user`, `paperless_tag`.
