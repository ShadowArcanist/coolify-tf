package database_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// The delete options of every type: a destroy keeps the volumes and backups by default and sends
// every option; a changed option changes only the state and counts at the destroy
// (acctest.DeleteOptions).

func TestAccPostgresql_deleteOptions(t *testing.T) { accDeleteOptions(t, postgresqlType) }
func TestAccRedis_deleteOptions(t *testing.T)      { accDeleteOptions(t, redisType) }
func TestAccKeydb_deleteOptions(t *testing.T)      { accDeleteOptions(t, keydbType) }
func TestAccDragonfly_deleteOptions(t *testing.T)  { accDeleteOptions(t, dragonflyType) }
func TestAccMysql_deleteOptions(t *testing.T)      { accDeleteOptions(t, mysqlType) }
func TestAccMariadb_deleteOptions(t *testing.T)    { accDeleteOptions(t, mariadbType) }
func TestAccMongodb_deleteOptions(t *testing.T)    { accDeleteOptions(t, mongodbType) }
func TestAccClickhouse_deleteOptions(t *testing.T) { accDeleteOptions(t, clickhouseType) }
func TestAccSqlite_deleteOptions(t *testing.T)     { accDeleteOptions(t, sqliteType) }

func TestPostgresql_deleteOptions(t *testing.T) { emulatorDeleteOptions(t, postgresqlType) }
func TestRedis_deleteOptions(t *testing.T)      { emulatorDeleteOptions(t, redisType) }
func TestKeydb_deleteOptions(t *testing.T)      { emulatorDeleteOptions(t, keydbType) }
func TestDragonfly_deleteOptions(t *testing.T)  { emulatorDeleteOptions(t, dragonflyType) }
func TestMysql_deleteOptions(t *testing.T)      { emulatorDeleteOptions(t, mysqlType) }
func TestMariadb_deleteOptions(t *testing.T)    { emulatorDeleteOptions(t, mariadbType) }
func TestMongodb_deleteOptions(t *testing.T)    { emulatorDeleteOptions(t, mongodbType) }
func TestClickhouse_deleteOptions(t *testing.T) { emulatorDeleteOptions(t, clickhouseType) }
func TestSqlite_deleteOptions(t *testing.T)     { emulatorDeleteOptions(t, sqliteType) }

func accDeleteOptions(t *testing.T, d databaseType) {
	t.Helper()
	tfresource.Test(t, testDatabaseDeleteOptions(t, d, nil))
}

func emulatorDeleteOptions(t *testing.T, d databaseType) {
	t.Helper()
	emu := acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testDatabaseDeleteOptions(t, d, emu))
}

// testDatabaseDeleteOptions: emu is the emulator, nil against a real Coolify.
func testDatabaseDeleteOptions(t *testing.T, d databaseType, emu *emulator.Emulator) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	o := acctest.DeleteOptions{
		Addr:    d.addr(),
		Config:  func(body string) string { return d.config(project, body) },
		Without: acctest.PlacementConfig(project),
		Gone: func(uuid string) error {
			if _, err := acctest.Client(t).GetDatabase(t.Context(), uuid); !client.IsNotFound(err) {
				return fmt.Errorf("database %s after the destroy: %v, want 404", uuid, err)
			}
			return nil
		},
	}
	if emu != nil {
		o.Deleted = emu.DeleteOptions
	}
	return d.testCase(t, o.Steps(t)...)
}
