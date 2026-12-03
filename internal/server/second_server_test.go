package server_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The second-server cases use a server at the SSH test host that Coolify never validates (proxy
// NONE): Coolify gives every new server the destination "coolify" (Server.php#L211-L238), and
// places applications and databases there without connecting. Only this test uses the server, so
// its lookups list exactly what the test put on it.

func TestAccServer_resources(t *testing.T) { tfresource.Test(t, testServerResources(t)) }

func TestServer_resources(t *testing.T) {
	acctest.NewServerTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testServerResources(t))
}

// secondServerConfig is the server "test" at the test host with an application (with a domain) and
// a Redis database on its default destination, and the lookups of the server.
func secondServerConfig(t *testing.T, key, name string) string {
	return testServerConfig(t, key, name, `proxy_type = "NONE"`) + fmt.Sprintf(`
resource "coolify_project" "test" {
  name = %[1]q
}

data "coolify_project_environment" "production" {
  project_uuid = coolify_project.test.uuid
  name         = "production"
}

data "coolify_server_destination" "default" {
  server_uuid = coolify_server.test.uuid
  network     = "coolify"
}

resource "coolify_redis" "test" {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = coolify_server.test.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
  name             = %[1]q
}

resource "coolify_application" "test" {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = coolify_server.test.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
  name             = %[1]q
  domains          = ["https://%[1]s.example.com"]
  docker_image = {
    image = "nginx"
  }
}

data "coolify_server_resources" "test" {
  server_uuid = coolify_server.test.uuid
  depends_on  = [coolify_redis.test, coolify_application.test]
}

data "coolify_server_domains" "test" {
  server_uuid = coolify_server.test.uuid
  depends_on  = [coolify_application.test]
}

data "coolify_destinations" "all" {
  depends_on = [coolify_server.test]
}

output "resources" {
  value = { for r in data.coolify_server_resources.test.resources : r.uuid => r.type }
}

output "server_destinations" {
  value = [for d in data.coolify_destinations.all.destinations : d.name if d.server_uuid == coolify_server.test.uuid]
}
`, name)
}

// testServerResources: the lookups of a second server list exactly its default destination, its
// application (with its domain at the server's address) and its database. Coolify refuses to
// delete the server while they exist, and the error says what to do; once they are gone, the
// server goes.
func testServerResources(t *testing.T) tfresource.TestCase {
	key, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	host, _ := acctest.ServerTarget(t)
	config := secondServerConfig(t, key, name)
	var redisUUID, applicationUUID string
	// The application and the database leave the configuration but stay in Coolify (removed blocks),
	// and the server leaves too: Terraform tries to delete it. The project stays: it holds them.
	withoutServer := testServerKeyConfig(t, key) + fmt.Sprintf(`
resource "coolify_project" "test" {
  name = %q
}

removed {
  from = coolify_redis.test
  lifecycle {
    destroy = false
  }
}

removed {
  from = coolify_application.test
  lifecycle {
    destroy = false
  }
}
`, name)
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: config,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.coolify_server_destination.default", tfjsonpath.New("name"), knownvalue.StringExact("coolify")),
					statecheck.ExpectKnownOutputValue("server_destinations", knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("coolify")})),
					statecheck.ExpectKnownValue("data.coolify_server_domains.test", tfjsonpath.New("addresses"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.ObjectExact(map[string]knownvalue.Check{
							"ip":      knownvalue.StringExact(host),
							"domains": knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact(name + ".example.com")}),
						}),
					})),
				},
				Check: func(s *terraform.State) error {
					var err error
					if redisUUID, err = stateUUID(s, "coolify_redis.test"); err != nil {
						return err
					}
					if applicationUUID, err = stateUUID(s, "coolify_application.test"); err != nil {
						return err
					}
					outputs := s.RootModule().Outputs["resources"]
					want := map[string]any{redisUUID: "standalone-redis", applicationUUID: "application"}
					if fmt.Sprint(outputs.Value) != fmt.Sprint(want) {
						return fmt.Errorf("resources of the server: %v, want %v", outputs.Value, want)
					}
					return nil
				},
			},
			{
				Config:      withoutServer,
				ExpectError: regexp.MustCompile(`Server has resources[\s\S]*The provider never deletes the applications,\s+databases\s+and\s+services\s+of\s+a\s+server`),
			},
			{
				// Without its resources, Coolify deletes the server.
				PreConfig: func() {
					c := acctest.Client(t)
					if err := c.DeleteDatabase(t.Context(), redisUUID, client.DeleteOptions{}); err != nil {
						t.Fatalf("deleting the database: %v", err)
					}
					// Nothing else: the server is the CI runner, and the job of the delete connects to it.
					if err := c.DeleteApplicationWithOptions(t.Context(), applicationUUID, client.DeleteApplicationOptions{}); err != nil {
						t.Fatalf("deleting the application: %v", err)
					}
					err := acctest.WaitFor(t.Context(), "the deleted application and database", 2*time.Minute, func(ctx context.Context) error {
						if _, err := c.GetDatabase(ctx, redisUUID); !client.IsNotFound(err) {
							return fmt.Errorf("the database is still there (%v)", err)
						}
						if _, err := c.GetApplication(ctx, applicationUUID); !client.IsNotFound(err) {
							return fmt.Errorf("the application is still there (%v)", err)
						}
						return nil
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: withoutServer,
			},
		},
	}
}

