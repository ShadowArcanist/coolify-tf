package gitapp_test

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
)

// Tests of coolify_github_app_repositories and coolify_github_app_branches:
// TestAcc<Name>DataSource_<case> against a real Coolify, Test<Name>DataSource_<case> against the
// Coolify emulator (which plays GitHub too). Coolify asks GitHub with the app's installation, so
// the acceptance _basic cases need a real, installed GitHub app; the _notFound cases never reach
// GitHub and run everywhere.
//   - _basic: the repository is listed with its owner and default branch, and the default branch
//     is a branch of it.
//   - _notFound: an app that is not in the team, and refused lookup attributes.

// EnvTestGithubApp is the name of an installed GitHub app of the token's team (the application
// source tests use the same variable), and
// EnvTestGithubRepository a repository (owner/name) that its installation can access. The API
// cannot install a GitHub app, so the acceptance _basic tests run only when both are set.
const (
	EnvTestGithubApp        = "COOLIFY_TEST_GITHUB_APP"
	EnvTestGithubRepository = "COOLIFY_TEST_GITHUB_REPOSITORY"
)

func TestAccGithubAppRepositoriesDataSource_basic(t *testing.T) {
	app, repository := githubTestTarget(t)
	tfresource.Test(t, testGithubAppLookupsBasic(t, app, repository))
}

func TestAccGithubAppRepositoriesDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testGithubAppRepositoriesDataSourceNotFound(t))
}

func TestAccGithubAppBranchesDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testGithubAppBranchesDataSourceNotFound(t))
}

// TestGithubAppRepositoriesDataSource_basic also covers coolify_github_app_branches (_basic).
func TestGithubAppRepositoriesDataSource_basic(t *testing.T) {
	emulator.New(t).AddGithubApp("tfacc-installed", map[string][]string{
		"tfacc-org/web":   {"trunk", "feature"},
		"tfacc-org/api":   {"main"},
		"tfacc-other/web": {"main"},
	})
	tfresource.UnitTest(t, testGithubAppLookupsBasic(t, "tfacc-installed", "tfacc-org/web"))
}

func TestGithubAppRepositoriesDataSource_notFound(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGithubAppRepositoriesDataSourceNotFound(t))
}

func TestGithubAppBranchesDataSource_notFound(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGithubAppBranchesDataSourceNotFound(t))
}

// githubTestTarget returns the GitHub app and repository of the acceptance tests, or skips.
func githubTestTarget(t *testing.T) (string, string) {
	app, repository := os.Getenv(EnvTestGithubApp), os.Getenv(EnvTestGithubRepository)
	if (app == "" || repository == "") && os.Getenv("TF_ACC") != "" {
		t.Skipf("The Coolify API cannot install a GitHub app; set %s (its name) and %s (owner/name of a repository it can access) to run this test.",
			EnvTestGithubApp, EnvTestGithubRepository)
	}
	return app, repository
}

// testGithubAppLookupsBasic: the repository is in the list of the app's installation, and its
// default branch is in the list of its branches (the first 30 that GitHub gives).
func testGithubAppLookupsBasic(t *testing.T, app, repository string) tfresource.TestCase {
	owner, name, _ := strings.Cut(repository, "/")
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: fmt.Sprintf(`
data "coolify_github_app" "test" {
  name = %[1]q
}

data "coolify_github_app_repositories" "test" {
  github_app_id = data.coolify_github_app.test.id
}

data "coolify_github_app_branches" "test" {
  github_app_id = data.coolify_github_app.test.id
  repository    = %[2]q
}

locals {
  repository = one([for r in data.coolify_github_app_repositories.test.repositories : r if r.full_name == %[2]q])
}

output "repository" {
  value = { name = local.repository.name, owner = local.repository.owner, html_url = local.repository.html_url }
}

output "default_branch_listed" {
  value = contains(data.coolify_github_app_branches.test.branches[*].name, local.repository.default_branch)
}

output "branches_have_commits" {
  value = alltrue([for b in data.coolify_github_app_branches.test.branches : length(b.commit_sha) == 40])
}
`, app, repository),
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownOutputValue("repository", knownvalue.ObjectExact(map[string]knownvalue.Check{
				"name":     knownvalue.StringExact(name),
				"owner":    knownvalue.StringExact(owner),
				"html_url": knownvalue.StringRegexp(regexp.MustCompile(`/` + regexp.QuoteMeta(repository) + `$`)),
			})),
			statecheck.ExpectKnownOutputValue("default_branch_listed", knownvalue.Bool(true)),
			statecheck.ExpectKnownOutputValue("branches_have_commits", knownvalue.Bool(true)),
		},
	})
}

// githubAppNotFound is Coolify's 404 for an app that is not in the token's team.
var githubAppNotFound = acctest.ErrorText("GitHub app not found")

func testGithubAppRepositoriesDataSourceNotFound(t *testing.T) tfresource.TestCase {
	return acctest.DataSourceCase(t,
		tfresource.TestStep{
			Config:      `data "coolify_github_app_repositories" "test" { github_app_id = 987654321 }`,
			ExpectError: githubAppNotFound,
		},
		tfresource.TestStep{
			// The public GitHub source has no installation.
			Config:      `data "coolify_github_app_repositories" "test" { github_app_id = 0 }`,
			ExpectError: regexp.MustCompile(`must be at least 1`),
		},
	)
}

func testGithubAppBranchesDataSourceNotFound(t *testing.T) tfresource.TestCase {
	invalid := regexp.MustCompile(`must be <owner>/<name>`)
	step := func(repository string, expectError *regexp.Regexp) tfresource.TestStep {
		return tfresource.TestStep{
			Config: fmt.Sprintf(`
data "coolify_github_app_branches" "test" {
  github_app_id = 987654321
  repository    = %q
}
`, repository),
			ExpectError: expectError,
		}
	}
	return acctest.DataSourceCase(t,
		step("tfacc-org/web", githubAppNotFound),
		// Dots inside a part pass; a part that starts with a dot is refused: Coolify's nginx answers
		// 403 to such paths before Coolify sees them.
		step("tfacc-org/web.site", githubAppNotFound),
		step("tfacc-org/.github", regexp.MustCompile(`must not have a part that starts with a dot`)),
		step("tfacc-org", invalid),
		step("tfacc-org/web/extra", invalid),
		step("../web", invalid),
		step("tfacc-org/..", invalid),
		step("tfacc org/web", invalid),
	)
}
