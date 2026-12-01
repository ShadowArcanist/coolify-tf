package server_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
)

// Tests of the lookups coolify_destinations, coolify_server_domains and coolify_server_resources:
// TestAcc<Name>DataSource_<case> against a real Coolify, Test<Name>DataSource_<case> against the
// Coolify emulator. Other tests add objects to the same Coolify at the same time, so the cases find
// their own objects in the lists (Terraform outputs) instead of counting them.
//   - _basic: the list has the objects that the case created or that every Coolify has.
//   - _notFound: an unknown server.

func TestAccDestinationsDataSource_basic(t *testing.T) {
	tfresource.Test(t, testDestinationsDataSourceBasic(t))
}

func TestAccServerResourcesDataSource_basic(t *testing.T) {
	tfresource.Test(t, testServerResourcesDataSourceBasic(t))
}

func TestAccServerResourcesDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testServerLookupNotFound(t, "coolify_server_resources"))
}

func TestAccServerDomainsDataSource_basic(t *testing.T) {
	tfresource.Test(t, testServerDomainsDataSourceBasic(t))
}

func TestAccServerDomainsDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testServerLookupNotFound(t, "coolify_server_domains"))
}

func TestDestinationsDataSource_basic(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testDestinationsDataSourceBasic(t))
}

func TestServerResourcesDataSource_basic(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServerResourcesDataSourceBasic(t))
}

func TestServerResourcesDataSource_notFound(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServerLookupNotFound(t, "coolify_server_resources"))
}

func TestServerDomainsDataSource_basic(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServerDomainsDataSourceBasic(t))
}

func TestServerDomainsDataSource_notFound(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServerLookupNotFound(t, "coolify_server_domains"))
}

// testDestinationsDataSourceBasic: the list has the default destination of the localhost server
// with the values of coolify_server_destination.
func testDestinationsDataSourceBasic(t *testing.T) tfresource.TestCase {
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: `
data "coolify_server" "localhost" {
  name = "localhost"
}

data "coolify_server_destination" "default" {
  server_uuid = data.coolify_server.localhost.uuid
  network     = "coolify"
}

data "coolify_destinations" "all" {}

output "default_listed" {
  value = jsonencode([for d in data.coolify_destinations.all.destinations : d if d.uuid == data.coolify_server_destination.default.uuid]) == jsonencode([data.coolify_server_destination.default])
}
`,
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownOutputValue("default_listed", knownvalue.Bool(true)),
		},
	})
}

// serverApplicationConfig is an application with a domain on the localhost server and the data
// source on that server; it reads after the application exists.
func serverApplicationConfig(name, dataSource string) string {
	return acctest.ApplicationConfig(tfacctest.RandomWithPrefix("tfacc"), fmt.Sprintf(`  name    = %[1]q
  domains = ["https://%[1]s.example.com"]
`, name)+acctest.NginxBlock("")) + fmt.Sprintf(`
data %q "test" {
  server_uuid = data.coolify_server.localhost.uuid
  depends_on  = [coolify_application.test]
}
`, dataSource)
}

// testServerResourcesDataSourceBasic: the list of the localhost server has the new application.
func testServerResourcesDataSourceBasic(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: serverApplicationConfig(name, "coolify_server_resources") + `
output "application" {
  value = [for r in data.coolify_server_resources.test.resources : r if r.uuid == coolify_application.test.uuid]
}
`,
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownOutputValue("application", knownvalue.ListExact([]knownvalue.Check{
				knownvalue.ObjectExact(map[string]knownvalue.Check{
					"uuid":   knownvalue.NotNull(),
					"name":   knownvalue.StringExact(name),
					"type":   knownvalue.StringExact("application"),
					"status": knownvalue.NotNull(),
				}),
			})),
		},
	})
}

// testServerDomainsDataSourceBasic: the domains of the localhost server have the host of the new
// application's URL (without the scheme).
func testServerDomainsDataSourceBasic(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: serverApplicationConfig(name, "coolify_server_domains") + fmt.Sprintf(`
output "listed" {
  value = contains(flatten(data.coolify_server_domains.test.addresses[*].domains), "%s.example.com")
}
`, name),
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownOutputValue("listed", knownvalue.Bool(true)),
		},
	})
}

// testServerLookupNotFound: an unknown server is Coolify's 404 "Server not found.".
func testServerLookupNotFound(t *testing.T, dataSource string) tfresource.TestCase {
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config:      fmt.Sprintf(`data %q "test" { server_uuid = "tfacc-no-such-server" }`, dataSource),
		ExpectError: acctest.ErrorText("Server not found."),
	})
}
