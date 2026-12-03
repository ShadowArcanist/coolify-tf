package cloudserver_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/cloudserver"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/fakeapis"
	"github.com/coollabsio/terraform-provider-coolify/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The cloud server tests: TestAcc<Cloud>Server_<case> runs against a real Coolify, Test<Cloud>Server_<case>
// against the Coolify emulator. The acceptance tests buy machines (money): they skip unless
// COOLIFY_TEST_CLOUD_PROVIDER is the cloud, COOLIFY_TEST_CLOUD_TOKEN is set and
// COOLIFY_TEST_CLOUD_SERVERS=1 (acctest.CloudServerTarget); the Coolify token then needs the deploy
// permission (destroy deletes the machines). Hostinger runs them only against the fake clouds of CI
// (acctest.FakeClouds): Coolify cannot cancel a VPS. With the fake clouds a new machine is a real
// server: _basic waits until Coolify validated it over SSH.

// cloudCase is a cloud under test.
type cloudCase struct {
	cloud, title       string // hetzner, Hetzner
	resource           func() resource.Resource
	machineID          string // attribute with the id of the machine
	deleteFromProvider bool
	cloudInit          bool
	data               string // data sources that body uses
	// body returns the create fields; alt gives another place (a replace).
	body func(alt bool) string
	// refused are create fields that the cloud refuses, and Coolify's message.
	refused, refusedMessage string
	// extraKeys are more SSH keys at the cloud (they need the deploy permission).
	extraKeys  string
	createOnly []string
	// options are create fields of the cloud for _options, which also sets instant_validate = false;
	// sent is the JSON object of the fields that the create must send for them, atCloud what the
	// fake cloud of CI must show for the machine.
	options string
	sent    string
	atCloud fakeapis.MachineOptions
}

func (c cloudCase) addr() string { return "coolify_" + c.cloud + "_server.test" }

var hetzner = cloudCase{
	cloud: "hetzner", title: "Hetzner", resource: cloudserver.NewHetznerServerResource, machineID: "hetzner_server_id",
	deleteFromProvider: true, cloudInit: true,
	data: `
data "coolify_hetzner_images" "test" {
  cloud_token_uuid = coolify_cloud_token.test.uuid
}
`,
	body: func(alt bool) string {
		return fmt.Sprintf(`  location         = %q
  server_type      = "cx23"
  image            = one([for i in data.coolify_hetzner_images.test.images : i.id if i.name == "ubuntu-24.04" && i.architecture == "x86"])
`, map[bool]string{false: "nbg1", true: "fsn1"}[alt])
	},
	refused: `  location         = "xyz1"
  server_type      = "cx23"
  image            = 161547269
`,
	refusedMessage: "HTTP 502: Failed to create Hetzner server. Hetzner rejected the request as invalid. Check the selected values and your account limits. Invalid fields: location.",
	extraKeys:      "  hetzner_ssh_key_ids = [1001]\n",
	createOnly: []string{"location", "server_type", "image", "enable_ipv4", "enable_ipv6", "enable_backups", "hetzner_ssh_key_ids",
		"hetzner_firewall_ids", "hetzner_network_ids", "cloud_init_script", "cloud_init_script_wo_version"},
	// The firewall and the network of fakeapis.Catalogs.
	options: `  enable_backups       = true
  hetzner_firewall_ids = [2001]
  hetzner_network_ids  = [3001]
`,
	sent:    `{"enable_backups": true, "hetzner_firewall_ids": [2001], "hetzner_network_ids": [3001], "instant_validate": false}`,
	atCloud: fakeapis.MachineOptions{Backups: true, Firewalls: []int64{2001}, Networks: []int64{3001}},
}

// covers: coolify_digitalocean_server;
var digitalOcean = cloudCase{
	cloud: "digitalocean", title: "DigitalOcean", resource: cloudserver.NewDigitalOceanServerResource, machineID: "digitalocean_droplet_id",
	deleteFromProvider: true, cloudInit: true,
	body: func(alt bool) string {
		return fmt.Sprintf(`  region           = %q
  size             = "s-1vcpu-1gb"
  image            = "ubuntu-24-04-x64"
`, map[bool]string{false: "fra1", true: "nyc3"}[alt])
	},
	refused: `  region           = "xyz1"
  size             = "s-1vcpu-1gb"
  image            = "ubuntu-24-04-x64"
`,
	refusedMessage: "HTTP 502: Failed to create DigitalOcean server. DigitalOcean rejected the request as invalid. Check the selected values and your account limits. Invalid fields: region.",
	extraKeys:      "  digitalocean_ssh_key_ids = [4001]\n",
	createOnly: []string{"region", "size", "image", "enable_ipv6", "monitoring", "digitalocean_ssh_key_ids",
		"cloud_init_script", "cloud_init_script_wo_version"},
	// Not Coolify's default (true): a monitoring flag that does not reach the cloud shows.
	options: "  monitoring = false\n",
	sent:    `{"monitoring": false, "instant_validate": false}`,
	atCloud: fakeapis.MachineOptions{Monitoring: false},
}

