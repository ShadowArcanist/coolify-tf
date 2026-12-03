package server_test

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/provider"
	"github.com/coollabsio/terraform-provider-coolify/internal/server"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The registry login tests: TestAccServerRegistry_<case> against a real Coolify,
// TestServerRegistry_<case> against the Coolify emulator. Coolify runs docker login on the
// localhost server, so the real runs need a registry with a test account (COOLIFY_TEST_REGISTRY,
// COOLIFY_TEST_REGISTRY_USERNAME, COOLIFY_TEST_REGISTRY_PASSWORD) and a token with deploy and
// read:sensitive (COOLIFY_TEST_DEPLOY=1, e.g. a root token). In CI the group "full" has both: a
// registry at localhost:5000 on the runner (.github/scripts/ci-services.sh); the other groups run
// only _validation.

const (
	serverRegistryAddr = "coolify_server_registry.test"

	EnvTestRegistry         = "COOLIFY_TEST_REGISTRY" // host of the registry, e.g. ghcr.io
	EnvTestRegistryUsername = "COOLIFY_TEST_REGISTRY_USERNAME"
	EnvTestRegistryPassword = "COOLIFY_TEST_REGISTRY_PASSWORD"
)

func TestAccServerRegistry_basic(t *testing.T)  { tfresource.Test(t, testServerRegistryBasic(t)) }
func TestAccServerRegistry_update(t *testing.T) { tfresource.Test(t, testServerRegistryUpdate(t)) }
func TestAccServerRegistry_import(t *testing.T) { tfresource.Test(t, testServerRegistryImport(t)) }
func TestAccServerRegistry_disappears(t *testing.T) {
	tfresource.Test(t, testServerRegistryDisappears(t))
}
func TestAccServerRegistry_validation(t *testing.T) {
	tfresource.Test(t, testServerRegistryValidation(t))
}

// newRegistryTestEmulator starts the emulator with the localhost server, a token that may log in
// and read the logins, and a registry account.
func newRegistryTestEmulator(t *testing.T) {
	t.Helper()
	emu := acctest.NewDestinationTestEmulator(t)
	emu.AllowDeploy()
	emu.AllowReadSensitive()
	t.Setenv(EnvTestRegistry, "registry.example.com:5000")
	t.Setenv(EnvTestRegistryUsername, "tfacc")
	t.Setenv(EnvTestRegistryPassword, "tfacc-password")
}

func registryEmulatorTest(t *testing.T, testCase func(*testing.T) tfresource.TestCase) {
	t.Helper()
	newRegistryTestEmulator(t)
	tfresource.UnitTest(t, testCase(t))
}

func TestServerRegistry_basic(t *testing.T)  { registryEmulatorTest(t, testServerRegistryBasic) }
func TestServerRegistry_update(t *testing.T) { registryEmulatorTest(t, testServerRegistryUpdate) }
func TestServerRegistry_import(t *testing.T) { registryEmulatorTest(t, testServerRegistryImport) }
func TestServerRegistry_disappears(t *testing.T) {
	registryEmulatorTest(t, testServerRegistryDisappears)
}

func TestServerRegistry_validation(t *testing.T) {
	// Like the CI token: no deploy permission.
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testServerRegistryValidation(t))
}

// TestServerRegistry_replace: another server or registry is another login. The real runs have one
// registry account, so only the emulator changes the registry.
func TestServerRegistry_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, server.NewServerRegistryResource()), "server_uuid", "registry")
	newRegistryTestEmulator(t)
	serverUUID := acctest.LocalhostServerUUID(t)
	config := func(registry string) string {
		return testServerRegistryConfig(serverUUID, registry, "tfacc", `password = "tfacc-password"`)
	}
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerRegistryDestroyed(t),
		Steps: []tfresource.TestStep{
			{Config: config("registry.example.com")},
			{
				Config: config("docker.io"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverRegistryAddr, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: testCheckServerRegistryMatchesAPI(t),
			},
		},
	})
}

func TestServerRegistry_schema(t *testing.T) {
	for name, attr := range acctest.ResourceSchema(t, server.NewServerRegistryResource()).Attributes {
		if got, want := attr.IsSensitive(), name == "password" || name == "password_wo"; got != want {
			t.Errorf("attribute %s: Sensitive = %t, want %t", name, got, want)
		}
		if got, want := attr.IsWriteOnly(), name == "password_wo"; got != want {
			t.Errorf("attribute %s: WriteOnly = %t, want %t", name, got, want)
		}
	}
}

