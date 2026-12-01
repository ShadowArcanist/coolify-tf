package serversetting_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The field cases set the log drain and Sentinel fields that the shared cases leave out: the
// custom Fluent Bit drain (with its write-only pair and Coolify's refusals) and the New Relic key,
// the Sentinel debug flag, intervals, retention, URL and token. The server is never validated, so
// Coolify starts no drain or Sentinel on it.

func TestAccServerLogDrain_custom(t *testing.T) { accTest(t, logDrainType, testLogDrainCustom) }
func TestAccServerSentinel_fields(t *testing.T) { accTest(t, sentinelType, testSentinelFields) }

func TestServerLogDrain_custom(t *testing.T) { emulatorRejectTest(t, logDrainType, testLogDrainCustom) }
func TestServerSentinel_fields(t *testing.T) { emulatorTest(t, sentinelType, testSentinelFields) }

// A custom log drain needs the forward input that the containers send their logs to (Coolify
// v4.7.7 and newer refuse a config without it).
const (
	fluentBitConfig = `[INPUT]
    Name   forward
    Listen 0.0.0.0
    Port   24224

[OUTPUT]
    Name  stdout
    Match *`
	fluentBitConfig2 = `[INPUT]
    Name forward

[OUTPUT]
    Name  null
    Match tfacc.*`
	fluentBitParser = `[PARSER]
    Name   tfacc
    Format json`
	fluentBitParser2 = `[MULTILINE_PARSER]
    Name tfacc-multiline
    Type regex`
)

// checkHiddenWithAPI compares the hidden fields and secrets that the API returns (only to tokens
// with read:sensitive) with what the test sent.
func checkHiddenWithAPI(t *testing.T, s settingType, want map[string]string) tfresource.TestCheckFunc {
	return func(st *terraform.State) error {
		uuid, err := serverUUID(st)
		if err != nil {
			return err
		}
		setting, err := acctest.Client(t).GetServerSetting(t.Context(), uuid, s.path)
		if err != nil {
			return err
		}
		for field, value := range want {
			if got, returned := setting[field]; returned && got != value {
				return fmt.Errorf("%s: API %q, sent %q", field, got, value)
			}
		}
		return nil
	}
}

// testLogDrainCustom: the custom drain with its config in the state, then with the write-only
// config (and turned off); Coolify refuses a denied plugin and a config without the forward input.
func testLogDrainCustom(t *testing.T, s settingType) tfresource.TestCase {
	first := fmt.Sprintf(`  is_logdrain_custom_enabled    = true
  logdrain_custom_config        = %s
  logdrain_custom_config_parser = %s
  logdrain_newrelic_license_key = "tfacc-license-1"
`, acctest.HCLString(fluentBitConfig), acctest.HCLString(fluentBitParser))
	second := fmt.Sprintf(`  is_logdrain_custom_enabled                = false
  logdrain_custom_config_wo                 = %s
  logdrain_custom_config_wo_version         = 1
  logdrain_custom_config_parser             = %s
  logdrain_newrelic_license_key_wo          = "tfacc-license-2"
  logdrain_newrelic_license_key_wo_version  = 1
`, acctest.HCLString(fluentBitConfig2), acctest.HCLString(fluentBitParser2))
	refused := func(config, message string) tfresource.TestStep {
		return tfresource.TestStep{
			Config:      settingConfig(t, s, "  logdrain_custom_config = "+acctest.HCLString(config)+"\n"),
			ExpectError: acctest.ErrorText(message),
		}
	}
	withoutForward := refused("[OUTPUT]\n    Name  stdout\n    Match *", `it has no [INPUT] section with "Name forward"`)
	withoutForward.SkipFunc = acctest.Below(t, "4.7.7")
	return testCase(t,
		tfresource.TestStep{
			Config: settingConfig(t, s, first),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr(), plancheck.ResourceActionCreate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: settingChecks(s, map[string]knownvalue.Check{
				"is_logdrain_custom_enabled":    knownvalue.Bool(true),
				"logdrain_custom_config":        knownvalue.StringExact(fluentBitConfig),
				"logdrain_custom_config_parser": knownvalue.StringExact(fluentBitParser),
				"logdrain_newrelic_license_key": knownvalue.StringExact("tfacc-license-1"),
				"is_logdrain_newrelic_enabled":  knownvalue.Bool(false),
			}),
			Check: tfresource.ComposeTestCheckFunc(testCheckSettingMatchesAPI(t, s), checkHiddenWithAPI(t, s, map[string]string{
				"logdrain_custom_config": fluentBitConfig, "logdrain_custom_config_parser": fluentBitParser,
				"logdrain_newrelic_license_key": "tfacc-license-1",
			})),
		},
		tfresource.TestStep{
			Config: settingConfig(t, s, second),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr(), plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: settingChecks(s, map[string]knownvalue.Check{
				"is_logdrain_custom_enabled":               knownvalue.Bool(false),
				"logdrain_custom_config":                   knownvalue.Null(),
				"logdrain_custom_config_wo_version":        knownvalue.Int64Exact(1),
				"logdrain_custom_config_parser":            knownvalue.StringExact(fluentBitParser2),
				"logdrain_newrelic_license_key":            knownvalue.Null(),
				"logdrain_newrelic_license_key_wo_version": knownvalue.Int64Exact(1),
			}),
			Check: tfresource.ComposeTestCheckFunc(testCheckSettingMatchesAPI(t, s), checkHiddenWithAPI(t, s, map[string]string{
				"logdrain_custom_config": fluentBitConfig2, "logdrain_custom_config_parser": fluentBitParser2,
				"logdrain_newrelic_license_key": "tfacc-license-2",
			})),
		},
		refused("[INPUT]\n    Name forward\n\n[FILTER]\n    Name lua", "The logdrain custom config is not allowed: line 5 uses the lua plugin."),
		refused("@INCLUDE /etc/passwd\n[INPUT]\n    Name forward", "line 1 uses the @include directive."),
		withoutForward,
		tfresource.TestStep{Config: settingConfig(t, s, second)}, // the destroy at the end runs with this config
	)
}

