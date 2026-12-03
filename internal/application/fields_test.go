package application_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The tests of the flat attributes. Nothing is deployed, so the values only need to be accepted
// and returned by Coolify.

func TestAccApplication_buildFields(t *testing.T) { tfresource.Test(t, testApplicationBuildFields(t)) }
func TestAccApplication_runFields(t *testing.T)   { tfresource.Test(t, testApplicationRunFields(t)) }
func TestAccApplication_writeOnly(t *testing.T)   { tfresource.Test(t, testApplicationWriteOnly(t)) }
func TestAccApplication_fieldValidation(t *testing.T) {
	tfresource.Test(t, testApplicationFieldValidation(t))
}

func TestApplication_buildFields(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationBuildFields(t))
}

func TestApplication_runFields(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationRunFields(t))
}

func TestApplication_writeOnly(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationWriteOnly(t))
}

func TestApplication_fieldValidation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationFieldValidation(t))
}

// fieldStep is a step that expects the action, an empty plan after it, the uuid check, the state
// values and the API values (attribute: "<field>" or "settings.<field>" of the GET answer).
func fieldStep(t *testing.T, config string, action plancheck.ResourceActionType, sameUUID statecheck.StateCheck,
	state map[string]knownvalue.Check, api map[string]string,
) tfresource.TestStep {
	checks := []statecheck.StateCheck{sameUUID}
	for attr, want := range state {
		p := tfjsonpath.New(attr)
		if name, key, nested := strings.Cut(attr, "."); nested {
			p = tfjsonpath.New(name).AtMapKey(key)
		}
		checks = append(checks, statecheck.ExpectKnownValue(applicationAddr, p, want))
	}
	return tfresource.TestStep{
		Config: config,
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(applicationAddr, action)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: checks,
		Check:             tfresource.ComposeTestCheckFunc(testCheckApplicationMatchesAPI(t), testCheckApplicationFieldsMatchAPI(t, api)),
	}
}

// testCheckApplicationFieldsMatchAPI compares state attributes with fields of the GET answer;
// lists are compared joined with sep.
func testCheckApplicationFieldsMatchAPI(t *testing.T, fields map[string]string) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[applicationAddr].Primary.Attributes
		app, err := acctest.Client(t).GetApplication(t.Context(), attrs["uuid"])
		if err != nil {
			return err
		}
		settings, _ := app.Extra["settings"].(map[string]any)
		for attr, field := range fields {
			var got any
			if key, ok := strings.CutPrefix(field, "settings."); ok {
				got = settings[key]
			} else {
				got = app.Extra[field]
			}
			want := attrs[attr]
			if n := attrs[attr+".#"]; n != "" { // a list: compare it joined
				var items []string
				for i := 0; fmt.Sprint(i) != n; i++ {
					items = append(items, attrs[fmt.Sprintf("%s.%d", attr, i)])
				}
				sep := ","
				if attr == "watch_paths" {
					sep = "\n"
				}
				want = strings.Join(items, sep)
			}
			if fmt.Sprint(got) != want {
				return fmt.Errorf("state %s = %q, API %s = %q", attr, want, field, fmt.Sprint(got))
			}
		}
		return nil
	}
}

