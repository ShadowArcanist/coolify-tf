package serversetting_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// Race tests (acctest.RaceCase): a second side changes the Docker cleanup settings at an exact
// point of an apply. Coolify cannot delete settings, and their update answers the settings: only
// the plan-apply and update cases exist, plus raceCreateRead for the read that the create does
// before its write.

func TestAccServerDockerCleanup_racePlanApply(t *testing.T) {
	acctest.Race(t, dockerCleanupRace, acctest.RacePlanApply)
}
func TestAccServerDockerCleanup_raceUpdateReadBack(t *testing.T) {
	acctest.Race(t, dockerCleanupRace, acctest.RaceUpdateReadBack)
}
func TestAccServerDockerCleanup_raceCreateRead(t *testing.T) {
	tfresource.Test(t, testDockerCleanupRaceCreateRead(t, acctest.RaceProxy(t)))
}

func TestServerDockerCleanup_racePlanApply(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, dockerCleanupRace, acctest.RacePlanApply)
}
func TestServerDockerCleanup_raceUpdateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, dockerCleanupRace, acctest.RaceUpdateReadBack)
}
func TestServerDockerCleanup_raceCreateRead(t *testing.T) {
	tfresource.UnitTest(t, testDockerCleanupRaceCreateRead(t, acctest.NewDestinationTestEmulator(t).Hooks()))
}

const dockerCleanupPath = `/servers/[^/]+/docker-cleanup`

// outsideDockerCleanup changes fields of the settings at the request path p through the API.
func outsideDockerCleanup(t *testing.T, p string, fields map[string]any) {
	server := strings.Split(strings.Trim(p, "/"), "/")[1]
	_, err := acctest.Outside(t).UpdateServerSetting(t.Context(), server, "docker-cleanup", fields)
	acctest.Must(t, "docker cleanup", err)
}

func dockerCleanupConfig(t *testing.T, frequency string) string {
	return settingConfig(t, dockerCleanupType, fmt.Sprintf("  docker_cleanup_frequency = %q\n  docker_cleanup_threshold = 70\n  delete_unused_networks   = false\n", frequency))
}

// dockerCleanupRace: the configuration changes the frequency; the second side changes the
// threshold. The update sends only the changed fields, so a change after the plan ends in the
// clear error.
func dockerCleanupRace(t *testing.T) acctest.RaceTarget {
	return acctest.RaceTarget{
		Addr:           dockerCleanupType.addr(),
		Field:          "docker_cleanup_frequency",
		Values:         [2]string{"0 1 * * *", "0 2 * * *"},
		Config:         func(v string) string { return dockerCleanupConfig(t, v) },
		Update:         acctest.RaceRequest{Method: "PATCH", Path: dockerCleanupPath},
		PlanApplyFails: true,
		Change: func(t *testing.T, p string) {
			outsideDockerCleanup(t, p, map[string]any{"docker_cleanup_threshold": 50})
		},
		CheckAPI:     func(string) tfresource.TestCheckFunc { return testCheckSettingMatchesAPI(t, dockerCleanupType) },
		CheckDestroy: testCheckServersDeleted(t),
	}
}

// testDockerCleanupRaceCreateRead: the create reads the settings and sends only what differs.
// delete_unused_networks is configured as Coolify's default, so the create does not send it; the
// second side turns it on between that read and the write: the clear error, and the next apply
// (a replace, which only forgets and sets the settings again) turns it off.
func testDockerCleanupRaceCreateRead(t *testing.T, hooks *emulator.Hooks) tfresource.TestCase {
	return testCase(t,
		tfresource.TestStep{
			PreConfig: func() {
				hooks.After("GET", dockerCleanupPath, 1, func(p string) {
					outsideDockerCleanup(t, p, map[string]any{"delete_unused_networks": true})
				})
			},
			Config:      dockerCleanupConfig(t, "0 1 * * *"),
			ExpectError: acctest.ChangedInCoolify,
		},
		tfresource.TestStep{
			Config: dockerCleanupConfig(t, "0 1 * * *"),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(dockerCleanupType.addr(), plancheck.ResourceActionDestroyBeforeCreate),
			}},
			Check: testCheckSettingMatchesAPI(t, dockerCleanupType),
		},
	)
}