var vultr = cloudCase{
	cloud: "vultr", title: "Vultr", resource: cloudserver.NewVultrServerResource, machineID: "vultr_instance_id",
	deleteFromProvider: true, cloudInit: true,
	data: `
data "coolify_vultr_operating_systems" "test" {
  cloud_token_uuid = coolify_cloud_token.test.uuid
}
`,
	body: func(alt bool) string {
		return fmt.Sprintf(`  region           = %q
  plan             = "vc2-1c-1gb"
  os_id            = one([for o in data.coolify_vultr_operating_systems.test.operating_systems : o.id if o.name == "Ubuntu 24.04 LTS x64"])
`, map[bool]string{false: "fra", true: "ewr"}[alt])
	},
	refused: `  region           = "fra"
  plan             = "vc2-1c-2gb"
  os_id            = 2284
`,
	refusedMessage: "HTTP 502: Failed to create Vultr server. Vultr rejected the request as invalid. Check the selected values and your account limits. Invalid fields: plan.",
	extraKeys:      "  vultr_ssh_key_ids = [\"cb676a46-66fd-4dfb-b839-443f2e6c0b60\"]\n",
	createOnly: []string{"region", "plan", "os_id", "enable_ipv6", "disable_public_ipv4", "vultr_ssh_key_ids",
		"cloud_init_script", "cloud_init_script_wo_version"},
	sent: `{"instant_validate": false}`,
}

var hostinger = cloudCase{
	cloud: "hostinger", title: "Hostinger", resource: cloudserver.NewHostingerServerResource, machineID: "hostinger_virtual_machine_id",
	data: `
data "coolify_hostinger_data_centers" "test" {
  cloud_token_uuid = coolify_cloud_token.test.uuid
}

data "coolify_hostinger_templates" "test" {
  cloud_token_uuid = coolify_cloud_token.test.uuid
}
`,
	body: func(alt bool) string {
		return fmt.Sprintf(`  item_id          = "hostingercom-vps-kvm1-usd-1m"
  data_center_id   = one([for d in data.coolify_hostinger_data_centers.test.data_centers : d.id if d.city == %q])
  template_id      = one([for t in data.coolify_hostinger_templates.test.templates : t.id if t.name == "Ubuntu 24.04 LTS"])
`, map[bool]string{false: "Amsterdam", true: "Boston"}[alt])
	},
	refused: `  item_id          = "hostingercom-vps-kvm9-usd-1m"
  data_center_id   = 9
  template_id      = 1077
`,
	refusedMessage: "HTTP 500: Failed to create Hostinger server.",
	extraKeys:      "  public_key_ids = [325]\n",
	createOnly:     []string{"item_id", "data_center_id", "template_id", "enable_backups", "public_key_ids", "post_install_script_id"},
	// The post-install script of fakeapis.Catalogs (it needs the deploy permission).
	options: `  enable_backups         = true
  post_install_script_id = 501
`,
	sent:    `{"enable_backups": true, "post_install_script_id": 501, "instant_validate": false}`,
	atCloud: fakeapis.MachineOptions{Backups: true, PostInstallScript: 501},
}

// The HetznerServer tests.
func TestAccHetznerServer_basic(t *testing.T)  { tfresource.Test(t, testCloudServerBasic(t, hetzner)) }
func TestAccHetznerServer_update(t *testing.T) { tfresource.Test(t, testCloudServerUpdate(t, hetzner)) }
func TestAccHetznerServer_replace(t *testing.T) {
	tfresource.Test(t, testCloudServerReplace(t, hetzner))
}
func TestAccHetznerServer_import(t *testing.T) { tfresource.Test(t, testCloudServerImport(t, hetzner)) }
func TestAccHetznerServer_disappears(t *testing.T) {
	tfresource.Test(t, testCloudServerDisappears(t, hetzner))
}
func TestAccHetznerServer_validation(t *testing.T) {
	tfresource.Test(t, testCloudServerValidation(t, hetzner))
}
func TestAccHetznerServer_writeOnly(t *testing.T) {
	tfresource.Test(t, testCloudServerWriteOnly(t, hetzner))
}
func TestAccHetznerServer_options(t *testing.T) {
	tfresource.Test(t, testCloudServerOptions(t, hetzner))
}
func TestHetznerServer_basic(t *testing.T)         { testEmulated(t, hetzner, testCloudServerBasic) }
func TestHetznerServer_update(t *testing.T)        { testEmulated(t, hetzner, testCloudServerUpdate) }
func TestHetznerServer_replace(t *testing.T)       { testReplace(t, hetzner) }
func TestHetznerServer_import(t *testing.T)        { testEmulated(t, hetzner, testCloudServerImport) }
func TestHetznerServer_disappears(t *testing.T)    { testEmulated(t, hetzner, testCloudServerDisappears) }
func TestHetznerServer_validation(t *testing.T)    { testValidation(t, hetzner) }
func TestHetznerServer_writeOnly(t *testing.T)     { testEmulated(t, hetzner, testCloudServerWriteOnly) }
func TestHetznerServer_options(t *testing.T)       { testOptions(t, hetzner) }
func TestHetznerServer_readBackFails(t *testing.T) { testReadBackFails(t, hetzner) }
func TestHetznerServer_apiErrors(t *testing.T)     { testAPIErrors(t, hetzner) }
func TestHetznerServer_withoutDeploy(t *testing.T) { testWithoutDeploy(t, hetzner) }
func TestHetznerServer_schema(t *testing.T)        { testSchema(t, hetzner) }

