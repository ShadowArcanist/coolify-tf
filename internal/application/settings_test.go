package application_test

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The settings of builds, deployments, the proxy and GPUs, and the Docker Compose fields. Each is
// set on create, changed in place, read back with an empty plan and compared with the GET answer.
// Nothing is deployed, and Coolify stores these values without a check of the server: a build
// server (use_build_server), a log drain or GPUs need not exist. None needs the deploy ability.

func TestAccApplication_settings(t *testing.T) { tfresource.Test(t, testApplicationSettings(t)) }
func TestAccApplication_composeFields(t *testing.T) {
	tfresource.Test(t, testApplicationComposeFields(t))
}
func TestAccApplication_settingsV47(t *testing.T) {
	acctest.SkipBelow(t, "4.7.0") // APPLICATION_SETTING_FIELDS has them from v4.7
	tfresource.Test(t, testApplicationSettingsV47(t))
}

// The emulator twins can read the hidden commands (read:sensitive) and compare them too.
func TestApplication_settings(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).AllowReadSensitive()
	tfresource.UnitTest(t, testApplicationSettings(t))
}

func TestApplication_composeFields(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).AllowReadSensitive()
	tfresource.UnitTest(t, testApplicationComposeFields(t))
}

func TestApplication_settingsV47(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationSettingsV47(t))
}

// change is the value of an attribute on create and after the update (bool, int or string), and
// its field in the GET answer ("settings.<name>" for a setting). An empty api is a field that GET
// hides: it is compared only when the token has read:sensitive.
type change struct {
	first, second any
	api           string
}

// changeSteps returns the create step and the update step of an application with base and the
// attributes of changes: their first values, then their second values.
func changeSteps(t *testing.T, base string, changes map[string]change) []tfresource.TestStep {
	project := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	var steps []tfresource.TestStep
	for i, action := range []plancheck.ResourceActionType{plancheck.ResourceActionCreate, plancheck.ResourceActionUpdate} {
		body := base
		state, api, hidden := map[string]knownvalue.Check{}, map[string]string{}, map[string]string{}
		for _, name := range slices.Sorted(maps.Keys(changes)) {
			c := changes[name]
			value := c.first
			if i == 1 {
				value = c.second
			}
			switch v := value.(type) {
			case bool:
				body += fmt.Sprintf("  %s = %t\n", name, v)
				state[name] = knownvalue.Bool(v)
			case int:
				body += fmt.Sprintf("  %s = %d\n", name, v)
				state[name] = knownvalue.Int64Exact(int64(v))
			case string:
				body += fmt.Sprintf("  %s = %q\n", name, v)
				state[name] = knownvalue.StringExact(v)
				if c.api == "" {
					hidden[name] = v
				}
			default:
				t.Fatalf("%s: unexpected value %#v", name, value)
			}
			if c.api != "" {
				api[name] = c.api
			}
		}
		steps = append(steps, secretStep(t, acctest.ApplicationConfig(project, body), action,
			sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")), state, api, hidden))
	}
	return steps
}

// testApplicationSettings: the settings of a git application with the dockerfile build pack (for
// dockerfile_target_build and inject_build_args_to_dockerfile); each changes to the other value.
func testApplicationSettings(t *testing.T) tfresource.TestCase {
	source := "  git_public = {\n    repository = \"https://github.com/coollabsio/coolify-examples\"\n    branch     = \"main\"\n" +
		"    build_pack = \"dockerfile\"\n  }\n"
	return applicationCase(t, changeSteps(t, source, map[string]change{
		"connect_to_docker_network":         {true, false, "settings.connect_to_docker_network"},
		"is_container_label_escape_enabled": {false, true, "settings.is_container_label_escape_enabled"},
		"use_build_server":                  {true, false, "settings.is_build_server_enabled"},
		"use_build_secrets":                 {true, false, "settings.use_build_secrets"},
		"is_preserve_repository_enabled":    {true, false, "settings.is_preserve_repository_enabled"},
		"is_git_submodules_enabled":         {false, true, "settings.is_git_submodules_enabled"},
		"is_git_shallow_clone_enabled":      {false, true, "settings.is_git_shallow_clone_enabled"},
		"inject_build_args_to_dockerfile":   {false, true, "settings.inject_build_args_to_dockerfile"},
		"include_source_commit_in_build":    {true, false, "settings.include_source_commit_in_build"},
		"is_env_sorting_enabled":            {true, false, "settings.is_env_sorting_enabled"},
		"redact_all_env_values_in_logs":     {true, false, "settings.redact_all_env_values_in_logs"},
		"include_coolify_default_variables": {false, true, "settings.include_coolify_default_variables"},
		"is_preview_deployments_enabled":    {true, false, "settings.is_preview_deployments_enabled"},
		"is_pr_deployments_public_enabled":  {true, false, "settings.is_pr_deployments_public_enabled"},
		"is_log_drain_enabled":              {true, false, "settings.is_log_drain_enabled"},
		"is_stripprefix_enabled":            {false, true, "settings.is_stripprefix_enabled"},
		"is_permanent_redirect_enabled":     {true, false, "settings.is_permanent_redirect_enabled"},
		"traefik_certificate_resolver":      {"letsencrypt", "none", "settings.traefik_certificate_resolver"},
		"rolling_update_drain_seconds":      {30, 0, "settings.rolling_update_drain_seconds"},
		"is_gpu_enabled":                    {true, false, "settings.is_gpu_enabled"},
		"gpu_count":                         {"all", "2", "settings.gpu_count"},
		"gpu_device_ids":                    {"0", "0,1", "settings.gpu_device_ids"},
		"gpu_options":                       {"capabilities=compute", "com.nvidia.gpu=all", "settings.gpu_options"},
		"dockerfile_target_build":           {"builder", "runner", "dockerfile_target_build"},
		"pre_deployment_command_container":  {"web", "worker", "pre_deployment_command_container"},
		"post_deployment_command_container": {"web", "worker", "post_deployment_command_container"},
		"post_deployment_command":           {"php artisan cache:clear", "php artisan optimize", ""},
	})...)
}

// testApplicationComposeFields: the fields of the dockercompose build pack. Coolify reads the
// compose file once after the create (LoadComposeFile); a new docker_compose_location is only
// stored.
func testApplicationComposeFields(t *testing.T) tfresource.TestCase {
	return applicationCase(t, changeSteps(t, composeBlock(""), map[string]change{
		"docker_compose_location":             {"/docker-compose.yaml", "/compose.yaml", "docker_compose_location"},
		"docker_compose_custom_start_command": {"docker compose up -d", "docker compose up -d --remove-orphans", ""},
		"docker_compose_custom_build_command": {"docker compose build", "docker compose build --pull", ""},
		"is_raw_compose_deployment_enabled":   {true, false, "settings.is_raw_compose_deployment_enabled"},
	})...)
}

// testApplicationSettingsV47: the settings that Coolify v4.7 added.
func testApplicationSettingsV47(t *testing.T) tfresource.TestCase {
	return applicationCase(t, changeSteps(t, examplesRepoBlock("main"), map[string]change{
		"is_auto_cancel_queued_deployments_enabled":   {false, true, "settings.is_auto_cancel_queued_deployments_enabled"},
		"is_auto_cancel_building_deployments_enabled": {true, false, "settings.is_auto_cancel_building_deployments_enabled"},
		"include_network_hosts_in_build":              {false, true, "settings.include_network_hosts_in_build"},
		"is_image_scan_enabled":                       {false, true, "settings.is_image_scan_enabled"},
	})...)
}
