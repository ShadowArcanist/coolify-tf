package project_test

import (
	"path"
	"strings"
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

func TestAccProjectEnvironment_racePlanApply(t *testing.T) {
	acctest.Race(t, environmentRace, acctest.RacePlanApply)
}
func TestAccProjectEnvironment_racePlanApplyDeleted(t *testing.T) {
	acctest.Race(t, environmentRace, acctest.RacePlanApplyDeleted)
}
func TestAccProjectEnvironment_raceCreateReadBack(t *testing.T) {
	acctest.Race(t, environmentRace, acctest.RaceCreateReadBack)
}
func TestAccProjectEnvironment_raceCreateDeleted(t *testing.T) {
	acctest.Race(t, environmentRace, acctest.RaceCreateDeleted)
}
func TestAccProjectEnvironment_raceUpdateReadBack(t *testing.T) {
	acctest.Race(t, environmentRace, acctest.RaceUpdateReadBack)
}
func TestAccProjectEnvironment_raceUpdateDeleted(t *testing.T) {
	acctest.Race(t, environmentRace, acctest.RaceUpdateDeleted)
}
func TestAccProjectEnvironment_raceDestroy(t *testing.T) {
	acctest.Race(t, environmentRace, acctest.RaceDestroy)
}

func TestProjectEnvironment_racePlanApply(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, environmentRace, acctest.RacePlanApply)
}
func TestProjectEnvironment_racePlanApplyDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, environmentRace, acctest.RacePlanApplyDeleted)
}
func TestProjectEnvironment_raceCreateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, environmentRace, acctest.RaceCreateReadBack)
}
func TestProjectEnvironment_raceCreateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, environmentRace, acctest.RaceCreateDeleted)
}
func TestProjectEnvironment_raceUpdateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, environmentRace, acctest.RaceUpdateReadBack)
}
func TestProjectEnvironment_raceUpdateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, environmentRace, acctest.RaceUpdateDeleted)
}
func TestProjectEnvironment_raceDestroy(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, environmentRace, acctest.RaceDestroy)
}

// environmentRace: the configuration changes the description; the second side renames the
// environment. Paths: POST /projects/{p}/environments, GET /projects/{p}/{env},
// PATCH and DELETE /projects/{p}/environments/{env}.
func environmentRace(t *testing.T) acctest.RaceTarget {
	project := tfacctest.RandomWithPrefix("tfacc-race")
	name := "race-" + tfacctest.RandString(8)
	item := `/projects/[^/]+/environments/[^/]+`
	// ids returns the project and environment uuid of a path.
	ids := func(p string) (string, string) {
		parts := strings.Split(strings.Trim(p, "/"), "/")
		return parts[1], parts[len(parts)-1]
	}
	return acctest.RaceTarget{
		Addr:   projectEnvironmentAddr,
		Field:  "description",
		Values: [2]string{"first", "second"},
		Config: func(v string) string { return acctest.ProjectEnvironmentConfig(project, name, v) },
		Create: acctest.RaceRequest{Method: "POST", Path: `/projects/[^/]+/environments`},
		// GET /projects/{p}/{env}; the project's own read is /projects/{p}.
		ReadBack: acctest.RaceRequest{Method: "GET", Path: `/projects/[^/]+/[^/]+`},
		Update:   acctest.RaceRequest{Method: "PATCH", Path: item}, Delete: acctest.RaceRequest{Method: "DELETE", Path: item},
		UpdateReadsBack: true,
		Change: func(t *testing.T, p string) {
			projectUUID, uuid := ids(p)
			c := acctest.Outside(t)
			got, err := c.GetEnvironment(t.Context(), projectUUID, uuid)
			acctest.Must(t, "read", err)
			if err == nil {
				acctest.Must(t, "rename", c.UpdateEnvironment(t.Context(), projectUUID, uuid, client.UpdateEnvironmentRequest{Name: name + "-ui", Description: got.Description}))
			}
		},
		Remove: func(t *testing.T, p string) {
			projectUUID, uuid := ids(p)
			acctest.Must(t, "delete", acctest.Outside(t).DeleteEnvironment(t.Context(), projectUUID, uuid))
		},
		CheckAPI:     func(string) tfresource.TestCheckFunc { return testCheckProjectEnvironmentMatchesAPI(t) },
		CheckDestroy: testCheckProjectEnvironmentDestroyed(t),
	}
}
