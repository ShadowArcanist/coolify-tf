# Terraform Provider for Coolify

The official [Terraform](https://www.terraform.io) provider for [Coolify](https://coolify.io).
It manages Coolify resources through the [Coolify API](https://coolify.io/docs/api-reference/authorization).

Status: in testing, not published yet. Supports Coolify v4.5.1 to v4.7.10 (the API spec of the newest is in
[`api/`](api/)); items that need a newer Coolify than the instance runs fail at plan time.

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