// The DigitalOceanServer tests.
func TestAccDigitalOceanServer_basic(t *testing.T) {
	tfresource.Test(t, testCloudServerBasic(t, digitalOcean))
}
func TestAccDigitalOceanServer_update(t *testing.T) {
	tfresource.Test(t, testCloudServerUpdate(t, digitalOcean))
}
func TestAccDigitalOceanServer_replace(t *testing.T) {
	tfresource.Test(t, testCloudServerReplace(t, digitalOcean))
}
func TestAccDigitalOceanServer_import(t *testing.T) {
	tfresource.Test(t, testCloudServerImport(t, digitalOcean))
}
func TestAccDigitalOceanServer_disappears(t *testing.T) {
	tfresource.Test(t, testCloudServerDisappears(t, digitalOcean))
}
func TestAccDigitalOceanServer_validation(t *testing.T) {
	tfresource.Test(t, testCloudServerValidation(t, digitalOcean))
}
func TestAccDigitalOceanServer_writeOnly(t *testing.T) {
	tfresource.Test(t, testCloudServerWriteOnly(t, digitalOcean))
}
func TestAccDigitalOceanServer_options(t *testing.T) {
	tfresource.Test(t, testCloudServerOptions(t, digitalOcean))
}
func TestDigitalOceanServer_basic(t *testing.T) { testEmulated(t, digitalOcean, testCloudServerBasic) }
func TestDigitalOceanServer_update(t *testing.T) {
	testEmulated(t, digitalOcean, testCloudServerUpdate)
}
func TestDigitalOceanServer_replace(t *testing.T) { testReplace(t, digitalOcean) }
func TestDigitalOceanServer_import(t *testing.T) {
	testEmulated(t, digitalOcean, testCloudServerImport)
}
func TestDigitalOceanServer_disappears(t *testing.T) {
	testEmulated(t, digitalOcean, testCloudServerDisappears)
}
func TestDigitalOceanServer_validation(t *testing.T) { testValidation(t, digitalOcean) }
func TestDigitalOceanServer_writeOnly(t *testing.T) {
	testEmulated(t, digitalOcean, testCloudServerWriteOnly)
}
func TestDigitalOceanServer_options(t *testing.T)       { testOptions(t, digitalOcean) }
func TestDigitalOceanServer_readBackFails(t *testing.T) { testReadBackFails(t, digitalOcean) }
func TestDigitalOceanServer_apiErrors(t *testing.T)     { testAPIErrors(t, digitalOcean) }
func TestDigitalOceanServer_withoutDeploy(t *testing.T) { testWithoutDeploy(t, digitalOcean) }
func TestDigitalOceanServer_schema(t *testing.T)        { testSchema(t, digitalOcean) }

// The VultrServer tests.
func TestAccVultrServer_basic(t *testing.T)   { tfresource.Test(t, testCloudServerBasic(t, vultr)) }
func TestAccVultrServer_update(t *testing.T)  { tfresource.Test(t, testCloudServerUpdate(t, vultr)) }
func TestAccVultrServer_replace(t *testing.T) { tfresource.Test(t, testCloudServerReplace(t, vultr)) }
func TestAccVultrServer_import(t *testing.T)  { tfresource.Test(t, testCloudServerImport(t, vultr)) }
func TestAccVultrServer_disappears(t *testing.T) {
	tfresource.Test(t, testCloudServerDisappears(t, vultr))
}
func TestAccVultrServer_validation(t *testing.T) {
	tfresource.Test(t, testCloudServerValidation(t, vultr))
}
func TestAccVultrServer_writeOnly(t *testing.T) {
	tfresource.Test(t, testCloudServerWriteOnly(t, vultr))
}
func TestAccVultrServer_options(t *testing.T)    { tfresource.Test(t, testCloudServerOptions(t, vultr)) }
func TestVultrServer_basic(t *testing.T)         { testEmulated(t, vultr, testCloudServerBasic) }
func TestVultrServer_update(t *testing.T)        { testEmulated(t, vultr, testCloudServerUpdate) }
func TestVultrServer_replace(t *testing.T)       { testReplace(t, vultr) }
func TestVultrServer_import(t *testing.T)        { testEmulated(t, vultr, testCloudServerImport) }
func TestVultrServer_disappears(t *testing.T)    { testEmulated(t, vultr, testCloudServerDisappears) }
func TestVultrServer_validation(t *testing.T)    { testValidation(t, vultr) }
func TestVultrServer_writeOnly(t *testing.T)     { testEmulated(t, vultr, testCloudServerWriteOnly) }
func TestVultrServer_options(t *testing.T)       { testOptions(t, vultr) }
func TestVultrServer_readBackFails(t *testing.T) { testReadBackFails(t, vultr) }
func TestVultrServer_apiErrors(t *testing.T)     { testAPIErrors(t, vultr) }
func TestVultrServer_withoutDeploy(t *testing.T) { testWithoutDeploy(t, vultr) }
func TestVultrServer_schema(t *testing.T)        { testSchema(t, vultr) }

// The HostingerServer tests.
func TestAccHostingerServer_basic(t *testing.T) {
	tfresource.Test(t, testCloudServerBasic(t, hostinger))
}
func TestAccHostingerServer_update(t *testing.T) {
	tfresource.Test(t, testCloudServerUpdate(t, hostinger))
}
func TestAccHostingerServer_replace(t *testing.T) {
	tfresource.Test(t, testCloudServerReplace(t, hostinger))
}
func TestAccHostingerServer_import(t *testing.T) {
	tfresource.Test(t, testCloudServerImport(t, hostinger))
}
func TestAccHostingerServer_disappears(t *testing.T) {
	tfresource.Test(t, testCloudServerDisappears(t, hostinger))
}
func TestAccHostingerServer_validation(t *testing.T) {
	tfresource.Test(t, testCloudServerValidation(t, hostinger))
}
func TestAccHostingerServer_options(t *testing.T) {
	tfresource.Test(t, testCloudServerOptions(t, hostinger))
}
func TestHostingerServer_basic(t *testing.T)   { testEmulated(t, hostinger, testCloudServerBasic) }
func TestHostingerServer_update(t *testing.T)  { testEmulated(t, hostinger, testCloudServerUpdate) }
func TestHostingerServer_replace(t *testing.T) { testReplace(t, hostinger) }
func TestHostingerServer_import(t *testing.T)  { testEmulated(t, hostinger, testCloudServerImport) }
func TestHostingerServer_disappears(t *testing.T) {
	testEmulated(t, hostinger, testCloudServerDisappears)
}
func TestHostingerServer_validation(t *testing.T)    { testValidation(t, hostinger) }
func TestHostingerServer_options(t *testing.T)       { testOptions(t, hostinger) }
func TestHostingerServer_readBackFails(t *testing.T) { testReadBackFails(t, hostinger) }
func TestHostingerServer_apiErrors(t *testing.T)     { testAPIErrors(t, hostinger) }
func TestHostingerServer_withoutDeploy(t *testing.T) { testWithoutDeploy(t, hostinger) }
func TestHostingerServer_schema(t *testing.T)        { testSchema(t, hostinger) }

