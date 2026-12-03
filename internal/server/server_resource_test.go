package server_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/server"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The server tests follow the project tests: TestAccServer_<case> runs against a real Coolify,
// TestServer_<case> against the Coolify emulator. Each test config also creates the private key.
//
// A real server needs a host that Coolify reaches over SSH: COOLIFY_TEST_SSH_HOST and
// COOLIFY_TEST_SSH_KEY (the private key, base64). .github/scripts/coolify-up.sh sets them for
// the CI runner.

const serverAddr = "coolify_server.test"

func TestAccServer_basic(t *testing.T)      { tfresource.Test(t, testServerBasic(t)) }
func TestAccServer_update(t *testing.T)     { tfresource.Test(t, testServerUpdate(t)) }
func TestAccServer_import(t *testing.T)     { tfresource.Test(t, testServerImport(t)) }
func TestAccServer_disappears(t *testing.T) { tfresource.Test(t, testServerDisappears(t)) }
func TestAccServer_validation(t *testing.T) { tfresource.Test(t, testServerValidation(t)) }
func TestAccServer_validate(t *testing.T)   { tfresource.Test(t, testServerValidate(t)) }

func TestServer_basic(t *testing.T) {
	acctest.NewServerTestEmulator(t)
	tfresource.UnitTest(t, testServerBasic(t))
}

func TestServer_update(t *testing.T) {
	acctest.NewServerTestEmulator(t)
	tfresource.UnitTest(t, testServerUpdate(t))
}

func TestServer_import(t *testing.T) {
	acctest.NewServerTestEmulator(t)
	tfresource.UnitTest(t, testServerImport(t))
}

func TestServer_disappears(t *testing.T) {
	acctest.NewServerTestEmulator(t)
	tfresource.UnitTest(t, testServerDisappears(t))
}

func TestServer_validation(t *testing.T) {
	acctest.NewServerTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testServerValidation(t))
}

func TestServer_validate(t *testing.T) {
	// Like the test host: nothing listens on port 1.
	acctest.NewServerTestEmulator(t).RefuseSSH(func(ip string, port int64, privateKey string) string {
		if port == 1 {
			return fmt.Sprintf("ssh: connect to host %s port 1: Connection refused", ip)
		}
		return ""
	})
	tfresource.UnitTest(t, testServerValidate(t))
}

// TestServer_replace: only a change of the host key replaces a server (and of ip and port while it
// has one: TestServer_sshHostKey); every other change is an update in place.
func TestServer_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, server.NewServerResource()), "ssh_host_key")
}

func TestServer_schema(t *testing.T) {
	for name, attr := range acctest.ResourceSchema(t, server.NewServerResource()).Attributes {
		if attr.IsSensitive() {
			t.Errorf("attribute %s is Sensitive; a server has no secrets (the key is a coolify_private_key)", name)
		}
	}
}

// TestServer_readBackFails: a server whose read-back fails after create stays in the state
// (tainted) and is replaced on the next apply.
func TestServer_readBackFails(t *testing.T) {
	emu := acctest.NewServerTestEmulator(t)
	emu.ExpectRejections = true
	key, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			// The key first, so that the failing read-back is the one of the server.
			{Config: testServerKeyConfig(t, key)},
			{
				PreConfig: func() {
					emu.FailNextReadBack()
				},
				Config:      testServerConfig(t, key, name, ""),
				ExpectError: regexp.MustCompile(`Error reading server after create`),
			},
			{
				Config: testServerConfig(t, key, name, ""),
				Check: func(*terraform.State) error {
					if n := emu.Count("servers"); n != 1 {
						return fmt.Errorf("Coolify has %d servers, want 1 (the tainted one replaced)", n)
					}
					return nil
				},
			},
		},
	})
}

func testServerKeyConfig(t *testing.T, keyName string) string {
	_, privateKey := acctest.ServerTarget(t)
	return fmt.Sprintf(`
resource "coolify_private_key" "test" {
  name        = %q
  private_key = %q
}
`, keyName, privateKey)
}

