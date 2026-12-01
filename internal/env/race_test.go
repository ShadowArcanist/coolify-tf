package env_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/client"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Race tests (acctest.RaceCase): a second side changes or deletes the variable at an exact point
// of an apply.

func TestAccApplicationEnv_racePlanApply(t *testing.T) {
	acctest.Race(t, applicationEnvRace, acctest.RacePlanApply)
}
func TestAccApplicationEnv_racePlanApplyDeleted(t *testing.T) {
	acctest.Race(t, applicationEnvRace, acctest.RacePlanApplyDeleted)
}
func TestAccApplicationEnv_raceCreateReadBack(t *testing.T) {
	acctest.Race(t, applicationEnvRace, acctest.RaceCreateReadBack)
}
func TestAccApplicationEnv_raceCreateDeleted(t *testing.T) {
	acctest.Race(t, applicationEnvRace, acctest.RaceCreateDeleted)
}
func TestAccApplicationEnv_raceUpdateReadBack(t *testing.T) {
	acctest.Race(t, applicationEnvRace, acctest.RaceUpdateReadBack)
}
func TestAccApplicationEnv_raceUpdateDeleted(t *testing.T) {
	acctest.Race(t, applicationEnvRace, acctest.RaceUpdateDeleted)
}
func TestAccApplicationEnv_raceDestroy(t *testing.T) {
	acctest.Race(t, applicationEnvRace, acctest.RaceDestroy)
}

func TestApplicationEnv_racePlanApply(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationEnvRace, acctest.RacePlanApply)
}
func TestApplicationEnv_racePlanApplyDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationEnvRace, acctest.RacePlanApplyDeleted)
}
func TestApplicationEnv_raceCreateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationEnvRace, acctest.RaceCreateReadBack)
}
func TestApplicationEnv_raceCreateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationEnvRace, acctest.RaceCreateDeleted)
}
func TestApplicationEnv_raceUpdateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationEnvRace, acctest.RaceUpdateReadBack)
}
func TestApplicationEnv_raceUpdateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationEnvRace, acctest.RaceUpdateDeleted)
}
func TestApplicationEnv_raceDestroy(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationEnvRace, acctest.RaceDestroy)
}

// envListPath returns the list path (/applications/{uuid}/envs) of a variable request path.
func envListPath(p string) string {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return "/" + strings.Join(parts[:3], "/")
}

// outsideEnv returns the variable with key in the list, as the second side sees it.
func outsideEnv(t *testing.T, list, key string) *client.EnvVar {
	envs, err := acctest.Outside(t).ListEnvs(t.Context(), list)
	acctest.Must(t, "list", err)
	for _, e := range envs {
		if e.Key == key {
			return &e
		}
	}
	t.Errorf("outside: no variable %s in %s", key, list)
	return nil
}

// applicationEnvRace: the configuration changes the comment; the second side sets is_literal.
func applicationEnvRace(t *testing.T) acctest.RaceTarget {
	prefix := tfacctest.RandomWithPrefix("tfacc-race")
	key := envKey()
	return acctest.RaceTarget{
		Addr:   applicationEnvType.addr(),
		Field:  "comment",
		Values: [2]string{"first", "second"},
		Config: func(v string) string {
			return applicationEnvType.config(prefix, key, fmt.Sprintf("  value = \"plain\"\n  is_literal = false\n  comment = %q", v))
		},
		Create:   acctest.RaceRequest{Method: "POST", Path: `/applications/[^/]+/envs`},
		ReadBack: acctest.RaceRequest{Method: "GET", Path: `/applications/[^/]+/envs`},
		Update:   acctest.RaceRequest{Method: "PATCH", Path: `/applications/[^/]+/envs`},
		Delete:   acctest.RaceRequest{Method: "DELETE", Path: `/applications/[^/]+/envs/[^/]+`},
		// The update finds the variable in the list again.
		UpdateReadsBack: true,
		Change: func(t *testing.T, p string) {
			literal := true
			acctest.Must(t, "is_literal", acctest.Outside(t).UpdateEnv(t.Context(), envListPath(p),
				client.ApplicationEnvRequest{EnvRequest: client.EnvRequest{Key: &key, IsLiteral: &literal}}))
		},
		Remove: func(t *testing.T, p string) {
			list := envListPath(p)
			if e := outsideEnv(t, list, key); e != nil {
				acctest.Must(t, "delete", acctest.Outside(t).DeleteEnv(t.Context(), list+"/"+e.UUID))
			}
		},
		CheckAPI: func(string) tfresource.TestCheckFunc { return testCheckEnvMatchesAPI(t, applicationEnvType) },
	}
}