// testEmulated runs a case against the emulator with the deploy permission (destroy deletes the
// machine), and checks that destroy left no machine at the cloud (Hostinger: that it kept them).
func testEmulated(t *testing.T, c cloudCase, testCase func(*testing.T, cloudCase) tfresource.TestCase) {
	emu := acctest.NewCloudServerTestEmulator(t, c.cloud)
	emu.AllowDeploy()
	tfresource.UnitTest(t, testCase(t, c))
	if n := emu.CloudMachines(c.cloud); c.deleteFromProvider && n != 0 {
		t.Errorf("%s still has %d machines after destroy, want 0", c.title, n)
	}
}

// testValidation runs the validation case against the emulator; its last step is a refusal.
func testValidation(t *testing.T, c cloudCase) {
	acctest.NewCloudServerTestEmulator(t, c.cloud).ExpectRejections = true
	tfresource.UnitTest(t, testCloudServerValidation(t, c))
}

// target returns the cloud token and a new private key of a test that buys machines.
func target(t *testing.T, c cloudCase) (token, key string) {
	token = acctest.CloudServerTarget(t, c.cloud)
	if !c.deleteFromProvider && !emulated() && !acctest.FakeClouds() {
		t.Skipf("%s server tests run only against the emulator: Coolify cannot cancel a %s VPS", c.title, c.title)
	}
	return token, acctest.NewTestKey(t).Private
}

// emulated reports whether the test runs against the Coolify emulator.
func emulated() bool {
	return os.Getenv(provider.EnvDevkitRun) == emulator.DevkitRun
}

func testCloudServerConfig(c cloudCase, name, token, key, server string) string {
	return fmt.Sprintf(`
resource "coolify_private_key" "test" {
  name        = %[1]q
  private_key = %[2]q
}

resource "coolify_cloud_token" "test" {
  name           = %[1]q
  cloud_provider = %[3]q
  token          = %[4]q
}
%[5]s%[6]s`, name, key, c.cloud, token, c.data, server)
}

// testServer is the server block with the create fields and extra.
func testServer(c cloudCase, alt bool, extra string) string {
	return fmt.Sprintf(`
resource "coolify_%s_server" "test" {
  cloud_token_uuid = coolify_cloud_token.test.uuid
  private_key_uuid = coolify_private_key.test.uuid
%s%s}
`, c.cloud, c.body(alt), extra)
}

// testCloudServerBasic: create, read back, no changes on the second plan, delete (with the machine).
func testCloudServerBasic(t *testing.T, c cloudCase) tfresource.TestCase {
	token, key := target(t, c)
	name := tfacctest.RandomWithPrefix("tfacc")
	checks := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("uuid"), knownvalue.NotNull()),
		statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("name"), knownvalue.StringExact(name)),
		statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("description"), knownvalue.StringExact("Bought by Terraform")),
		statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New(c.machineID), knownvalue.NotNull()),
		statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("server_role"), knownvalue.StringExact("both")),
		statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("proxy_type"), knownvalue.StringExact("TRAEFIK")),
	}
	if c.deleteFromProvider {
		checks = append(checks, statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("delete_from_provider"), knownvalue.Bool(true)))
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudServerDestroyed(t, c),
		Steps: []tfresource.TestStep{{
			Config: testCloudServerConfig(c, name, token, key, testServer(c, false, fmt.Sprintf(`  name             = %q
  description      = "Bought by Terraform"
`, name))),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(c.addr(), plancheck.ResourceActionCreate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: checks,
			Check:             tfresource.ComposeTestCheckFunc(testCheckCloudServerMatchesAPI(t, c), testCheckCloudServerValidated(t, c)),
		}},
	}
}

// testCheckCloudServerValidated waits until Coolify validated the new server over SSH (reachable
// and usable: Docker works) when the machine is a real server: with the fake clouds of CI, whose
// machines are pool servers with the keys that Coolify sent, and a token with the deploy permission
// (then instant_validate is true). Coolify asks the cloud every 30 seconds until the machine runs.
func testCheckCloudServerValidated(t *testing.T, c cloudCase) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		if emulated() || !acctest.FakeClouds() || os.Getenv(acctest.EnvTestDeploy) == "" {
			return nil
		}
		uuid := s.RootModule().Resources[c.addr()].Primary.Attributes["uuid"]
		return acctest.WaitFor(t.Context(), "Coolify validates the new "+c.title+" server", 5*time.Minute, func(ctx context.Context) error {
			got, err := acctest.Client(t).GetCloudServer(ctx, uuid)
			if err != nil {
				return err
			}
			if !got.Settings.IsReachable || !got.Settings.IsUsable {
				return fmt.Errorf("is_reachable=%t, is_usable=%t, ip %s", got.Settings.IsReachable, got.Settings.IsUsable, got.IP)
			}
			return nil
		})
	}
}