// testServerConfig returns the key and a server at the test host; extra goes into the server block.
func testServerConfig(t *testing.T, keyName, name, extra string) string {
	host, _ := acctest.ServerTarget(t)
	return testServerKeyConfig(t, keyName) + fmt.Sprintf(`
resource "coolify_server" "test" {
  name             = %q
  ip               = %q
  private_key_uuid = coolify_private_key.test.uuid
  %s
}
`, name, host, extra)
}

// testServerBasic: create with Coolify's defaults, read back, no changes on the second plan, delete.
func testServerBasic(t *testing.T) tfresource.TestCase {
	key, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	host, _ := acctest.ServerTarget(t)
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testServerConfig(t, key, name, ""),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("uuid"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("description"), knownvalue.Null()),
					statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("ip"), knownvalue.StringExact(host)),
					statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("port"), knownvalue.Int64Exact(22)),
					statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("user"), knownvalue.StringExact("root")),
					statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("proxy_type"), knownvalue.StringExact("TRAEFIK")),
					statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("server_role"), knownvalue.StringExact("both")),
					statecheck.CompareValuePairs(serverAddr, tfjsonpath.New("private_key_uuid"), "coolify_private_key.test", tfjsonpath.New("uuid"), compare.ValuesSame()),
				},
				Check: testCheckServerMatchesAPI(t),
			},
		},
	}
}

// testServerUpdate: every field changes in place (same uuid).
func testServerUpdate(t *testing.T) tfresource.TestCase {
	key, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(name, extra string, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testServerConfig(t, key, name, extra),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(serverAddr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
			},
			Check: testCheckServerMatchesAPI(t),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerDestroyed(t),
		Steps: []tfresource.TestStep{
			step(name, `proxy_type = "NONE"`, plancheck.ResourceActionCreate),
			step(name+"-renamed", `
  proxy_type  = "NONE"
  description = "Updated by Terraform tests"
  port        = 2222
  user        = "deploy"
  server_role = "build"
`, plancheck.ResourceActionUpdate),
			// Back to the defaults; server_role keeps its last value when it is removed.
			step(name, "proxy_type  = \"NONE\"\n  server_role = \"both\"", plancheck.ResourceActionUpdate),
		},
	}
}

// testServerImport: import by uuid gives the same state as the create, except the values that
// Coolify does not return.
func testServerImport(t *testing.T) tfresource.TestCase {
	key, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerDestroyed(t),
		Steps: []tfresource.TestStep{
			{Config: testServerConfig(t, key, name, `description = "Imported by Terraform tests"`)},
			{
				ResourceName:                         serverAddr,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "uuid",
				ImportStateVerifyIgnore:              []string{"private_key_uuid", "instant_validate"},
				ImportStateIdFunc:                    serverUUIDFromState,
			},
		},
	}
}

// testServerDisappears: when the server is deleted outside Terraform, the next plan wants to
// create it again instead of failing.
func testServerDisappears(t *testing.T) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testServerConfig(t, tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc"), ""),
				Check: func(s *terraform.State) error {
					uuid, err := serverUUIDFromState(s)
					if err != nil {
						return err
					}
					return acctest.Client(t).DeleteServer(t.Context(), uuid, false)
				},
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverAddr, plancheck.ResourceActionCreate)},
				},
				ExpectNonEmptyPlan: true,
			},
		},
	}
}

