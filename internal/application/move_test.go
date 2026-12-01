package application_test

import (
	"fmt"
	"net/url"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/emulator"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestAccApplication_move(t *testing.T) { tfresource.Test(t, testApplicationMove(t, nil)) }
func TestAccApplication_deleteOptions(t *testing.T) {
	tfresource.Test(t, testApplicationDeleteOptions(t, nil))
}

// TestApplication_move also checks the environment that Coolify has (the API returns only its id).
func TestApplication_move(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationMove(t, emu))
}

// TestApplication_deleteOptions also checks the query options of the DELETE.
func TestApplication_deleteOptions(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationDeleteOptions(t, emu))
}

// moveConfig is the application in the environment env (a reference) of the project project (a
// reference), next to a second environment of the test project and a second project.
func moveConfig(names [3]string, projectRef, envRef string) string {
	return acctest.PlacementConfig(names[0]) + fmt.Sprintf(`
resource "coolify_project_environment" "staging" {
  project_uuid = coolify_project.test.uuid
  name         = "staging"
}

resource "coolify_project" "other" {
  name = %q
}

data "coolify_project_environment" "other" {
  project_uuid = coolify_project.other.uuid
  name         = "production"
}

resource "coolify_application" "test" {
  project_uuid     = %s.uuid
  environment_uuid = %s.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
  name             = %q
%s}
`, names[1], projectRef, envRef, names[2], acctest.NginxBlock(""))
}

// testApplicationMove: another environment of the project, then an environment of another project,
// move the application in place (same uuid). An environment that is not in the project is refused
// before anything moves.
func testApplicationMove(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	names := [3]string{tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")}
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(projectRef, envRef string, action plancheck.ResourceActionType) tfresource.TestStep {
		s := fieldStep(t, moveConfig(names, projectRef, envRef), action, sameUUID.AddStateValue(applicationAddr, tfjsonpathUUID), nil, nil)
		s.ConfigStateChecks = append(s.ConfigStateChecks,
			statecheck.CompareValuePairs(applicationAddr, tfjsonpath.New("project_uuid"), projectRef, tfjsonpathUUID, compare.ValuesSame()),
			statecheck.CompareValuePairs(applicationAddr, tfjsonpath.New("environment_uuid"), envRef, tfjsonpathUUID, compare.ValuesSame()))
		if emu != nil {
			s.Check = tfresource.ComposeTestCheckFunc(s.Check, func(st *terraform.State) error {
				a := st.RootModule().Resources[applicationAddr].Primary.Attributes
				if got := emu.ApplicationEnvironment(a["uuid"]); got != a["environment_uuid"] {
					return fmt.Errorf("Coolify has the application in the environment %s, want %s", got, a["environment_uuid"])
				}
				return nil
			})
		}
		return s
	}
	return applicationCase(t,
		step("coolify_project.test", "data.coolify_project_environment.production", plancheck.ResourceActionCreate),
		step("coolify_project.test", "coolify_project_environment.staging", plancheck.ResourceActionUpdate),
		tfresource.TestStep{
			Config:      moveConfig(names, "coolify_project.test", "data.coolify_project_environment.other"),
			ExpectError: acctest.ErrorText("Environment not in the project"),
		},
		step("coolify_project.other", "data.coolify_project_environment.other", plancheck.ResourceActionUpdate),
	)
}

// testApplicationDeleteOptions: the destroy options default to keeping the volumes and change in
// place; with emu, the DELETE carries them.
func testApplicationDeleteOptions(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	defaults := map[string]knownvalue.Check{
		"delete_configurations": knownvalue.Bool(true), "delete_volumes": knownvalue.Bool(false), "docker_cleanup": knownvalue.Bool(true),
		"delete_connected_networks": knownvalue.Bool(true), "delete_backups": knownvalue.Bool(false),
	}
	c := applicationCase(t,
		fieldStep(t, acctest.ApplicationConfig(project, acctest.NginxBlock("")), plancheck.ResourceActionCreate,
			sameUUID.AddStateValue(applicationAddr, tfjsonpathUUID), defaults, nil),
		fieldStep(t, acctest.ApplicationConfig(project, acctest.NginxBlock("")+"  delete_volumes = true\n  docker_cleanup = false\n"),
			plancheck.ResourceActionUpdate, sameUUID.AddStateValue(applicationAddr, tfjsonpathUUID),
			map[string]knownvalue.Check{"delete_volumes": knownvalue.Bool(true), "docker_cleanup": knownvalue.Bool(false)}, nil),
	)
	if emu != nil {
		destroyed := c.CheckDestroy
		c.CheckDestroy = func(s *terraform.State) error {
			want := url.Values{"delete_configurations": {"true"}, "delete_volumes": {"true"}, "docker_cleanup": {"false"},
				"delete_connected_networks": {"true"}, "delete_backups": {"false"}}
			got := emu.ApplicationDeleteOptions(s.RootModule().Resources[applicationAddr].Primary.Attributes["uuid"])
			if got.Encode() != want.Encode() {
				return fmt.Errorf("DELETE options %s, want %s", got.Encode(), want.Encode())
			}
			return destroyed(s)
		}
	}
	return c
}
