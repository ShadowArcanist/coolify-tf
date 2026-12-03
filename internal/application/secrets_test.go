package application_test

import (
	"fmt"
	"regexp"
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

// The tests of the secrets: each is set, changed, and moved between the plain attribute and its
// write-only pair. A write-only value never reaches the state. Coolify returns the basic auth
// password and the webhook secrets only to a token with read:sensitive (the emulator twins have
// it, CI's token does not): then the API must have the configured value. The git HTTPS password is
// never returned. The proof that the proxy asks for the basic auth password is
// TestAccProof_basicAuth (internal/actions).

func TestAccApplication_basicAuth(t *testing.T) { tfresource.Test(t, testApplicationBasicAuth(t)) }
func TestAccApplication_webhookSecrets(t *testing.T) {
	tfresource.Test(t, testApplicationWebhookSecrets(t))
}
func TestAccApplication_gitHTTPS(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")
	tfresource.Test(t, testApplicationGitHTTPS(t))
}

func TestApplication_basicAuth(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.AllowReadSensitive()
	emu.ExpectRejections = true // argon2id without Caddy
	tfresource.UnitTest(t, testApplicationBasicAuth(t))
}

func TestApplication_webhookSecrets(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).AllowReadSensitive()
	tfresource.UnitTest(t, testApplicationWebhookSecrets(t))
}

func TestApplication_gitHTTPS(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).AllowReadSensitive()
	tfresource.UnitTest(t, testApplicationGitHTTPS(t))
}

// secretStep is fieldStep with the secrets that the API returns only to a token with
// read:sensitive: field name to the configured value.
func secretStep(t *testing.T, config string, action plancheck.ResourceActionType, sameUUID statecheck.StateCheck,
	state map[string]knownvalue.Check, api map[string]string, secrets map[string]string,
) tfresource.TestStep {
	step := fieldStep(t, config, action, sameUUID, state, api)
	step.Check = tfresource.ComposeTestCheckFunc(step.Check, testCheckApplicationSecretsMatchAPI(t, secrets))
	return step
}

// testCheckApplicationSecretsMatchAPI compares the secrets with the GET answer when it has them.
func testCheckApplicationSecretsMatchAPI(t *testing.T, secrets map[string]string) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		app, err := acctest.Client(t).GetApplication(t.Context(), s.RootModule().Resources[applicationAddr].Primary.Attributes["uuid"])
		if err != nil {
			return err
		}
		for field, want := range secrets {
			if got, returned := app.Extra[field]; returned && got != want {
				return fmt.Errorf("API %s = %v, want the configured value", field, got)
			}
		}
		return nil
	}
}

