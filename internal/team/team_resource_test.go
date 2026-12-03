package team_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/team"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The team tests: TestAccTeam_<case> runs against a real Coolify, TestTeam_<case> against the
// Coolify emulator. They change the CI team's build server fallback and set it back to Coolify's
// default (true) at the end. Image scanning on new servers is in settings_test.go (it only presets
// the forms of the Coolify UI, so the servers of other tests keep scanning off).

const teamAddr = "coolify_team.test"

func TestAccTeam_basic(t *testing.T)      { tfresource.Test(t, testTeamBasic(t)) }
func TestAccTeam_update(t *testing.T)     { tfresource.Test(t, testTeamUpdate(t, false)) }
func TestAccTeam_import(t *testing.T)     { tfresource.Test(t, testTeamImport(t)) }
func TestAccTeam_disappears(t *testing.T) { tfresource.Test(t, testTeamDisappears(t)) }
func TestAccTeam_validation(t *testing.T) { tfresource.Test(t, testTeamValidation(t)) }

func TestTeam_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testTeamBasic(t))
}

func TestTeam_update(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testTeamUpdate(t, false))
}

// TestTeam_updateScanImages also turns image scanning on new servers on and off (emulator only).
func TestTeam_updateScanImages(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testTeamUpdate(t, true))
}

func TestTeam_import(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testTeamImport(t))
}

func TestTeam_disappears(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testTeamDisappears(t))
}

func TestTeam_validation(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testTeamValidation(t))
}

// TestTeam_replace: every change is an update in place.
func TestTeam_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, team.NewTeamResource()))
}

func TestTeam_schema(t *testing.T) {
	for name, attr := range acctest.ResourceSchema(t, team.NewTeamResource()).Attributes {
		if attr.IsSensitive() {
			t.Errorf("attribute %s is Sensitive", name)
		}
	}
}

var checkTeamMatchesAPI = func(t *testing.T) tfresource.TestCheckFunc {
	return acctest.CheckSettingsMatchAPI(t, teamAddr, (*client.Client).GetTeam)
}

// testTeamBasic: create changes only the configured setting, reads the team, the second plan is
// empty, and destroy leaves the team as it is.
func testTeamBasic(t *testing.T) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkTeamMatchesAPI(t),
		Steps: []tfresource.TestStep{
			{
				Config: testTeamConfig(`is_build_server_fallback_enabled = true`),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(teamAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(teamAddr, tfjsonpath.New("id"), knownvalue.StringExact("team")),
					statecheck.ExpectKnownValue(teamAddr, tfjsonpath.New("team_id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(teamAddr, tfjsonpath.New("name"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(teamAddr, tfjsonpath.New("personal_team"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(teamAddr, tfjsonpath.New("is_build_server_fallback_enabled"), knownvalue.Bool(true)),
				},
				Check: checkTeamMatchesAPI(t),
			},
		},
	}
}

// testTeamUpdate: the settings change in place; the last step sets Coolify's defaults again.
// scanImages also manages scan_images_on_new_servers, which needs Coolify v4.7.
func testTeamUpdate(t *testing.T, scanImages bool) tfresource.TestCase {
	step := func(fallback, scan bool, action plancheck.ResourceActionType) tfresource.TestStep {
		config := fmt.Sprintf("is_build_server_fallback_enabled = %t", fallback)
		checks := []statecheck.StateCheck{
			statecheck.ExpectKnownValue(teamAddr, tfjsonpath.New("id"), knownvalue.StringExact("team")),
			statecheck.ExpectKnownValue(teamAddr, tfjsonpath.New("is_build_server_fallback_enabled"), knownvalue.Bool(fallback)),
		}
		if scanImages {
			config += fmt.Sprintf("\n  scan_images_on_new_servers = %t", scan)
			checks = append(checks, statecheck.ExpectKnownValue(teamAddr, tfjsonpath.New("scan_images_on_new_servers"), knownvalue.Bool(scan)))
		}
		return tfresource.TestStep{
			Config: testTeamConfig(config),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(teamAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: checks,
			Check:             checkTeamMatchesAPI(t),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkTeamMatchesAPI(t),
		Steps: []tfresource.TestStep{
			step(true, false, plancheck.ResourceActionCreate),
			step(false, scanImages, plancheck.ResourceActionUpdate),
			step(true, false, plancheck.ResourceActionUpdate),
		},
	}
}

// testTeamImport: import with the ID "team" gives the same state as the create.
func testTeamImport(t *testing.T) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkTeamMatchesAPI(t),
		Steps: []tfresource.TestStep{
			{Config: testTeamConfig(`is_build_server_fallback_enabled = true`)},
			{
				ResourceName:                         teamAddr,
				ImportState:                          true,
				ImportStateId:                        "team",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "id",
			},
		},
	}
}

// testTeamDisappears: a setting changed outside Terraform shows as an update, and the next apply
// sets it again. (Coolify cannot delete the team of the token: this is the drift check.)
func testTeamDisappears(t *testing.T) tfresource.TestCase {
	config := testTeamConfig(`is_build_server_fallback_enabled = true`)
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkTeamMatchesAPI(t),
		Steps: []tfresource.TestStep{
			{
				Config: config,
				Check: func(*terraform.State) error {
					_, err := acctest.Client(t).UpdateTeam(t.Context(), map[string]any{"is_build_server_fallback_enabled": false})
					return err
				},
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(teamAddr, plancheck.ResourceActionUpdate)},
				},
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(teamAddr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(teamAddr, tfjsonpath.New("is_build_server_fallback_enabled"), knownvalue.Bool(true)),
				},
				Check: checkTeamMatchesAPI(t),
			},
		},
	}
}

// testTeamValidation: the import ID is fixed.
func testTeamValidation(t *testing.T) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config:        testTeamConfig(""),
				ResourceName:  teamAddr,
				ImportState:   true,
				ImportStateId: "0",
				ExpectError:   acctest.ErrorText(`Import the team with the ID "team"`),
			},
		},
	}
}

func testTeamConfig(body string) string {
	return fmt.Sprintf(`
resource "coolify_team" "test" {
  %s
}
`, body)
}
