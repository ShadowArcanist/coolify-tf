package cloudserver_test

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/cloudserver"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Data source tests of the cloud catalogs, per cloud: TestAcc<Cloud>Catalogs_<case> against a real
// Coolify, Test<Cloud>Catalogs_<case> against the Coolify emulator (its catalogs are small fixed
// lists). Coolify asks the cloud's API, so the acceptance tests need a token of the cloud
// (acctest.CloudTarget; CI: the fake clouds) and skip without one. They buy nothing.
//   - _basic: every catalog of the cloud gives a list; against the emulator and the fake clouds of CI
//     (acctest.FakeClouds, the same catalogs), their exact values: so the emulator answers as Coolify.
//   - _notFound: a cloud token that the team does not have.

type catalogCase struct {
	cloud, title string
	lists        map[string]string // data source (without coolify_) -> list attribute
	extra        string            // more data sources
	exact        []statecheck.StateCheck
}

func value(ds, path string, want knownvalue.Check) statecheck.StateCheck {
	p := tfjsonpath.New(strings.Split(path, ".")[0])
	for _, part := range strings.Split(path, ".")[1:] {
		var i int
		if _, err := fmt.Sscan(part, &i); err == nil {
			p = p.AtSliceIndex(i)
		} else {
			p = p.AtMapKey(part)
		}
	}
	return statecheck.ExpectKnownValue("data.coolify_"+ds, p, want)
}

// covers: data.coolify_hetzner_locations, data.coolify_hetzner_server_types, data.coolify_hetzner_images,
// data.coolify_hetzner_ssh_keys, data.coolify_hetzner_firewalls, data.coolify_hetzner_networks;
// The case builds the configs of these data sources from lists.
var hetznerCatalogs = catalogCase{
	cloud: "hetzner", title: "Hetzner",
	lists: map[string]string{
		"hetzner_locations": "locations", "hetzner_server_types": "server_types", "hetzner_images": "images",
		"hetzner_ssh_keys": "ssh_keys", "hetzner_firewalls": "firewalls", "hetzner_networks": "networks",
	},
	extra: `
data "coolify_hetzner_server_types" "ash" {
  cloud_token_uuid = coolify_cloud_token.test.uuid
  location         = "ash"
}
`,
	exact: []statecheck.StateCheck{
		value("hetzner_locations.test", "locations.1.name", knownvalue.StringExact("nbg1")),
		value("hetzner_locations.test", "locations.1.network_zone", knownvalue.StringExact("eu-central")),
		value("hetzner_server_types.test", "server_types", knownvalue.ListSizeExact(3)),
		value("hetzner_server_types.test", "server_types.0.name", knownvalue.StringExact("cx23")),
		value("hetzner_server_types.test", "server_types.0.memory", knownvalue.Float64Exact(4)),
		value("hetzner_server_types.test", "server_types.0.locations", knownvalue.ListExact([]knownvalue.Check{
			knownvalue.StringExact("fsn1"), knownvalue.StringExact("nbg1")})),
		value("hetzner_server_types.test", "server_types.0.prices.1.price_monthly_gross", knownvalue.StringExact("4.1531000000")),
		value("hetzner_server_types.ash", "location", knownvalue.StringExact("ash")),
		value("hetzner_server_types.ash", "server_types", knownvalue.ListSizeExact(1)),
		value("hetzner_server_types.ash", "server_types.0.name", knownvalue.StringExact("cpx11")),
		value("hetzner_images.test", "images.0.id", knownvalue.Int64Exact(161547269)),
		value("hetzner_images.test", "images.1.architecture", knownvalue.StringExact("arm")),
		value("hetzner_ssh_keys.test", "ssh_keys.0.id", knownvalue.Int64Exact(1001)),
		value("hetzner_firewalls.test", "firewalls.0.name", knownvalue.StringExact("web")),
		value("hetzner_networks.test", "networks.0.ip_range", knownvalue.StringExact("10.0.0.0/16")),
	},
}

// covers: data.coolify_digitalocean_regions, data.coolify_digitalocean_sizes, data.coolify_digitalocean_images,
// data.coolify_digitalocean_ssh_keys;
// The case builds the configs of these data sources from lists.
var digitalOceanCatalogs = catalogCase{
	cloud: "digitalocean", title: "DigitalOcean",
	lists: map[string]string{
		"digitalocean_regions": "regions", "digitalocean_sizes": "sizes", "digitalocean_images": "images", "digitalocean_ssh_keys": "ssh_keys",
	},
	exact: []statecheck.StateCheck{
		value("digitalocean_regions.test", "regions.0.slug", knownvalue.StringExact("fra1")),
		value("digitalocean_regions.test", "regions.0.sizes.1", knownvalue.StringExact("s-1vcpu-1gb")),
		value("digitalocean_sizes.test", "sizes.0.memory", knownvalue.Int64Exact(512)),
		value("digitalocean_sizes.test", "sizes.0.price_monthly", knownvalue.Float64Exact(4)),
		value("digitalocean_images.test", "images.0.slug", knownvalue.StringExact("ubuntu-24-04-x64")),
		value("digitalocean_images.test", "images.0.id", knownvalue.Int64Exact(159651797)),
		value("digitalocean_ssh_keys.test", "ssh_keys.0.id", knownvalue.Int64Exact(4001)),
	},
}