// testApplicationBasicAuth: the basic auth with bcrypt, then new costs with a new user and password
// (argon2id needs a server with Caddy 2.11 or newer; the test server runs Traefik),
// then the password moves to the write-only attribute (out of the state) and changes with its
// version.
func testApplicationBasicAuth(t *testing.T) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	image := acctest.NginxBlock("")
	api := map[string]string{
		"is_http_basic_auth_enabled": "is_http_basic_auth_enabled", "http_basic_auth_username": "http_basic_auth_username",
		"http_basic_auth_hash_algorithm": "http_basic_auth_hash_algorithm", "http_basic_auth_bcrypt_cost": "http_basic_auth_bcrypt_cost",
		"http_basic_auth_argon2id_memory_cost": "http_basic_auth_argon2id_memory_cost",
		"http_basic_auth_argon2id_time_cost":   "http_basic_auth_argon2id_time_cost",
	}
	writeOnly := func(version int) string {
		return fmt.Sprintf(`
  is_http_basic_auth_enabled          = true
  http_basic_auth_username            = "tfacc-admin-2"
  http_basic_auth_password_wo         = "tfacc-basic-auth-wo-%[1]d"
  http_basic_auth_password_wo_version = %[1]d
  http_basic_auth_hash_algorithm      = "bcrypt"
`, version)
	}
	return applicationCase(t,
		secretStep(t, acctest.ApplicationConfig(project, image+`
  is_http_basic_auth_enabled     = true
  http_basic_auth_username       = "tfacc-admin"
  http_basic_auth_password       = "tfacc-basic-auth-1"
  http_basic_auth_hash_algorithm = "bcrypt"
  http_basic_auth_bcrypt_cost    = 12
`), plancheck.ResourceActionCreate, sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
			map[string]knownvalue.Check{
				"http_basic_auth_password": knownvalue.StringExact("tfacc-basic-auth-1"), "http_basic_auth_hash_algorithm": knownvalue.StringExact("bcrypt"),
				"http_basic_auth_bcrypt_cost": knownvalue.Int64Exact(12), "http_basic_auth_argon2id_memory_cost": knownvalue.NotNull(),
				"http_basic_auth_argon2id_time_cost": knownvalue.NotNull(),
			},
			api, map[string]string{"http_basic_auth_password": "tfacc-basic-auth-1"}),
		secretStep(t, acctest.ApplicationConfig(project, image+`
  is_http_basic_auth_enabled           = true
  http_basic_auth_username             = "tfacc-admin-2"
  http_basic_auth_password             = "tfacc-basic-auth-2"
  http_basic_auth_hash_algorithm       = "bcrypt"
  http_basic_auth_bcrypt_cost          = 4
  http_basic_auth_argon2id_memory_cost = 16384
  http_basic_auth_argon2id_time_cost   = 2
`), plancheck.ResourceActionUpdate, sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
			map[string]knownvalue.Check{
				"http_basic_auth_username": knownvalue.StringExact("tfacc-admin-2"), "http_basic_auth_password": knownvalue.StringExact("tfacc-basic-auth-2"),
				"http_basic_auth_hash_algorithm": knownvalue.StringExact("bcrypt"), "http_basic_auth_bcrypt_cost": knownvalue.Int64Exact(4),
				"http_basic_auth_argon2id_memory_cost": knownvalue.Int64Exact(16384), "http_basic_auth_argon2id_time_cost": knownvalue.Int64Exact(2),
			},
			api, map[string]string{"http_basic_auth_password": "tfacc-basic-auth-2"}),
		// The costs left out of the config keep their values (Optional + Computed).
		secretStep(t, acctest.ApplicationConfig(project, image+writeOnly(1)), plancheck.ResourceActionUpdate,
			sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
			map[string]knownvalue.Check{
				"http_basic_auth_password": knownvalue.Null(), "http_basic_auth_password_wo": knownvalue.Null(),
				"http_basic_auth_password_wo_version": knownvalue.Int64Exact(1), "http_basic_auth_argon2id_memory_cost": knownvalue.Int64Exact(16384),
			},
			api, map[string]string{"http_basic_auth_password": "tfacc-basic-auth-wo-1"}),
		secretStep(t, acctest.ApplicationConfig(project, image+writeOnly(2)), plancheck.ResourceActionUpdate,
			sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
			map[string]knownvalue.Check{"http_basic_auth_password": knownvalue.Null(), "http_basic_auth_password_wo_version": knownvalue.Int64Exact(2)},
			api, map[string]string{"http_basic_auth_password": "tfacc-basic-auth-wo-2"}),
		// argon2id needs a server that runs Caddy 2.11 or newer; the test server runs Traefik.
		tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, image+strings.Replace(writeOnly(2), `"bcrypt"`, `"argon2id"`, 1)),
			ExpectError: regexp.MustCompile(`Argon2id needs a server that runs the Caddy proxy`),
		},
	)
}

