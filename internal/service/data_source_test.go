package service_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Data source tests of coolify_service: TestAcc<Name>DataSource_<case> against a real Coolify,
// Test<Name>DataSource_<case> against the Coolify emulator. Each case creates what it reads.
//   - _basic: find by uuid and by name; the values equal the resource's.
//   - _notFound: an unknown name, a name of two objects, and a wrong set of lookup attributes.

func TestAccServiceDataSource_basic(t *testing.T) {
	tfresource.Test(t, testServiceDataSourceBasic(t))
}

func TestAccServiceDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testServiceDataSourceNotFound(t))
}

func TestServiceDataSource_basic(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServiceDataSourceBasic(t))
}

func TestServiceDataSource_notFound(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServiceDataSourceNotFound(t))
}

// serviceDataSourceAttrs are the attributes that the data source and the resource share.
var serviceDataSourceAttrs = []string{"uuid", "name", "description", "connect_to_docker_network", "applications", "databases"}

// templateServiceConfig is a service "<name>" from the it-tools template in the placement of PlacementConfig.
func templateServiceConfig(resource, body string) string {
	return fmt.Sprintf(`
resource "coolify_service" %q {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
  type             = "it-tools"
%s}
`, resource, body)
}

func testServiceDataSourceBasic(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	body := fmt.Sprintf("  name        = %q\n  description = \"Found by Terraform tests\"\n", name) + composeBody("", fmt.Sprintf("https://%s.example.com", name))
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: acctest.ServiceConfig(tfacctest.RandomWithPrefix("tfacc"), body) + templateServiceConfig("template", "") + `
data "coolify_service" "by_uuid" {
  uuid = coolify_service.test.uuid
}

data "coolify_service" "by_name" {
  name = coolify_service.test.name
}

data "coolify_service" "template" {
  uuid = coolify_service.template.uuid
}
`,
		ConfigStateChecks: append(append(append(
			acctest.SameAs("data.coolify_service.by_uuid", serviceAddr, serviceDataSourceAttrs...),
			acctest.SameAs("data.coolify_service.by_name", serviceAddr, serviceDataSourceAttrs...)...),
			acctest.SameAs("data.coolify_service.template", "coolify_service.template", "uuid", "name", "type", "applications", "databases")...),
			statecheck.ExpectKnownValue("data.coolify_service.by_name", tfjsonpath.New("type"), knownvalue.Null()),
			statecheck.ExpectKnownValue("data.coolify_service.by_name", tfjsonpath.New("status"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue("data.coolify_service.template", tfjsonpath.New("type"), knownvalue.StringExact("it-tools")),
		),
	})
}

func testServiceDataSourceNotFound(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	body := fmt.Sprintf("  name             = %q\n", name)
	resources := acctest.PlacementConfig(tfacctest.RandomWithPrefix("tfacc")) + templateServiceConfig("one", body) + templateServiceConfig("two", body)
	return acctest.DataSourceCase(t,
		tfresource.TestStep{
			Config:      `data "coolify_service" "test" {}`,
			ExpectError: acctest.ExactlyOneOf,
		},
		tfresource.TestStep{
			Config:      `data "coolify_service" "test" { name = "tfacc-no-such-service" }`,
			ExpectError: acctest.ErrorText(`Coolify has no service named "tfacc-no-such-service".`),
		},
		tfresource.TestStep{
			Config: resources + fmt.Sprintf(`
data "coolify_service" "test" {
  name       = %q
  depends_on = [coolify_service.one, coolify_service.two]
}
`, name),
			ExpectError: acctest.ErrorText(fmt.Sprintf(`Coolify has 2 services named %q`, name)),
		},
		// The destroy at the end runs with the last config: only the resources.
		tfresource.TestStep{Config: resources},
	)
}
