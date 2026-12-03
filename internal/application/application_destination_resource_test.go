package application_test

import (
	"fmt"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/application"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The additional destination tests: TestAccApplicationDestination_<case> against a real Coolify,
// TestApplicationDestination_<case> against the Coolify emulator. The application runs on the
// localhost server; Coolify refuses a second destination on the same server, so the tests add the
// server test target (COOLIFY_TEST_SSH_HOST, as the server tests do), wait until Coolify has
// validated it, and attach a new destination on it. Nothing is deployed.

const applicationDestinationAddr = "coolify_application_destination.test"

func TestAccApplicationDestination_basic(t *testing.T) {
	tfresource.Test(t, testApplicationDestinationBasic(t))
}
func TestAccApplicationDestination_replace(t *testing.T) {
	tfresource.Test(t, testApplicationDestinationReplace(t))
}
func TestAccApplicationDestination_import(t *testing.T) {
	tfresource.Test(t, testApplicationDestinationImport(t))
}
func TestAccApplicationDestination_disappears(t *testing.T) {
	tfresource.Test(t, testApplicationDestinationDisappears(t))
}
func TestAccApplicationDestination_validation(t *testing.T) {
	tfresource.Test(t, testApplicationDestinationValidation(t))
}

func applicationDestinationEmulatorTest(t *testing.T, testCase func(*testing.T) tfresource.TestCase) {
	t.Helper()
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testCase(t))
}

func TestApplicationDestination_basic(t *testing.T) {
	applicationDestinationEmulatorTest(t, testApplicationDestinationBasic)
}
func TestApplicationDestination_import(t *testing.T) {
	applicationDestinationEmulatorTest(t, testApplicationDestinationImport)
}
func TestApplicationDestination_disappears(t *testing.T) {
	applicationDestinationEmulatorTest(t, testApplicationDestinationDisappears)
}

func TestApplicationDestination_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, application.NewApplicationDestinationResource()), "application_uuid", "destination_uuid")
	applicationDestinationEmulatorTest(t, testApplicationDestinationReplace)
}

func TestApplicationDestination_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testApplicationDestinationValidation(t))
}

// secondServerConfig is the application "test" on the localhost server, and a key and the server
// "second" at the server test target, validated at once. Without a proxy: the localhost server
// runs one on that machine already.
func secondServerConfig(t *testing.T, prefix string) string {
	host, privateKey := acctest.ServerTarget(t)
	return acctest.ApplicationConfig(prefix, acctest.NginxBlock("")) + fmt.Sprintf(`
resource "coolify_private_key" "second" {
  name        = %[1]q
  private_key = %[2]q
}

resource "coolify_server" "second" {
  name             = %[1]q
  ip               = %[3]q
  private_key_uuid = coolify_private_key.second.uuid
  proxy_type       = "NONE"
  instant_validate = true
}
`, prefix, privateKey, host)
}

// attachedConfig adds the destinations with the given networks on the second server and attaches
// the one of attach.
func attachedConfig(t *testing.T, prefix string, networks []string, attach string) string {
	config := secondServerConfig(t, prefix)
	for _, network := range networks {
		config += fmt.Sprintf(`
resource "coolify_server_destination" %[1]q {
  server_uuid = coolify_server.second.uuid
  network     = %[1]q
}
`, network)
	}
	return config + fmt.Sprintf(`
resource "coolify_application_destination" "test" {
  application_uuid = coolify_application.test.uuid
  destination_uuid = coolify_server_destination.%s.uuid
}
`, attach)
}

// waitServerValidated is the first step: the application and the second server, until Coolify's
// validation in the background marks the server reachable and usable (a destination needs that).
func waitServerValidated(t *testing.T, prefix string) tfresource.TestStep {
	return tfresource.TestStep{
		Config: secondServerConfig(t, prefix),
		Check: func(s *terraform.State) error {
			uuid := s.RootModule().Resources["coolify_server.second"].Primary.Attributes["uuid"]
			deadline := time.Now().Add(3 * time.Minute)
			for {
				srv, err := acctest.Client(t).GetServer(t.Context(), uuid)
				if err != nil {
					return err
				}
				if srv.Settings.IsReachable && srv.Settings.IsUsable {
					return nil
				}
				if time.Now().After(deadline) {
					return fmt.Errorf("server %s is not reachable and usable after 3 minutes", uuid)
				}
				time.Sleep(5 * time.Second)
			}
		},
	}
}

func applicationDestinationCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckApplicationDestinationDestroyed(t),
		Steps:                    steps,
	}
}

// testApplicationDestinationBasic: attach, read back, no changes on the second plan, detach.
func testApplicationDestinationBasic(t *testing.T) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	return applicationDestinationCase(t,
		waitServerValidated(t, prefix),
		tfresource.TestStep{
			Config: attachedConfig(t, prefix, []string{prefix}, prefix),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(applicationDestinationAddr, plancheck.ResourceActionCreate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(applicationDestinationAddr, tfjsonpath.New("application_uuid"), knownvalue.NotNull()),
				statecheck.ExpectKnownValue(applicationDestinationAddr, tfjsonpath.New("destination_uuid"), knownvalue.NotNull()),
			},
			Check: testCheckApplicationDestinationMatchesAPI(t),
		},
	)
}