// registryTarget returns the registry account of the tests and skips without one.
func registryTarget(t *testing.T) (registry, username, password string) {
	t.Helper()
	acctest.Privileged(t)
	registry, username, password = os.Getenv(EnvTestRegistry), os.Getenv(EnvTestRegistryUsername), os.Getenv(EnvTestRegistryPassword)
	if os.Getenv(provider.EnvDevkitRun) == emulator.DevkitRun || (registry != "" && username != "" && password != "" && os.Getenv(acctest.EnvTestDeploy) != "") {
		return registry, username, password
	}
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set") // the TestAcc* functions build their config first
	}
	t.Skipf("Coolify runs docker login on the server: set %s, %s, %s for a registry account and %s=1 for a token with deploy and read:sensitive",
		EnvTestRegistry, EnvTestRegistryUsername, EnvTestRegistryPassword, acctest.EnvTestDeploy)
	return "", "", ""
}

// testServerRegistryConfig is the login "test" with the password line given.
func testServerRegistryConfig(serverUUID, registry, username, password string) string {
	return fmt.Sprintf(`
resource "coolify_server_registry" "test" {
  server_uuid = %q
  registry    = %q
  username    = %q
  %s
}
`, serverUUID, registry, username, password)
}

func serverRegistryCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerRegistryDestroyed(t),
		Steps:                    steps,
	}
}

// testServerRegistryBasic: log in, read back, no changes on the second plan, log out.
func testServerRegistryBasic(t *testing.T) tfresource.TestCase {
	registry, username, password := registryTarget(t)
	serverUUID := acctest.LocalhostServerUUID(t)
	return serverRegistryCase(t, tfresource.TestStep{
		Config: testServerRegistryConfig(serverUUID, registry, username, fmt.Sprintf("password = %q", password)),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverRegistryAddr, plancheck.ResourceActionCreate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(serverRegistryAddr, tfjsonpath.New("server_uuid"), knownvalue.StringExact(serverUUID)),
			statecheck.ExpectKnownValue(serverRegistryAddr, tfjsonpath.New("registry"), knownvalue.StringExact(registry)),
			statecheck.ExpectKnownValue(serverRegistryAddr, tfjsonpath.New("username"), knownvalue.StringExact(username)),
			statecheck.ExpectKnownValue(serverRegistryAddr, tfjsonpath.New("password"), knownvalue.StringExact(password)),
			statecheck.ExpectKnownValue(serverRegistryAddr, tfjsonpath.New("password_wo_version"), knownvalue.Null()),
		},
		Check: testCheckServerRegistryMatchesAPI(t),
	})
}

// testServerRegistryUpdate: moving the password to password_wo logs in again in place; the
// write-only password never reaches the state, and only a new version sends it again.
func testServerRegistryUpdate(t *testing.T) tfresource.TestCase {
	registry, username, password := registryTarget(t)
	serverUUID := acctest.LocalhostServerUUID(t)
	writeOnly := func(version int) string {
		return testServerRegistryConfig(serverUUID, registry, username,
			fmt.Sprintf("password_wo = %q\n  password_wo_version = %d", password, version))
	}
	update := func(config string, version int64) tfresource.TestStep {
		return tfresource.TestStep{
			Config: config,
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverRegistryAddr, plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(serverRegistryAddr, tfjsonpath.New("password"), knownvalue.Null()),
				statecheck.ExpectKnownValue(serverRegistryAddr, tfjsonpath.New("password_wo"), knownvalue.Null()),
				statecheck.ExpectKnownValue(serverRegistryAddr, tfjsonpath.New("password_wo_version"), knownvalue.Int64Exact(version)),
			},
			Check: testCheckServerRegistryMatchesAPI(t),
		}
	}
	return serverRegistryCase(t,
		tfresource.TestStep{Config: testServerRegistryConfig(serverUUID, registry, username, fmt.Sprintf("password = %q", password))},
		update(writeOnly(1), 1),
		update(writeOnly(2), 2),
	)
}

// testServerRegistryImport: import by <server_uuid>/<registry>. Coolify never returns the
// password, so the next apply logs in again.
func testServerRegistryImport(t *testing.T) tfresource.TestCase {
	registry, username, password := registryTarget(t)
	serverUUID := acctest.LocalhostServerUUID(t)
	config := testServerRegistryConfig(serverUUID, registry, username, fmt.Sprintf("password = %q", password))
	return serverRegistryCase(t,
		tfresource.TestStep{Config: config},
		tfresource.TestStep{
			ResourceName:                         serverRegistryAddr,
			ImportState:                          true,
			ImportStateId:                        serverUUID + "/" + registry,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "registry",
			ImportStateVerifyIgnore:              []string{"password"},
		},
	)
}

