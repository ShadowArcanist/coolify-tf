# Examples

These examples are used in the generated documentation (`docs/`) and can also be run with the Terraform CLI.

The documentation tool (tfplugindocs) reads these files:

* **provider/provider.tf**: example for the provider page
* **resources/`resource name`/resource.tf**: example for the resource page
* **resources/`resource name`/import.sh**: import example for the resource page

Run `go generate ./...` after changing an example.
