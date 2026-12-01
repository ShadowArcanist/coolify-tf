# Terraform Provider for Coolify

The official [Terraform](https://www.terraform.io) provider for [Coolify](https://coolify.io).
It manages Coolify resources through the [Coolify API](https://coolify.io/docs/api-reference/authorization).

Status: early development. Targets the Coolify API of v4.7.10 (see [`api/`](api/)).

## Requirements

- [Terraform](https://developer.hashicorp.com/terraform/downloads) >= 1.14 or [OpenTofu](https://opentofu.org/docs/intro/install/) >= 1.13
- [Go](https://go.dev/doc/install) >= 1.26 (only to build the provider)
- A Coolify instance with the API enabled and an API token

## Using the provider

```hcl
terraform {
  required_providers {
    coolify = {
      source = "coollabsio/coolify"
    }
  }
}

provider "coolify" {
  endpoint = "https://coolify.example.com/api/v1"
  # token: set the COOLIFY_TOKEN environment variable instead of writing it here.
}
```

| Setting    | Environment variable | Description                                                   |
|------------|----------------------|---------------------------------------------------------------|
| `endpoint` | `COOLIFY_ENDPOINT`   | Base URL of the Coolify API, including `/api/v1`.             |
| `token`    | `COOLIFY_TOKEN`      | API token (Keys & Tokens > API tokens in the Coolify UI).     |
| `allow_insecure` | `COOLIFY_ALLOW_INSECURE` | Allow an `http` endpoint on another machine (refused without it). |

See [`docs/`](docs/) for every resource.

## Developing the provider

```shell
make build     # go build ./...
make test      # unit tests and tests against the Coolify emulator (no instance needed)
make testacc   # acceptance tests against a real Coolify instance (see below)
make generate  # format examples and regenerate docs/
make lint      # golangci-lint, pinned in tools/golangci-lint
```

Acceptance tests create and delete real resources (names start with `tfacc-`). They need:

```shell
export COOLIFY_ENDPOINT=https://coolify.example.com/api/v1
export COOLIFY_TOKEN=...   # never commit this
make testacc
```

Rules for contributors (and AI agents) are in [AGENTS.md](AGENTS.md).
