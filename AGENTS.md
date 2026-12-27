# terraform-provider-paperless

Terraform / OpenTofu provider for the configuration of a
[Paperless-ngx](https://docs.paperless-ngx.com) instance: users, groups,
permissions, tags, workflows, mail rules and the like. It does not manage
documents.

If a `handover.md` exists in the repository root, read it first: the author's
local working notes (scope of the next release, next steps). It is git-ignored.

The code and the acceptance tests are the documentation of how the
Paperless-ngx API behaves (permissions, defaults, quirks): the tests run
against a real instance and catch when it changes. Explain a quirk in a code
comment where it is handled; don't duplicate it in Markdown.

## Key Conventions

- **Go version**: from `mise.toml` (`go` directive in `go.mod` stays at the minimum).
- **Module path**: `github.com/timofurrer/terraform-provider-paperless`
- **Provider address**: `registry.terraform.io/timofurrer/paperless`, type name `paperless`.
- **Resource names**: `paperless_<object>` after the API endpoint, singular:
  `paperless_tag`, `paperless_document_type`, `paperless_mail_rule`, `paperless_workflow`.
- **API version**: pinned in `internal/api` (`api.APIVersion`, sent as
  `Accept: application/json; version=10`). The OpenAPI schema of the targeted
  Paperless-ngx version is in [openapi/](openapi/).
- **IDs**: Paperless-ngx objects have numeric IDs and reference each other by ID.
  Expose `id` as a number so it can be used directly in other resources
  (`groups = [paperless_group.family.id]`). Import accepts the ID; data sources
  look objects up by name.
- **Enums**: integers in the API, lower-case strings in HCL
  (`matching_algorithm = "auto"`, trigger `type = "document_added"`). Map them in
  one place per enum and validate with `stringvalidator.OneOf`.
- **Permissions**: one shared implementation for `owner` and
  `view_*`/`change_*` users and groups (`internal/provider/permissions.go`).
- **Secrets** (user and mail account passwords): never read back (the API masks
  them). Mark them `Sensitive`; prefer write-only attributes.
- **Tests**: acceptance tests run against a real, disposable Paperless-ngx from
  `testenv/` (no in-memory fake). Never point tests at an instance with real data.
- **Public repository**: no private hostnames, user names, e-mail addresses or
  document data in code, tests, examples, docs or commit messages.

## Paperless-ngx upstream docs

- REST API: https://docs.paperless-ngx.com/api/ (schema: [openapi/](openapi/))
- Permissions: https://docs.paperless-ngx.com/usage/#permissions
- Workflows: https://docs.paperless-ngx.com/usage/#workflows
- Mail rules: https://docs.paperless-ngx.com/usage/#incoming-mail
- Configuration (instance settings, not managed here): https://docs.paperless-ngx.com/configuration/
- Source (serializers define the API behaviour): https://github.com/paperless-ngx/paperless-ngx,
  `src/documents/serialisers.py`, `src/paperless_mail/serialisers.py`, `src/paperless/serialisers.py`

## Terraform Provider docs

- Support the latest Terraform (1.14) and OpenTofu (1.13) versions.
- Resources: https://developer.hashicorp.com/terraform/plugin/framework/resources
- Data sources: https://developer.hashicorp.com/terraform/plugin/framework/data-sources
- Write-only arguments: https://developer.hashicorp.com/terraform/plugin/framework/resources/write-only-arguments
- Import: https://developer.hashicorp.com/terraform/plugin/framework/resources/import
- List Resources: https://developer.hashicorp.com/terraform/plugin/framework/list-resources
- Acceptance tests: https://developer.hashicorp.com/terraform/plugin/testing/acceptance-tests

## Make Targets

- `make fmt` — format code
- `make lint` — run linters
- `make test` — unit tests
- `make generate` — generate docs and copyright headers
- `make testenv-up` / `make testenv-down` — disposable Paperless-ngx on `127.0.0.1:8000`
- `make testacc` — acceptance tests with Terraform; first `eval "$(testenv/token.sh)"` to set
  `PAPERLESS_URL` and `PAPERLESS_TOKEN`
- `make testacc-tofu` — the same with OpenTofu
- `RUN=<regexp>` limits both to matching tests, e.g. `make testacc RUN=TestAccTag`

`make testenv-up` uses `docker compose`, or `podman-compose` when Docker is not
installed. Podman needs bridge networking; if it fails with `netavark: create
bridge: Netlink error: Operation not supported`, the running kernel has no
matching modules (reboot after a kernel update). `testenv/pod.sh up [name]
[port]` runs the same instance as a Podman pod without bridge networking, and
several side by side on different ports (`PAPERLESS_TESTENV_PORT=<port>
testenv/token.sh`).

Tools come from `mise.toml`: run commands through `mise exec --` (e.g.
`mise exec -- golangci-lint run`) when the shell does not activate mise.

## Adding a resource

- API types and helpers in `internal/api/<object>.go`; read objects with an owner
  through `api.FullPerms()`.
- Resource in `internal/provider/<object>_resource.go`, data source in
  `<object>_data_source.go`, both registered in `provider.go`.
- Objects with an owner embed `ownerPermissionsModel` and merge
  `ownerPermissionsResourceAttributes` / `ownerPermissionsDataSourceAttributes`
  (`permissions.go`). Enums use `newIntEnum` (`enums.go`).
- Resources embed `identifiedByID` (`identity.go`: identity and import) and have a
  list resource in `list_resources.go`; add a case to `TestAccListResources`.
- Acceptance tests use the helpers in `acctest_test.go` (unique names, destroy
  check). Cover create, update in place, import, deletion outside Terraform, and
  drift; the plan must be empty after every apply.
- Examples in `examples/resources/<type>/` (`resource.tf`, `import.sh`,
  `import-by-string-id.tf`), `examples/data-sources/<type>/data-source.tf` and
  `examples/list-resources/<type>/list-resource.tfquery.hcl`, then `make generate`.

## Project Structure

```
internal/api/       — REST API client (auth, versioning, pagination, errors)
internal/provider/  — Terraform resources and data sources
openapi/            — OpenAPI schema of the targeted Paperless-ngx version
testenv/            — disposable Paperless-ngx for acceptance tests
examples/           — examples used in the generated docs
docs/               — generated by `make generate`, do not edit
```
