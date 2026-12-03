package gitapp_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/gitapp"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Data source tests: TestAcc<Name>DataSource_<case> against a real Coolify,
// Test<Name>DataSource_<case> against the Coolify emulator.
//   - _basic: find by id, uuid and name; the values equal the resource's. Coolify's public
//     source (id 0) is in the list of a fresh Coolify.
//   - _notFound: an unknown name or id, a name of two apps, and a wrong set of lookup attributes.

// EnvTestGiteaApp names a Gitea app of the Coolify under test. The API cannot create Gitea apps,
// so TestAccGiteaAppDataSource_basic runs only when it is set (CI sets it for the group "apps":
// .github/scripts/ci-services.sh).
const EnvTestGiteaApp = "COOLIFY_TEST_GITEA_APP"

func TestAccGithubAppDataSource_basic(t *testing.T) {
	tfresource.Test(t, testGithubAppDataSourceBasic(t))
}

func TestAccGithubAppDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testGithubAppDataSourceNotFound(t))
}

func TestAccGitlabAppDataSource_basic(t *testing.T) {
	tfresource.Test(t, testGitlabAppDataSourceBasic(t))
}

func TestAccGitlabAppDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testGitlabAppDataSourceNotFound(t))
}

func TestAccGiteaAppDataSource_basic(t *testing.T) {
	acctest.SkipBelow(t, "4.7.0")

	name := os.Getenv(EnvTestGiteaApp)
	if name == "" && os.Getenv("TF_ACC") != "" {
		t.Skipf("The Coolify API cannot create Gitea apps; set %s to the name of one to run this test.", EnvTestGiteaApp)
	}
	tfresource.Test(t, testGiteaAppDataSourceBasic(t, name))
}

func TestAccGiteaAppDataSource_notFound(t *testing.T) {
	acctest.SkipBelow(t, "4.7.0")

	tfresource.Test(t, testGiteaAppDataSourceNotFound(t))
}

func TestGithubAppDataSource_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGithubAppDataSourceBasic(t))
}

func TestGithubAppDataSource_notFound(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGithubAppDataSourceNotFound(t))
}

func TestGitlabAppDataSource_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGitlabAppDataSourceBasic(t))
}

func TestGitlabAppDataSource_notFound(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGitlabAppDataSourceNotFound(t))
}

func TestGiteaAppDataSource_basic(t *testing.T) {
	name := tfacctest.RandomWithPrefix("tfacc")
	emulator.New(t).AddGiteaApp(name)
	tfresource.UnitTest(t, testGiteaAppDataSourceBasic(t, name))
}

func TestGiteaAppDataSource_notFound(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGiteaAppDataSourceNotFound(t))
}

// TestGitAppDataSources_schema: the data sources never give secrets.
func TestGitAppDataSources_schema(t *testing.T) {
	for name, d := range map[string]datasource.DataSource{
		"coolify_github_app": gitapp.NewGithubAppDataSource(),
		"coolify_gitlab_app": gitapp.NewGitlabAppDataSource(),
		"coolify_gitea_app":  gitapp.NewGiteaAppDataSource(),
	} {
		for attr := range acctest.DataSourceSchema(t, d).Attributes {
			switch attr {
			case "client_secret", "webhook_secret", "webhook_token", "access_token", "refresh_token":
				t.Errorf("the %s data source must not have the secret %s", name, attr)
			}
		}
	}
}

var githubDataAttrs = []string{"id", "uuid", "name", "organization", "api_url", "html_url", "custom_user", "custom_port",
	"app_id", "installation_id", "client_id", "is_system_wide"}

func testGithubAppDataSourceBasic(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	public := "data.coolify_github_app.public"
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: githubAppConfig(acctest.NewTestKey(t).Private, "", githubAppBody(name, `  organization = "tfacc-org"`)) + `
data "coolify_github_app" "by_id" {
  id = coolify_github_app.test.id
}

data "coolify_github_app" "by_uuid" {
  uuid = coolify_github_app.test.uuid
}

data "coolify_github_app" "by_name" {
  name = coolify_github_app.test.name
}

data "coolify_github_app" "public" {
  id = 0
}
`,
		ConfigStateChecks: append(append(append(
			acctest.SameAs("data.coolify_github_app.by_id", githubAddr, githubDataAttrs...),
			acctest.SameAs("data.coolify_github_app.by_uuid", githubAddr, githubDataAttrs...)...),
			acctest.SameAs("data.coolify_github_app.by_name", githubAddr, githubDataAttrs...)...),
			statecheck.ExpectKnownValue("data.coolify_github_app.by_id", tfjsonpath.New("is_public"), knownvalue.Bool(false)),
			statecheck.ExpectKnownValue(public, tfjsonpath.New("name"), knownvalue.StringExact("Public GitHub")),
			statecheck.ExpectKnownValue(public, tfjsonpath.New("is_public"), knownvalue.Bool(true)),
			statecheck.ExpectKnownValue(public, tfjsonpath.New("html_url"), knownvalue.StringExact("https://github.com")),
			statecheck.ExpectKnownValue(public, tfjsonpath.New("app_id"), knownvalue.Null()),
		),
	})
}