// stateUUID returns the uuid of a resource in the state.
func stateUUID(s *terraform.State, addr string) (string, error) {
	rs, ok := s.RootModule().Resources[addr]
	if !ok {
		return "", fmt.Errorf("%s not in state", addr)
	}
	return rs.Primary.Attributes["uuid"], nil
}

func TestAccServer_buildServer(t *testing.T) { tfresource.Test(t, testServerBuildServer(t)) }

func TestServer_buildServer(t *testing.T) {
	emu := acctest.NewServerTestEmulator(t)
	emu.ExpectRejections = true
	// Like the test host: nothing listens on port 1.
	emu.RefuseSSH(func(ip string, port int64, privateKey string) string {
		if port == 1 {
			return fmt.Sprintf("ssh: connect to host %s port 1: Connection refused", ip)
		}
		return ""
	})
	tfresource.UnitTest(t, testServerBuildServer(t))
}

// buildServerConfig is the build server "build" at the test host (validated with validate) and
// the parts in extra.
func buildServerConfig(t *testing.T, key, name string, port int, validate bool, extra string) string {
	host, _ := acctest.ServerTarget(t)
	return testServerKeyConfig(t, key) + fmt.Sprintf(`
resource "coolify_server" "build" {
  name             = "%[1]s-build"
  ip               = %[2]q
  port             = %[3]d
  private_key_uuid = coolify_private_key.test.uuid
  proxy_type       = "NONE"
  server_role      = "build"
  instant_validate = %[4]t
}
`, name, host, port, validate) + extra
}