// testServerValidation: plan-time validation catches values that Coolify would change, and the
// refusals of Coolify (the same address twice, a proxy change without the deploy permission)
// reach the user verbatim.
func testServerValidation(t *testing.T) tfresource.TestCase {
	key, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testServerKeyConfig(t, key) + `
resource "coolify_server" "test" {
  name             = "tfacc-valid"
  ip               = "2A01:04F8::0001"
  private_key_uuid = coolify_private_key.test.uuid
}
`,
				ExpectError: regexp.MustCompile(`Coolify stores "2A01:04F8::0001" as "2a01:4f8::1"`),
			},
			{
				Config:      testServerConfig(t, key, name, `user = "-root"`),
				ExpectError: regexp.MustCompile(`must contain only letters, numbers and \. _ -`),
			},
			{
				Config:      testServerConfig(t, key, name, `proxy_type = "traefik"`),
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
			{
				Config:      testServerConfig(t, key, name, `server_timezone = "US/Eastern"`),
				ExpectError: acctest.ErrorText(`Coolify refuses "US/Eastern": the value must be a timezone name`),
			},
			{
				Config:      testServerConfig(t, key, name, `server_disk_usage_check_frequency = "every_second"`),
				ExpectError: acctest.ErrorText(`Coolify refuses "every_second"`),
			},
			{
				Config:      testServerConfig(t, key, name, `wildcard_domain = "example.com"`),
				ExpectError: acctest.ErrorText(`must be a URL, e.g. https://example.com`),
			},
			{
				Config:      testServerConfig(t, key, name, `public_ipv4 = "2001:db8::1"`),
				ExpectError: acctest.ErrorText(`Coolify refuses "2001:db8::1": the value must be an IPv4 address.`),
			},
			{
				Config:      testServerConfig(t, key, name, `public_ipv6 = "2001:DB8::0001"`),
				ExpectError: acctest.ErrorText(`Coolify stores "2001:DB8::0001" as "2001:db8::1"`),
			},
			{
				Config:      testServerConfig(t, key, name, "backup_compression_cpu_percentage = 30"),
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
			{
				Config:      testServerConfig(t, key, name, "connection_timeout = 301"),
				ExpectError: regexp.MustCompile(`value must be between 1 and 300`),
			},
			{
				// Data that is no key blob of the type (Coolify: ServerSetting::normalizeSshHostKeys()).
				Config:      testServerConfig(t, key, name, `ssh_host_key = "ssh-ed25519 AAAAC3NzaC1yc2E= root@host"`),
				ExpectError: acctest.ErrorText(`The SSH host key must contain public key lines ("type base64") or known_hosts lines.`),
			},
			{
				// Two servers at the same address and port: Coolify stores the first and refuses the second
				// (before v4.7 without "and SSH port": it refuses the same address on any port).
				Config: testServerConfig(t, key, name, "") + `
resource "coolify_server" "same" {
  name             = "tfacc-same-address"
  ip               = coolify_server.test.ip
  private_key_uuid = coolify_private_key.test.uuid
}
`,
				ExpectError: regexp.MustCompile(`HTTP 400: A server with this IP/Domain (and SSH port )?is\s+already\s+in\s+use\.`),
			},
			{
				// The CI token has no deploy permission, which a proxy change needs.
				SkipFunc:    acctest.WithDeploy,
				Config:      testServerConfig(t, key, name, `proxy_type = "CADDY"`),
				ExpectError: regexp.MustCompile(`HTTP 403: Missing required\s+permissions: deploy\.`),
			},
		},
	}
}

// testServerValidate: instant_validate makes Coolify connect to the server over SSH; the next
// refresh shows the result. At the end the server moves to a port where nothing listens, so its
// delete runs nothing on the test host.
func testServerValidate(t *testing.T) tfresource.TestCase {
	key, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	// The test host is the machine that already runs the localhost server's proxy and Sentinel:
	// proxy_type NONE, and a build server, on which Coolify starts no Sentinel. A delete of a
	// usable server removes the container coolify-sentinel there (DeleteServer).
	config := testServerConfig(t, key, name, "proxy_type = \"NONE\"\n  server_role = \"build\"\n  instant_validate = true")
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: config,
				Check:  testCheckServerUsable(t, 3*time.Minute),
			},
			{
				// The apply refreshes the state; the plan has no changes.
				Config: config,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("is_reachable"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("is_usable"), knownvalue.Bool(true)),
				},
			},
			{
				// Nothing listens on port 1: the validation marks the server not reachable.
				Config: testServerConfig(t, key, name, "proxy_type = \"NONE\"\n  server_role = \"build\"\n  instant_validate = true\n  port = 1"),
				Check:  testCheckServerNotReachable(t, 3*time.Minute),
			},
		},
	}
}

