package application_test

import (
	"fmt"
	"path"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Race tests (acctest.RaceCase): a second side changes or deletes the application at an exact
// point of an apply.

func TestAccApplication_racePlanApply(t *testing.T) {
	acctest.Race(t, applicationRace, acctest.RacePlanApply)
}
func TestAccApplication_racePlanApplyDeleted(t *testing.T) {
	acctest.Race(t, applicationRace, acctest.RacePlanApplyDeleted)
}
func TestAccApplication_raceCreateReadBack(t *testing.T) {
	acctest.Race(t, applicationRace, acctest.RaceCreateReadBack)
}
func TestAccApplication_raceCreateDeleted(t *testing.T) {
	acctest.Race(t, applicationRace, acctest.RaceCreateDeleted)
}
func TestAccApplication_raceUpdateReadBack(t *testing.T) {
	acctest.Race(t, applicationRace, acctest.RaceUpdateReadBack)
}
func TestAccApplication_raceUpdateDeleted(t *testing.T) {
	acctest.Race(t, applicationRace, acctest.RaceUpdateDeleted)
}
func TestAccApplication_raceDestroy(t *testing.T) {
	acctest.Race(t, applicationRace, acctest.RaceDestroy)
}

func TestApplication_racePlanApply(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationRace, acctest.RacePlanApply)
}
func TestApplication_racePlanApplyDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationRace, acctest.RacePlanApplyDeleted)
}
func TestApplication_raceCreateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationRace, acctest.RaceCreateReadBack)
}
func TestApplication_raceCreateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationRace, acctest.RaceCreateDeleted)
}
func TestApplication_raceUpdateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationRace, acctest.RaceUpdateReadBack)
}
func TestApplication_raceUpdateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationRace, acctest.RaceUpdateDeleted)
}
func TestApplication_raceDestroy(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationRace, acctest.RaceDestroy)
}

// applicationRace: the configuration changes the description; the second side changes
// max_restart_count. The update sends such fields only when the configuration changes them, so a
// change after the plan ends in the clear error.
func applicationRace(t *testing.T) acctest.RaceTarget {
	prefix := tfacctest.RandomWithPrefix("tfacc-race")
	item := `/applications/[^/]+`
	return acctest.RaceTarget{
		Addr:   applicationAddr,
		Field:  "description",
		Values: [2]string{"first", "second"},
		Config: func(v string) string {
			return acctest.ApplicationConfig(prefix, acctest.NginxBlock("")+fmt.Sprintf("  description = %q\n  max_restart_count = 7\n", v))
		},
		Create: acctest.RaceRequest{Method: "POST", Path: `/applications/dockerimage`}, ReadBack: acctest.RaceRequest{Method: "GET", Path: item},
		Update: acctest.RaceRequest{Method: "PATCH", Path: item}, Delete: acctest.RaceRequest{Method: "DELETE", Path: item},
		UpdateReadsBack: true,
		PlanApplyFails:  true,
		Change: func(t *testing.T, p string) {
			acctest.Must(t, "max_restart_count", acctest.Outside(t).UpdateApplication(t.Context(), path.Base(p), client.UpdateApplicationRequest{
				ApplicationFields: client.ApplicationFields{Extra: map[string]any{"max_restart_count": 3}},
			}))
		},
		Remove: func(t *testing.T, p string) {
			acctest.Must(t, "delete", acctest.Outside(t).DeleteApplication(t.Context(), path.Base(p)))
		},
		CheckAPI:     func(string) tfresource.TestCheckFunc { return testCheckApplicationMatchesAPI(t) },
		CheckDestroy: testCheckApplicationDestroyed(t),
	}
}
