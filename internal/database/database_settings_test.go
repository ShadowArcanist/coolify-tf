package database_test

import (
	"fmt"
	"maps"
	"os"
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

// The settings that only the update accepts, the connection URLs, the move to another environment
// and the delete options are shared by all types: the cases run for PostgreSQL (and the settings
// also for SQLite, which has no public port).

func TestAccPostgresql_settings(t *testing.T) {
	tfresource.Test(t, testDatabaseSettings(t, postgresqlType))
}
func TestAccSqlite_settings(t *testing.T) { tfresource.Test(t, testDatabaseSettings(t, sqliteType)) }
func TestAccPostgresql_logDrain(t *testing.T) {
	tfresource.Test(t, testDatabaseLogDrain(t, postgresqlType))
}
func TestAccPostgresql_move(t *testing.T) {
	tfresource.Test(t, testDatabaseMove(t, postgresqlType, nil))
}
func TestAccPostgresql_readSensitive(t *testing.T) {
	if os.Getenv(envTestReadSensitive) == "" {
		t.Skipf("the CI token cannot read secrets: set %s=1 for a token with read:sensitive", envTestReadSensitive)
	}
	tfresource.Test(t, testDatabaseReadSensitive(t, postgresqlType))
}

func TestPostgresql_settings(t *testing.T) {
	databaseEmulatorTest(t, postgresqlType, testDatabaseSettings)
}
func TestSqlite_settings(t *testing.T) { databaseEmulatorTest(t, sqliteType, testDatabaseSettings) }
func TestPostgresql_logDrain(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testDatabaseLogDrain(t, postgresqlType))
}
func TestPostgresql_move(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testDatabaseMove(t, postgresqlType, emu))
}
func TestPostgresql_readSensitive(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).AllowReadSensitive()
	tfresource.UnitTest(t, testDatabaseReadSensitive(t, postgresqlType))
}

// envTestReadSensitive says that the token of the acceptance tests has read:sensitive (or root).
const envTestReadSensitive = "COOLIFY_TEST_READ_SENSITIVE"

// testDatabaseSettings: the update-only settings are sent with a PATCH after the create, change in
// place, and keep their values when they leave the config.
func testDatabaseSettings(t *testing.T, d databaseType) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	settings := func(enabled bool, interval, startPeriod, timeout int, redact, include bool) string {
		body := fmt.Sprintf(`
  health_check_enabled              = %t
  health_check_interval             = %d
  health_check_timeout              = 10
  health_check_retries              = 3
  health_check_start_period         = %d
  redact_all_env_values_in_logs     = %t
  include_coolify_default_variables = %t
`, enabled, interval, startPeriod, redact, include)
		if d.kind.Public {
			body += fmt.Sprintf("  public_port_timeout = %d\n", timeout)
		}
		return body
	}
	check := func(enabled bool, interval int64, redact bool) []statecheck.StateCheck {
		return []statecheck.StateCheck{
			sameUUID.AddStateValue(d.addr(), tfjsonpath.New("uuid")),
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("health_check_enabled"), knownvalue.Bool(enabled)),
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("health_check_interval"), knownvalue.Int64Exact(interval)),
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("health_check_retries"), knownvalue.Int64Exact(3)),
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("redact_all_env_values_in_logs"), knownvalue.Bool(redact)),
		}
	}
	step := func(body string, action plancheck.ResourceActionType, checks []statecheck.StateCheck) tfresource.TestStep {
		return tfresource.TestStep{
			Config: d.config(project, body),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(d.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: checks,
			Check:             testCheckDatabaseMatchesAPI(t, d),
		}
	}
	return d.testCase(t,
		step(settings(false, 30, 0, 7200, false, true), plancheck.ResourceActionCreate, check(false, 30, false)),
		step(settings(true, 20, 10, 600, true, false), plancheck.ResourceActionUpdate, check(true, 20, true)),
		// Without the settings in the config, Coolify keeps them and the plan is empty.
		tfresource.TestStep{Config: d.config(project, ""), PlanOnly: true},
	)
}

// testDatabaseLogDrain: is_log_drain_enabled = true needs a log drain on the server; the CI server
// has none (enabling one needs the deploy permission), so Coolify refuses it.
func testDatabaseLogDrain(t *testing.T, d databaseType) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	return d.testCase(t,
		tfresource.TestStep{
			Config:      d.config(project, "  is_log_drain_enabled = true\n"),
			ExpectError: regexp.MustCompile(`Log drain is not enabled on the server`),
		},
		// The database exists (tainted): the next apply replaces it; the destroy runs with this config.
		tfresource.TestStep{
			Config: d.config(project, "  is_log_drain_enabled = false\n"),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("is_log_drain_enabled"), knownvalue.Bool(false)),
			},
		},
	)
}

