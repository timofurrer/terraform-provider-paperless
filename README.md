# Terraform / OpenTofu Provider for Paperless-ngx

Manage the configuration of a [Paperless-ngx](https://docs.paperless-ngx.com)
instance as code: users, groups, permissions, tags, workflows, mail rules and the
like, through the Paperless-ngx [REST API](https://docs.paperless-ngx.com/api/).
Documents themselves are not managed.

> **Status:** early development, no release yet. See [handover.md](handover.md)
> for the scope of the first release and the plan.

## Using the provider

```hcl
terraform {
  required_providers {
    paperless = {
      source = "timofurrer/paperless"
    }
  }
}

provider "paperless" {
  url   = "https://paperless.example.com"
  token = var.paperless_token # or PAPERLESS_URL / PAPERLESS_TOKEN
}
```

The token belongs to the user the provider acts as (Settings > My Profile > API
Auth Token). Managing users, groups and other users' objects needs a superuser.

The provider speaks API version 10 (Paperless-ngx 3.x).

## Developing

Tools are pinned in `mise.toml` (`mise install`).

```sh
make build test lint
make testenv-up                  # disposable Paperless-ngx on 127.0.0.1:8000
eval "$(testenv/token.sh)"       # sets PAPERLESS_URL and PAPERLESS_TOKEN
make testacc
make testenv-down
make generate                    # docs and copyright headers
```

The OpenAPI schema of the targeted Paperless-ngx version is in [openapi/](openapi/).
