# Terraform Provider for Coolify

The official [Terraform](https://www.terraform.io) provider for [Coolify](https://coolify.io).
It manages Coolify resources through the [Coolify API](https://coolify.io/docs/api-reference/authorization).

Status: in testing, not published yet. Supports Coolify v4.5.1 and newer (tested with v4.5, v4.6
and v4.7; the API spec of the newest is in [`api/`](api/)). Items that need a newer Coolify than
the instance runs fail at plan time.

## Requirements

- Coolify v4.5.1 or newer, with the API enabled (**Settings > Advanced > API Access**).
- Terraform 1.14 or newer, or OpenTofu 1.13 or newer. OpenTofu has no `action` blocks, so it
  cannot use the actions (deploy, start, stop).

## Use the provider

```terraform
terraform {
  required_providers {
    coolify = {
      source  = "coollabsio/coolify"
      version = "~> 0.1.0"
    }
  }
}

provider "coolify" {
  endpoint = "https://coolify.example.com/api/v1" # the token comes from COOLIFY_TOKEN
}
```

Start with the [Getting started](docs/guides/getting-started.md) guide: API token, first
application, deploy.

## Documentation

| Where | What |
|---|---|
| [coolify.io/docs/terraform](https://coolify.io/docs/terraform/what-is-the-terraform-provider) | The Terraform documentation for Coolify users. |
| [`docs/`](docs/) | The generated reference and guides, as the Terraform Registry shows them (do not edit by hand). |
| [`docs-src/public/`](docs-src/README.md) | The sources of the guides. |
| [`docs-src/internal/`](docs-src/internal/README.md) | Team docs: how to build and test, what the tests prove, how to release, what is still open. |
| [`AGENTS.md`](AGENTS.md) and `internal/<package>/AGENTS.md` | Rules, tests and the Coolify API facts, for the team and its agents. |

## Report a bug

Use the [bug report form](../../issues/new/choose) of this repository. Report a vulnerability privately: see [SECURITY.md](SECURITY.md).

## Contributing

External contributions are disabled. See [CONTRIBUTING.md](CONTRIBUTING.md).