// testApplicationBuildFields: the build attributes of a git application. A static site gets port
// 80 from Coolify; the hidden commands stay in the state; removing a hidden command clears it.
func testApplicationBuildFields(t *testing.T) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	source := examplesRepoBlock("main")
	return applicationCase(t,
		fieldStep(t, acctest.ApplicationConfig(project, source+`
  base_directory         = "/nodejs"
  install_command        = "npm ci"
  build_command          = "npm run build"
  start_command          = "npm start"
  git_commit_sha         = "HEAD"
  watch_paths            = ["src/**", "!docs"]
  pre_deployment_command = "php artisan migrate"
  is_auto_deploy_enabled = false
  is_git_lfs_enabled     = false
  disable_build_cache    = true
  docker_images_to_keep  = 3
  stop_grace_period      = 60
`), plancheck.ResourceActionCreate, sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
			map[string]knownvalue.Check{
				"base_directory": knownvalue.StringExact("/nodejs"), "install_command": knownvalue.StringExact("npm ci"),
				"build_command": knownvalue.StringExact("npm run build"), "start_command": knownvalue.StringExact("npm start"),
				"watch_paths":            knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("src/**"), knownvalue.StringExact("!docs")}),
				"pre_deployment_command": knownvalue.StringExact("php artisan migrate"), "is_auto_deploy_enabled": knownvalue.Bool(false),
				"is_static": knownvalue.Bool(false), "docker_images_to_keep": knownvalue.Int64Exact(3),
			},
			map[string]string{"base_directory": "base_directory", "git_commit_sha": "git_commit_sha", "watch_paths": "watch_paths",
				"is_auto_deploy_enabled": "settings.is_auto_deploy_enabled", "is_git_lfs_enabled": "settings.is_git_lfs_enabled",
				"disable_build_cache": "settings.disable_build_cache", "docker_images_to_keep": "settings.docker_images_to_keep",
				"stop_grace_period": "settings.stop_grace_period", "is_static": "settings.is_static"}),
		// A static site: Coolify sets the port to 80. The start command is removed (cleared), the
		// other attributes keep their values.
		fieldStep(t, acctest.ApplicationConfig(project, source+`
  base_directory             = "/static"
  publish_directory          = "/dist"
  install_command            = "npm ci"
  build_command              = "npm run build"
  is_static                  = true
  is_spa                     = true
  static_image               = "nginx:alpine"
  custom_nginx_configuration = "server {\n  listen 80;\n}\n"
  is_auto_deploy_enabled     = true
`), plancheck.ResourceActionUpdate, sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
			map[string]knownvalue.Check{
				"base_directory": knownvalue.StringExact("/static"), "publish_directory": knownvalue.StringExact("/dist"),
				"is_static": knownvalue.Bool(true), "is_spa": knownvalue.Bool(true), "ports_exposes": knownvalue.StringExact("80"),
				"start_command": knownvalue.Null(), "custom_nginx_configuration": knownvalue.StringExact("server {\n  listen 80;\n}\n"),
				"is_git_lfs_enabled": knownvalue.Bool(false), "docker_images_to_keep": knownvalue.Int64Exact(3),
			},
			map[string]string{"base_directory": "base_directory", "publish_directory": "publish_directory", "static_image": "static_image",
				"is_static": "settings.is_static", "is_spa": "settings.is_spa", "ports_exposes": "ports_exposes",
				"is_git_lfs_enabled": "settings.is_git_lfs_enabled"}),
	)
}

