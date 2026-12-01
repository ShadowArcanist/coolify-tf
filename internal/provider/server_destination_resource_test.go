package provider

import (
	"fmt"
	"github.com/coollabsio/coolify-terraform/internal/emulator"
	"os"
	"regexp"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The destination tests follow the project tests: TestAccServerDestination_<case> runs against a
// real Coolify, TestServerDestination_<case> against the Coolify emulator. A destination needs a
// validated server: the tests use the localhost server, which every Coolify has.

const serverDestinationAddr = "coolify_server_destination.test"

func TestAccServerDestination_basic(t *testing.T) {
	tfresource.Test(t, testServerDestinationBasic(t))
}
func TestAccServerDestination_update(t *testing.T) {
	tfresource.Test(t, testServerDestinationUpdate(t))
}
func TestAccServerDestination_replace(t *testing.T) {
	tfresource.Test(t, testServerDestinationReplace(t))
}
func TestAccServerDestination_import(t *testing.T) {
	tfresource.Test(t, testServerDestinationImport(t))
}
func TestAccServerDestination_disappears(t *testing.T) {
	tfresource.Test(t, testServerDestinationDisappears(t))
}
func TestAccServerDestination_validation(t *testing.T) {
	tfresource.Test(t, testServerDestinationValidation(t))
}

// newDestinationTestEmulator starts the emulator with the localhost server and the server test
// target (for the test that needs a server that is not validated).
func newDestinationTestEmulator(t *testing.T) *emulator.Emulator {
	t.Helper()
	emu := newServerTestEmulator(t)
	emu.AddLocalhostServer()
	return emu
}

func TestServerDestination_basic(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServerDestinationBasic(t))
}

func TestServerDestination_update(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServerDestinationUpdate(t))
}

func TestServerDestination_replace(t *testing.T) {
	checkRequiresReplace(t, resourceSchema(t, NewServerDestinationResource()), "server_uuid", "network")
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServerDestinationReplace(t))
}

func TestServerDestination_import(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServerDestinationImport(t))
}

func TestServerDestination_disappears(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServerDestinationDisappears(t))
}

func TestServerDestination_validation(t *testing.T) {
	newDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testServerDestinationValidation(t))
}

func TestServerDestination_schema(t *testing.T) {
	for name, attr := range resourceSchema(t, NewServerDestinationResource()).Attributes {
		if attr.IsSensitive() {
			t.Errorf("attribute %s is Sensitive; a destination has no secrets", name)
		}
	}
}

// testLocalhostServerUUID finds the server that Coolify runs on (ProductionSeeder names it
// "localhost").
func testLocalhostServerUUID(t *testing.T) string {
	t.Helper()
	if os.Getenv("TF_ACC") == "" && os.Getenv(EnvDevkitRun) != emulator.DevkitRun {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set") // the TestAcc* functions build their config first
	}
	servers, err := testClient(t).ListServers(t.Context())
	if err != nil {
		t.Fatalf("listing servers to find localhost: %v", err)
	}
	for _, s := range servers {
		if s.Name == "localhost" && s.IP == "host.docker.internal" {
			return s.UUID
		}
	}
	t.Fatal("no localhost server (name localhost, ip host.docker.internal) in Coolify")
	return ""
}

func testServerDestinationConfig(serverUUID, network, name string) string {
	if name == "" {
		return fmt.Sprintf(`
resource "coolify_server_destination" "test" {
  server_uuid = %q
  network     = %q
}
`, serverUUID, network)
	}
	return fmt.Sprintf(`
resource "coolify_server_destination" "test" {
  server_uuid = %q
  network     = %q
  name        = %q
}
`, serverUUID, network, name)
}

// testServerDestinationBasic: create with Coolify's default name, read back, no changes on the
// second plan, delete.
func testServerDestinationBasic(t *testing.T) tfresource.TestCase {
	server, network := testLocalhostServerUUID(t), acctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckServerDestinationDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testServerDestinationConfig(server, network, ""),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverDestinationAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(serverDestinationAddr, tfjsonpath.New("uuid"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(serverDestinationAddr, tfjsonpath.New("server_uuid"), knownvalue.StringExact(server)),
					statecheck.ExpectKnownValue(serverDestinationAddr, tfjsonpath.New("network"), knownvalue.StringExact(network)),
					statecheck.ExpectKnownValue(serverDestinationAddr, tfjsonpath.New("name"), knownvalue.StringExact("localhost-"+network)),
					statecheck.ExpectKnownValue(serverDestinationAddr, tfjsonpath.New("type"), knownvalue.StringExact("standalone")),
				},
				Check: testCheckServerDestinationMatchesAPI(t),
			},
		},
	}
}