// testServerRegistryDisappears: a logout outside Terraform makes the next plan log in again.
func testServerRegistryDisappears(t *testing.T) tfresource.TestCase {
	registry, username, password := registryTarget(t)
	serverUUID := acctest.LocalhostServerUUID(t)
	return serverRegistryCase(t, tfresource.TestStep{
		Config: testServerRegistryConfig(serverUUID, registry, username, fmt.Sprintf("password = %q", password)),
		Check: func(*terraform.State) error {
			return acctest.Client(t).LogoutServerRegistry(t.Context(), serverUUID, registry)
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverRegistryAddr, plancheck.ResourceActionCreate)},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testServerRegistryValidation: plan-time validation catches registries and usernames that
// Coolify refuses or rewrites and a wrong choice of password attributes; a token without the
// deploy permission gets Coolify's 403. Nothing is created, so it runs in CI.
func testServerRegistryValidation(t *testing.T) tfresource.TestCase {
	serverUUID := acctest.LocalhostServerUUID(t)
	step := func(registry, username, password, want string) tfresource.TestStep {
		return tfresource.TestStep{
			Config:      testServerRegistryConfig(serverUUID, registry, username, password),
			ExpectError: regexp.MustCompile(want),
		}
	}
	const pw = `password = "secret"`
	steps := []tfresource.TestStep{
		step("GHCR.io", "tfacc", pw, `must be a registry host in lower case`),
		step("https://ghcr.io", "tfacc", pw, `must be a registry host in lower case`),
		step("ghcr.io/owner", "tfacc", pw, `must be a registry host in lower case`),
		step("index.docker.io", "tfacc", pw, `value must be none of`),
		step("ghcr.io", "tf acc", pw, `must not contain spaces`),
		step("ghcr.io", "tfacc", `password = " secret"`, `must not start or end with whitespace`),
		step("ghcr.io", "tfacc", "", `Exactly one of these attributes must be configured`),
		step("ghcr.io", "tfacc", pw+"\n  password_wo = \"secret\"\n  password_wo_version = 1", `Invalid Attribute Combination`),
		step("ghcr.io", "tfacc", `password_wo = "secret"`, `Attribute "password_wo_version" must be specified`),
	}
	if !acctest.CanDeploy(t) {
		steps = append(steps, tfresource.TestStep{
			Config:      testServerRegistryConfig(serverUUID, "ghcr.io", "tfacc", pw),
			ExpectError: acctest.ErrorText("HTTP 403: Missing required permissions: deploy"),
		})
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps:                    steps,
	}
}

// findRegistryLogin returns the login of the resource at addr from the API, or nil.
func findRegistryLogin(t *testing.T, attrs map[string]string) (*client.ServerRegistry, error) {
	list, err := acctest.Client(t).ListServerRegistries(t.Context(), attrs["server_uuid"])
	if err != nil {
		return nil, err
	}
	if list.Error != nil {
		return nil, fmt.Errorf("coolify could not read the registry logins: %s", *list.Error)
	}
	for _, row := range list.Registries {
		if row.Registry == attrs["registry"] && row.LoggedIn {
			return &row, nil
		}
	}
	return nil, nil
}

// testCheckServerRegistryMatchesAPI expects the login with the username of the state.
func testCheckServerRegistryMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[serverRegistryAddr]
		if !ok {
			return fmt.Errorf("%s not in state", serverRegistryAddr)
		}
		login, err := findRegistryLogin(t, rs.Primary.Attributes)
		if err != nil {
			return err
		}
		if login == nil {
			return fmt.Errorf("server has no login for %s", rs.Primary.Attributes["registry"])
		}
		if login.Username != nil && *login.Username != rs.Primary.Attributes["username"] {
			return fmt.Errorf("state username = %q, API username = %q", rs.Primary.Attributes["username"], *login.Username)
		}
		return nil
	}
}

// testCheckServerRegistryDestroyed expects no login for every registry left in the final state.
func testCheckServerRegistryDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_server_registry" {
				continue
			}
			login, err := findRegistryLogin(t, rs.Primary.Attributes)
			if err != nil {
				return fmt.Errorf("checking the login for %s after destroy: %w", rs.Primary.Attributes["registry"], err)
			}
			if login != nil {
				return fmt.Errorf("server is still logged in to %s after destroy", rs.Primary.Attributes["registry"])
			}
		}
		return nil
	}
}
