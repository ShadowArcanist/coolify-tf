package database_test

import (
	"fmt"
	"path"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Race tests (acctest.RaceCase): a second side changes or deletes the database at an exact point
// of an apply.

func TestAccPostgresql_racePlanApply(t *testing.T) {
	acctest.Race(t, postgresqlRace, acctest.RacePlanApply)
}
func TestAccPostgresql_racePlanApplyDeleted(t *testing.T) {
	acctest.Race(t, postgresqlRace, acctest.RacePlanApplyDeleted)
}
func TestAccPostgresql_raceCreateReadBack(t *testing.T) {
	acctest.Race(t, postgresqlRace, acctest.RaceCreateReadBack)
}
func TestAccPostgresql_raceCreateDeleted(t *testing.T) {
	acctest.Race(t, postgresqlRace, acctest.RaceCreateDeleted)
}
func TestAccPostgresql_raceUpdateReadBack(t *testing.T) {
	acctest.Race(t, postgresqlRace, acctest.RaceUpdateReadBack)
}
func TestAccPostgresql_raceUpdateDeleted(t *testing.T) {
	acctest.Race(t, postgresqlRace, acctest.RaceUpdateDeleted)
}
func TestAccPostgresql_raceDestroy(t *testing.T) {
	acctest.Race(t, postgresqlRace, acctest.RaceDestroy)
}

func TestPostgresql_racePlanApply(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, postgresqlRace, acctest.RacePlanApply)
}
func TestPostgresql_racePlanApplyDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, postgresqlRace, acctest.RacePlanApplyDeleted)
}
func TestPostgresql_raceCreateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, postgresqlRace, acctest.RaceCreateReadBack)
}
func TestPostgresql_raceCreateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, postgresqlRace, acctest.RaceCreateDeleted)
}
func TestPostgresql_raceUpdateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, postgresqlRace, acctest.RaceUpdateReadBack)
}
func TestPostgresql_raceUpdateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, postgresqlRace, acctest.RaceUpdateDeleted)
}
func TestPostgresql_raceDestroy(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, postgresqlRace, acctest.RaceDestroy)
}

// postgresqlRace: the configuration changes the description; the second side renames the
// database. The update sends both, so Terraform's values win.
func postgresqlRace(t *testing.T) acctest.RaceTarget {
	prefix := tfacctest.RandomWithPrefix("tfacc-race")
	item := `/databases/[^/]+`
	return acctest.RaceTarget{
		Addr:   postgresqlType.resource + ".test",
		Field:  "description",
		Values: [2]string{"first", "second"},
		Config: func(v string) string {
			return acctest.DatabaseConfig(postgresqlType.resource, prefix, fmt.Sprintf("  name = %q\n  description = %q\n", prefix, v))
		},
		Create: acctest.RaceRequest{Method: "POST", Path: `/databases/postgresql`}, ReadBack: acctest.RaceRequest{Method: "GET", Path: item},
		Update: acctest.RaceRequest{Method: "PATCH", Path: item}, Delete: acctest.RaceRequest{Method: "DELETE", Path: item},
		UpdateReadsBack: true,
		Change: func(t *testing.T, p string) {
			name := prefix + "-ui"
			acctest.Must(t, "name", acctest.Outside(t).UpdateDatabase(t.Context(), path.Base(p), client.UpdateDatabaseRequest{DatabaseFields: client.DatabaseFields{Name: &name}}))
		},
		Remove: func(t *testing.T, p string) {
			acctest.Must(t, "delete", acctest.Outside(t).DeleteDatabase(t.Context(), path.Base(p), client.DeleteOptions{}))
		},
		CheckAPI:     func(string) tfresource.TestCheckFunc { return testCheckDatabaseMatchesAPI(t, postgresqlType) },
		CheckDestroy: testCheckDatabaseDestroyed(t, postgresqlType.resource),
	}
}