// testCloudServerUpdate: name, description, role, cloud token and delete_from_provider change in
// place (same uuid, same machine); a removed description is cleared.
func testCloudServerUpdate(t *testing.T, c cloudCase) tfresource.TestCase {
	token, key := target(t, c)
	name := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	sameMachine := statecheck.CompareValue(compare.ValuesSame())
	// A second cloud token (a token rotation): the server moves to it in the state only.
	second := fmt.Sprintf(`
resource "coolify_cloud_token" "second" {
  name           = "%s-second"
  cloud_provider = %q
  token          = %q
}
`, name, c.cloud, token)
	step := func(extra string, action plancheck.ResourceActionType, checks ...statecheck.StateCheck) tfresource.TestStep {
		server := testServer(c, false, extra)
		if strings.Contains(extra, "Renamed") {
			server = strings.Replace(server, "coolify_cloud_token.test.uuid", "coolify_cloud_token.second.uuid", 1)
		}
		return tfresource.TestStep{
			Config: testCloudServerConfig(c, name, token, key, server) + second,
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(c.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: append(checks,
				sameUUID.AddStateValue(c.addr(), tfjsonpath.New("uuid")),
				sameMachine.AddStateValue(c.addr(), tfjsonpath.New(c.machineID))),
			Check: testCheckCloudServerMatchesAPI(t, c),
		}
	}
	keep := ""
	if c.deleteFromProvider {
		keep = "  delete_from_provider = false\n"
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudServerDestroyed(t, c),
		Steps: []tfresource.TestStep{
			step(fmt.Sprintf("  name = %q\n", name), plancheck.ResourceActionCreate,
				statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("description"), knownvalue.Null())),
			step(fmt.Sprintf("  name = %q\n  description = \"Renamed\"\n  server_role = \"build\"\n%s", name+"-renamed", keep), plancheck.ResourceActionUpdate,
				statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("name"), knownvalue.StringExact(name+"-renamed")),
				statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("description"), knownvalue.StringExact("Renamed")),
				statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("server_role"), knownvalue.StringExact("build"))),
			// Back to the defaults, so destroy deletes the machine.
			step(fmt.Sprintf("  name = %q\n  server_role = \"both\"\n", name+"-renamed"), plancheck.ResourceActionUpdate,
				statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("description"), knownvalue.Null()),
				statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("server_role"), knownvalue.StringExact("both"))),
		},
	}
}

// testCloudServerReplace: another place of the machine buys a new one (destroy first, which
// deletes the old one).
func testCloudServerReplace(t *testing.T, c cloudCase) tfresource.TestCase {
	token, key := target(t, c)
	name := tfacctest.RandomWithPrefix("tfacc")
	differentMachine := statecheck.CompareValue(compare.ValuesDiffer())
	step := func(alt bool, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testCloudServerConfig(c, name, token, key, testServer(c, alt, "")),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(c.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{differentMachine.AddStateValue(c.addr(), tfjsonpath.New(c.machineID))},
			Check:             testCheckCloudServerMatchesAPI(t, c),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudServerDestroyed(t, c),
		Steps:                    []tfresource.TestStep{step(false, plancheck.ResourceActionCreate), step(true, plancheck.ResourceActionDestroyBeforeCreate)},
	}
}

// testReplace: only the create fields replace the server; then the same against the emulator.
func testReplace(t *testing.T, c cloudCase) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, c.resource()), c.createOnly...)
	testEmulated(t, c, testCloudServerReplace)
}

// testCloudServerImport: import by uuid gives the same state as the create, except what Coolify
// does not return. After an import the configured create fields are taken without a new machine.
func testCloudServerImport(t *testing.T, c cloudCase) tfresource.TestCase {
	token, key := target(t, c)
	config := testCloudServerConfig(c, tfacctest.RandomWithPrefix("tfacc"), token, key, testServer(c, false, ""))
	ignore := append([]string{"cloud_token_uuid", "private_key_uuid", "delete_from_provider", "instant_validate"}, c.createOnly...)
	importedAddr := "coolify_" + c.cloud + "_server.imported"
	imported := strings.Replace(testServer(c, false, ""), `"test" {`, `"imported" {`, 1)
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudServerDestroyed(t, c),
		Steps: []tfresource.TestStep{
			{Config: config},
			{
				ResourceName:                         c.addr(),
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "uuid",
				ImportStateVerifyIgnore:              ignore,
				ImportStateIdFunc:                    acctest.StateUUID(c.addr()),
			},
			{
				// A second address for the same server: the import of a server that Terraform did not create.
				Config:             config + imported,
				ResourceName:       importedAddr,
				ImportState:        true,
				ImportStatePersist: true,
				ImportStateIdFunc:  acctest.StateUUID(c.addr()),
			},
			{
				Config: config + imported,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(importedAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction(c.addr(), plancheck.ResourceActionNoop),
					},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	}
}

// testCloudServerDisappears: a server deleted outside Terraform (with its machine) is created again.
func testCloudServerDisappears(t *testing.T, c cloudCase) tfresource.TestCase {
	token, key := target(t, c)
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudServerDestroyed(t, c),
		Steps: []tfresource.TestStep{{
			Config: testCloudServerConfig(c, tfacctest.RandomWithPrefix("tfacc"), token, key, testServer(c, false, "")),
			Check: func(s *terraform.State) error {
				uuid, err := acctest.StateUUID(c.addr())(s)
				if err != nil {
					return err
				}
				if err := acctest.Client(t).DeleteCloudServer(t.Context(), uuid, c.deleteFromProvider); err != nil {
					return err
				}
				// This delete is not the provider's, so the cloud token delete at the end of the test
				// does not wait for Coolify's machine delete (client.CloudDeleteWait): wait here, or
				// the machine stays at the cloud (Coolify issue 12752).
				return waitForMachineDelete(t, c, s.RootModule().Resources[c.addr()].Primary.Attributes[c.machineID])
			},
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(c.addr(), plancheck.ResourceActionCreate)},
			},
			ExpectNonEmptyPlan: true,
		}},
	}
}

