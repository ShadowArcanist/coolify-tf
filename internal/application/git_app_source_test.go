package application_test

import (
	"fmt"
	"os"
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

// Creating an application from a GitHub or Gitea app makes Coolify call GitHub or Gitea (a token
// and the repository), so the acceptance tests need an app that is connected to a real account.
const (
	// EnvTestGithubApp names a connected GitHub app of the Coolify under test, and
	// EnvTestGithubRepository a repository (owner/name, branch main) that it can read.
	EnvTestGithubApp        = "COOLIFY_TEST_GITHUB_APP"
	EnvTestGithubRepository = "COOLIFY_TEST_GITHUB_REPOSITORY"
	// EnvTestGiteaApp names a connected Gitea app (the API cannot create them), and
	// EnvTestGiteaRepository a repository (owner/name, branch main) that it can read. CI starts
	// Gitea and the app for the group "apps" (.github/scripts/ci-services.sh).
	EnvTestGiteaApp        = "COOLIFY_TEST_GITEA_APP"
	EnvTestGiteaRepository = "COOLIFY_TEST_GITEA_REPOSITORY"
)

func TestAccApplication_githubApp(t *testing.T) {
	name, repository := os.Getenv(EnvTestGithubApp), os.Getenv(EnvTestGithubRepository)
	if (name == "" || repository == "") && os.Getenv("TF_ACC") != "" {
		t.Skipf("Creating an application from a GitHub app calls GitHub; set %s and %s to run this test.", EnvTestGithubApp, EnvTestGithubRepository)
	}
	source := fmt.Sprintf("data \"coolify_github_app\" \"one\" {\n  name = %q\n}\n", name)
	tfresource.Test(t, testApplicationGitApp(t, "github_app", source, repository, "data.coolify_github_app.one"))
}

func TestAccApplication_giteaApp(t *testing.T) {
	acctest.SkipBelow(t, "4.7.0") // POST /applications/private-gitea-app

	name, repository := os.Getenv(EnvTestGiteaApp), os.Getenv(EnvTestGiteaRepository)
	if (name == "" || repository == "") && os.Getenv("TF_ACC") != "" {
		t.Skipf("Creating an application from a Gitea app calls Gitea; set %s and %s to run this test.", EnvTestGiteaApp, EnvTestGiteaRepository)
	}
	source := fmt.Sprintf("data \"coolify_gitea_app\" \"one\" {\n  name = %q\n}\n", name)
	tfresource.Test(t, testApplicationGitApp(t, "gitea_app", source, repository, "data.coolify_gitea_app.one"))
}

// TestApplication_githubApp creates two GitHub apps in the emulator: the second step moves the
// application to the other app in place.
func TestApplication_githubApp(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	sources := ""
	for _, name := range []string{"one", "two"} {
		sources += fmt.Sprintf(`
resource "coolify_private_key" %[1]q {
  name        = "tfacc-%[1]s"
  private_key = %[2]q
}

resource "coolify_github_app" %[1]q {
  name             = "tfacc-%[1]s"
  html_url         = "https://github.com"
  app_id           = 123456
  installation_id  = 7891011
  client_id        = "Iv1.tfacc000000000"
  client_secret    = "tfacc-client-secret"
  webhook_secret   = "tfacc-webhook-secret"
  private_key_uuid = coolify_private_key.%[1]s.uuid
}
`, name, acctest.NewTestKey(t).Private)
	}
	tfresource.UnitTest(t, testApplicationGitApp(t, "github_app", sources, "coollabsio/coolify-examples", "coolify_github_app.one", "coolify_github_app.two"))
}

func TestApplication_giteaApp(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	sources := ""
	for _, name := range []string{"one", "two"} {
		emu.AddGiteaApp("tfacc-gitea-" + name)
		sources += fmt.Sprintf("data \"coolify_gitea_app\" %q {\n  name = \"tfacc-gitea-%s\"\n}\n", name, name)
	}
	tfresource.UnitTest(t, testApplicationGitApp(t, "gitea_app", sources, "owner/app", "data.coolify_gitea_app.one", "data.coolify_gitea_app.two"))
}

// TestApplication_gitAppRefused: Coolify refuses a GitHub app that cannot get a token (the public
// GitHub app has no key).
func TestApplication_gitAppRefused(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.ExpectRejections = true
	project := tfacctest.RandomWithPrefix("tfacc")
	tfresource.UnitTest(t, applicationCase(t,
		tfresource.TestStep{
			Config: `data "coolify_github_app" "public" {
  name = "Public GitHub"
}
` + acctest.ApplicationConfig(project, gitAppBlock("github_app", "data.coolify_github_app.public", "coollabsio/coolify-examples", "nixpacks")),
			ExpectError: acctest.ErrorText("Failed to generate Github App token."),
		},
	))
}

// gitAppBlock is a github_app or gitea_app block for the app at ref (a resource or data source address).
// covers: coolify_application.gitea_app;
func gitAppBlock(kind, ref, repository, buildPack string) string {
	return fmt.Sprintf(`  %[1]s = {
    %[1]s_uuid = %[2]s.uuid
    repository = %[3]q
    branch     = "main"
    build_pack = %[4]q
  }
`, kind, ref, repository, buildPack)
}

// testApplicationGitApp: an application from a repository of a GitHub or Gitea app (kind
// github_app or gitea_app). A new build pack and another app (when apps has two) update it in place.
func testApplicationGitApp(t *testing.T, kind, sources, repository string, apps ...string) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(app, buildPack string, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: sources + acctest.ApplicationConfig(project, gitAppBlock(kind, app, repository, buildPack)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(applicationAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New(kind).AtMapKey("repository"), knownvalue.StringExact(repository)),
				statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New(kind).AtMapKey("build_pack"), knownvalue.StringExact(buildPack)),
				statecheck.CompareValuePairs(applicationAddr, tfjsonpath.New(kind).AtMapKey(kind+"_uuid"), app, tfjsonpath.New("uuid"), compare.ValuesSame()),
				statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("git_public"), knownvalue.Null()),
			},
			Check: testCheckApplicationMatchesAPI(t),
		}
	}
	steps := []tfresource.TestStep{
		step(apps[0], "nixpacks", plancheck.ResourceActionCreate),
		step(apps[0], "static", plancheck.ResourceActionUpdate),
	}
	if len(apps) > 1 {
		steps = append(steps, step(apps[1], "static", plancheck.ResourceActionUpdate))
	}
	return applicationCase(t, steps...)
}
