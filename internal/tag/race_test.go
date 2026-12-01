package tag_test

import (
	"path"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/coollabsio/coolify-terraform/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Race tests (acctest.RaceCase): a second side renames or deletes the tag at an exact point of an
// apply. Create and update answer the tag: there is no read-back.

func TestAccTag_racePlanApply(t *testing.T) {
	acctest.Race(t, tagRace, acctest.RacePlanApply)
}
func TestAccTag_racePlanApplyDeleted(t *testing.T) {
	acctest.Race(t, tagRace, acctest.RacePlanApplyDeleted)
}
func TestAccTag_raceUpdateReadBack(t *testing.T) {
	acctest.Race(t, tagRace, acctest.RaceUpdateReadBack)
}
func TestAccTag_raceUpdateDeleted(t *testing.T) {
	acctest.Race(t, tagRace, acctest.RaceUpdateDeleted)
}
func TestAccTag_raceDestroy(t *testing.T) {
	acctest.Race(t, tagRace, acctest.RaceDestroy)
}

func TestTag_racePlanApply(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, tagRace, acctest.RacePlanApply)
}
func TestTag_racePlanApplyDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, tagRace, acctest.RacePlanApplyDeleted)
}
func TestTag_raceUpdateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, tagRace, acctest.RaceUpdateReadBack)
}
func TestTag_raceUpdateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, tagRace, acctest.RaceUpdateDeleted)
}
func TestTag_raceDestroy(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, tagRace, acctest.RaceDestroy)
}

// tagRace: the configuration and the second side both change the name, the tag's only field.
func tagRace(t *testing.T) acctest.RaceTarget {
	name := tfacctest.RandomWithPrefix("tfacc-race")
	item := `/tags/[^/]+`
	return acctest.RaceTarget{
		Addr:   tagAddr,
		Field:  "name",
		Values: [2]string{name, name + "-2"},
		Config: testTagConfig,
		Create: acctest.RaceRequest{Method: "POST", Path: `/tags`},
		Update: acctest.RaceRequest{Method: "PATCH", Path: item}, Delete: acctest.RaceRequest{Method: "DELETE", Path: item},
		Change: func(t *testing.T, p string) {
			_, err := acctest.Outside(t).UpdateTag(t.Context(), path.Base(p), client.TagRequest{Name: name + "-ui"})
			acctest.Must(t, "rename", err)
		},
		Remove: func(t *testing.T, p string) {
			acctest.Must(t, "delete", acctest.Outside(t).DeleteTag(t.Context(), path.Base(p)))
		},
		CheckAPI:     func(string) tfresource.TestCheckFunc { return testCheckTagMatchesAPI(t) },
		CheckDestroy: testCheckTagDestroyed(t),
	}
}
