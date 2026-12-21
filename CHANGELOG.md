## 0.2.0

- New data source `paperless_tags`: all tags, e.g. to find IDs to import or to
  warn in a `check` block about tags created outside of Terraform.

## 0.1.0

- Provider configuration: `url`, `token`, `max_retries` (or `PAPERLESS_URL`,
  `PAPERLESS_TOKEN`). Targets Paperless-ngx 3.6 (API version 10).
- New resources: `paperless_group`, `paperless_user` (write-only password),
  `paperless_tag` (owner and object permissions), `paperless_workflow`.
- New data sources: `paperless_group`, `paperless_user`, `paperless_tag`.
