package tag_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/tag"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The random test renames one tag to strange and random names (acctest.RandomTexts). Tag names have
// no character rules, only Coolify's normalization (lower case, strip_tags, trim): a name that the
// validators accept must come back as it was configured; a refused one must fail at plan time.

func TestAccTag_random(t *testing.T) { tfresource.Test(t, testTagRandom(t)) }

func TestTag_random(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testTagRandom(t))
}

func testTagRandom(t *testing.T) tfresource.TestCase {
	r := acctest.Rand(t)
	names := acctest.RandomTexts(t, r, acctest.AnyText, 255-len("tfacc-"))
	// Most random names are lower case: upper case is refused, and StrangeTexts have some.
	for i, name := range names {
		if !slices.Contains(acctest.StrangeTexts, name) && r.IntN(4) > 0 {
			names[i] = strings.ToLower(name)
		}
	}
	fields := []acctest.RandomField{{Name: "name", Validators: acctest.StringValidators(t, tag.NewTagResource(), "name"),
		Initial: tfacctest.RandomWithPrefix("tfacc"), Texts: acctest.Prefixed(names)}}
	config := func(v map[string]string) string {
		return "resource \"coolify_tag\" \"test\" {\n" + acctest.Attribute("name", v["name"]) + "}\n"
	}
	check := func(v map[string]string) tfresource.TestCheckFunc {
		return func(s *terraform.State) error {
			uuid := s.RootModule().Resources[tagAddr].Primary.Attributes["uuid"]
			tags, err := acctest.Client(t).ListTags(t.Context())
			if err != nil {
				return err
			}
			for _, tag := range tags {
				if tag.UUID == uuid {
					return acctest.CheckValues(v, map[string]*string{"name": &tag.Name})
				}
			}
			return fmt.Errorf("tag %s is not in the list", uuid)
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckTagDestroyed(t),
		Steps:                    acctest.RandomSteps(t, r, tagAddr, fields, config, check),
	}
}
