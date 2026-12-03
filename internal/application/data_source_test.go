package application_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Data source tests of coolify_application: TestAcc<Name>DataSource_<case> against a real Coolify,
// Test<Name>DataSource_<case> against the Coolify emulator. Each case creates what it reads.
//   - _basic: find by uuid and by name; the values equal the resource's.
//   - _notFound: an unknown name, a name of two objects, and a wrong set of lookup attributes.

func TestAccApplicationDataSource_basic(t *testing.T) {
	tfresource.Test(t, testApplicationDataSourceBasic(t))
}

func TestAccApplicationDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testApplicationDataSourceNotFound(t))
}

func TestApplicationDataSource_basic(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationDataSourceBasic(t))
}

func TestApplicationDataSource_notFound(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationDataSourceNotFound(t))
}

// applicationDataSourceAttrs are the attributes that the data source and the resource share.
var applicationDataSourceAttrs = []string{"uuid", "name", "description", "domains", "ports_exposes", "docker_image", "limits"}

func testApplicationDataSourceBasic(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	body := fmt.Sprintf("  name        = %q\n  description = \"Found by Terraform tests\"\n", name) + acctest.NginxBlock("")
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: acctest.ApplicationConfig(tfacctest.RandomWithPrefix("tfacc"), body) + `
resource "coolify_application" "git" {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
` + examplesRepoBlock("main") + `}

data "coolify_application" "by_uuid" {
  uuid = coolify_application.test.uuid
}

data "coolify_application" "by_name" {
  name = coolify_application.test.name
}

data "coolify_application" "git" {
  uuid = coolify_application.git.uuid
}
`,
		ConfigStateChecks: append(append(
			acctest.SameAs("data.coolify_application.by_uuid", applicationAddr, applicationDataSourceAttrs...),
			acctest.SameAs("data.coolify_application.by_name", applicationAddr, applicationDataSourceAttrs...)...),
			// The resource's health check has the hidden command and response text too.
			statecheck.CompareValuePairs("data.coolify_application.by_name", tfjsonpath.New("health_check").AtMapKey("path"),
				applicationAddr, tfjsonpath.New("health_check").AtMapKey("path"), compare.ValuesSame()),
			statecheck.CompareValuePairs("data.coolify_application.by_name", tfjsonpath.New("health_check").AtMapKey("type"),
				applicationAddr, tfjsonpath.New("health_check").AtMapKey("type"), compare.ValuesSame()),
			statecheck.ExpectKnownValue("data.coolify_application.by_name", tfjsonpath.New("build_pack"), knownvalue.StringExact("dockerimage")),
			statecheck.ExpectKnownValue("data.coolify_application.by_name", tfjsonpath.New("git_repository"), knownvalue.Null()),
			statecheck.ExpectKnownValue("data.coolify_application.by_name", tfjsonpath.New("git_branch"), knownvalue.Null()),
			statecheck.ExpectKnownValue("data.coolify_application.by_name", tfjsonpath.New("status"), knownvalue.NotNull()),
			// Coolify stores a github.com repository as owner/repo.
			statecheck.ExpectKnownValue("data.coolify_application.git", tfjsonpath.New("git_repository"), knownvalue.StringExact("coollabsio/coolify-examples")),
			statecheck.ExpectKnownValue("data.coolify_application.git", tfjsonpath.New("git_branch"), knownvalue.StringExact("main")),
			statecheck.ExpectKnownValue("data.coolify_application.git", tfjsonpath.New("build_pack"), knownvalue.StringExact("nixpacks")),
			statecheck.ExpectKnownValue("data.coolify_application.git", tfjsonpath.New("docker_image"), knownvalue.Null()),
		),
	})
}

func testApplicationDataSourceNotFound(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	resources := acctest.PlacementConfig(tfacctest.RandomWithPrefix("tfacc"))
	for _, n := range []string{"one", "two"} {
		resources += fmt.Sprintf(`
resource "coolify_application" %q {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
  name             = %q
%s}
`, n, name, acctest.NginxBlock(""))
	}
	return acctest.DataSourceCase(t,
		tfresource.TestStep{
			Config:      `data "coolify_application" "test" {}`,
			ExpectError: acctest.ExactlyOneOf,
		},
		tfresource.TestStep{
			Config:      `data "coolify_application" "test" { name = "tfacc-no-such-application" }`,
			ExpectError: acctest.ErrorText(`Coolify has no application named "tfacc-no-such-application".`),
		},
		tfresource.TestStep{
			Config: resources + fmt.Sprintf(`
data "coolify_application" "test" {
  name       = %q
  depends_on = [coolify_application.one, coolify_application.two]
}
`, name),
			ExpectError: acctest.ErrorText(fmt.Sprintf(`Coolify has 2 applications named %q`, name)),
		},
		// The destroy at the end runs with the last config: only the resources.
		tfresource.TestStep{Config: resources},
	)
}