// covers: data.coolify_vultr_regions, data.coolify_vultr_plans, data.coolify_vultr_operating_systems,
// data.coolify_vultr_ssh_keys;
// The case builds the configs of these data sources from lists.
var vultrCatalogs = catalogCase{
	cloud: "vultr", title: "Vultr",
	lists: map[string]string{
		"vultr_regions": "regions", "vultr_plans": "plans", "vultr_operating_systems": "operating_systems", "vultr_ssh_keys": "ssh_keys",
	},
	exact: []statecheck.StateCheck{
		value("vultr_regions.test", "regions.0.id", knownvalue.StringExact("fra")),
		value("vultr_plans.test", "plans.0.monthly_cost", knownvalue.Float64Exact(5)),
		value("vultr_plans.test", "plans.1.locations", knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("ewr")})),
		value("vultr_operating_systems.test", "operating_systems.0.id", knownvalue.Int64Exact(2284)),
		value("vultr_ssh_keys.test", "ssh_keys.0.public_key", knownvalue.StringRegexp(regexp.MustCompile(`^ssh-ed25519 `))),
	},
}

// covers: data.coolify_hostinger_data_centers, data.coolify_hostinger_catalog, data.coolify_hostinger_templates,
// data.coolify_hostinger_ssh_keys, data.coolify_hostinger_post_install_scripts;
// The case builds the configs of these data sources from lists.
var hostingerCatalogs = catalogCase{
	cloud: "hostinger", title: "Hostinger",
	lists: map[string]string{
		"hostinger_data_centers": "data_centers", "hostinger_catalog": "items", "hostinger_templates": "templates",
		"hostinger_ssh_keys": "ssh_keys", "hostinger_post_install_scripts": "post_install_scripts",
	},
	exact: []statecheck.StateCheck{
		value("hostinger_data_centers.test", "data_centers.0.city", knownvalue.StringExact("Amsterdam")),
		value("hostinger_catalog.test", "items.1.name", knownvalue.StringExact("KVM 2")),
		value("hostinger_catalog.test", "items.0.prices.0.id", knownvalue.StringExact("hostingercom-vps-kvm1-usd-1m")),
		value("hostinger_catalog.test", "items.0.prices.1.period", knownvalue.Int64Exact(12)),
		value("hostinger_templates.test", "templates.0.id", knownvalue.Int64Exact(1077)),
		value("hostinger_ssh_keys.test", "ssh_keys.0.name", knownvalue.StringExact("ops-laptop")),
		value("hostinger_post_install_scripts.test", "post_install_scripts.0.id", knownvalue.Int64Exact(501)),
	},
}

func TestAccHetznerCatalogs_basic(t *testing.T) {
	tfresource.Test(t, testCatalogsBasic(t, hetznerCatalogs, acctest.FakeClouds()))
}
func TestAccHetznerCatalogs_notFound(t *testing.T) {
	tfresource.Test(t, testCatalogsNotFound(t, hetznerCatalogs))
}
func TestAccDigitalOceanCatalogs_basic(t *testing.T) {
	tfresource.Test(t, testCatalogsBasic(t, digitalOceanCatalogs, acctest.FakeClouds()))
}
func TestAccDigitalOceanCatalogs_notFound(t *testing.T) {
	tfresource.Test(t, testCatalogsNotFound(t, digitalOceanCatalogs))
}
func TestAccVultrCatalogs_basic(t *testing.T) {
	tfresource.Test(t, testCatalogsBasic(t, vultrCatalogs, acctest.FakeClouds()))
}
func TestAccVultrCatalogs_notFound(t *testing.T) {
	tfresource.Test(t, testCatalogsNotFound(t, vultrCatalogs))
}
func TestAccHostingerCatalogs_basic(t *testing.T) {
	tfresource.Test(t, testCatalogsBasic(t, hostingerCatalogs, acctest.FakeClouds()))
}
func TestAccHostingerCatalogs_notFound(t *testing.T) {
	tfresource.Test(t, testCatalogsNotFound(t, hostingerCatalogs))
}

func TestHetznerCatalogs_basic(t *testing.T)    { testCatalogsEmulated(t, hetznerCatalogs, true) }
func TestHetznerCatalogs_notFound(t *testing.T) { testCatalogsEmulated(t, hetznerCatalogs, false) }
func TestDigitalOceanCatalogs_basic(t *testing.T) {
	testCatalogsEmulated(t, digitalOceanCatalogs, true)
}
func TestDigitalOceanCatalogs_notFound(t *testing.T) {
	testCatalogsEmulated(t, digitalOceanCatalogs, false)
}
func TestVultrCatalogs_basic(t *testing.T)        { testCatalogsEmulated(t, vultrCatalogs, true) }
func TestVultrCatalogs_notFound(t *testing.T)     { testCatalogsEmulated(t, vultrCatalogs, false) }
func TestHostingerCatalogs_basic(t *testing.T)    { testCatalogsEmulated(t, hostingerCatalogs, true) }
func TestHostingerCatalogs_notFound(t *testing.T) { testCatalogsEmulated(t, hostingerCatalogs, false) }