// testServerDestinationUpdate: the name changes in place (same uuid).
func testServerDestinationUpdate(t *testing.T) tfresource.TestCase {
	server, network := testLocalhostServerUUID(t), acctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(name string, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testServerDestinationConfig(server, network, name),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverDestinationAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(serverDestinationAddr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(serverDestinationAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
			},
			Check: testCheckServerDestinationMatchesAPI(t),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckServerDestinationDestroyed(t),
		Steps: []tfresource.TestStep{
			step(network+" first", plancheck.ResourceActionCreate),
			step(network+" second", plancheck.ResourceActionUpdate),
		},
	}
}

// testServerDestinationReplace: a new network creates a new destination.
func testServerDestinationReplace(t *testing.T) tfresource.TestCase {
	server, network := testLocalhostServerUUID(t), acctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckServerDestinationDestroyed(t),
		Steps: []tfresource.TestStep{
			{Config: testServerDestinationConfig(server, network, "")},
			{
				Config: testServerDestinationConfig(server, network+"-new", ""),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverDestinationAddr, plancheck.ResourceActionDestroyBeforeCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(serverDestinationAddr, tfjsonpath.New("network"), knownvalue.StringExact(network+"-new")),
				},
				Check: testCheckServerDestinationMatchesAPI(t),
			},
		},
	}
}

// testServerDestinationImport: import by uuid gives the same state as the create.
func testServerDestinationImport(t *testing.T) tfresource.TestCase {
	server, network := testLocalhostServerUUID(t), acctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckServerDestinationDestroyed(t),
		Steps: []tfresource.TestStep{
			{Config: testServerDestinationConfig(server, network, "imported")},
			{
				ResourceName:                         serverDestinationAddr,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "uuid",
				ImportStateIdFunc:                    serverDestinationUUIDFromState,
			},
		},
	}
}

// testServerDestinationDisappears: when the destination is deleted outside Terraform, the next
// plan wants to create it again instead of failing.
func testServerDestinationDisappears(t *testing.T) tfresource.TestCase {
	server := testLocalhostServerUUID(t)
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckServerDestinationDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testServerDestinationConfig(server, acctest.RandomWithPrefix("tfacc"), ""),
				Check: func(s *terraform.State) error {
					uuid, err := serverDestinationUUIDFromState(s)
					if err != nil {
						return err
					}
					return testClient(t).DeleteDestination(t.Context(), uuid)
				},
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverDestinationAddr, plancheck.ResourceActionCreate)},
				},
				ExpectNonEmptyPlan: true,
			},
		},
	}
}

// testServerDestinationValidation: plan-time validation catches Docker's own networks and bad
// names; the refusals of Coolify (an existing network, the same network twice, a server that
// is not validated yet) reach the user verbatim.
func testServerDestinationValidation(t *testing.T) tfresource.TestCase {
	server, network := testLocalhostServerUUID(t), acctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckServerDestinationDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config:      testServerDestinationConfig(server, "Bridge", ""),
				ExpectError: regexp.MustCompile(`value must be none of`),
			},
			{
				Config:      testServerDestinationConfig(server, "-net", ""),
				ExpectError: regexp.MustCompile(`must start with a letter or number`),
			},
			{
				// The localhost server has the network of its default destination already.
				Config:      testServerDestinationConfig(server, "coolify", ""),
				ExpectError: regexp.MustCompile(`HTTP 4(09|22)`),
			},
			{
				Config: testServerDestinationConfig(server, network, "") + fmt.Sprintf(`
resource "coolify_server_destination" "same" {
  server_uuid = %q
  network     = coolify_server_destination.test.network
}
`, server),
				ExpectError: errorText("HTTP 409: A destination with this network already exists on the server."),
			},
			{
				// A server and its destination in one apply: Coolify has not validated the server yet.
				Config: testServerConfig(t, acctest.RandomWithPrefix("tfacc"), acctest.RandomWithPrefix("tfacc"), "") + fmt.Sprintf(`
resource "coolify_server_destination" "test" {
  server_uuid = coolify_server.test.uuid
  network     = %q
}
`, network),
				ExpectError: errorText("HTTP 400: Server is not functional."),
			},
		},
	}
}

func serverDestinationUUIDFromState(s *terraform.State) (string, error) {
	rs, ok := s.RootModule().Resources[serverDestinationAddr]
	if !ok {
		return "", fmt.Errorf("%s not in state", serverDestinationAddr)
	}
	return rs.Primary.Attributes["uuid"], nil
}

// testCheckServerDestinationMatchesAPI compares the state with a GET from the API.
func testCheckServerDestinationMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		uuid, err := serverDestinationUUIDFromState(s)
		if err != nil {
			return err
		}
		d, err := testClient(t).GetDestination(t.Context(), uuid)
		if err != nil {
			return err
		}
		attrs := s.RootModule().Resources[serverDestinationAddr].Primary.Attributes
		for attr, value := range map[string]string{"name": d.Name, "network": d.Network, "server_uuid": d.ServerUUID, "type": d.Type} {
			if attrs[attr] != value {
				return fmt.Errorf("state %s = %q, API %s = %q", attr, attrs[attr], attr, value)
			}
		}
		return nil
	}
}

// testCheckServerDestinationDestroyed expects a 404 for every destination left in the final state.
func testCheckServerDestinationDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_server_destination" {
				continue
			}
			uuid := rs.Primary.Attributes["uuid"]
			_, err := testClient(t).GetDestination(t.Context(), uuid)
			if err == nil {
				return fmt.Errorf("destination %s still exists after destroy", uuid)
			}
			if !client.IsNotFound(err) {
				return fmt.Errorf("checking destination %s after destroy: %w", uuid, err)
			}
		}
		return nil
	}
}