// testApplicationRunFields: the runtime and proxy attributes of a Docker image application.
func testApplicationRunFields(t *testing.T) tfresource.TestCase {
	project, prefix := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	image := acctest.NginxBlock("")
	return applicationCase(t,
		fieldStep(t, acctest.ApplicationConfig(project, image+fmt.Sprintf(`
  ports_mappings                      = "18080:80"
  custom_network_aliases              = ["web-alias", "api-alias"]
  custom_docker_run_options           = "--cap-add SYS_ADMIN"
  is_container_label_readonly_enabled = false
  custom_labels                       = "traefik.enable=false\n"
  redirect                            = "www"
  is_force_https_enabled              = false
  max_restart_count                   = 3
  is_gzip_enabled                     = false
  custom_container_name_prefix        = %q
  is_http_basic_auth_enabled          = true
  http_basic_auth_username            = "admin"
  http_basic_auth_password            = "tfacc-basic-auth-password"
  manual_webhook_secret_github        = "tfacc-webhook-secret-github"
  health_check = {
    enabled = true
    type    = "cmd"
    command = "curl -f http://localhost/"
  }
`, prefix)), plancheck.ResourceActionCreate, sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
			map[string]knownvalue.Check{
				"ports_mappings": knownvalue.StringExact("18080:80"), "redirect": knownvalue.StringExact("www"),
				"custom_network_aliases": knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("web-alias"), knownvalue.StringExact("api-alias")}),
				"custom_labels":          knownvalue.StringExact("traefik.enable=false\n"), "max_restart_count": knownvalue.Int64Exact(3),
				"http_basic_auth_password": knownvalue.StringExact("tfacc-basic-auth-password"), "health_check.type": knownvalue.StringExact("cmd"),
				"health_check.command": knownvalue.StringExact("curl -f http://localhost/"), "http_basic_auth_username": knownvalue.StringExact("admin"),
			},
			map[string]string{"ports_mappings": "ports_mappings", "custom_network_aliases": "custom_network_aliases", "redirect": "redirect",
				"max_restart_count": "max_restart_count", "is_force_https_enabled": "settings.is_force_https_enabled",
				"is_gzip_enabled": "settings.is_gzip_enabled", "custom_container_name_prefix": "settings.custom_container_name_prefix",
				"is_container_label_readonly_enabled": "settings.is_container_label_readonly_enabled",
				"is_http_basic_auth_enabled":          "is_http_basic_auth_enabled", "http_basic_auth_username": "http_basic_auth_username",
				"health_check.type": "health_check_type"}),
		// Changed values update in place; the health check goes back to HTTP without a command.
		fieldStep(t, acctest.ApplicationConfig(project, image+fmt.Sprintf(`
  ports_mappings                      = "18081:80"
  custom_network_aliases              = ["web-alias"]
  is_container_label_readonly_enabled = false
  custom_labels                       = "traefik.enable=true\n"
  redirect                            = "both"
  is_force_https_enabled              = true
  max_restart_count                   = 5
  custom_container_name_prefix        = %q
  is_http_basic_auth_enabled          = false
  http_basic_auth_username            = "admin2"
  http_basic_auth_password            = "tfacc-basic-auth-password-2"
  manual_webhook_secret_github        = "tfacc-webhook-secret-github-2"
  health_check = {
    type = "http"
  }
`, prefix+"-2")), plancheck.ResourceActionUpdate, sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
			map[string]knownvalue.Check{
				"ports_mappings": knownvalue.StringExact("18081:80"), "redirect": knownvalue.StringExact("both"),
				"custom_network_aliases": knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("web-alias")}),
				"health_check.command":   knownvalue.Null(), "is_gzip_enabled": knownvalue.Bool(false),
				"manual_webhook_secret_github": knownvalue.StringExact("tfacc-webhook-secret-github-2"),
			},
			map[string]string{"ports_mappings": "ports_mappings", "custom_network_aliases": "custom_network_aliases", "redirect": "redirect",
				"max_restart_count": "max_restart_count", "is_force_https_enabled": "settings.is_force_https_enabled",
				"custom_container_name_prefix": "settings.custom_container_name_prefix", "is_http_basic_auth_enabled": "is_http_basic_auth_enabled",
				"http_basic_auth_username": "http_basic_auth_username", "health_check.type": "health_check_type"}),
	)
}

