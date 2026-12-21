# Paperless-ngx OpenAPI schema

`paperless-ngx-v3.6.2.json` is the OpenAPI 3.0.3 schema of the Paperless-ngx REST
API, version 3.6.2 (API version 10). It is the reference for the request and
response shapes the provider sends and reads.

- Paperless-ngx generates it from its code with
  [drf-spectacular](https://drf-spectacular.readthedocs.io/). Every instance
  serves it at `/api/schema/` and as a browsable UI at `/api/schema/view/`
  (both need a login).
- The prose docs only cover what the schema cannot express (permissions, bulk
  editing, versioning): https://docs.paperless-ngx.com/api/.
- The `info.version` inside the file (`6.0.0`) is not the Paperless-ngx or API
  version; ignore it.

## What the schema does not tell you

Verified against a 3.6.2 instance; details in [../handover.md](../handover.md#api-behaviour-verified-against-362).

- `?full_perms=true` adds a `permissions` object to responses; it is not in the
  schema.
- Integer choices (`matching_algorithm`, workflow trigger/action types, mail
  rule actions, ...) are described in the `*Enum` schemas' `description`.
- Server-side defaults (owner, color, matching algorithm) are not visible.

## Regenerating for a new Paperless-ngx version

1. Bump the image digest in `testenv/compose.yaml` and start it: `make testenv-up`.
2. Generate:

   ```sh
   docker compose -f testenv/compose.yaml exec paperless sh -c \
     'cd /usr/src/paperless/src && s6-setuidgid paperless python3 manage.py spectacular --format openapi-json' \
     | jq . > openapi/paperless-ngx-vX.Y.Z.json
   ```

3. Diff against the previous file and check the
   [API changelog](https://docs.paperless-ngx.com/api/#api-changelog) for a
   new API version.

The committed file was generated on an instance backed by PostgreSQL. The test
instance uses SQLite; schemas generated there differ only in the integer
`minimum`/`maximum` bounds (drf-spectacular takes them from the database
column types). Keep one backend per file to avoid noisy diffs.
