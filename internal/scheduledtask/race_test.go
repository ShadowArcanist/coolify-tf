package scheduledtask_test

import (
	"fmt"
	"path"
	"strings"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/client"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Race tests (acctest.RaceCase): a second side changes or deletes the task at an exact point of an
// apply. Create and update answer the task: there is no read-back.

func TestAccApplicationScheduledTask_racePlanApply(t *testing.T) {
	acctest.Race(t, applicationTaskRace, acctest.RacePlanApply)
}
func TestAccApplicationScheduledTask_racePlanApplyDeleted(t *testing.T) {
	acctest.Race(t, applicationTaskRace, acctest.RacePlanApplyDeleted)
}
func TestAccApplicationScheduledTask_raceUpdateReadBack(t *testing.T) {
	acctest.Race(t, applicationTaskRace, acctest.RaceUpdateReadBack)
}
func TestAccApplicationScheduledTask_raceUpdateDeleted(t *testing.T) {
	acctest.Race(t, applicationTaskRace, acctest.RaceUpdateDeleted)
}
func TestAccApplicationScheduledTask_raceDestroy(t *testing.T) {
	acctest.Race(t, applicationTaskRace, acctest.RaceDestroy)
}

func TestApplicationScheduledTask_racePlanApply(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationTaskRace, acctest.RacePlanApply)
}
func TestApplicationScheduledTask_racePlanApplyDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationTaskRace, acctest.RacePlanApplyDeleted)
}
func TestApplicationScheduledTask_raceUpdateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationTaskRace, acctest.RaceUpdateReadBack)
}
func TestApplicationScheduledTask_raceUpdateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationTaskRace, acctest.RaceUpdateDeleted)
}
func TestApplicationScheduledTask_raceDestroy(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationTaskRace, acctest.RaceDestroy)
}

// taskParent returns the parent path (/applications/{uuid}) of a task request path.
func taskParent(p string) string {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return "/" + strings.Join(parts[:2], "/")
}

// applicationTaskRace: the configuration changes the name; the second side changes the frequency.
// The update sends every field, so Terraform's values win.
func applicationTaskRace(t *testing.T) acctest.RaceTarget {
	prefix := tfacctest.RandomWithPrefix("tfacc-race")
	k := applicationTaskType
	item := `/applications/[^/]+/scheduled-tasks/[^/]+`
	return acctest.RaceTarget{
		Addr:   k.addr(),
		Field:  "name",
		Values: [2]string{"race-first", "race-second"},
		Config: func(v string) string {
			return k.config(prefix, fmt.Sprintf("  name = %q\n  command = \"echo race\"\n  frequency = \"0 0 1 1 *\"\n  enabled = false\n", v))
		},
		Create: acctest.RaceRequest{Method: "POST", Path: `/applications/[^/]+/scheduled-tasks`},
		Update: acctest.RaceRequest{Method: "PATCH", Path: item}, Delete: acctest.RaceRequest{Method: "DELETE", Path: item},
		Change: func(t *testing.T, p string) {
			frequency := "0 0 2 1 *"
			_, err := acctest.Outside(t).UpdateScheduledTask(t.Context(), taskParent(p), path.Base(p), client.ScheduledTaskRequest{Frequency: &frequency})
			acctest.Must(t, "frequency", err)
		},
		Remove: func(t *testing.T, p string) {
			acctest.Must(t, "delete", acctest.Outside(t).DeleteScheduledTask(t.Context(), taskParent(p), path.Base(p)))
		},
		CheckAPI:     func(string) tfresource.TestCheckFunc { return testCheckScheduledTaskMatchesAPI(t, k) },
		CheckDestroy: k.checkDestroyed(t),
	}
}