// testApplicationWebhookSecrets: the four manual webhook secrets, each plain or write-only, then
// each switched to the other form or to a new value.
func testApplicationWebhookSecrets(t *testing.T) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	image := acctest.NginxBlock("")
	return applicationCase(t,
		secretStep(t, acctest.ApplicationConfig(project, image+`
  manual_webhook_secret_github_wo            = "tfacc-github-secret-wo-1"
  manual_webhook_secret_github_wo_version    = 1
  manual_webhook_secret_gitlab               = "tfacc-gitlab-secret-1"
  manual_webhook_secret_bitbucket_wo         = "tfacc-bitbucket-secret-wo-1"
  manual_webhook_secret_bitbucket_wo_version = 1
  manual_webhook_secret_gitea                = "tfacc-gitea-secret-1"
`), plancheck.ResourceActionCreate, sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
			map[string]knownvalue.Check{
				"manual_webhook_secret_github": knownvalue.Null(), "manual_webhook_secret_github_wo": knownvalue.Null(),
				"manual_webhook_secret_github_wo_version": knownvalue.Int64Exact(1),
				"manual_webhook_secret_gitlab":            knownvalue.StringExact("tfacc-gitlab-secret-1"),
				"manual_webhook_secret_bitbucket":         knownvalue.Null(), "manual_webhook_secret_bitbucket_wo": knownvalue.Null(),
				"manual_webhook_secret_bitbucket_wo_version": knownvalue.Int64Exact(1),
				"manual_webhook_secret_gitea":                knownvalue.StringExact("tfacc-gitea-secret-1"),
			}, nil,
			map[string]string{"manual_webhook_secret_github": "tfacc-github-secret-wo-1", "manual_webhook_secret_gitlab": "tfacc-gitlab-secret-1",
				"manual_webhook_secret_bitbucket": "tfacc-bitbucket-secret-wo-1", "manual_webhook_secret_gitea": "tfacc-gitea-secret-1"}),
		secretStep(t, acctest.ApplicationConfig(project, image+`
  manual_webhook_secret_github_wo         = "tfacc-github-secret-wo-2"
  manual_webhook_secret_github_wo_version = 2
  manual_webhook_secret_gitlab_wo         = "tfacc-gitlab-secret-wo-1"
  manual_webhook_secret_gitlab_wo_version = 1
  manual_webhook_secret_bitbucket         = "tfacc-bitbucket-secret-2"
  manual_webhook_secret_gitea             = "tfacc-gitea-secret-2"
`), plancheck.ResourceActionUpdate, sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
			map[string]knownvalue.Check{
				"manual_webhook_secret_github_wo_version": knownvalue.Int64Exact(2),
				"manual_webhook_secret_gitlab":            knownvalue.Null(), "manual_webhook_secret_gitlab_wo": knownvalue.Null(),
				"manual_webhook_secret_gitlab_wo_version":    knownvalue.Int64Exact(1),
				"manual_webhook_secret_bitbucket":            knownvalue.StringExact("tfacc-bitbucket-secret-2"),
				"manual_webhook_secret_bitbucket_wo_version": knownvalue.Null(),
				"manual_webhook_secret_gitea":                knownvalue.StringExact("tfacc-gitea-secret-2"),
			}, nil,
			map[string]string{"manual_webhook_secret_github": "tfacc-github-secret-wo-2", "manual_webhook_secret_gitlab": "tfacc-gitlab-secret-wo-1",
				"manual_webhook_secret_bitbucket": "tfacc-bitbucket-secret-2", "manual_webhook_secret_gitea": "tfacc-gitea-secret-2"}),
	)
}

// testApplicationGitHTTPS: the HTTPS credentials of a repository that is not on github.com (Coolify
// v4.6 or newer). The user name is returned, the password never: it stays in the state, or out of
// it as the write-only attribute, and a new version sends a new one.
func testApplicationGitHTTPS(t *testing.T) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	api := map[string]string{"git_https_username": "git_https_username"}
	writeOnly := func(version int) string {
		return fmt.Sprintf(`
  git_https_username            = "tfacc-user-2"
  git_https_password_wo         = "tfacc-token-wo-%[1]d"
  git_https_password_wo_version = %[1]d
`, version)
	}
	return applicationCase(t,
		fieldStep(t, acctest.ApplicationConfig(project, gitLabRepoBlock+`
  git_https_username = "tfacc-user"
  git_https_password = "tfacc-token-1"
`), plancheck.ResourceActionCreate, sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
			map[string]knownvalue.Check{
				"git_https_username": knownvalue.StringExact("tfacc-user"), "git_https_password": knownvalue.StringExact("tfacc-token-1"),
			}, api),
		fieldStep(t, acctest.ApplicationConfig(project, gitLabRepoBlock+`
  git_https_username = "tfacc-user"
  git_https_password = "tfacc-token-2"
`), plancheck.ResourceActionUpdate, sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
			map[string]knownvalue.Check{"git_https_password": knownvalue.StringExact("tfacc-token-2")}, api),
		fieldStep(t, acctest.ApplicationConfig(project, gitLabRepoBlock+writeOnly(1)), plancheck.ResourceActionUpdate,
			sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
			map[string]knownvalue.Check{
				"git_https_username": knownvalue.StringExact("tfacc-user-2"), "git_https_password": knownvalue.Null(),
				"git_https_password_wo": knownvalue.Null(), "git_https_password_wo_version": knownvalue.Int64Exact(1),
			}, api),
		fieldStep(t, acctest.ApplicationConfig(project, gitLabRepoBlock+writeOnly(2)), plancheck.ResourceActionUpdate,
			sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
			map[string]knownvalue.Check{"git_https_password": knownvalue.Null(), "git_https_password_wo_version": knownvalue.Int64Exact(2)}, api),
	)
}
