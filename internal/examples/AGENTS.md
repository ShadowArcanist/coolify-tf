# Examples test: facts for agents

`internal/examples` has only tests. They prove that the files in [`examples/`](../../examples)
(which `go generate` copies into `docs/`) work with the provider.

- `TestAccExamples` (real Coolify, CI group `rest`) and `TestExamples` (emulator) run every
  `resources/*/resource.tf`, `data-sources/*/data-source.tf` and `actions/*/action.tf`. The default
  is a plan (`PlanOnly`); a `terraform_data` marker makes every plan non-empty. The table
  `examples` sets per file: `apply` (apply and destroy; only cheap objects that need no deploy
  permission and change nothing outside themselves), `before` (fixtures applied before the plan,
  so data sources read real objects), `minimum` (Coolify version, `acctest.SkipBelow`), `skip`
  (why it cannot run against a real Coolify) and `emulator` (objects that the API cannot create).
- An example refers to objects that it does not declare (`coolify_project.example`,
  `coolify_application.web`): `fixtures` has them by address. A reference without a fixture
  fails the test. A variable that an example uses but does not declare becomes a sensitive string
  variable. Variable values come from `variableValues` as `TF_VAR_<name>`; a variable without a
  value fails the test.
- Names that an example looks up are the example's names (`web`, `main-db`, `shop`, `backups`,
  `deploy-key`, ...), not `tfacc-` names: a leftover of a failed destroy needs a manual delete.
- Examples with an `action` block skip on OpenTofu (`tfversion.SkipBelow(1.14.0)`).
- `provider/provider.tf` does not run: it points the provider at `coolify.example.com`.
- `TestExampleImports` checks each `import-by-string-id.tf` against the `import.sh` of the same
  resource (same address and ID, address of that resource). An import block is not valid without
  the resource's configuration, so the import does not run.
- A new example runs as a plan with no change here. Add a line to `examples` when it must apply,
  needs a lookup target, a newer Coolify or cannot run; add a fixture for each new address it
  refers to.
