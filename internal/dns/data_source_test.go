package dns_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/dns"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The coolify_dns_zone tests need Cloudflare tokens, so the real runs skip without
// acctest.CloudflareTarget. The zone that no token has is checked in testDNSValidation, which CI runs.

func TestAccDNSZoneDataSource_basic(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")
	tfresource.Test(t, testDNSZoneDataSourceBasic(t))
}
func TestAccDNSZoneDataSource_notFound(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testDNSZoneDataSourceNotFound(t))
}

func TestDNSZoneDataSource_basic(t *testing.T) {
	acctest.DataSourceSchema(t, dns.NewDNSZoneDataSource())
	acctest.NewCloudflareTestEmulator(t)
	tfresource.UnitTest(t, testDNSZoneDataSourceBasic(t))
}

func TestDNSZoneDataSource_notFound(t *testing.T) {
	acctest.NewCloudflareTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testDNSZoneDataSourceNotFound(t))
}

// zoneTokens is n Cloudflare tokens with the same secret, so they can access the same zones.
func zoneTokens(prefix, token string, n int) string {
	config := ""
	for i := range n {
		config += fmt.Sprintf(`
resource "coolify_integration_token" "t%d" {
  type          = "cloudflare"
  name          = "%s-%d"
  token         = %q
  automatic_dns = false
}
`, i, prefix, i, token)
	}
	return config
}

// testDNSZoneDataSourceBasic: the zone by name, and by name and token when two tokens can access it.
func testDNSZoneDataSourceBasic(t *testing.T) tfresource.TestCase {
	token, zone := acctest.CloudflareTarget(t)
	prefix := tfacctest.RandomWithPrefix("tfacc")
	lookup := func(label, attrs string) string {
		return fmt.Sprintf("\ndata \"coolify_dns_zone\" %q {\n  name = %q\n%s}\n", label, zone, attrs)
	}
	return acctest.DataSourceCase(t,
		tfresource.TestStep{
			Config: zoneTokens(prefix, token, 1) + lookup("by_name", "  depends_on = [coolify_integration_token.t0]\n"),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.coolify_dns_zone.by_name", tfjsonpath.New("name"), knownvalue.StringExact(zone)),
				statecheck.ExpectKnownValue("data.coolify_dns_zone.by_name", tfjsonpath.New("integration_token_name"), knownvalue.StringExact(prefix+"-0")),
				statecheck.ExpectKnownValue("data.coolify_dns_zone.by_name", tfjsonpath.New("managed_records_count"), knownvalue.Int64Exact(0)),
				statecheck.CompareValuePairs("data.coolify_dns_zone.by_name", tfjsonpath.New("integration_token_uuid"),
					"coolify_integration_token.t0", tfjsonpath.New("uuid"), compare.ValuesSame()),
			},
		},
		tfresource.TestStep{
			Config: zoneTokens(prefix, token, 2) + lookup("by_token", "  integration_token_uuid = coolify_integration_token.t1.uuid\n"),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.coolify_dns_zone.by_token", tfjsonpath.New("integration_token_name"), knownvalue.StringExact(prefix+"-1")),
			},
		},
	)
}

// testDNSZoneDataSourceNotFound: two tokens that can access the zone need integration_token_uuid.
// The data source depends on the tokens, so it is read after they exist; the last step drops it,
// because the destroy runs with the last config.
func testDNSZoneDataSourceNotFound(t *testing.T) tfresource.TestCase {
	token, zone := acctest.CloudflareTarget(t)
	prefix := tfacctest.RandomWithPrefix("tfacc")
	tokens := zoneTokens(prefix, token, 2)
	return acctest.DataSourceCase(t,
		tfresource.TestStep{Config: tokens},
		tfresource.TestStep{
			Config: tokens + fmt.Sprintf(`
data "coolify_dns_zone" "ambiguous" {
  name       = %q
  depends_on = [coolify_integration_token.t0, coolify_integration_token.t1]
}
`, zone),
			ExpectError: acctest.ErrorText(fmt.Sprintf("2 Cloudflare tokens can access the zone %q", zone)),
		},
		tfresource.TestStep{Config: tokens},
	)
}
