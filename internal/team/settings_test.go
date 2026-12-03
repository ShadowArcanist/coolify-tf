package team_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// More team cases: image scanning on new servers (each value, drift, and what it does to a server
// that the API adds) and the coolify_team data source next to the resource.

func TestAccTeam_scanImages(t *testing.T) {
	acctest.SkipBelow(t, "4.7.0")
	tfresource.Test(t, testTeamScanImages(t))
}

func TestAccTeam_dataSource(t *testing.T) { tfresource.Test(t, testTeamWithDataSource(t)) }

func TestTeam_scanImages(t *testing.T) {
	acctest.NewServerTestEmulator(t)
	tfresource.UnitTest(t, testTeamScanImages(t))
}

func TestTeam_dataSource(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testTeamWithDataSource(t))
}

// checkTeamAPI compares the settings of the team in the API with the values.
func checkTeamAPI(t *testing.T, want map[string]bool) tfresource.TestCheckFunc {
	return func(*terraform.State) error {
		got, err := acctest.Client(t).GetTeam(t.Context())
		if err != nil {
			return err
		}
		for name, value := range want {
			v, present, err := got.Bool(name)
			if err != nil || !present || v == nil || *v != value {
				return fmt.Errorf("API %s = %v (present %t, %v), want %t", name, v, present, err, value)
			}
		}
		return nil
	}
}

// checkServerScanning expects that the server "test" has image scanning off: the team setting
// only presets the forms of the Coolify UI (app/Livewire/Server/New/Concerns/SetsImageScanning.php).
func checkServerScanning(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources["coolify_server.test"]
		if !ok {
			return fmt.Errorf("coolify_server.test not in state")
		}
		setting, err := acctest.Client(t).GetServerSetting(t.Context(), rs.Primary.Attributes["uuid"], "image-scanning")
		if err != nil {
			return err
		}
		if on, _ := setting["is_image_scan_enabled"].(bool); on {
			return fmt.Errorf("the new server has image scanning on")
		}
		return nil
	}
}

// testTeamScanImages: scan_images_on_new_servers on with a new server (which keeps scanning off),
// a change outside Terraform that the next apply undoes, and off again (Coolify's default).
func testTeamScanImages(t *testing.T) tfresource.TestCase {
	on := testTeamConfig("is_build_server_fallback_enabled = true\n  scan_images_on_new_servers       = true") +
		acctest.ServerConfig(t, tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc"), `proxy_type = "NONE"`)
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkTeamMatchesAPI(t),
		Steps: []tfresource.TestStep{
			{
				Config: on,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(teamAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(teamAddr, tfjsonpath.New("scan_images_on_new_servers"), knownvalue.Bool(true)),
				},
				Check: tfresource.ComposeTestCheckFunc(checkTeamMatchesAPI(t),
					checkTeamAPI(t, map[string]bool{"scan_images_on_new_servers": true}), checkServerScanning(t)),
			},
			{
				Config: on,
				Check: func(*terraform.State) error {
					_, err := acctest.Client(t).UpdateTeam(t.Context(), map[string]any{"scan_images_on_new_servers": false})
					return err
				},
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(teamAddr, plancheck.ResourceActionUpdate)},
				},
				ExpectNonEmptyPlan: true,
			},
			{
				Config: on,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(teamAddr, plancheck.ResourceActionUpdate)},
				},
				Check: checkTeamAPI(t, map[string]bool{"scan_images_on_new_servers": true}),
			},
			{
				Config: testTeamConfig("is_build_server_fallback_enabled = true\n  scan_images_on_new_servers       = false"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(teamAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: tfresource.ComposeTestCheckFunc(checkTeamMatchesAPI(t),
					checkTeamAPI(t, map[string]bool{"scan_images_on_new_servers": false, "is_build_server_fallback_enabled": true})),
			},
		},
	}
}

// testTeamWithDataSource: the coolify_team data source, read after the resource, has the values
// that the resource set (each value of the build server fallback, back to Coolify's default).
func testTeamWithDataSource(t *testing.T) tfresource.TestCase {
	step := func(fallback bool, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testTeamConfig(fmt.Sprintf("is_build_server_fallback_enabled = %t", fallback)) + `
data "coolify_team" "test" {
  depends_on = [coolify_team.test]
}
`,
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(teamAddr, action)},
			},
			ConfigStateChecks: append(acctest.SameAs("data.coolify_team.test", teamAddr,
				"name", "description", "personal_team", "is_build_server_fallback_enabled", "scan_images_on_new_servers"),
				statecheck.CompareValuePairs("data.coolify_team.test", tfjsonpath.New("id"), teamAddr, tfjsonpath.New("team_id"), compare.ValuesSame()),
				statecheck.ExpectKnownValue("data.coolify_team.test", tfjsonpath.New("is_build_server_fallback_enabled"), knownvalue.Bool(fallback)),
			),
			Check: tfresource.ComposeTestCheckFunc(checkTeamMatchesAPI(t),
				checkTeamAPI(t, map[string]bool{"is_build_server_fallback_enabled": fallback})),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkTeamMatchesAPI(t),
		Steps: []tfresource.TestStep{
			step(false, plancheck.ResourceActionCreate),
			step(true, plancheck.ResourceActionUpdate),
		},
	}
}