// testDatabaseMove: a new environment, also of another project, moves the database (same uuid); a
// new project with the same environment is refused at plan time. emu checks the environment in the
// emulator (nil against a real Coolify).
func testDatabaseMove(t *testing.T, d databaseType, emu *emulator.Emulator) tfresource.TestCase {
	project, other := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	extra := fmt.Sprintf(`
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
`, other)
	// config places the database in the environment env of the project projectRef.
	config := func(projectRef, env string) string {
		return acctest.PlacementConfig(project) + extra + fmt.Sprintf(`
resource %q "test" {
  project_uuid     = %s.uuid
  environment_uuid = %s.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
}
`, d.resource, projectRef, env)
	}
	step := func(projectRef, env string, action plancheck.ResourceActionType) tfresource.TestStep {
		s := tfresource.TestStep{
			Config: config(projectRef, env),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(d.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{sameUUID.AddStateValue(d.addr(), tfjsonpath.New("uuid"))},
		}
		if emu != nil {
			s.Check = func(st *terraform.State) error {
				a := st.RootModule().Resources[d.addr()].Primary.Attributes
				if got := emu.Environment(a["uuid"]); got != a["environment_uuid"] {
					return fmt.Errorf("the database is in environment %s in Coolify, want %s", got, a["environment_uuid"])
				}
				return nil
			}
		}
		return s
	}
	return d.testCase(t,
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

// testDatabaseReadSensitive: with a token that has read:sensitive, the password that Coolify
// generates and the connection URL are read into the state; with the write-only password the state
// holds none.
func testDatabaseReadSensitive(t *testing.T, d databaseType) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	return d.testCase(t,
		tfresource.TestStep{
			Config: d.config(project, ""),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New(d.secret), knownvalue.NotNull()),
				statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("internal_db_url"), knownvalue.NotNull()),
				statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("external_db_url"), knownvalue.Null()),
			},
		},
		tfresource.TestStep{
			Config: d.config(project, fmt.Sprintf("  %s_wo = \"first-Password-1\"\n  %s_wo_version = 1\n", d.secret, d.secret)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(d.addr(), plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New(d.secret), knownvalue.Null()),
				statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("internal_db_url"), knownvalue.NotNull()),
			},
		},
	)
}

// TestPostgresql_deleteOptions: a destroy keeps the volumes and backups by default and sends every
// option; a changed option changes only the state and counts at the destroy.
func TestPostgresql_deleteOptions(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	project := tfacctest.RandomWithPrefix("tfacc")
	var uuids []string
	remember := func(s *terraform.State) error {
		uuids = append(uuids, s.RootModule().Resources[postgresqlType.addr()].Primary.Attributes["uuid"])
		return nil
	}
	expect := func(uuid string, want map[string]bool) error {
		if got := emu.DeleteOptions(uuid); !maps.Equal(got, want) {
			return fmt.Errorf("delete options of %s = %v, want %v", uuid, got, want)
		}
		return nil
	}
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config: postgresqlType.config(project, ""),
				Check:  remember,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(postgresqlType.addr(), tfjsonpath.New("delete_volumes"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(postgresqlType.addr(), tfjsonpath.New("delete_backups"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(postgresqlType.addr(), tfjsonpath.New("delete_configurations"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(postgresqlType.addr(), tfjsonpath.New("docker_cleanup"), knownvalue.Bool(true)),
				},
			},
			// Without the database in the config, the destroy sends the defaults.
			{Config: acctest.PlacementConfig(project), Check: func(*terraform.State) error {
				return expect(uuids[0], map[string]bool{"delete_volumes": false, "delete_backups": false, "delete_configurations": true,
					"docker_cleanup": true, "delete_connected_networks": false})
			}},
			{Config: postgresqlType.config(project, ""), Check: remember},
			{
				Config: postgresqlType.config(project, "  delete_volumes = true\n  docker_cleanup = false\n"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(postgresqlType.addr(), plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: func(*terraform.State) error {
					if got := emu.DeleteOptions(uuids[1]); got != nil {
						return fmt.Errorf("the database was deleted (%v), want only a state change", got)
					}
					return nil
				},
			},
			{Config: acctest.PlacementConfig(project), Check: func(*terraform.State) error {
				return expect(uuids[1], map[string]bool{"delete_volumes": true, "delete_backups": false, "delete_configurations": true,
					"docker_cleanup": false, "delete_connected_networks": false})
			}},
		},
	})
}
