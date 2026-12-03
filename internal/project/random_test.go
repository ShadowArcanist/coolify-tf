package project_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/project"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The random tests send strange and random names and descriptions (acctest.RandomTexts): a text
// that the validators accept must come back from Coolify as it was configured, with an empty plan
// after the apply; a text that they refuse must fail at plan time. COOLIFY_TEST_SEED repeats a run.

func TestAccProject_random(t *testing.T) { tfresource.Test(t, testProjectRandom(t)) }

func TestProject_random(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testProjectRandom(t))
}

func TestAccProjectEnvironment_random(t *testing.T) {
	tfresource.Test(t, testProjectEnvironmentRandom(t))
}

func TestProjectEnvironment_random(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testProjectEnvironmentRandom(t))
}

func testProjectRandom(t *testing.T) tfresource.TestCase {
	r := acctest.Rand(t)
	res := project.NewProjectResource()
	fields := []acctest.RandomField{
		{Name: "name", Validators: acctest.StringValidators(t, res, "name"), Initial: tfacctest.RandomWithPrefix("tfacc"),
			Texts: acctest.Prefixed(acctest.RandomTexts(t, r, acctest.NameText, 255-len("tfacc-")))},
		{Name: "description", Validators: acctest.StringValidators(t, res, "description"),
			Texts: acctest.RandomTexts(t, r, acctest.DescriptionText, 255)},
	}
	config := func(v map[string]string) string {
		return "resource \"coolify_project\" \"test\" {\n" + acctest.Attribute("name", v["name"]) + acctest.Attribute("description", v["description"]) + "}\n"
	}
	check := func(v map[string]string) tfresource.TestCheckFunc {
		return func(s *terraform.State) error {
			uuid, err := projectUUIDFromState(s)
			if err != nil {
				return err
			}
			p, err := acctest.Client(t).GetProject(t.Context(), uuid)
			if err != nil {
				return err
			}
			return acctest.CheckValues(v, map[string]*string{"name": &p.Name, "description": p.Description})
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckProjectDestroyed(t),
		Steps:                    acctest.RandomSteps(t, r, projectAddr, fields, config, check),
	}
}

// testProjectEnvironmentRandom: environment names must be lower case, so most random names are.
func testProjectEnvironmentRandom(t *testing.T) tfresource.TestCase {
	r := acctest.Rand(t)
	res := project.NewProjectEnvironmentResource()
	names := acctest.RandomTexts(t, r, acctest.NameText, 255)
	for i, name := range names {
		if !slices.Contains(acctest.StrangeTexts, name) {
			names[i] = strings.ToLower(name)
		}
	}
	fields := []acctest.RandomField{
		{Name: "name", Validators: acctest.StringValidators(t, res, "name"), Initial: "tfacc-staging", Texts: names},
		{Name: "description", Validators: acctest.StringValidators(t, res, "description"),
			Texts: acctest.RandomTexts(t, r, acctest.DescriptionText, 255)},
	}
	projectName := tfacctest.RandomWithPrefix("tfacc")
	config := func(v map[string]string) string {
		return acctest.ProjectConfig(projectName, "") + "resource \"coolify_project_environment\" \"test\" {\n" +
			"  project_uuid = coolify_project.test.uuid\n" + acctest.Attribute("name", v["name"]) + acctest.Attribute("description", v["description"]) + "}\n"
	}
	check := func(v map[string]string) tfresource.TestCheckFunc {
		return func(s *terraform.State) error {
			attrs := s.RootModule().Resources[projectEnvironmentAddr].Primary.Attributes
			e, err := acctest.Client(t).GetEnvironment(t.Context(), attrs["project_uuid"], attrs["uuid"])
			if err != nil {
				return err
			}
			return acctest.CheckValues(v, map[string]*string{"name": &e.Name, "description": e.Description})
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckProjectEnvironmentDestroyed(t),
		Steps:                    acctest.RandomSteps(t, r, projectEnvironmentAddr, fields, config, check),
	}
}