// testApplicationWriteOnly: the write-only secrets never reach the state; a new version sends them.
func testApplicationWriteOnly(t *testing.T) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	body := func(version int) string {
		return acctest.ApplicationConfig(project, acctest.NginxBlock("")+fmt.Sprintf(`
  is_http_basic_auth_enabled          = true
  http_basic_auth_username            = "admin"
  http_basic_auth_password_wo         = "tfacc-password-%[1]d"
  http_basic_auth_password_wo_version = %[1]d
  manual_webhook_secret_gitea_wo         = "tfacc-webhook-secret-%[1]d"
  manual_webhook_secret_gitea_wo_version = %[1]d
`, version))
	}
	state := func(version int64) map[string]knownvalue.Check {
		return map[string]knownvalue.Check{
			"http_basic_auth_password": knownvalue.Null(), "http_basic_auth_password_wo": knownvalue.Null(),
			"http_basic_auth_password_wo_version": knownvalue.Int64Exact(version), "manual_webhook_secret_gitea_wo": knownvalue.Null(),
		}
	}
	return applicationCase(t,
		fieldStep(t, body(1), plancheck.ResourceActionCreate, sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")), state(1), map[string]string{"is_http_basic_auth_enabled": "is_http_basic_auth_enabled"}),
		fieldStep(t, body(2), plancheck.ResourceActionUpdate, sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")), state(2), nil),
	)
}

// gitLabRepoBlock is the git_public block of a repository on a host that is not github.com, the
// only kind that takes HTTPS credentials. Nothing clones it.
const gitLabRepoBlock = "  git_public = {\n    repository = \"https://gitlab.com/gitlab-org/gitlab-runner\"\n    branch     = \"main\"\n    build_pack = \"nixpacks\"\n  }\n"

// testApplicationFieldValidation: plan-time validation of the flat attributes.
func testApplicationFieldValidation(t *testing.T) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	image := acctest.NginxBlock("")
	step := func(body, message string) tfresource.TestStep {
		return tfresource.TestStep{Config: acctest.ApplicationConfig(project, image+body), ExpectError: acctest.ErrorText(message)}
	}
	return applicationCase(t,
		step(`  is_static = true`+"\n"+`  ports_exposes = "3000"`, `Coolify sets the port of a static site (is_static = true) to 80`),
		step(`  custom_labels = "a=b"`, `Coolify replaces custom_labels with its own labels unless is_container_label_readonly_enabled = false`),
		step(`  git_https_username = "user"`, `Coolify accepts HTTPS credentials only for a public git source`),
		step(`  is_raw_compose_deployment_enabled = true`, `Coolify enables a raw compose deployment only for an application with build_pack = "dockercompose"`),
		tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, examplesRepoBlock("main")+`  git_https_username = "user"`),
			ExpectError: acctest.ErrorText("Coolify accepts HTTPS credentials only for a public git source (git_public) on a host that is not github.com."),
		},
		tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, gitLabRepoBlock+`  git_https_username = "user"`),
			ExpectError: acctest.ErrorText("Coolify refuses git_https_username without git_https_password"),
		},
		step(`  custom_internal_name = "web"`+"\n"+`  is_consistent_container_name_enabled = false`, `Coolify uses custom_internal_name only with is_consistent_container_name_enabled = true`),
		step(`  noindex_domains = ["https://a.example.com"]`, `Coolify keeps only noindex domains that are in domains`),
		step(`  domains = ["https://a.example.com:3000"]`+"\n"+`  noindex_domains = ["https://b.example.com"]`, `https://b.example.com is not in domains`),
		step(`  base_directory = "app"`, `must start with / and contain only letters`),
		step(`  watch_paths = ["/src"]`, `must be a path without a leading /`),
		step(`  custom_container_name_prefix = "My App"`, `must be lower-case letters and numbers`),
		step(`  ports_mappings = "80"`, `must be port pairs like 8080:80`),
		step(`  install_command = "npm ci; rm -rf /"`, `must be a command without shell expansions`),
		step(`  redirect = "always"`, `value must be one of`),
		step(`  manual_webhook_secret_github = "short"`, `UTF-8 character count must be at least 16`),
		step(`  dockerfile_location = "/docker/"`, `must start with /, not end with /`),
		// A varchar(255) column: Coolify answers 500 to a longer value.
		step(`  preview_url_template = "`+strings.Repeat("x", 256)+`"`, `must be 1 to 255 characters`),
		step(`  health_check = { command = "curl $HOST" }`, `must contain only letters, numbers, spaces`),
		step(`  http_basic_auth_password = "x"`+"\n"+`  http_basic_auth_password_wo = "y"`+"\n"+`  http_basic_auth_password_wo_version = 1`, `Invalid Attribute Combination`),
		// A valid plan last: the destroy at the end runs with this config.
		tfresource.TestStep{Config: acctest.ApplicationConfig(project, image), PlanOnly: true, ExpectNonEmptyPlan: true},
	)
}