// waitForMachineDelete waits until Coolify deleted the machine of a server that the test deleted
// itself: with the fake clouds until the fake has no machine with the id, against a real cloud for
// client.CloudDeleteWait. Nothing to wait for on the emulator or when Coolify keeps the machine.
func waitForMachineDelete(t *testing.T, c cloudCase, id string) error {
	if emulated() || !c.deleteFromProvider {
		return nil
	}
	if !acctest.FakeClouds() {
		time.Sleep(client.CloudDeleteWait)
		return nil
	}
	return acctest.WaitFor(t.Context(), "the delete of the "+c.title+" machine "+id, 3*time.Minute, func(context.Context) error {
		_, err := fakeAPIsMachine(t, c.cloud, id)
		if err != nil && strings.Contains(err.Error(), "has no machine") {
			return nil
		}
		if err == nil {
			return fmt.Errorf("the machine is still there")
		}
		return err
	})
}

// testCloudServerValidation: plan-time validation refuses what Coolify would refuse or change,
// before any machine is bought.
func testCloudServerValidation(t *testing.T, c cloudCase) tfresource.TestCase {
	token, key := target(t, c)
	step := func(extra, want string) tfresource.TestStep {
		return tfresource.TestStep{
			Config:      testCloudServerConfig(c, "tfacc-valid", token, key, testServer(c, false, extra)),
			ExpectError: regexp.MustCompile(want),
		}
	}
	steps := []tfresource.TestStep{
		step("  name = \"Tfacc-Upper\"\n", `must be lower case`),
		step("  name = \"tfacc_underscore\"\n", `must be a host name`),
		step("  name = \"ab\"\n", `must be 3 to 253 characters`),
		step("  description = \"\"\n", `must be 1 to 255 characters`),
		step("  proxy_type = \"traefik\"\n", `value must be one of`),
		step(regexp.MustCompile(`= \[[^]]*\]`).ReplaceAllString(c.extraKeys, "= []"), `set must contain at least 1 elements`),
	}
	switch c.cloud {
	case "hetzner":
		steps = append(steps, step("  enable_ipv4 = false\n  enable_ipv6 = false\n", `Enable at least one of enable_ipv4 and enable_ipv6`))
	case "vultr":
		steps = append(steps, step("  disable_public_ipv4 = true\n  enable_ipv6 = false\n", `Enable IPv6 when disabling public IPv4`))
	}
	if c.cloudInit {
		steps = append(steps, step("  cloud_init_script = \"#!/bin/sh\"\n  cloud_init_script_wo = \"#!/bin/sh\"\n  cloud_init_script_wo_version = 1\n",
			`cannot be specified when`))
	}
	// Coolify's refusal reaches the user verbatim (a cloud token that the team does not have).
	steps = append(steps, tfresource.TestStep{
		Config: testCloudServerConfig(c, tfacctest.RandomWithPrefix("tfacc"), token, key,
			strings.Replace(testServer(c, false, ""), "coolify_cloud_token.test.uuid", `"tfacc-missing-token"`, 1)),
		ExpectError: acctest.ErrorText("HTTP 404: " + c.title + " cloud provider token not found."),
	})
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps:                    steps,
	}
}

// testCloudServerWriteOnly: cloud_init_script_wo never reaches the state; a new script without a
// new version changes nothing, a new version buys a new machine.
func testCloudServerWriteOnly(t *testing.T, c cloudCase) tfresource.TestCase {
	token, key := target(t, c)
	name := tfacctest.RandomWithPrefix("tfacc")
	differentUUID := statecheck.CompareValue(compare.ValuesDiffer())
	config := func(script string, version int) string {
		return testCloudServerConfig(c, name, token, key, testServer(c, false,
			fmt.Sprintf("  cloud_init_script_wo         = %q\n  cloud_init_script_wo_version = %d\n", script, version)))
	}
	checks := func(version int64) []statecheck.StateCheck {
		return []statecheck.StateCheck{
			differentUUID.AddStateValue(c.addr(), tfjsonpath.New("uuid")),
			statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("cloud_init_script"), knownvalue.Null()),
			statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("cloud_init_script_wo"), knownvalue.Null()),
			statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("cloud_init_script_wo_version"), knownvalue.Int64Exact(version)),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudServerDestroyed(t, c),
		Steps: []tfresource.TestStep{
			{
				Config: config("#!/bin/sh\necho one > /root/tfacc", 1),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(c.addr(), plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: checks(1),
			},
			{Config: config("#!/bin/sh\necho two > /root/tfacc", 1), PlanOnly: true},
			{
				Config: config("#!/bin/sh\necho two > /root/tfacc", 2),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(c.addr(), plancheck.ResourceActionDestroyBeforeCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: checks(2),
			},
		},
	}
}

