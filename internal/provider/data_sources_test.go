package provider

import (
	"fmt"
	"github.com/coollabsio/coolify-terraform/internal/emulator"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Data source tests: TestAcc<Name>DataSource_<case> against a real Coolify,
// Test<Name>DataSource_<case> against the Coolify emulator. Each case creates what it reads.
//   - _basic: find by uuid and by name; the values equal the resource's.
//   - _notFound: an unknown name, a name of two objects, and a wrong set of lookup attributes.

var exactlyOneOf = regexp.MustCompile(`Exactly one of these attributes must be configured`)

// sameAs expects that the data source has the resource's value for each attribute.
func sameAs(dataAddr, resourceAddr string, attrs ...string) []statecheck.StateCheck {
	checks := make([]statecheck.StateCheck, 0, len(attrs))
	for _, attr := range attrs {
		checks = append(checks, statecheck.CompareValuePairs(dataAddr, tfjsonpath.New(attr), resourceAddr, tfjsonpath.New(attr), compare.ValuesSame()))
	}
	return checks
}

func dataSourceCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    steps,
	}
}

// --- coolify_project ---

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
	return dataSourceCase(t, tfresource.TestStep{
		Config: testProjectConfig(acctest.RandomWithPrefix("tfacc"), "Found by Terraform tests") + `
data "coolify_project" "by_uuid" {
  uuid = coolify_project.test.uuid
}

data "coolify_project" "by_name" {
  name = coolify_project.test.name
}
`,
		ConfigStateChecks: append(
			sameAs("data.coolify_project.by_uuid", projectAddr, "uuid", "name", "description"),
			sameAs("data.coolify_project.by_name", projectAddr, "uuid", "name", "description")...),
	})
}

func testProjectDataSourceNotFound(t *testing.T) tfresource.TestCase {
	name := acctest.RandomWithPrefix("tfacc")
	resources := fmt.Sprintf(`
resource "coolify_project" "one" {
  name = %[1]q
}

resource "coolify_project" "two" {
  name = %[1]q
}
`, name)
	return dataSourceCase(t,
		tfresource.TestStep{
			Config:      `data "coolify_project" "test" {}`,
			ExpectError: exactlyOneOf,
		},
		tfresource.TestStep{
			Config:      `data "coolify_project" "test" { name = "tfacc-no-such-project" }`,
			ExpectError: errorText(`Coolify has no project named "tfacc-no-such-project".`),
		},
		tfresource.TestStep{
			Config: resources + fmt.Sprintf(`
data "coolify_project" "test" {
  name       = %q
  depends_on = [coolify_project.one, coolify_project.two]
}
`, name),
			ExpectError: errorText(fmt.Sprintf(`Coolify has 2 projects named %q`, name)),
		},
		// The destroy at the end runs with the last config: only the resources.
		tfresource.TestStep{Config: resources},
	)
}

