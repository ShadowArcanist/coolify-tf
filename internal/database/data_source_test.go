package database_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/database"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Data source tests of coolify_database: TestAcc<Name>DataSource_<case> against a real Coolify,
// Test<Name>DataSource_<case> against the Coolify emulator. Each case creates what it reads.
//   - _basic: find by uuid and by name; the values equal the resource's.
//   - _notFound: an unknown name, a name of two objects (of two types), and a wrong set of lookup attributes.

func TestAccDatabaseDataSource_basic(t *testing.T) {
	tfresource.Test(t, testDatabaseDataSourceBasic(t))
}

func TestAccDatabaseDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testDatabaseDataSourceNotFound(t))
}

func TestDatabaseDataSource_basic(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testDatabaseDataSourceBasic(t))
}

func TestDatabaseDataSource_notFound(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testDatabaseDataSourceNotFound(t))
}

func TestDatabaseDataSource_schema(t *testing.T) {
	// The data source never gives secrets: passwords, configuration files, connection URLs.
	for name, attr := range acctest.DataSourceSchema(t, database.NewDatabaseDataSource()).Attributes {
		if attr.IsSensitive() || strings.Contains(name, "password") || strings.HasSuffix(name, "_conf") || strings.HasSuffix(name, "_url") {
			t.Errorf("attribute %s gives a secret", name)
		}
	}
}

// databaseDataSourceAttrs are the attributes that the data source and the resources share.
var databaseDataSourceAttrs = []string{"uuid", "name", "description", "image", "is_public", "public_port", "limits"}

// databaseConfig is a database resource "<name>" of the type in the placement of PlacementConfig.
func databaseConfig(resource, name, body string) string {
	return fmt.Sprintf(`
resource %q %q {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
%s}
`, resource, name, body)
}

func testDatabaseDataSourceBasic(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	body := fmt.Sprintf("  name        = %q\n  description = \"Found by Terraform tests\"\n", name)
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: acctest.PlacementConfig(tfacctest.RandomWithPrefix("tfacc")) +
			databaseConfig("coolify_postgresql", "test", body) + databaseConfig("coolify_sqlite", "test", "") + `
data "coolify_database" "by_uuid" {
  uuid = coolify_postgresql.test.uuid
}

data "coolify_database" "by_name" {
  name = coolify_postgresql.test.name
}

data "coolify_database" "sqlite" {
  uuid = coolify_sqlite.test.uuid
}
`,
		ConfigStateChecks: append(append(append(
			acctest.SameAs("data.coolify_database.by_uuid", "coolify_postgresql.test", databaseDataSourceAttrs...),
			acctest.SameAs("data.coolify_database.by_name", "coolify_postgresql.test", databaseDataSourceAttrs...)...),
			acctest.SameAs("data.coolify_database.sqlite", "coolify_sqlite.test", "uuid", "name", "image", "limits")...),
			statecheck.ExpectKnownValue("data.coolify_database.by_uuid", tfjsonpath.New("type"), knownvalue.StringExact("postgresql")),
			statecheck.ExpectKnownValue("data.coolify_database.by_name", tfjsonpath.New("type"), knownvalue.StringExact("postgresql")),
			statecheck.ExpectKnownValue("data.coolify_database.by_name", tfjsonpath.New("status"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue("data.coolify_database.sqlite", tfjsonpath.New("type"), knownvalue.StringExact("sqlite")),
			statecheck.ExpectKnownValue("data.coolify_database.sqlite", tfjsonpath.New("is_public"), knownvalue.Null()),
			statecheck.ExpectKnownValue("data.coolify_database.sqlite", tfjsonpath.New("public_port"), knownvalue.Null()),
		),
	})
}

func testDatabaseDataSourceNotFound(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	body := fmt.Sprintf("  name = %q\n", name)
	// Two databases of two types with one name.
	resources := acctest.PlacementConfig(tfacctest.RandomWithPrefix("tfacc")) +
		databaseConfig("coolify_postgresql", "one", body) + databaseConfig("coolify_redis", "two", body)
	return acctest.DataSourceCase(t,
		tfresource.TestStep{
			Config:      `data "coolify_database" "test" {}`,
			ExpectError: acctest.ExactlyOneOf,
		},
		tfresource.TestStep{
			Config:      `data "coolify_database" "test" { name = "tfacc-no-such-database" }`,
			ExpectError: acctest.ErrorText(`Coolify has no database named "tfacc-no-such-database".`),
		},
		tfresource.TestStep{
			Config: resources + fmt.Sprintf(`
data "coolify_database" "test" {
  name       = %q
  depends_on = [coolify_postgresql.one, coolify_redis.two]
}
`, name),
			ExpectError: acctest.ErrorText(fmt.Sprintf(`Coolify has 2 databases named %q`, name)),
		},
		// The destroy at the end runs with the last config: only the resources.
		tfresource.TestStep{Config: resources},
	)
}
