package server_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Data source tests of coolify_server and coolify_server_destination: TestAcc<Name>DataSource_<case> against a real Coolify,
// Test<Name>DataSource_<case> against the Coolify emulator. Each case creates what it reads.
//   - _basic: find by uuid and by name; the values equal the resource's.
//   - _notFound: an unknown name, a name of two objects, and a wrong set of lookup attributes.

func TestAccServerDataSource_basic(t *testing.T) { tfresource.Test(t, testServerDataSourceBasic(t)) }

func TestAccServerDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testServerDataSourceNotFound(t))
}

func TestServerDataSource_basic(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServerDataSourceBasic(t))
}

func TestServerDataSource_notFound(t *testing.T) {
	acctest.NewServerTestEmulator(t)
	tfresource.UnitTest(t, testServerDataSourceNotFound(t))
}

func testServerDataSourceBasic(t *testing.T) tfresource.TestCase {
	// The server that Coolify runs on has the address host.docker.internal; another test server
	// (COOLIFY_TEST_SERVER) has its own.
	var ip knownvalue.Check = knownvalue.NotNull()
	if acctest.TestServer() == "localhost" {
		ip = knownvalue.StringExact("host.docker.internal")
	}
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: testServerConfig(t, tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc"), `description = "Found by Terraform tests"`) + `
data "coolify_server" "by_uuid" {
  uuid = coolify_server.test.uuid
}

data "coolify_server" "by_name" {
  name = coolify_server.test.name
}


# The server that Coolify runs on (or COOLIFY_TEST_SERVER).
` + acctest.TestServerData(),
		ConfigStateChecks: append(append(
			acctest.SameAs("data.coolify_server.by_uuid", serverAddr, "uuid", "name", "description", "ip", "port", "user", "proxy_type", "server_role"),
			acctest.SameAs("data.coolify_server.by_name", serverAddr, "uuid", "name", "description", "ip", "port", "user", "proxy_type", "server_role")...),
			statecheck.ExpectKnownValue("data.coolify_server.localhost", tfjsonpath.New("ip"), ip),
			statecheck.ExpectKnownValue("data.coolify_server.localhost", tfjsonpath.New("is_usable"), knownvalue.Bool(true)),
		),
	})
}

func testServerDataSourceNotFound(t *testing.T) tfresource.TestCase {
	host, _ := acctest.ServerTarget(t)
	name := tfacctest.RandomWithPrefix("tfacc")
	resources := testServerKeyConfig(t, tfacctest.RandomWithPrefix("tfacc")) + fmt.Sprintf(`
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
	return acctest.DataSourceCase(t,
		tfresource.TestStep{
			Config: `
data "coolify_server" "test" {
  uuid = "x"
  name = "y"
}
`,
			ExpectError: acctest.ExactlyOneOf,
		},
		tfresource.TestStep{
			Config:      `data "coolify_server" "test" { name = "tfacc-no-such-server" }`,
			ExpectError: acctest.ErrorText(`Coolify has no server named "tfacc-no-such-server".`),
		},
		tfresource.TestStep{
			// Two servers with one name need two addresses: the same host on two ports.
			Config: resources + fmt.Sprintf(`
data "coolify_server" "test" {
  name       = %q
  depends_on = [coolify_server.one, coolify_server.two]
}
`, name),
			ExpectError: acctest.ErrorText(fmt.Sprintf(`Coolify has 2 servers named %q`, name)),
		},
		// The destroy at the end runs with the last config: only the resources.
		tfresource.TestStep{Config: resources},
	)
}

func TestAccServerDestinationDataSource_basic(t *testing.T) {
	tfresource.Test(t, testServerDestinationDataSourceBasic(t))
}

func TestAccServerDestinationDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testServerDestinationDataSourceNotFound(t))
}

func TestServerDestinationDataSource_basic(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServerDestinationDataSourceBasic(t))
}

func TestServerDestinationDataSource_notFound(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServerDestinationDataSourceNotFound(t))
}

func testServerDestinationDataSourceBasic(t *testing.T) tfresource.TestCase {
	server := acctest.LocalhostServerUUID(t)
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: testServerDestinationConfig(server, tfacctest.RandomWithPrefix("tfacc"), "") + `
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
			acctest.SameAs("data.coolify_server_destination.by_uuid", serverDestinationAddr, "uuid", "name", "network", "server_uuid", "type"),
			acctest.SameAs("data.coolify_server_destination.by_network", serverDestinationAddr, "uuid", "name", "network", "server_uuid", "type")...),
			statecheck.ExpectKnownValue("data.coolify_server_destination.default", tfjsonpath.New("uuid"), knownvalue.NotNull()),
		),
	})
}

func testServerDestinationDataSourceNotFound(t *testing.T) tfresource.TestCase {
	server := acctest.LocalhostServerUUID(t)
	return acctest.DataSourceCase(t,
		tfresource.TestStep{
			Config: fmt.Sprintf(`
data "coolify_server_destination" "test" {
  server_uuid = %q
  network     = "tfacc-no-such-network"
}
`, server),
			ExpectError: acctest.ErrorText(fmt.Sprintf(`The server %s has no destination with the network "tfacc-no-such-network".`, server)),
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