// testCheckServerNotReachable waits until Coolify's validation marks the server not reachable.
func testCheckServerNotReachable(t *testing.T, timeout time.Duration) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		uuid, err := serverUUIDFromState(s)
		if err != nil {
			return err
		}
		return acctest.WaitFor(t.Context(), "an unreachable server", timeout, func(ctx context.Context) error {
			server, err := acctest.Client(t).GetServer(ctx, uuid)
			if err != nil {
				return err
			}
			if server.Settings.IsReachable {
				return fmt.Errorf("server %s is still reachable", uuid)
			}
			return nil
		})
	}
}

func serverUUIDFromState(s *terraform.State) (string, error) {
	rs, ok := s.RootModule().Resources[serverAddr]
	if !ok {
		return "", fmt.Errorf("%s not in state", serverAddr)
	}
	return rs.Primary.Attributes["uuid"], nil
}

// testCheckServerUsable waits until Coolify's validation marks the server reachable and usable.
func testCheckServerUsable(t *testing.T, timeout time.Duration) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		uuid, err := serverUUIDFromState(s)
		if err != nil {
			return err
		}
		deadline := time.Now().Add(timeout)
		for {
			server, err := acctest.Client(t).GetServer(t.Context(), uuid)
			if err != nil {
				return err
			}
			if server.Settings.IsReachable && server.Settings.IsUsable {
				return nil
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("server %s is not reachable and usable after %v (is_reachable=%t, is_usable=%t)",
					uuid, timeout, server.Settings.IsReachable, server.Settings.IsUsable)
			}
			time.Sleep(5 * time.Second)
		}
	}
}

// testCheckServerMatchesAPI compares the state with a GET from the API.
func testCheckServerMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		uuid, err := serverUUIDFromState(s)
		if err != nil {
			return err
		}
		server, err := acctest.Client(t).GetServer(t.Context(), uuid)
		if err != nil {
			return err
		}
		attrs := s.RootModule().Resources[serverAddr].Primary.Attributes
		want := map[string]string{
			"name":        server.Name,
			"ip":          server.IP,
			"port":        fmt.Sprint(server.Port),
			"user":        server.User,
			"proxy_type":  server.Proxy.Type,
			"server_role": server.Settings.ServerRole,

			"concurrent_builds":                             fmt.Sprint(server.Settings.ConcurrentBuilds),
			"dynamic_timeout":                               fmt.Sprint(server.Settings.DynamicTimeout),
			"deployment_queue_limit":                        fmt.Sprint(server.Settings.DeploymentQueueLimit),
			"server_disk_usage_notification_threshold":      fmt.Sprint(server.Settings.ServerDiskUsageNotificationThreshold),
			"server_disk_usage_check_frequency":             server.Settings.ServerDiskUsageCheckFrequency,
			"server_disk_usage_notification_interval_hours": fmt.Sprint(server.Settings.ServerDiskUsageNotificationIntervalHours),
			"connection_timeout":                            fmt.Sprint(server.Settings.ConnectionTimeout),
			"server_timezone":                               server.Settings.ServerTimezone,
			"backup_compression_cpu_percentage":             fmt.Sprint(server.Settings.BackupCompressionCPUPercentage),
			"is_terminal_enabled":                           fmt.Sprint(server.Settings.IsTerminalEnabled),
		}
		if server.Description != nil {
			want["description"] = *server.Description
		}
		// A null attribute is missing from the state: "".
		for attr, v := range map[string]*string{"wildcard_domain": server.Settings.WildcardDomain,
			"public_ipv4": server.Settings.PublicIPv4, "public_ipv6": server.Settings.PublicIPv6} {
			want[attr] = ""
			if v != nil {
				want[attr] = *v
			}
		}
		for attr, value := range want {
			if attrs[attr] != value {
				return fmt.Errorf("state %s = %q, API %s = %q", attr, attrs[attr], attr, value)
			}
		}
		return nil
	}
}

// testCheckServerDestroyed expects a 404 for every server left in the final state.
func testCheckServerDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_server" {
				continue
			}
			uuid := rs.Primary.Attributes["uuid"]
			_, err := acctest.Client(t).GetServer(t.Context(), uuid)
			if err == nil {
				return fmt.Errorf("server %s still exists after destroy", uuid)
			}
			if !client.IsNotFound(err) {
				return fmt.Errorf("checking server %s after destroy: %w", uuid, err)
			}
		}
		return nil
	}
}