// testApplicationDestinationReplace: another destination detaches the old one first (one per server).
func testApplicationDestinationReplace(t *testing.T) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	networks := []string{prefix, prefix + "-2"}
	return applicationDestinationCase(t,
		waitServerValidated(t, prefix),
		tfresource.TestStep{Config: attachedConfig(t, prefix, networks, prefix)},
		tfresource.TestStep{
			Config: attachedConfig(t, prefix, networks, prefix+"-2"),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(applicationDestinationAddr, plancheck.ResourceActionDestroyBeforeCreate)},
			},
			Check: testCheckApplicationDestinationMatchesAPI(t),
		},
	)
}

// testApplicationDestinationImport: import by <application_uuid>/<destination_uuid>.
func testApplicationDestinationImport(t *testing.T) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	return applicationDestinationCase(t,
		waitServerValidated(t, prefix),
		tfresource.TestStep{Config: attachedConfig(t, prefix, []string{prefix}, prefix)},
		tfresource.TestStep{
			ResourceName:      applicationDestinationAddr,
			ImportState:       true,
			ImportStateVerify: true,
			ImportStateIdFunc: func(s *terraform.State) (string, error) {
				attrs := s.RootModule().Resources[applicationDestinationAddr].Primary.Attributes
				return attrs["application_uuid"] + "/" + attrs["destination_uuid"], nil
			},
			ImportStateVerifyIdentifierAttribute: "destination_uuid",
		},
	)
}

// testApplicationDestinationDisappears: a destination detached outside Terraform is attached again.
func testApplicationDestinationDisappears(t *testing.T) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	return applicationDestinationCase(t,
		waitServerValidated(t, prefix),
		tfresource.TestStep{
			Config: attachedConfig(t, prefix, []string{prefix}, prefix),
			Check: func(s *terraform.State) error {
				attrs := s.RootModule().Resources[applicationDestinationAddr].Primary.Attributes
				return acctest.Client(t).RemoveApplicationDestination(t.Context(), attrs["application_uuid"], attrs["destination_uuid"])
			},
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(applicationDestinationAddr, plancheck.ResourceActionCreate)},
			},
			ExpectNonEmptyPlan: true,
		},
	)
}

// testApplicationDestinationValidation: Coolify's refusals reach the user verbatim: the primary
// destination, another destination on the primary server, a missing destination. It needs only
// the localhost server, so it runs in CI without the second server.
func testApplicationDestinationValidation(t *testing.T) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	base := acctest.ApplicationConfig(prefix, acctest.NginxBlock(""))
	attach := func(destination string) string {
		return fmt.Sprintf(`
resource "coolify_application_destination" "test" {
  application_uuid = coolify_application.test.uuid
  destination_uuid = %s
}
`, destination)
	}
	return applicationDestinationCase(t,
		tfresource.TestStep{Config: base + attach(`""`), ExpectError: regexp.MustCompile(`string length must be at least 1`)},
		tfresource.TestStep{
			Config:      base + attach("data.coolify_server_destination.default.uuid"),
			ExpectError: acctest.ErrorText("HTTP 422: Destination is already the primary destination."),
		},
		tfresource.TestStep{
			Config: base + fmt.Sprintf(`
resource "coolify_server_destination" "local" {
  server_uuid = data.coolify_server.localhost.uuid
  network     = %q
}
`, prefix) + attach("coolify_server_destination.local.uuid"),
			ExpectError: acctest.ErrorText("HTTP 422: Cannot attach a destination on the same server as the primary destination."),
		},
		tfresource.TestStep{
			Config:      base + attach(`"tfacc-missing"`),
			ExpectError: acctest.ErrorText("HTTP 404: Destination not found."),
		},
		// A valid configuration last: the destroy at the end runs with it.
		tfresource.TestStep{Config: base},
	)
}

// attachedDestination reports whether the API lists the destination of the state as an
// additional destination of the application.
func attachedDestination(t *testing.T, attrs map[string]string) (bool, error) {
	destinations, err := acctest.Client(t).ListApplicationDestinations(t.Context(), attrs["application_uuid"])
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(destinations, func(d client.ApplicationDestination) bool {
		return d.UUID == attrs["destination_uuid"] && !d.IsPrimary
	}), nil
}

func testCheckApplicationDestinationMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[applicationDestinationAddr].Primary.Attributes
		attached, err := attachedDestination(t, attrs)
		if err != nil {
			return err
		}
		if !attached {
			return fmt.Errorf("destination %s is not an additional destination of application %s", attrs["destination_uuid"], attrs["application_uuid"])
		}
		return nil
	}
}

// testCheckApplicationDestinationDestroyed expects every destination of the final state detached
// (or its application deleted).
func testCheckApplicationDestinationDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_application_destination" {
				continue
			}
			attached, err := attachedDestination(t, rs.Primary.Attributes)
			if client.IsNotFound(err) {
				continue
			}
			if err != nil {
				return fmt.Errorf("checking destination %s after destroy: %w", rs.Primary.Attributes["destination_uuid"], err)
			}
			if attached {
				return fmt.Errorf("destination %s is still attached after destroy", rs.Primary.Attributes["destination_uuid"])
			}
		}
		return nil
	}
}
