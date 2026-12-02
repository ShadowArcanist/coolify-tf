# Docs sources

`docs/` at the root holds the generated reference that the Terraform Registry reads (its layout is
fixed). This folder holds the hand-written sources:

| Folder | For |
|---|---|
| [`public/`](public/) | Users: the guides. They become `docs/guides/` and the Coolify docs. Keep this folder to templates only: the docs tool copies every file in it to `docs/`. |
| [`internal/`](internal/README.md) | The Coolify team: development, testing, releasing, Coolify versions, open items. |

## `public/`: pages for users (source)

The hand-written pages for users. `go generate ./...` (tfplugindocs, `--website-source-dir
docs-src/public`) renders `public/guides/*.md.tmpl` into `docs/guides/`, next to the reference pages that
it makes from the schema and `examples/`. The Terraform Registry shows `docs/`; the Terraform
section of the Coolify docs is generated from it too.

Do not edit `docs/` by hand: change the schema descriptions, `examples/` or the templates here,
then run `go generate ./...`.

Rules for these pages: ASD-STE100 Simplified Technical English, short sentences, examples that
work as they are, no internal details (tests, CI, releases: those go in `internal/`).

| Guide | For |
|---|---|
| [`public/guides/getting-started.md.tmpl`](public/guides/getting-started.md.tmpl) | The token, the provider block, a first application with a domain and a deploy. |
| [`public/guides/troubleshooting.md.tmpl`](public/guides/troubleshooting.md.tmpl) | Coolify versions, token permissions, debug log, HTTPS, common errors. |
| [`public/guides/migrate-from-community-providers.md.tmpl`](public/guides/migrate-from-community-providers.md.tmpl) | `moved {}` from `coolify-terraform/coolify` and `sierrajc/coolify`. |
