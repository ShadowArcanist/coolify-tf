package privatekey_test

import (
	"fmt"
	"path"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Race tests (acctest.RaceCase): a second side replaces the key or deletes it at an exact point
// of an apply.

func TestAccPrivateKey_racePlanApply(t *testing.T) {
	acctest.Race(t, privateKeyRace, acctest.RacePlanApply)
}
func TestAccPrivateKey_racePlanApplyDeleted(t *testing.T) {
	acctest.Race(t, privateKeyRace, acctest.RacePlanApplyDeleted)
}
func TestAccPrivateKey_raceCreateReadBack(t *testing.T) {
	acctest.Race(t, privateKeyRace, acctest.RaceCreateReadBack)
}
func TestAccPrivateKey_raceCreateDeleted(t *testing.T) {
	acctest.Race(t, privateKeyRace, acctest.RaceCreateDeleted)
}
func TestAccPrivateKey_raceUpdateReadBack(t *testing.T) {
	acctest.Race(t, privateKeyRace, acctest.RaceUpdateReadBack)
}
func TestAccPrivateKey_raceUpdateDeleted(t *testing.T) {
	acctest.Race(t, privateKeyRace, acctest.RaceUpdateDeleted)
}
func TestAccPrivateKey_raceDestroy(t *testing.T) {
	acctest.Race(t, privateKeyRace, acctest.RaceDestroy)
}

func TestPrivateKey_racePlanApply(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, privateKeyRace, acctest.RacePlanApply)
}
func TestPrivateKey_racePlanApplyDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, privateKeyRace, acctest.RacePlanApplyDeleted)
}
func TestPrivateKey_raceCreateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, privateKeyRace, acctest.RaceCreateReadBack)
}
func TestPrivateKey_raceCreateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, privateKeyRace, acctest.RaceCreateDeleted)
}
func TestPrivateKey_raceUpdateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, privateKeyRace, acctest.RaceUpdateReadBack)
}
func TestPrivateKey_raceUpdateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, privateKeyRace, acctest.RaceUpdateDeleted)
}
func TestPrivateKey_raceDestroy(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, privateKeyRace, acctest.RaceDestroy)
}

// privateKeyRace: the configuration changes the name; the second side puts another key in. The
// update sends the key only when the configuration changes it, so a key replaced after the plan
// ends in the clear error, and the next apply sends the configured key again.
func privateKeyRace(t *testing.T) acctest.RaceTarget {
	name := tfacctest.RandomWithPrefix("tfacc-race")
	key := acctest.NewTestKey(t)
	item := `/security/keys/[^/]+`
	return acctest.RaceTarget{
		Addr:   privateKeyAddr,
		Field:  "name",
		Values: [2]string{name, name + "-2"},
		Config: func(v string) string { return testPrivateKeyConfig(v, "", key.Private) },
		Create: acctest.RaceRequest{Method: "POST", Path: `/security/keys`}, ReadBack: acctest.RaceRequest{Method: "GET", Path: item},
		Update: acctest.RaceRequest{Method: "PATCH", Path: item}, Delete: acctest.RaceRequest{Method: "DELETE", Path: item},
		UpdateReadsBack: true,
		PlanApplyFails:  true,
		Change: func(t *testing.T, p string) {
			c := acctest.Outside(t)
			got, err := c.GetPrivateKey(t.Context(), path.Base(p))
			acctest.Must(t, "read", err)
			if err == nil {
				other := acctest.NewTestKey(t).Private
				acctest.Must(t, "key", c.UpdatePrivateKey(t.Context(), got.UUID, client.UpdatePrivateKeyRequest{Name: got.Name, PrivateKey: &other}))
			}
		},
		Remove: func(t *testing.T, p string) {
			acctest.Must(t, "delete", acctest.Outside(t).DeletePrivateKey(t.Context(), path.Base(p)))
		},
		CheckAPI: func(string) tfresource.TestCheckFunc {
			return tfresource.ComposeTestCheckFunc(testCheckPrivateKeyMatchesAPI(t), func(s *terraform.State) error {
				uuid, err := privateKeyUUIDFromState(s)
				if err != nil {
					return err
				}
				got, err := acctest.Client(t).GetPrivateKey(t.Context(), uuid)
				if err != nil {
					return err
				}
				if strings.TrimSpace(got.PublicKey) != key.Public {
					return fmt.Errorf("Coolify has the public key %q, the configured key is %q", got.PublicKey, key.Public)
				}
				return nil
			})
		},
		CheckDestroy: testCheckPrivateKeyDestroyed(t),
	}
}