func testCatalogsEmulated(t *testing.T, c catalogCase, basic bool) {
	acctest.NewCloudServerTestEmulator(t, c.cloud)
	if basic {
		tfresource.UnitTest(t, testCatalogsBasic(t, c, true))
	} else {
		tfresource.UnitTest(t, testCatalogsNotFound(t, c))
	}
}

// TestCatalogs_schema: every catalog data source is registered here, with the list attribute and
// the cloud token.
func TestCatalogs_schema(t *testing.T) {
	sources := map[string]func() datasource.DataSource{
		"hetzner_locations": cloudserver.NewHetznerLocationsDataSource, "hetzner_server_types": cloudserver.NewHetznerServerTypesDataSource,
		"hetzner_images": cloudserver.NewHetznerImagesDataSource, "hetzner_ssh_keys": cloudserver.NewHetznerSSHKeysDataSource,
		"hetzner_firewalls": cloudserver.NewHetznerFirewallsDataSource, "hetzner_networks": cloudserver.NewHetznerNetworksDataSource,
		"digitalocean_regions": cloudserver.NewDigitalOceanRegionsDataSource, "digitalocean_sizes": cloudserver.NewDigitalOceanSizesDataSource,
		"digitalocean_images": cloudserver.NewDigitalOceanImagesDataSource, "digitalocean_ssh_keys": cloudserver.NewDigitalOceanSSHKeysDataSource,
		"vultr_regions": cloudserver.NewVultrRegionsDataSource, "vultr_plans": cloudserver.NewVultrPlansDataSource,
		"vultr_operating_systems": cloudserver.NewVultrOperatingSystemsDataSource, "vultr_ssh_keys": cloudserver.NewVultrSSHKeysDataSource,
		"hostinger_data_centers": cloudserver.NewHostingerDataCentersDataSource, "hostinger_catalog": cloudserver.NewHostingerCatalogDataSource,
		"hostinger_templates": cloudserver.NewHostingerTemplatesDataSource, "hostinger_ssh_keys": cloudserver.NewHostingerSSHKeysDataSource,
		"hostinger_post_install_scripts": cloudserver.NewHostingerPostInstallScriptsDataSource,
	}
	tested := map[string]string{}
	for _, c := range []catalogCase{hetznerCatalogs, digitalOceanCatalogs, vultrCatalogs, hostingerCatalogs} {
		for ds, list := range c.lists {
			tested[ds] = list
		}
	}
	for name, newDataSource := range sources {
		attrs := acctest.DataSourceSchema(t, newDataSource()).Attributes
		if _, ok := attrs["cloud_token_uuid"]; !ok {
			t.Errorf("%s has no cloud_token_uuid", name)
		}
		if list, ok := tested[name]; !ok {
			t.Errorf("%s is not in a catalog test", name)
		} else if _, ok := attrs[list]; !ok {
			t.Errorf("%s has no attribute %s", name, list)
		}
	}
}

func catalogNames(c catalogCase) []string {
	names := make([]string, 0, len(c.lists))
	for ds := range c.lists {
		names = append(names, ds)
	}
	sort.Strings(names)
	return names
}

// testCatalogsBasic reads every catalog of the cloud; exact checks the values of fakeapis.Catalogs.
func testCatalogsBasic(t *testing.T, c catalogCase, exact bool) tfresource.TestCase {
	token := acctest.CloudTarget(t, c.cloud)
	config := fmt.Sprintf(`
resource "coolify_cloud_token" "test" {
  name           = %q
  cloud_provider = %q
  token          = %q
}
`, tfacctest.RandomWithPrefix("tfacc"), c.cloud, token) + c.extra
	var checks []statecheck.StateCheck
	for _, ds := range catalogNames(c) {
		config += fmt.Sprintf(`
data "coolify_%s" "test" {
  cloud_token_uuid = coolify_cloud_token.test.uuid
}
`, ds)
		checks = append(checks, value(ds+".test", c.lists[ds], knownvalue.NotNull()))
	}
	if exact {
		checks = append(checks, c.exact...)
	}
	return acctest.DataSourceCase(t, tfresource.TestStep{Config: config, ConfigStateChecks: checks})
}

// testCatalogsNotFound: a cloud token that the team does not have is Coolify's 404.
func testCatalogsNotFound(t *testing.T, c catalogCase) tfresource.TestCase {
	acctest.CloudTarget(t, c.cloud)
	var steps []tfresource.TestStep
	for _, ds := range catalogNames(c) {
		steps = append(steps, tfresource.TestStep{
			Config: fmt.Sprintf(`
data "coolify_%s" "test" {
  cloud_token_uuid = "tfacc-missing-token"
}
`, ds),
			ExpectError: acctest.ErrorText("HTTP 404: " + c.title + " cloud provider token not found."),
		})
	}
	return acctest.DataSourceCase(t, steps...)
}
