## Unreleased

- Provider configuration: `url`, `token`, `max_retries` (or `PAPERLESS_URL`,
  `PAPERLESS_TOKEN`). Targets Paperless-ngx 3.6 (API version 10).
- New resources: `paperless_group`, `paperless_user` (write-only password),
  `paperless_tag` (owner and object permissions), `paperless_workflow`.
- New data sources: `paperless_group`, `paperless_user`, `paperless_tag`.
