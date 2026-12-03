package tag_test

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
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

// testTagRaceDuplicateName: a tag with the name exists in Coolify (made in the UI) when Terraform
// creates it: Coolify answers 409 and the error names the import ID; after the import the
// configuration manages it.
func testTagRaceDuplicateName(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc-race")
	uuid := func() (string, error) {
		tags, err := acctest.Outside(t).ListTags(t.Context())
		if err != nil {
			return "", err
		}
		for _, tag := range tags {
			if tag.Name == name {
				return tag.UUID, nil
			}
		}
		return "", fmt.Errorf("no tag %s", name)
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckTagDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				PreConfig: func() {
					_, err := acctest.Outside(t).CreateTag(t.Context(), client.TagRequest{Name: name})
					acctest.Must(t, "create", err)
				},
				Config:      testTagConfig(name),
				ExpectError: regexp.MustCompile(`already\s+exists\s+in\s+Coolify[\s\S]*import\s+it[\s\S]*id\s+=\s+"[a-z0-9]+"`),
			},
			{
				Config: testTagConfig(name), ResourceName: tagAddr, ImportState: true, ImportStatePersist: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) { return uuid() },
			},
			{Config: testTagConfig(name), Check: testCheckTagMatchesAPI(t)},
		},
	}
}

func TestAccTag_raceDuplicateName(t *testing.T) { tfresource.Test(t, testTagRaceDuplicateName(t)) }
func TestTag_raceDuplicateName(t *testing.T) {
	emulator.New(t).ExpectRejections = true // the 409 of the create
	tfresource.UnitTest(t, testTagRaceDuplicateName(t))
}

// Twenty tags in one apply, with Terraform's default parallelism (10): at the end state, API and
// configuration must agree.

func TestAccTag_raceMany(t *testing.T) { tfresource.Test(t, testTagRaceMany(t)) }
func TestTag_raceMany(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testTagRaceMany(t))
}

const manyTags = 20

func testTagRaceMany(t *testing.T) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc-race")
	config := func(round string, n int) string {
		return fmt.Sprintf(`
resource "coolify_tag" "many" {
  count = %d
  name  = "%s-%s-${count.index}"
}
`, n, prefix, round)
	}
	check := func(round string, n int) tfresource.TestCheckFunc {
		return func(s *terraform.State) error {
			tags, err := acctest.Client(t).ListTags(t.Context())
			if err != nil {
				return err
			}
			inState := map[string]string{} // uuid: name
			for addr, rs := range s.RootModule().Resources {
				if strings.HasPrefix(addr, "coolify_tag.many") {
					inState[rs.Primary.Attributes["uuid"]] = rs.Primary.Attributes["name"]
				}
			}
			found := 0
			for _, tag := range tags {
				if !strings.HasPrefix(tag.Name, prefix+"-") {
					continue
				}
				found++
				if inState[tag.UUID] != tag.Name || !strings.HasPrefix(tag.Name, prefix+"-"+round+"-") {
					return fmt.Errorf("Coolify has the tag %s (%s), the state %q", tag.Name, tag.UUID, inState[tag.UUID])
				}
			}
			if found != n || len(inState) != n {
				return fmt.Errorf("Coolify has %d tags, the state %d, want %d", found, len(inState), n)
			}
			return nil
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckTagDestroyed(t),
		Steps: []tfresource.TestStep{
			{Config: config("first", manyTags), Check: check("first", manyTags)},
			{Config: config("second", manyTags), Check: check("second", manyTags)},
		},
	}
}
