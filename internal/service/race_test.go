package service_test

import (
	"fmt"
	"path"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Race tests (acctest.RaceCase): a second side changes or deletes the service at an exact point
// of an apply.

func TestAccService_racePlanApply(t *testing.T) {
	acctest.Race(t, serviceRace, acctest.RacePlanApply)
}
func TestAccService_racePlanApplyDeleted(t *testing.T) {
	acctest.Race(t, serviceRace, acctest.RacePlanApplyDeleted)
}
func TestAccService_raceCreateReadBack(t *testing.T) {
	acctest.Race(t, serviceRace, acctest.RaceCreateReadBack)
}
func TestAccService_raceCreateDeleted(t *testing.T) {
	acctest.Race(t, serviceRace, acctest.RaceCreateDeleted)
}
func TestAccService_raceUpdateReadBack(t *testing.T) {
	acctest.Race(t, serviceRace, acctest.RaceUpdateReadBack)
}
func TestAccService_raceUpdateDeleted(t *testing.T) {
	acctest.Race(t, serviceRace, acctest.RaceUpdateDeleted)
}
func TestAccService_raceDestroy(t *testing.T) {
	acctest.Race(t, serviceRace, acctest.RaceDestroy)
}

func TestService_racePlanApply(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, serviceRace, acctest.RacePlanApply)
}
func TestService_racePlanApplyDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, serviceRace, acctest.RacePlanApplyDeleted)
}
func TestService_raceCreateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, serviceRace, acctest.RaceCreateReadBack)
}
func TestService_raceCreateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, serviceRace, acctest.RaceCreateDeleted)
}
func TestService_raceUpdateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, serviceRace, acctest.RaceUpdateReadBack)
}
func TestService_raceUpdateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, serviceRace, acctest.RaceUpdateDeleted)
}
func TestService_raceDestroy(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, serviceRace, acctest.RaceDestroy)
}

// serviceRace: the configuration changes the description; the second side renames the service.
// The update sends both, so Terraform's values win.
func serviceRace(t *testing.T) acctest.RaceTarget {
	prefix := tfacctest.RandomWithPrefix("tfacc-race")
	item := `/services/[^/]+`
	return acctest.RaceTarget{
		Addr:   serviceAddr,
		Field:  "description",
		Values: [2]string{"first", "second"},
		Config: func(v string) string {
			return acctest.ServiceConfig(prefix, fmt.Sprintf("  type = \"it-tools\"\n  name = %q\n  description = %q\n", prefix, v))
		},
		Create: acctest.RaceRequest{Method: "POST", Path: `/services`}, ReadBack: acctest.RaceRequest{Method: "GET", Path: item},
		Update: acctest.RaceRequest{Method: "PATCH", Path: item}, Delete: acctest.RaceRequest{Method: "DELETE", Path: item},
		UpdateReadsBack: true,
		Change: func(t *testing.T, p string) {
			name := prefix + "-ui"
			acctest.Must(t, "name", acctest.Outside(t).UpdateService(t.Context(), path.Base(p), client.UpdateServiceRequest{Name: &name}))
		},
		Remove: func(t *testing.T, p string) {
			acctest.Must(t, "delete", acctest.Outside(t).DeleteService(t.Context(), path.Base(p), client.DeleteOptions{}))
		},
		CheckAPI:     func(string) tfresource.TestCheckFunc { return testCheckServiceMatchesAPI(t) },
		CheckDestroy: testCheckServiceDestroyed(t),
	}
}