// testCloudServerOptions: the create fields of the cloud (c.options) reach the cloud, and
// instant_validate = false is taken from a token with the deploy permission (which would validate by
// default). With the fake clouds of CI the test reads what the fake cloud got (fakeAPIsMachine); the
// emulator twin checks the request (testOptions). A Hostinger VPS stays at the fake cloud.
func testCloudServerOptions(t *testing.T, c cloudCase) tfresource.TestCase {
	token, key := target(t, c)
	name := tfacctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudServerDestroyed(t, c),
		Steps: []tfresource.TestStep{{
			Config: testCloudServerConfig(c, name, token, key, testServer(c, false,
				fmt.Sprintf("  name             = %q\n  instant_validate = false\n%s", name, c.options))),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(c.addr(), plancheck.ResourceActionCreate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("instant_validate"), knownvalue.Bool(false)),
			},
			Check: tfresource.ComposeTestCheckFunc(testCheckCloudServerMatchesAPI(t, c), testCheckCloudServerAtCloud(t, c)),
		}},
	}
}

// testOptions runs the options case against the emulator, then checks the fields of the create.
func testOptions(t *testing.T, c cloudCase) {
	emu := acctest.NewCloudServerTestEmulator(t, c.cloud)
	emu.AllowDeploy()
	tfresource.UnitTest(t, testCloudServerOptions(t, c))
	bodies := emu.RequestBodies(http.MethodPost, "/servers/"+c.cloud)
	if len(bodies) != 1 {
		t.Fatalf("%d creates of a %s server, want 1", len(bodies), c.title)
	}
	var got, want map[string]any
	if err := json.Unmarshal([]byte(bodies[0]), &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(c.sent), &want); err != nil {
		t.Fatal(err)
	}
	for field, value := range want {
		if !reflect.DeepEqual(got[field], value) {
			t.Errorf("create sent %s = %v, want %v (body %s)", field, got[field], value, bodies[0])
		}
	}
}

// envFakeAPIsURL is the admin address of the fake clouds of CI (http://<address>:8080, see
// internal/fakeapis). With the fake clouds the options test reads what each machine got there.
const envFakeAPIsURL = "COOLIFY_TEST_FAKE_APIS_URL"

// testCheckCloudServerAtCloud checks, with the fake clouds of CI, that the machine of the server got
// c.atCloud. Against the emulator or a real cloud it checks nothing (the emulator twin checks the
// request).
func testCheckCloudServerAtCloud(t *testing.T, c cloudCase) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		if emulated() || !acctest.FakeClouds() {
			return nil
		}
		id := s.RootModule().Resources[c.addr()].Primary.Attributes[c.machineID]
		got, err := fakeAPIsMachine(t, c.cloud, id)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(got.MachineOptions, c.atCloud) {
			return fmt.Errorf("%s machine %s got %+v, want %+v", c.title, id, got.MachineOptions, c.atCloud)
		}
		return nil
	}
}

// fakeAPIsMachine returns the machine of the cloud with the id from the admin state of the fake
// clouds (envFakeAPIsURL).
func fakeAPIsMachine(t *testing.T, cloud, id string) (*fakeapis.MachineState, error) {
	base := os.Getenv(envFakeAPIsURL)
	if base == "" {
		return nil, fmt.Errorf("%s is not set: with the fake clouds the test reads what the cloud got from the fakes' GET /state", envFakeAPIsURL)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, strings.TrimSuffix(base, "/")+"/state", nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("reading the state of the fake clouds: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("reading the state of the fake clouds: HTTP %d", resp.StatusCode)
	}
	var st fakeapis.State
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return nil, fmt.Errorf("reading the state of the fake clouds: %w", err)
	}
	for _, m := range st.MachineList {
		if m.Cloud == cloud && m.ID == id {
			return &m, nil
		}
	}
	return nil, fmt.Errorf("the fake %s has no machine %s", cloud, id)
}

// testReadBackFails: when the read-back after the create fails, the server stays in the state
// without an error (an error would taint it, and the next apply would buy a new machine). The
// next refresh reads it.
func testReadBackFails(t *testing.T, c cloudCase) {
	emu := acctest.NewCloudServerTestEmulator(t, c.cloud)
	emu.AllowDeploy()
	emu.ExpectRejections = true
	token, key := target(t, c)
	name := tfacctest.RandomWithPrefix("tfacc")
	server := testServer(c, false, fmt.Sprintf("  name = %q\n", name))
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudServerDestroyed(t, c),
		Steps: []tfresource.TestStep{
			{Config: testCloudServerConfig(c, name, token, key, "")},
			{
				PreConfig: emu.FailNextReadBack,
				Config:    testCloudServerConfig(c, name, token, key, server),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: func(*terraform.State) error {
					if n := emu.CloudMachines(c.cloud); n != 1 {
						return fmt.Errorf("%s has %d machines, want 1", c.title, n)
					}
					return nil
				},
			},
			{
				Config: testCloudServerConfig(c, name, token, key, server),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(c.addr(), plancheck.ResourceActionNoop)},
				},
				Check: testCheckCloudServerMatchesAPI(t, c),
			},
		},
	})
}

