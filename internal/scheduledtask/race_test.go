package scheduledtask_test

import (
	"fmt"
	"path"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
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

// Ten tasks on one application in one apply, with Terraform's default parallelism (10): at the end
// state, API and configuration must agree.

func TestAccApplicationScheduledTask_raceMany(t *testing.T) {
	tfresource.Test(t, testTaskRaceMany(t))
}
func TestApplicationScheduledTask_raceMany(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testTaskRaceMany(t))
}

const manyTasks = 10

func testTaskRaceMany(t *testing.T) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc-race")
	k := applicationTaskType
	config := func(frequency string) string {
		return k.parent(prefix) + fmt.Sprintf(`
resource "coolify_application_scheduled_task" "many" {
  count            = %d
  application_uuid = coolify_application.test.uuid
  name             = "tfacc-many-${count.index}"
  command          = "echo ${count.index}"
  frequency        = %q
  enabled          = false
}
`, manyTasks, frequency)
	}
	check := func(n int, frequency string) tfresource.TestCheckFunc {
		return func(s *terraform.State) error {
			app := s.RootModule().Resources["coolify_application.test"].Primary.Attributes["uuid"]
			tasks, err := acctest.Client(t).ListScheduledTasks(t.Context(), "/applications/"+app)
			if err != nil {
				return err
			}
			inState := map[string]string{} // uuid: name
			for addr, rs := range s.RootModule().Resources {
				if strings.HasPrefix(addr, "coolify_application_scheduled_task.many") {
					inState[rs.Primary.Attributes["uuid"]] = rs.Primary.Attributes["name"]
				}
			}
			for _, task := range tasks {
				if inState[task.UUID] != task.Name || task.Frequency != frequency {
					return fmt.Errorf("Coolify has the task %s (%s, %s), the state %q", task.Name, task.UUID, task.Frequency, inState[task.UUID])
				}
			}
			if len(tasks) != n || len(inState) != n {
				return fmt.Errorf("Coolify has %d tasks, the state %d, want %d", len(tasks), len(inState), n)
			}
			return nil
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{Config: config("0 0 1 1 *"), Check: check(manyTasks, "0 0 1 1 *")},
			{Config: config("0 0 2 1 *"), Check: check(manyTasks, "0 0 2 1 *")},
			{Config: k.parent(prefix), Check: check(0, "")},
		},
	}
}