// testServerBuildServer: a server that only runs deployments needs a build server that Coolify has
// validated; a validated server takes a destination of its own (Coolify checks its Docker networks
// over SSH). At the end the build server moves to a port where nothing listens, so the validation
// marks it unreachable and its delete runs nothing on the test host.
func testServerBuildServer(t *testing.T) tfresource.TestCase {
	key, name, network := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	// TEST-NET-1: never reached, and another address than the build server (before v4.7 Coolify
	// refuses a second server at the same address on any port).
	deployment := fmt.Sprintf(`
resource "coolify_server" "deploy" {
  name             = "%[1]s-deploy"
  ip               = "192.0.2.11"
  private_key_uuid = coolify_private_key.test.uuid
  proxy_type       = "NONE"
  server_role      = "deployment"
  depends_on       = [coolify_server.build]
}
`, name)
	destination := fmt.Sprintf(`
resource "coolify_server_destination" "test" {
  server_uuid = coolify_server.build.uuid
  network     = %q
}

data "coolify_destinations" "all" {
  depends_on = [coolify_server_destination.test]
}

output "build_destinations" {
  value = sort([for d in data.coolify_destinations.all.destinations : d.network if d.server_uuid == coolify_server.build.uuid])
}
`, network)
	reachable := func(want bool) tfresource.TestCheckFunc {
		return func(s *terraform.State) error {
			uuid, err := stateUUID(s, "coolify_server.build")
			if err != nil {
				return err
			}
			return acctest.WaitFor(t.Context(), "the validation of the build server", 3*time.Minute, func(ctx context.Context) error {
				server, err := acctest.Client(t).GetServer(ctx, uuid)
				if err != nil {
					return err
				}
				if server.Settings.IsReachable != want || (want && !server.Settings.IsUsable) {
					return fmt.Errorf("is_reachable=%t, is_usable=%t", server.Settings.IsReachable, server.Settings.IsUsable)
				}
				return nil
			})
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				// The build server is not validated yet.
				Config:      buildServerConfig(t, key, name, 22, false, deployment),
				ExpectError: regexp.MustCompile(`Add a usable build server before you set this server to\s+deployments\s+only`),
			},
			{
				Config: buildServerConfig(t, key, name, 22, true, ""),
				Check:  reachable(true),
			},
			{
				Config: buildServerConfig(t, key, name, 22, true, deployment+destination),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("coolify_server.deploy", tfjsonpath.New("server_role"), knownvalue.StringExact("deployment")),
					statecheck.ExpectKnownValue("coolify_server.build", tfjsonpath.New("is_usable"), knownvalue.Bool(true)),
					statecheck.ExpectKnownOutputValue("build_destinations", knownvalue.ListExact([]knownvalue.Check{
						knownvalue.StringExact("coolify"), knownvalue.StringExact(network),
					})),
				},
				Check: func(s *terraform.State) error {
					uuid, err := stateUUID(s, "coolify_server.deploy")
					if err != nil {
						return err
					}
					server, err := acctest.Client(t).GetServer(t.Context(), uuid)
					if err != nil {
						return err
					}
					if server.Settings.ServerRole != "deployment" {
						return fmt.Errorf("API server_role = %q, want deployment", server.Settings.ServerRole)
					}
					return nil
				},
			},
			{
				// The deployment server and the destination go while the build server is reachable.
				Config: buildServerConfig(t, key, name, 22, true, ""),
			},
			{
				Config: buildServerConfig(t, key, name, 1, true, ""),
				Check:  reachable(false),
			},
		},
	}
}

// TestAccServer_proxyType changes the proxy type, which needs the deploy permission: Coolify
// starts the new proxy in the background (Server::changeProxy). The server is at a documentation
// address that Coolify never reaches, so no proxy starts anywhere.
func TestAccServer_proxyType(t *testing.T) {
	acctest.Privileged(t)
	if os.Getenv(acctest.EnvTestDeploy) == "" {
		t.Skipf("changing the proxy type needs a token with the deploy permission: set %s=1 for such a token", acctest.EnvTestDeploy)
	}
	tfresource.Test(t, testServerProxyType(t))
}

func TestServer_proxyType(t *testing.T) {
	acctest.NewServerTestEmulator(t).AllowDeploy()
	tfresource.UnitTest(t, testServerProxyType(t))
}

// testServerProxyType: each proxy type in place, as the API has it.
func testServerProxyType(t *testing.T) tfresource.TestCase {
	key, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	step := func(proxy string, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testServerKeyConfig(t, key) + fmt.Sprintf(`
resource "coolify_server" "test" {
  name             = %q
  ip               = "192.0.2.10" # TEST-NET-1: never reached
  private_key_uuid = coolify_private_key.test.uuid
  proxy_type       = %q
}
`, name, proxy),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("proxy_type"), knownvalue.StringExact(proxy)),
			},
			Check: testCheckServerMatchesAPI(t),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerDestroyed(t),
		Steps: []tfresource.TestStep{
			step("TRAEFIK", plancheck.ResourceActionCreate),
			step("CADDY", plancheck.ResourceActionUpdate),
			step("NONE", plancheck.ResourceActionUpdate),
			step("TRAEFIK", plancheck.ResourceActionUpdate),
		},
	}
}