// testSentinelFields: the Sentinel fields that the shared cases leave out, changed in place. The
// token goes write-only.
func testSentinelFields(t *testing.T, s settingType) tfresource.TestCase {
	body := func(debug bool, refresh, threshold, retention, geoip, version int) string {
		return fmt.Sprintf(`  is_sentinel_debug_enabled             = %t
  sentinel_metrics_refresh_rate_seconds = %d
  traffic_sample_threshold              = %d
  traffic_retention_1h_days             = %d
  geoip_refresh_days                    = %d
  sentinel_custom_url                   = "https://coolify-%[6]d.example.com"
  sentinel_token_wo                     = "tfacc-sentinel-token-%[6]d"
  sentinel_token_wo_version             = %[6]d
`, debug, refresh, threshold, retention, geoip, version)
	}
	step := func(debug bool, refresh, threshold, retention, geoip, version int, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: settingConfig(t, s, body(debug, refresh, threshold, retention, geoip, version)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: settingChecks(s, map[string]knownvalue.Check{
				"is_sentinel_debug_enabled":             knownvalue.Bool(debug),
				"sentinel_metrics_refresh_rate_seconds": knownvalue.Int64Exact(int64(refresh)),
				"traffic_sample_threshold":              knownvalue.Int64Exact(int64(threshold)),
				"traffic_retention_1h_days":             knownvalue.Int64Exact(int64(retention)),
				"geoip_refresh_days":                    knownvalue.Int64Exact(int64(geoip)),
				"sentinel_custom_url":                   knownvalue.StringExact(fmt.Sprintf("https://coolify-%d.example.com", version)),
				"sentinel_token":                        knownvalue.Null(),
				"sentinel_token_wo_version":             knownvalue.Int64Exact(int64(version)),
			}),
			Check: tfresource.ComposeTestCheckFunc(testCheckSettingMatchesAPI(t, s), checkHiddenWithAPI(t, s, map[string]string{
				"sentinel_custom_url": fmt.Sprintf("https://coolify-%d.example.com", version),
				"sentinel_token":      fmt.Sprintf("tfacc-sentinel-token-%d", version),
			})),
		}
	}
	return testCase(t,
		step(true, 5, 3, 10, 14, 1, plancheck.ResourceActionCreate),
		step(false, 10, 0, 7, 7, 2, plancheck.ResourceActionUpdate),
	)
}

// TestAccServerDockerCleanup_values sets each kind of frequency (a name, an @ name, a cron
// expression), the threshold at both ends and every flag on and off. Turning on
// delete_unused_volumes needs the deploy permission: without it the case leaves it out.
func TestAccServerDockerCleanup_values(t *testing.T) {
	acctest.Privileged(t) // with deploy it also sets delete_unused_volumes: the full group runs it
	tfresource.Test(t, testDockerCleanupValues(t, os.Getenv(acctest.EnvTestDeploy) != ""))
}

func TestServerDockerCleanup_values(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).AllowDeploy()
	tfresource.UnitTest(t, testDockerCleanupValues(t, true))
}

// testDockerCleanupValues: Coolify stores the cron expression of a named frequency; the state
// keeps the configured form, and the second plan is empty.
func testDockerCleanupValues(t *testing.T, volumes bool) tfresource.TestCase {
	s := dockerCleanupType
	step := func(frequency, cron string, threshold int, on bool, action plancheck.ResourceActionType) tfresource.TestStep {
		values := map[string]any{"force_docker_cleanup": on, "delete_unused_networks": on, "disable_application_image_retention": on}
		if volumes {
			values["delete_unused_volumes"] = on
		}
		body := fmt.Sprintf("  docker_cleanup_frequency = %q\n  docker_cleanup_threshold = %d\n", frequency, threshold)
		checks := map[string]knownvalue.Check{
			"docker_cleanup_frequency": knownvalue.StringExact(frequency), "docker_cleanup_threshold": knownvalue.Int64Exact(int64(threshold)),
		}
		for name, v := range values {
			on, _ := v.(bool)
			body += fmt.Sprintf("  %s = %t\n", name, on)
			checks[name] = knownvalue.Bool(on)
		}
		values["docker_cleanup_frequency"], values["docker_cleanup_threshold"] = cron, float64(threshold)
		return tfresource.TestStep{
			Config: settingConfig(t, s, body),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: settingChecks(s, checks),
			Check: func(st *terraform.State) error {
				uuid, err := serverUUID(st)
				if err != nil {
					return err
				}
				got, err := acctest.Client(t).GetServerSetting(t.Context(), uuid, s.path)
				if err != nil {
					return err
				}
				for name, want := range values {
					if got[name] != want {
						return fmt.Errorf("API %s = %v, want %v", name, got[name], want)
					}
				}
				return nil
			},
		}
	}
	return testCase(t,
		step("hourly", "0 * * * *", 1, true, plancheck.ResourceActionCreate),
		step("@weekly", "0 0 * * 0", 99, false, plancheck.ResourceActionUpdate),
		step("*/30 2 * * 1-5", "*/30 2 * * 1-5", 50, true, plancheck.ResourceActionUpdate),
		step("monthly", "0 0 1 * *", 80, false, plancheck.ResourceActionUpdate),
	)
}
