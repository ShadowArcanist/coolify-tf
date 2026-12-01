package service_test

import (
	"fmt"
	"maps"
	"regexp"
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

func TestAccService_settings(t *testing.T)       { tfresource.Test(t, testServiceSettings(t)) }
func TestAccService_domainConflict(t *testing.T) { tfresource.Test(t, testServiceDomainConflict(t)) }
func TestAccService_move(t *testing.T)           { tfresource.Test(t, testServiceMove(t, nil)) }

func TestService_settings(t *testing.T) { serviceEmulatorTest(t, testServiceSettings) }
func TestService_domainConflict(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testServiceDomainConflict(t))
}
func TestService_move(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServiceMove(t, emu))
}

// testServiceSettings: the flags are set on create (include_coolify_default_variables with a PATCH
// right after), change in place, and keep their values when they leave the config.
func testServiceSettings(t *testing.T) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	flags := func(v bool) string {
		return fmt.Sprintf("  is_container_label_escape_enabled = %t\n  redact_all_env_values_in_logs = %t\n  include_coolify_default_variables = %t\n", v, v, v)
	}
	step := func(body string, action plancheck.ResourceActionType, v bool) tfresource.TestStep {
		return tfresource.TestStep{
			Config: acctest.ServiceConfig(project, `  type = "it-tools"`+"\n"+body),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serviceAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(serviceAddr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(serviceAddr, tfjsonpath.New("is_container_label_escape_enabled"), knownvalue.Bool(v)),
				statecheck.ExpectKnownValue(serviceAddr, tfjsonpath.New("redact_all_env_values_in_logs"), knownvalue.Bool(v)),
				statecheck.ExpectKnownValue(serviceAddr, tfjsonpath.New("include_coolify_default_variables"), knownvalue.Bool(v)),
			},
			Check: testCheckServiceFlagsMatchAPI(t),
		}
	}
	return serviceCase(t,
		step(flags(false), plancheck.ResourceActionCreate, false),
		step(flags(true), plancheck.ResourceActionUpdate, true),
		// Without the flags in the config, Coolify keeps them and the plan is empty.
		tfresource.TestStep{Config: acctest.ServiceConfig(project, `  type = "it-tools"`), PlanOnly: true},
	)
}

// testCheckServiceFlagsMatchAPI compares the flags of the state with a GET from the API.
func testCheckServiceFlagsMatchAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[serviceAddr].Primary.Attributes
		service, err := acctest.Client(t).GetService(t.Context(), attrs["uuid"])
		if err != nil {
			return err
		}
		for attr, v := range map[string]*bool{"is_container_label_escape_enabled": service.IsContainerLabelEscapeEnabled,
			"redact_all_env_values_in_logs": service.RedactAllEnvValuesInLogs, "include_coolify_default_variables": service.IncludeCoolifyDefaultVariables} {
			if v == nil || attrs[attr] != fmt.Sprint(*v) {
				return fmt.Errorf("state %s = %q, API %v", attr, attrs[attr], v)
			}
		}
		return nil
	}
}

// testServiceDomainConflict: a URL that another service uses is refused with the conflict, and
// set with force_domain_override = true.
func testServiceDomainConflict(t *testing.T) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	url := fmt.Sprintf("https://%s.example.com", project)
	config := func(force string) string {
		return acctest.ServiceConfig(project, composeBody("", url)) + fmt.Sprintf(`
resource "coolify_service" "second" {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
  depends_on       = [coolify_service.test]
%s
%s
}
`, force, composeBody("", url))
	}
	return serviceCase(t,
		tfresource.TestStep{Config: acctest.ServiceConfig(project, composeBody("", url))},
		tfresource.TestStep{
			Config:      config(""),
			ExpectError: regexp.MustCompile(`(?s)HTTP 409: Domain conflicts detected.*already in use by service.*force_domain_override = true`),
		},
		tfresource.TestStep{
			Config: config("  force_domain_override = true"),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("coolify_service.second", tfjsonpath.New("urls").AtMapKey("web"), knownvalue.StringExact(url)),
				statecheck.ExpectKnownValue("coolify_service.second", tfjsonpath.New("force_domain_override"), knownvalue.Bool(true)),
			},
		},
	)
}

// testServiceMove: a new environment, also of another project, moves the service (same uuid). emu
// checks the environment in the emulator (nil against a real Coolify).
func testServiceMove(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	project, other := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	config := func(projectRef, env string) string {
		return acctest.PlacementConfig(project) + fmt.Sprintf(`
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

resource "coolify_service" "test" {
  project_uuid     = %s.uuid
  environment_uuid = %s.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
  type             = "it-tools"
}
`, other, projectRef, env)
	}
	step := func(projectRef, env string, action plancheck.ResourceActionType) tfresource.TestStep {
		s := tfresource.TestStep{
			Config: config(projectRef, env),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serviceAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{sameUUID.AddStateValue(serviceAddr, tfjsonpath.New("uuid"))},
		}
		if emu != nil {
			s.Check = func(st *terraform.State) error {
				a := st.RootModule().Resources[serviceAddr].Primary.Attributes
				if got := emu.Environment(a["uuid"]); got != a["environment_uuid"] {
					return fmt.Errorf("the service is in environment %s in Coolify, want %s", got, a["environment_uuid"])
				}
				return nil
			}
		}
		return s
	}
	return serviceCase(t,
		step("coolify_project.test", "data.coolify_project_environment.production", plancheck.ResourceActionCreate),
		step("coolify_project.test", "coolify_project_environment.staging", plancheck.ResourceActionUpdate),
		step("coolify_project.other", "data.coolify_project_environment.other", plancheck.ResourceActionUpdate),
		tfresource.TestStep{
			Config:      config("coolify_project.test", "data.coolify_project_environment.other"),
			ExpectError: regexp.MustCompile(`Project changed without the environment`),
		},
		// The destroy at the end runs with this config.
		step("coolify_project.other", "data.coolify_project_environment.other", plancheck.ResourceActionNoop),
	)
}

// TestService_deleteOptions: a destroy keeps the volumes and backups by default and sends every
// option; a changed option changes only the state and counts at the destroy.
func TestService_deleteOptions(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	project := tfacctest.RandomWithPrefix("tfacc")
	config := func(body string) string { return acctest.ServiceConfig(project, `  type = "it-tools"`+"\n"+body) }
	var uuids []string
	remember := func(s *terraform.State) error {
		uuids = append(uuids, s.RootModule().Resources[serviceAddr].Primary.Attributes["uuid"])
		return nil
	}
	expect := func(i int, want map[string]bool) tfresource.TestCheckFunc {
		return func(*terraform.State) error {
			if got := emu.DeleteOptions(uuids[i]); !maps.Equal(got, want) {
				return fmt.Errorf("delete options of %s = %v, want %v", uuids[i], got, want)
			}
			return nil
		}
	}
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{Config: config(""), Check: remember},
			// Without the service in the config, the destroy sends the defaults.
			{Config: acctest.PlacementConfig(project), Check: expect(0, map[string]bool{"delete_volumes": false, "delete_backups": false,
				"delete_configurations": true, "docker_cleanup": true, "delete_connected_networks": true})},
			{Config: config(""), Check: remember},
			{
				Config: config("  delete_volumes = true\n  delete_connected_networks = false\n"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serviceAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{Config: acctest.PlacementConfig(project), Check: expect(1, map[string]bool{"delete_volumes": true, "delete_backups": false,
				"delete_configurations": true, "docker_cleanup": true, "delete_connected_networks": false})},
		},
	})
}
