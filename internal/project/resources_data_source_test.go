package project_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
)

// Test of coolify_resources: TestAccResourcesDataSource_basic against a real Coolify,
// TestResourcesDataSource_basic against the Coolify emulator. It lists everything of the team,
// and other tests add resources at the same time: the case finds its own application and database
// in the list (Terraform outputs). The data source has no lookup that can fail: no _notFound case.

func TestAccResourcesDataSource_basic(t *testing.T) {
	tfresource.Test(t, testResourcesDataSourceBasic(t))
}

func TestResourcesDataSource_basic(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testResourcesDataSourceBasic(t))
}

// testResourcesDataSourceBasic: the list has a new application and a new PostgreSQL database with
// their names and types, and a status.
func testResourcesDataSourceBasic(t *testing.T) tfresource.TestCase {
	app, db := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: acctest.ApplicationConfig(tfacctest.RandomWithPrefix("tfacc"), fmt.Sprintf("  name = %q\n", app)+acctest.NginxBlock("")) + fmt.Sprintf(`
resource "coolify_postgresql" "test" {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
  name             = %q
}

data "coolify_resources" "all" {
  depends_on = [coolify_application.test, coolify_postgresql.test]
}

locals {
  mine = [for r in data.coolify_resources.all.resources : r if contains([coolify_application.test.uuid, coolify_postgresql.test.uuid], r.uuid)]
}

output "types_and_names" {
  value = sort([for r in local.mine : "${r.type} ${r.name}"])
}

output "with_status" {
  value = length([for r in local.mine : r if r.status != ""])
}
`, db),
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownOutputValue("types_and_names", knownvalue.ListExact([]knownvalue.Check{
				knownvalue.StringExact("application " + app),
				knownvalue.StringExact("standalone-postgresql " + db),
			})),
			statecheck.ExpectKnownOutputValue("with_status", knownvalue.Int64Exact(2)),
		},
	})
}