func testGithubAppDataSourceNotFound(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	// Two apps with one name; both use the one key.
	resources := keyConfig("test", acctest.NewTestKey(t).Private) + fmt.Sprintf(`
resource "coolify_github_app" "one" {
%[1]s
}

resource "coolify_github_app" "two" {
%[1]s
}
`, githubAppBody(name, ""))
	return acctest.DataSourceCase(t,
		tfresource.TestStep{Config: `data "coolify_github_app" "test" {}`, ExpectError: acctest.ExactlyOneOf},
		tfresource.TestStep{
			Config:      `data "coolify_github_app" "test" { name = "tfacc-no-such-app" }`,
			ExpectError: acctest.ErrorText(`Coolify has no GitHub app named "tfacc-no-such-app".`),
		},
		tfresource.TestStep{
			Config:      `data "coolify_github_app" "test" { id = 987654321 }`,
			ExpectError: acctest.ErrorText(`Coolify has no GitHub app with id 987654321.`),
		},
		tfresource.TestStep{
			Config: resources + fmt.Sprintf(`
data "coolify_github_app" "test" {
  name       = %q
  depends_on = [coolify_github_app.one, coolify_github_app.two]
}
`, name),
			ExpectError: acctest.ErrorText(fmt.Sprintf(`Coolify has 2 GitHub apps named %q`, name)),
		},
		// The destroy at the end runs with the last config: only the resources.
		tfresource.TestStep{Config: resources},
	)
}

var gitlabDataAttrs = []string{"id", "uuid", "name", "api_url", "html_url", "custom_user", "custom_port", "group_name",
	"client_id", "redirect_uri", "is_system_wide"}

func testGitlabAppDataSourceBasic(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	public := "data.coolify_gitlab_app.public"
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: gitlabAppConfig(name, `  group_name = "tfacc-group"
  client_id  = "tfacc-client"`) + `
data "coolify_gitlab_app" "by_id" {
  id = coolify_gitlab_app.test.id
}

data "coolify_gitlab_app" "by_uuid" {
  uuid = coolify_gitlab_app.test.uuid
}

data "coolify_gitlab_app" "by_name" {
  name = coolify_gitlab_app.test.name
}

data "coolify_gitlab_app" "public" {
  id = 0
}
`,
		ConfigStateChecks: append(append(append(
			acctest.SameAs("data.coolify_gitlab_app.by_id", gitlabAddr, gitlabDataAttrs...),
			acctest.SameAs("data.coolify_gitlab_app.by_uuid", gitlabAddr, gitlabDataAttrs...)...),
			acctest.SameAs("data.coolify_gitlab_app.by_name", gitlabAddr, gitlabDataAttrs...)...),
			statecheck.ExpectKnownValue(public, tfjsonpath.New("name"), knownvalue.StringExact("Public GitLab")),
			statecheck.ExpectKnownValue(public, tfjsonpath.New("is_public"), knownvalue.Bool(true)),
			statecheck.ExpectKnownValue(public, tfjsonpath.New("api_url"), knownvalue.StringExact("https://gitlab.com/api/v4")),
		),
	})
}

func testGitlabAppDataSourceNotFound(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	resources := fmt.Sprintf(`
resource "coolify_gitlab_app" "one" {
  name     = %[1]q
  html_url = "https://gitlab.com"
}

resource "coolify_gitlab_app" "two" {
  name     = %[1]q
  html_url = "https://gitlab.com"
}
`, name)
	return acctest.DataSourceCase(t,
		tfresource.TestStep{Config: `data "coolify_gitlab_app" "test" {}`, ExpectError: acctest.ExactlyOneOf},
		tfresource.TestStep{
			Config:      `data "coolify_gitlab_app" "test" { uuid = "tfacc-no-such-app" }`,
			ExpectError: acctest.ErrorText(`Coolify has no GitLab app with uuid "tfacc-no-such-app".`),
		},
		tfresource.TestStep{
			Config: resources + fmt.Sprintf(`
data "coolify_gitlab_app" "test" {
  name       = %q
  depends_on = [coolify_gitlab_app.one, coolify_gitlab_app.two]
}
`, name),
			ExpectError: acctest.ErrorText(fmt.Sprintf(`Coolify has 2 GitLab apps named %q`, name)),
		},
		tfresource.TestStep{Config: resources},
	)
}

func testGiteaAppDataSourceBasic(t *testing.T, name string) tfresource.TestCase {
	attrs := []string{"id", "uuid", "name", "organization", "api_url", "html_url", "custom_user", "custom_port", "client_id",
		"is_connected", "is_public", "is_system_wide"}
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: fmt.Sprintf(`
data "coolify_gitea_app" "by_name" {
  name = %q
}

data "coolify_gitea_app" "by_id" {
  id = data.coolify_gitea_app.by_name.id
}

data "coolify_gitea_app" "by_uuid" {
  uuid = data.coolify_gitea_app.by_name.uuid
}
`, name),
		ConfigStateChecks: append(append(
			acctest.SameAs("data.coolify_gitea_app.by_id", "data.coolify_gitea_app.by_name", attrs...),
			acctest.SameAs("data.coolify_gitea_app.by_uuid", "data.coolify_gitea_app.by_name", attrs...)...),
			statecheck.ExpectKnownValue("data.coolify_gitea_app.by_name", tfjsonpath.New("name"), knownvalue.StringExact(name)),
		),
	})
}

func testGiteaAppDataSourceNotFound(t *testing.T) tfresource.TestCase {
	return acctest.DataSourceCase(t,
		tfresource.TestStep{Config: `data "coolify_gitea_app" "test" {}`, ExpectError: acctest.ExactlyOneOf},
		tfresource.TestStep{
			Config:      `data "coolify_gitea_app" "test" { name = "tfacc-no-such-app" }`,
			ExpectError: acctest.ErrorText(`Coolify has no Gitea app named "tfacc-no-such-app".`),
		},
	)
}
