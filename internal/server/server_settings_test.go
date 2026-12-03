package server_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The settings of coolify_server that only Coolify's update endpoint takes: the provider sends
// them in a PATCH after the create, and with every update.

func TestAccServer_settings(t *testing.T) { tfresource.Test(t, testServerSettings(t)) }

func TestAccServer_publicIPs(t *testing.T) {
	acctest.SkipBelow(t, "4.7.0")
	tfresource.Test(t, testServerPublicIPs(t))
}

func TestServer_settings(t *testing.T) {
	acctest.NewServerTestEmulator(t)
	tfresource.UnitTest(t, testServerSettings(t))
}

func TestServer_publicIPs(t *testing.T) {
	acctest.NewServerTestEmulator(t)
	tfresource.UnitTest(t, testServerPublicIPs(t))
}

// TestServer_olderCoolify: before v4.7 Coolify does not know the public IPs and the host key, and
// ignores remove_ssh_key, so they fail at plan time; the other settings plan.
func TestServer_olderCoolify(t *testing.T) {
	acctest.NewServerTestEmulator(t).SetVersion("4.6.0")
	key, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config:      testServerConfig(t, key, name, `public_ipv4 = "203.0.113.10"`),
				ExpectError: acctest.ErrorText("coolify_server.public_ipv4 needs Coolify v4.7.0 or newer; the instance runs v4.6.0"),
			},
			{
				Config:      testServerConfig(t, key, name, `public_ipv6 = "2001:db8::10"`),
				ExpectError: acctest.ErrorText("coolify_server.public_ipv6 needs Coolify v4.7.0 or newer; the instance runs v4.6.0"),
			},
			{
				Config:      testServerConfig(t, key, name, "ssh_host_key = "+acctest.HCLString(acctest.NewTestKey(t).Public)),
				ExpectError: acctest.ErrorText("coolify_server.ssh_host_key needs Coolify v4.7.0 or newer; the instance runs v4.6.0"),
			},
			{
				Config:      testServerConfig(t, key, name, "remove_ssh_key = true"),
				ExpectError: acctest.ErrorText("coolify_server.remove_ssh_key needs Coolify v4.7.0 or newer; the instance runs v4.6.0"),
			},
			{
				Config: testServerConfig(t, key, name, "concurrent_builds = 4\n  wildcard_domain = \"https://example.com\""+
					"\n  is_terminal_enabled = false\n  remove_ssh_key = false"),
				PlanOnly: true, ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestServer_publicIPsLocalhost: Coolify ignores the public IPs of the server it runs on, and the
// apply says so instead of "Provider produced inconsistent result". Only in the emulator: the test
// changes the key of the localhost server.
func TestServer_publicIPsLocalhost(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	servers, err := acctest.Client(t).ListServers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var localhost string
	for _, s := range servers {
		if s.Name == "localhost" {
			localhost = s.UUID
		}
	}
	key := tfacctest.RandomWithPrefix("tfacc")
	server := func(extra string) string {
		return testServerKeyConfig(t, key) + fmt.Sprintf(`
import {
  to = coolify_server.test
  id = %q
}

resource "coolify_server" "test" {
  name             = "localhost"
  ip               = "host.docker.internal"
  private_key_uuid = coolify_private_key.test.uuid
  %s
}
`, localhost, extra)
	}
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config:      server(`public_ipv4 = "203.0.113.10"`),
				ExpectError: acctest.ErrorText("Coolify ignores public_ipv4 and public_ipv6 for the server it runs on (localhost)"),
			},
			{
				// Coolify refuses to delete the localhost server, and its key while localhost uses it:
				// let both go without a delete (the emulator ends with the test).
				Config: `
removed {
  from = coolify_server.test
  lifecycle {
    destroy = false
  }
}

removed {
  from = coolify_private_key.test
  lifecycle {
    destroy = false
  }
}
`,
			},
		},
	})
}