// --- coolify_project_environment ---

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
	return dataSourceCase(t, tfresource.TestStep{
		Config: testProjectEnvironmentConfig(acctest.RandomWithPrefix("tfacc"), acctest.RandomWithPrefix("tfacc"), "Found by Terraform tests") + `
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
			sameAs("data.coolify_project_environment.by_uuid", projectEnvironmentAddr, "uuid", "name", "description", "project_uuid"),
			sameAs("data.coolify_project_environment.by_name", projectEnvironmentAddr, "uuid", "name", "description", "project_uuid")...),
			statecheck.ExpectKnownValue("data.coolify_project_environment.production", tfjsonpath.New("uuid"), knownvalue.NotNull()),
		),
	})
}

func testProjectEnvironmentDataSourceNotFound(t *testing.T) tfresource.TestCase {
	project := testProjectConfig(acctest.RandomWithPrefix("tfacc"), "")
	return dataSourceCase(t,
		tfresource.TestStep{
			Config:      `data "coolify_project_environment" "test" { project_uuid = "x" }`,
			ExpectError: exactlyOneOf,
		},
		tfresource.TestStep{
			Config: project + `
data "coolify_project_environment" "test" {
  project_uuid = coolify_project.test.uuid
  name         = "no-such-environment"
}
`,
			ExpectError: errorText("HTTP 404: Environment not found."),
		},
		// The destroy at the end runs with the last config: only the resources.
		tfresource.TestStep{Config: project},
	)
}

// --- coolify_private_key ---

func TestAccPrivateKeyDataSource_basic(t *testing.T) {
	tfresource.Test(t, testPrivateKeyDataSourceBasic(t))
}
func TestAccPrivateKeyDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testPrivateKeyDataSourceNotFound(t))
}

func TestPrivateKeyDataSource_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testPrivateKeyDataSourceBasic(t))
}

func TestPrivateKeyDataSource_notFound(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testPrivateKeyDataSourceNotFound(t))
}

func TestPrivateKeyDataSource_schema(t *testing.T) {
	// The data source must never give the private key.
	if _, ok := dataSourceSchema(t, NewPrivateKeyDataSource()).Attributes["private_key"]; ok {
		t.Error("the coolify_private_key data source must not have a private_key attribute")
	}
}

func testPrivateKeyDataSourceBasic(t *testing.T) tfresource.TestCase {
	return dataSourceCase(t, tfresource.TestStep{
		Config: testPrivateKeyConfig(acctest.RandomWithPrefix("tfacc"), "Found by Terraform tests", newTestKey(t).private) + `
data "coolify_private_key" "by_uuid" {
  uuid = coolify_private_key.test.uuid
}

data "coolify_private_key" "by_name" {
  name = coolify_private_key.test.name
}
`,
		ConfigStateChecks: append(
			sameAs("data.coolify_private_key.by_uuid", privateKeyAddr, "uuid", "name", "description", "public_key", "fingerprint"),
			sameAs("data.coolify_private_key.by_name", privateKeyAddr, "uuid", "name", "description", "public_key", "fingerprint")...),
	})
}

func testPrivateKeyDataSourceNotFound(t *testing.T) tfresource.TestCase {
	name := acctest.RandomWithPrefix("tfacc")
	resources := fmt.Sprintf(`
resource "coolify_private_key" "one" {
  name        = %[1]q
  private_key = %[2]q
}

resource "coolify_private_key" "two" {
  name        = %[1]q
  private_key = %[3]q
}
`, name, newTestKey(t).private, newTestKey(t).private)
	return dataSourceCase(t,
		tfresource.TestStep{
			Config:      `data "coolify_private_key" "test" {}`,
			ExpectError: exactlyOneOf,
		},
		tfresource.TestStep{
			Config:      `data "coolify_private_key" "test" { name = "tfacc-no-such-key" }`,
			ExpectError: errorText(`Coolify has no private key named "tfacc-no-such-key".`),
		},
		tfresource.TestStep{
			Config: resources + fmt.Sprintf(`
data "coolify_private_key" "test" {
  name       = %q
  depends_on = [coolify_private_key.one, coolify_private_key.two]
}
`, name),
			ExpectError: errorText(fmt.Sprintf(`Coolify has 2 private keys named %q`, name)),
		},
		// The destroy at the end runs with the last config: only the resources.
		tfresource.TestStep{Config: resources},
	)
}

// --- coolify_server ---

func TestAccServerDataSource_basic(t *testing.T) { tfresource.Test(t, testServerDataSourceBasic(t)) }
func TestAccServerDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testServerDataSourceNotFound(t))
}

func TestServerDataSource_basic(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServerDataSourceBasic(t))
}

func TestServerDataSource_notFound(t *testing.T) {
	newServerTestEmulator(t)
	tfresource.UnitTest(t, testServerDataSourceNotFound(t))
}

func testServerDataSourceBasic(t *testing.T) tfresource.TestCase {
	return dataSourceCase(t, tfresource.TestStep{
		Config: testServerConfig(t, acctest.RandomWithPrefix("tfacc"), acctest.RandomWithPrefix("tfacc"), `description = "Found by Terraform tests"`) + `
data "coolify_server" "by_uuid" {
  uuid = coolify_server.test.uuid
}

data "coolify_server" "by_name" {
  name = coolify_server.test.name
}

# The server that Coolify runs on.
data "coolify_server" "localhost" {
  name = "localhost"
}
`,
		ConfigStateChecks: append(append(
			sameAs("data.coolify_server.by_uuid", serverAddr, "uuid", "name", "description", "ip", "port", "user", "proxy_type", "server_role"),
			sameAs("data.coolify_server.by_name", serverAddr, "uuid", "name", "description", "ip", "port", "user", "proxy_type", "server_role")...),
			statecheck.ExpectKnownValue("data.coolify_server.localhost", tfjsonpath.New("ip"), knownvalue.StringExact("host.docker.internal")),
			statecheck.ExpectKnownValue("data.coolify_server.localhost", tfjsonpath.New("is_usable"), knownvalue.Bool(true)),
		),
	})
}

func testServerDataSourceNotFound(t *testing.T) tfresource.TestCase {
	host, _ := testServerTarget(t)
	name := acctest.RandomWithPrefix("tfacc")
	resources := testServerKeyConfig(t, acctest.RandomWithPrefix("tfacc")) + fmt.Sprintf(`
resource "coolify_server" "one" {
  name             = %[1]q
  ip               = %[2]q
  port             = 2201
  private_key_uuid = coolify_private_key.test.uuid
}

resource "coolify_server" "two" {
  name             = %[1]q
  ip               = %[2]q
  port             = 2202
  private_key_uuid = coolify_private_key.test.uuid
}
`, name, host)
	return dataSourceCase(t,
		tfresource.TestStep{
			Config: `
data "coolify_server" "test" {
  uuid = "x"
  name = "y"
}
`,
			ExpectError: exactlyOneOf,
		},
		tfresource.TestStep{
			Config:      `data "coolify_server" "test" { name = "tfacc-no-such-server" }`,
			ExpectError: errorText(`Coolify has no server named "tfacc-no-such-server".`),
		},
		tfresource.TestStep{
			// Two servers with one name need two addresses: the same host on two ports.
			Config: resources + fmt.Sprintf(`
data "coolify_server" "test" {
  name       = %q
  depends_on = [coolify_server.one, coolify_server.two]
}
`, name),
			ExpectError: errorText(fmt.Sprintf(`Coolify has 2 servers named %q`, name)),
		},
		// The destroy at the end runs with the last config: only the resources.
		tfresource.TestStep{Config: resources},
	)
}

// --- coolify_server_destination ---

func TestAccServerDestinationDataSource_basic(t *testing.T) {
	tfresource.Test(t, testServerDestinationDataSourceBasic(t))
}
func TestAccServerDestinationDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testServerDestinationDataSourceNotFound(t))
}

func TestServerDestinationDataSource_basic(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServerDestinationDataSourceBasic(t))
}

func TestServerDestinationDataSource_notFound(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServerDestinationDataSourceNotFound(t))
}

func testServerDestinationDataSourceBasic(t *testing.T) tfresource.TestCase {
	server := testLocalhostServerUUID(t)
	return dataSourceCase(t, tfresource.TestStep{
		Config: testServerDestinationConfig(server, acctest.RandomWithPrefix("tfacc"), "") + `
data "coolify_server_destination" "by_uuid" {
  uuid = coolify_server_destination.test.uuid
}

data "coolify_server_destination" "by_network" {
  server_uuid = coolify_server_destination.test.server_uuid
  network     = coolify_server_destination.test.network
}

# Every validated server has it.
data "coolify_server_destination" "default" {
  server_uuid = coolify_server_destination.test.server_uuid
  network     = "coolify"
}
`,
		ConfigStateChecks: append(append(
			sameAs("data.coolify_server_destination.by_uuid", serverDestinationAddr, "uuid", "name", "network", "server_uuid", "type"),
			sameAs("data.coolify_server_destination.by_network", serverDestinationAddr, "uuid", "name", "network", "server_uuid", "type")...),
			statecheck.ExpectKnownValue("data.coolify_server_destination.default", tfjsonpath.New("uuid"), knownvalue.NotNull()),
		),
	})
}

func testServerDestinationDataSourceNotFound(t *testing.T) tfresource.TestCase {
	server := testLocalhostServerUUID(t)
	return dataSourceCase(t,
		tfresource.TestStep{
			Config: fmt.Sprintf(`
data "coolify_server_destination" "test" {
  server_uuid = %q
  network     = "tfacc-no-such-network"
}
`, server),
			ExpectError: errorText(fmt.Sprintf(`The server %s has no destination with the network "tfacc-no-such-network".`, server)),
		},
		tfresource.TestStep{
			Config:      `data "coolify_server_destination" "test" { server_uuid = "x" }`,
			ExpectError: regexp.MustCompile(`These attributes must be configured together`),
		},
		tfresource.TestStep{
			Config:      `data "coolify_server_destination" "test" { network = "coolify" }`,
			ExpectError: regexp.MustCompile(`(Exactly one of these attributes must be configured|These attributes must be configured together)`),
		},
	)
}
