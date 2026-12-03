# Examples

These examples are used in the generated documentation (`docs/`). They are snippets: many refer
to objects that they do not declare. CI plans each of them against the emulator.

The documentation tool (tfplugindocs) reads these files:

* **provider/provider.tf**: example for the provider page
* **resources/`resource name`/resource.tf**: example for the resource page
* **resources/`resource name`/import.sh**: import example for the resource page

Run `go generate ./...` after changing an example.

The tests in `internal/examples` run every example against the Coolify emulator (`go test ./...`)
and against a real Coolify (`TestAccExamples`, CI): a plan, or an apply for cheap objects. An
example can refer to objects that it does not declare (for example `coolify_project.example`): add a
fixture for each new one to `internal/examples/examples_test.go`.
