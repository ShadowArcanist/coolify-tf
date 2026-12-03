package project_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Data source tests of coolify_project and coolify_project_environment: TestAcc<Name>DataSource_<case> against a real Coolify,
// Test<Name>DataSource_<case> against the Coolify emulator. Each case creates what it reads.
//   - _basic: find by uuid and by name; the values equal the resource's.
//   - _notFound: an unknown name, a name of two objects, and a wrong set of lookup attributes.

func TestAccProjectDataSource_basic(t *testing.T) { tfresource.Test(t, testProjectDataSourceBasic(t)) }

func TestAccProjectDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testProjectDataSourceNotFound(t))
}

func TestProjectDataSource_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testProjectDataSourceBasic(t))
}

func TestProjectDataSource_notFound(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testProjectDataSourceNotFound(t))
}

func testProjectDataSourceBasic(t *testing.T) tfresource.TestCase {
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: acctest.ProjectConfig(tfacctest.RandomWithPrefix("tfacc"), "Found by Terraform tests") + `
data "coolify_project" "by_uuid" {
  uuid = coolify_project.test.uuid
}

data "coolify_project" "by_name" {
  name = coolify_project.test.name
}
`,
		ConfigStateChecks: append(
			acctest.SameAs("data.coolify_project.by_uuid", projectAddr, "uuid", "name", "description"),
			acctest.SameAs("data.coolify_project.by_name", projectAddr, "uuid", "name", "description")...),
	})
}

func testProjectDataSourceNotFound(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	resources := fmt.Sprintf(`
resource "coolify_project" "one" {
  name = %[1]q
}

resource "coolify_project" "two" {
  name = %[1]q
}
`, name)
	return acctest.DataSourceCase(t,
		tfresource.TestStep{
			Config:      `data "coolify_project" "test" {}`,
			ExpectError: acctest.ExactlyOneOf,
		},
		tfresource.TestStep{
			Config:      `data "coolify_project" "test" { name = "tfacc-no-such-project" }`,
			ExpectError: acctest.ErrorText(`Coolify has no project named "tfacc-no-such-project".`),
		},
		tfresource.TestStep{
			Config: resources + fmt.Sprintf(`
data "coolify_project" "test" {
  name       = %q
  depends_on = [coolify_project.one, coolify_project.two]
}
`, name),
			ExpectError: acctest.ErrorText(fmt.Sprintf(`Coolify has 2 projects named %q`, name)),
		},
		// The destroy at the end runs with the last config: only the resources.
		tfresource.TestStep{Config: resources},
	)
}

func TestAccProjectEnvironmentDataSource_basic(t *testing.T) {
	tfresource.Test(t, testProjectEnvironmentDataSourceBasic(t))
}

func TestAccProjectEnvironmentDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testProjectEnvironmentDataSourceNotFound(t))
}

func TestProjectEnvironmentDataSource_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testProjectEnvironmentDataSourceBasic(t))
}

func TestProjectEnvironmentDataSource_notFound(t *testing.T) {
	emulator.New(t).ExpectRejections = true
	tfresource.UnitTest(t, testProjectEnvironmentDataSourceNotFound(t))
}

func testProjectEnvironmentDataSourceBasic(t *testing.T) tfresource.TestCase {
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: acctest.ProjectEnvironmentConfig(tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc"), "Found by Terraform tests") + `
data "coolify_project_environment" "by_uuid" {
  project_uuid = coolify_project.test.uuid
  uuid         = coolify_project_environment.test.uuid
}

data "coolify_project_environment" "by_name" {
  project_uuid = coolify_project.test.uuid
  name         = coolify_project_environment.test.name
}

# Every project has it.
data "coolify_project_environment" "production" {
  project_uuid = coolify_project.test.uuid
  name         = "production"
}
`,
		ConfigStateChecks: append(append(
			acctest.SameAs("data.coolify_project_environment.by_uuid", projectEnvironmentAddr, "uuid", "name", "description", "project_uuid"),
			acctest.SameAs("data.coolify_project_environment.by_name", projectEnvironmentAddr, "uuid", "name", "description", "project_uuid")...),
			statecheck.ExpectKnownValue("data.coolify_project_environment.production", tfjsonpath.New("uuid"), knownvalue.NotNull()),
		),
	})
}

func testProjectEnvironmentDataSourceNotFound(t *testing.T) tfresource.TestCase {
	project := acctest.ProjectConfig(tfacctest.RandomWithPrefix("tfacc"), "")
	return acctest.DataSourceCase(t,
		tfresource.TestStep{
			Config:      `data "coolify_project_environment" "test" { project_uuid = "x" }`,
			ExpectError: acctest.ExactlyOneOf,
		},
		tfresource.TestStep{
			Config: project + `
data "coolify_project_environment" "test" {
  project_uuid = coolify_project.test.uuid
  name         = "no-such-environment"
}
`,
			ExpectError: acctest.ErrorText("HTTP 404: Environment not found."),
		},
		// The destroy at the end runs with the last config: only the resources.
		tfresource.TestStep{Config: project},
	)
}