// testServerSettings: the settings are set on create, change in place, and keep their value when
// they leave the configuration; only the wildcard domain is removed then.
func testServerSettings(t *testing.T) tfresource.TestCase {
	key, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(extra string, action plancheck.ResourceActionType, want map[string]knownvalue.Check) tfresource.TestStep {
		checks := []statecheck.StateCheck{sameUUID.AddStateValue(serverAddr, tfjsonpath.New("uuid"))}
		for attr, check := range want {
			checks = append(checks, statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New(attr), check))
		}
		return tfresource.TestStep{
			Config: testServerConfig(t, key, name, extra),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: checks,
			Check:             testCheckServerMatchesAPI(t),
		}
	}
	updated := map[string]knownvalue.Check{
		"concurrent_builds":                             knownvalue.Int64Exact(1),
		"dynamic_timeout":                               knownvalue.Int64Exact(60),
		"deployment_queue_limit":                        knownvalue.Int64Exact(1),
		"server_disk_usage_notification_threshold":      knownvalue.Int64Exact(100),
		"server_disk_usage_check_frequency":             knownvalue.StringExact("*/30 * * * *"),
		"server_disk_usage_notification_interval_hours": knownvalue.Int64Exact(720),
		"connection_timeout":                            knownvalue.Int64Exact(300),
		"server_timezone":                               knownvalue.StringExact("America/New_York"),
		"backup_compression_cpu_percentage":             knownvalue.Int64Exact(100),
		"is_terminal_enabled":                           knownvalue.Bool(true),
	}
	kept := map[string]knownvalue.Check{"wildcard_domain": knownvalue.Null()}
	for attr, check := range updated {
		kept[attr] = check
	}
	updated["wildcard_domain"] = knownvalue.StringExact("http://apps.example.com:8080")
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerDestroyed(t),
		Steps: []tfresource.TestStep{
			step(`
  concurrent_builds                             = 4
  dynamic_timeout                               = 1800
  deployment_queue_limit                        = 10
  server_disk_usage_notification_threshold      = 90
  server_disk_usage_check_frequency             = "daily"
  server_disk_usage_notification_interval_hours = 12
  connection_timeout                            = 20
  server_timezone                               = "Europe/Berlin"
  backup_compression_cpu_percentage             = 50
  wildcard_domain                               = "https://tfacc.example.com"
  is_terminal_enabled                           = false
`, plancheck.ResourceActionCreate, map[string]knownvalue.Check{
				"concurrent_builds":                             knownvalue.Int64Exact(4),
				"dynamic_timeout":                               knownvalue.Int64Exact(1800),
				"deployment_queue_limit":                        knownvalue.Int64Exact(10),
				"server_disk_usage_notification_threshold":      knownvalue.Int64Exact(90),
				"server_disk_usage_check_frequency":             knownvalue.StringExact("daily"),
				"server_disk_usage_notification_interval_hours": knownvalue.Int64Exact(12),
				"connection_timeout":                            knownvalue.Int64Exact(20),
				"server_timezone":                               knownvalue.StringExact("Europe/Berlin"),
				"backup_compression_cpu_percentage":             knownvalue.Int64Exact(50),
				"wildcard_domain":                               knownvalue.StringExact("https://tfacc.example.com"),
				"is_terminal_enabled":                           knownvalue.Bool(false),
				"public_ipv4":                                   knownvalue.Null(),
			}),
			step(`
  concurrent_builds                             = 1
  dynamic_timeout                               = 60
  deployment_queue_limit                        = 1
  server_disk_usage_notification_threshold      = 100
  server_disk_usage_check_frequency             = "*/30 * * * *"
  server_disk_usage_notification_interval_hours = 720
  connection_timeout                            = 300
  server_timezone                               = "America/New_York"
  backup_compression_cpu_percentage             = 100
  wildcard_domain                               = "http://apps.example.com:8080"
  is_terminal_enabled                           = true
`, plancheck.ResourceActionUpdate, updated),
			step("", plancheck.ResourceActionUpdate, kept),
		},
	}
}

// testServerPublicIPs: the public IPs are set on create, change, and are removed with the
// configuration.
func testServerPublicIPs(t *testing.T) tfresource.TestCase {
	key, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	step := func(extra string, action plancheck.ResourceActionType, ipv4, ipv6 knownvalue.Check) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testServerConfig(t, key, name, extra),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("public_ipv4"), ipv4),
				statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("public_ipv6"), ipv6),
			},
			Check: testCheckServerMatchesAPI(t),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerDestroyed(t),
		Steps: []tfresource.TestStep{
			step("public_ipv4 = \"203.0.113.10\"\n  public_ipv6 = \"2001:db8::10\"", plancheck.ResourceActionCreate,
				knownvalue.StringExact("203.0.113.10"), knownvalue.StringExact("2001:db8::10")),
			step(`public_ipv4 = "203.0.113.11"`, plancheck.ResourceActionUpdate, knownvalue.StringExact("203.0.113.11"), knownvalue.Null()),
			step("", plancheck.ResourceActionUpdate, knownvalue.Null(), knownvalue.Null()),
		},
	}
}
