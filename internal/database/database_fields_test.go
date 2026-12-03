package database_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The fields of each type besides the first password: users, database names, the PostgreSQL
// initdb settings, the SQLite files and the second password of MySQL and MariaDB. They are set on
// create and changed in place; the API returns the same (testCheckDatabaseMatchesAPI). A second
// password moves to its write-only attribute (out of the state). With read:sensitive (the emulator
// twins) the API must have the configured passwords.

// databaseFields are the config bodies of a fields case: the create, the update and the values
// that the API returns only to read:sensitive in each.
type databaseFields struct {
	create, update             string
	createSecret, updateSecret map[string]string
	state                      map[string]knownvalue.Check // after the update
}

var (
	postgresqlFields = databaseFields{
		create: `  postgres_user             = "tfacc_user"
  postgres_db               = "tfacc_db"
  postgres_initdb_args      = "--data-checksums"
  postgres_host_auth_method = "scram-sha-256"
`,
		update: `  postgres_user             = "tfacc_user2"
  postgres_db               = "tfacc_db2"
  postgres_initdb_args      = "--data-checksums --locale=C"
  postgres_host_auth_method = "md5"
`,
		state: map[string]knownvalue.Check{"postgres_initdb_args": knownvalue.StringExact("--data-checksums --locale=C"),
			"postgres_host_auth_method": knownvalue.StringExact("md5")},
	}
	mysqlFields = databaseFields{
		create: `  mysql_user     = "tfacc_user"
  mysql_database = "tfacc_db"
  mysql_password = "tfacc-Password-1"
`,
		update: `  mysql_user                = "tfacc_user2"
  mysql_database            = "tfacc_db2"
  mysql_password_wo         = "tfacc-Password-2"
  mysql_password_wo_version = 1
`,
		createSecret: map[string]string{"mysql_password": "tfacc-Password-1"},
		updateSecret: map[string]string{"mysql_password": "tfacc-Password-2"},
		state: map[string]knownvalue.Check{"mysql_user": knownvalue.StringExact("tfacc_user2"), "mysql_password": knownvalue.Null(),
			"mysql_password_wo": knownvalue.Null(), "mysql_password_wo_version": knownvalue.Int64Exact(1)},
	}
	mariadbFields = databaseFields{
		create: `  mariadb_user     = "tfacc_user"
  mariadb_database = "tfacc_db"
  mariadb_password = "tfacc-Password-1"
`,
		update: `  mariadb_user                = "tfacc_user2"
  mariadb_database            = "tfacc_db2"
  mariadb_password_wo         = "tfacc-Password-2"
  mariadb_password_wo_version = 1
`,
		createSecret: map[string]string{"mariadb_password": "tfacc-Password-1"},
		updateSecret: map[string]string{"mariadb_password": "tfacc-Password-2"},
		state: map[string]knownvalue.Check{"mariadb_user": knownvalue.StringExact("tfacc_user2"), "mariadb_password": knownvalue.Null(),
			"mariadb_password_wo": knownvalue.Null(), "mariadb_password_wo_version": knownvalue.Int64Exact(1)},
	}
	mongodbFields = databaseFields{
		create: `  mongo_initdb_root_username = "tfacc_root"
  mongo_initdb_database      = "tfacc_db"
`,
		update: `  mongo_initdb_root_username = "tfacc_root2"
  mongo_initdb_database      = "tfacc_db2"
`,
		state: map[string]knownvalue.Check{"mongo_initdb_root_username": knownvalue.StringExact("tfacc_root2"),
			"mongo_initdb_database": knownvalue.StringExact("tfacc_db2")},
	}
	clickhouseFields = databaseFields{
		create: "  clickhouse_admin_user = \"tfacc_admin\"\n",
		update: "  clickhouse_admin_user = \"tfacc_admin2\"\n",
		state:  map[string]knownvalue.Check{"clickhouse_admin_user": knownvalue.StringExact("tfacc_admin2")},
	}
	sqliteFields = databaseFields{
		create: "  sqlite_databases = \"app.db,cache.db\"\n",
		update: "  sqlite_databases = \"app.db\"\n",
		state:  map[string]knownvalue.Check{"sqlite_databases": knownvalue.StringExact("app.db")},
	}
)

func TestAccPostgresql_fields(t *testing.T) {
	tfresource.Test(t, testDatabaseFields(t, postgresqlType, postgresqlFields))
}
func TestAccMysql_fields(t *testing.T) {
	tfresource.Test(t, testDatabaseFields(t, mysqlType, mysqlFields))
}
func TestAccMariadb_fields(t *testing.T) {
	tfresource.Test(t, testDatabaseFields(t, mariadbType, mariadbFields))
}
func TestAccMongodb_fields(t *testing.T) {
	tfresource.Test(t, testDatabaseFields(t, mongodbType, mongodbFields))
}
func TestAccClickhouse_fields(t *testing.T) {
	tfresource.Test(t, testDatabaseFields(t, clickhouseType, clickhouseFields))
}
func TestAccSqlite_fields(t *testing.T) {
	tfresource.Test(t, testDatabaseFields(t, sqliteType, sqliteFields))
}

func TestPostgresql_fields(t *testing.T) { emulatorFieldsTest(t, postgresqlType, postgresqlFields) }
func TestMysql_fields(t *testing.T)      { emulatorFieldsTest(t, mysqlType, mysqlFields) }
func TestMariadb_fields(t *testing.T)    { emulatorFieldsTest(t, mariadbType, mariadbFields) }
func TestMongodb_fields(t *testing.T)    { emulatorFieldsTest(t, mongodbType, mongodbFields) }
func TestClickhouse_fields(t *testing.T) { emulatorFieldsTest(t, clickhouseType, clickhouseFields) }
func TestSqlite_fields(t *testing.T)     { emulatorFieldsTest(t, sqliteType, sqliteFields) }

func emulatorFieldsTest(t *testing.T, d databaseType, f databaseFields) {
	t.Helper()
	acctest.NewDestinationTestEmulator(t).AllowReadSensitive()
	tfresource.UnitTest(t, testDatabaseFields(t, d, f))
}

func testDatabaseFields(t *testing.T, d databaseType, f databaseFields) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(body string, action plancheck.ResourceActionType, secrets map[string]string, state map[string]knownvalue.Check) tfresource.TestStep {
		checks := []statecheck.StateCheck{sameUUID.AddStateValue(d.addr(), tfjsonpath.New("uuid"))}
		for attr, want := range state {
			checks = append(checks, statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New(attr), want))
		}
		return tfresource.TestStep{
			Config: d.config(project, body),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(d.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: checks,
			Check:             tfresource.ComposeTestCheckFunc(testCheckDatabaseMatchesAPI(t, d), testCheckDatabaseSecretsMatchAPI(t, d, secrets)),
		}
	}
	return d.testCase(t,
		step(f.create, plancheck.ResourceActionCreate, f.createSecret, nil),
		step(f.update, plancheck.ResourceActionUpdate, f.updateSecret, f.state),
	)
}

// testCheckDatabaseSecretsMatchAPI compares the secrets with the GET answer when it has them.
func testCheckDatabaseSecretsMatchAPI(t *testing.T, d databaseType, secrets map[string]string) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		db, err := acctest.Client(t).GetDatabase(t.Context(), s.RootModule().Resources[d.addr()].Primary.Attributes["uuid"])
		if err != nil {
			return err
		}
		for field, want := range secrets {
			if got, returned := db.Extra[field]; returned && got != want {
				return fmt.Errorf("API %s = %v, want the configured value", field, got)
			}
		}
		return nil
	}
}