// testAPIErrors: Coolify's refusals reach the user verbatim and no machine is bought: a value that
// the cloud does not have, a script or extra keys without the deploy permission, a cloud token of
// another cloud.
func testAPIErrors(t *testing.T, c cloudCase) {
	emu := acctest.NewCloudServerTestEmulator(t, c.cloud)
	emu.ExpectRejections = true
	token, key := target(t, c)
	name := tfacctest.RandomWithPrefix("tfacc")
	server := func(token, body, extra string) string {
		return fmt.Sprintf(`
resource "coolify_%s_server" "test" {
  cloud_token_uuid = coolify_cloud_token.%s.uuid
  private_key_uuid = coolify_private_key.test.uuid
%s%s}
`, c.cloud, token, body, extra)
	}
	deployReason := "A cloud-init script or extra SSH keys run as root on the new server, so it needs a token with the deploy permission."
	if c.cloud == "hostinger" {
		deployReason = "A post-install script or extra SSH keys run as root on the new server, so it needs a token with the deploy permission."
	}
	other := map[string]string{"hetzner": "vultr", "digitalocean": "hetzner", "vultr": "hostinger", "hostinger": "digitalocean"}[c.cloud]
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config:      testCloudServerConfig(c, name, token, key, server("test", c.refused, "")),
				ExpectError: acctest.ErrorText(c.refusedMessage),
			},
			{
				Config:      testCloudServerConfig(c, name, token, key, server("test", c.body(false), c.extraKeys)),
				ExpectError: acctest.ErrorText("HTTP 403: Missing required permissions: deploy. " + deployReason),
			},
			{
				Config: testCloudServerConfig(c, name, token, key, server("test", c.body(false), "  instant_validate = true\n")),
				ExpectError: acctest.ErrorText("HTTP 403: Missing required permissions: deploy. Instant validation installs Docker and " +
					"starts the proxy on the new server, so it needs a token with the deploy permission."),
			},
			{
				Config: testCloudServerConfig(c, name, token, key, server("other", c.body(false), "")) + fmt.Sprintf(`
resource "coolify_cloud_token" "other" {
  name           = %q
  cloud_provider = %q
  token          = %q
}
`, name, other, token),
				ExpectError: acctest.ErrorText("HTTP 404: " + c.title + " cloud provider token not found."),
			},
		},
	})
	if n := emu.CloudMachines(c.cloud); n != 0 {
		t.Errorf("%s has %d machines, want 0", c.title, n)
	}
}

// testWithoutDeploy: a token without the deploy permission (like CI's) can create a server without
// validation and remove it from Coolify while the machine stays (delete_from_provider = false); a
// cloud token cannot be deleted while the server uses it.
func testWithoutDeploy(t *testing.T, c cloudCase) {
	emu := acctest.NewCloudServerTestEmulator(t, c.cloud)
	token, key := target(t, c)
	name := tfacctest.RandomWithPrefix("tfacc")
	keep := ""
	if c.deleteFromProvider {
		keep = "  delete_from_provider = false\n"
	}
	config := testCloudServerConfig(c, name, token, key, testServer(c, false, keep))
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudServerDestroyed(t, c),
		Steps: []tfresource.TestStep{{
			Config: config,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("is_usable"), knownvalue.Bool(false)),
			},
			Check: func(s *terraform.State) error {
				uuid := s.RootModule().Resources["coolify_cloud_token.test"].Primary.Attributes["uuid"]
				err := acctest.Client(t).DeleteCloudToken(t.Context(), uuid)
				if err == nil || !regexp.MustCompile(`HTTP 400: Cannot delete token that is used by servers\.`).MatchString(err.Error()) {
					return fmt.Errorf("deleting the cloud token of a server: %v, want HTTP 400", err)
				}
				return nil
			},
		}},
	})
	emu.ExpectRejections = true // the 400 of the cloud token above
	if n := emu.CloudMachines(c.cloud); n != 1 {
		t.Errorf("%s has %d machines, want 1 (kept)", c.title, n)
	}
}

// testSchema: only the cloud-init script is a secret, and only its _wo attribute is write-only.
func testSchema(t *testing.T, c cloudCase) {
	for name, a := range acctest.ResourceSchema(t, c.resource()).Attributes {
		if got, want := a.IsSensitive(), name == "cloud_init_script" || name == "cloud_init_script_wo"; got != want {
			t.Errorf("attribute %s: Sensitive = %t, want %t", name, got, want)
		}
		if got, want := a.IsWriteOnly(), name == "cloud_init_script_wo"; got != want {
			t.Errorf("attribute %s: WriteOnly = %t, want %t", name, got, want)
		}
	}
}

// testCheckCloudServerMatchesAPI compares the state with a GET from the API.
func testCheckCloudServerMatchesAPI(t *testing.T, c cloudCase) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		if s == nil {
			return nil
		}
		rs, ok := s.RootModule().Resources[c.addr()]
		if !ok {
			return fmt.Errorf("%s not in state", c.addr())
		}
		attrs := rs.Primary.Attributes
		got, err := acctest.Client(t).GetCloudServer(t.Context(), attrs["uuid"])
		if err != nil {
			return err
		}
		description, machineID, ip := "", "", got.IP
		if got.Description != nil {
			description = *got.Description
		}
		switch {
		case got.HetznerServerID != nil:
			machineID = strconv.FormatInt(*got.HetznerServerID, 10)
		case got.DigitalOceanDropletID != nil:
			machineID = strconv.FormatInt(*got.DigitalOceanDropletID, 10)
		case got.VultrInstanceID != nil:
			machineID = *got.VultrInstanceID
		case got.HostingerVirtualMachineID != nil:
			machineID = strconv.FormatInt(*got.HostingerVirtualMachineID, 10)
		}
		if ip == "1.2.3.4" || ip == "0.0.0.0" || ip == "::" {
			ip = ""
		}
		for attr, value := range map[string]string{
			"name": got.Name, "description": description, "ip": ip, "server_role": got.Settings.ServerRole,
			"proxy_type": got.Proxy.Type, c.machineID: machineID,
		} {
			if attrs[attr] != value {
				return fmt.Errorf("state %s = %q, API = %q", attr, attrs[attr], value)
			}
		}
		return nil
	}
}

// testCheckCloudServerDestroyed expects a 404 for every cloud server left in the final state.
func testCheckCloudServerDestroyed(t *testing.T, c cloudCase) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_"+c.cloud+"_server" {
				continue
			}
			uuid := rs.Primary.Attributes["uuid"]
			_, err := acctest.Client(t).GetCloudServer(t.Context(), uuid)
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
