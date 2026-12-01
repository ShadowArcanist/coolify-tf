package project_test

import (
	"path"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/coollabsio/coolify-terraform/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Race tests (acctest.RaceCase): a second side changes or deletes the project at an exact point of
// an apply.

func TestAccProject_racePlanApply(t *testing.T) {
	acctest.Race(t, projectRace, acctest.RacePlanApply)
}
func TestAccProject_racePlanApplyDeleted(t *testing.T) {
	acctest.Race(t, projectRace, acctest.RacePlanApplyDeleted)
}
func TestAccProject_raceCreateReadBack(t *testing.T) {
	acctest.Race(t, projectRace, acctest.RaceCreateReadBack)
}
func TestAccProject_raceCreateDeleted(t *testing.T) {
	acctest.Race(t, projectRace, acctest.RaceCreateDeleted)
}
func TestAccProject_raceUpdateReadBack(t *testing.T) {
	acctest.Race(t, projectRace, acctest.RaceUpdateReadBack)
}
func TestAccProject_raceUpdateDeleted(t *testing.T) {
	acctest.Race(t, projectRace, acctest.RaceUpdateDeleted)
}
func TestAccProject_raceDestroy(t *testing.T) { acctest.Race(t, projectRace, acctest.RaceDestroy) }

func TestProject_racePlanApply(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, projectRace, acctest.RacePlanApply)
}
func TestProject_racePlanApplyDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, projectRace, acctest.RacePlanApplyDeleted)
}
func TestProject_raceCreateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, projectRace, acctest.RaceCreateReadBack)
}
func TestProject_raceCreateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, projectRace, acctest.RaceCreateDeleted)
}
func TestProject_raceUpdateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, projectRace, acctest.RaceUpdateReadBack)
}
func TestProject_raceUpdateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, projectRace, acctest.RaceUpdateDeleted)
}
func TestProject_raceDestroy(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, projectRace, acctest.RaceDestroy)
}

// projectRace: the configuration changes the name; the second side changes the description.
func projectRace(t *testing.T) acctest.RaceTarget {
	name := tfacctest.RandomWithPrefix("tfacc-race")
	item := `/projects/[^/]+`
	return acctest.RaceTarget{
		Addr:   projectAddr,
		Field:  "name",
		Values: [2]string{name, name + "-2"},
		Config: func(v string) string { return acctest.ProjectConfig(v, "terraform") },
		Create: acctest.RaceRequest{Method: "POST", Path: `/projects`}, ReadBack: acctest.RaceRequest{Method: "GET", Path: item},
		Update: acctest.RaceRequest{Method: "PATCH", Path: item}, Delete: acctest.RaceRequest{Method: "DELETE", Path: item},
		UpdateReadsBack: true,
		Change: func(t *testing.T, p string) {
			c := acctest.Outside(t)
			got, err := c.GetProject(t.Context(), path.Base(p))
			acctest.Must(t, "read", err)
			if err == nil {
				ui := "from the ui"
				acctest.Must(t, "description", c.UpdateProject(t.Context(), got.UUID, client.UpdateProjectRequest{Name: got.Name, Description: &ui}))
			}
		},
		Remove: func(t *testing.T, p string) {
			acctest.Must(t, "delete", acctest.Outside(t).DeleteProject(t.Context(), path.Base(p)))
		},
		CheckAPI:     func(string) tfresource.TestCheckFunc { return testCheckProjectMatchesAPI(t) },
		CheckDestroy: testCheckProjectDestroyed(t),
	}
}
