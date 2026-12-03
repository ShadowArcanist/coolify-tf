package acctest

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
)

// Coolify checks every integration token with its provider, and a DNS record is created at
// Cloudflare. Tests that need this run against a real Coolify only when these are set. CI sets
// them for the fake Cloudflare of internal/fakeapis (.github/scripts/fake-apis.sh), with the zone
// example.com and documentation addresses as the localhost server's public addresses.
const (
	// EnvTestCloudflareToken is a Cloudflare API token with Zone → Zone → Read and Zone → DNS → Edit.
	EnvTestCloudflareToken = "COOLIFY_TEST_CLOUDFLARE_TOKEN"
	// EnvTestCloudflareZone is a zone that the token can edit, e.g. example.com. The tests create
	// records named tfacc-<random>.<zone>.
	EnvTestCloudflareZone = "COOLIFY_TEST_CLOUDFLARE_ZONE"
	// EnvTestDNSAddresses are the public addresses of the localhost server (its public IPv4 and IPv6
	// in Coolify's settings), comma separated, IPv4 first. A test that needs two skips without them.
	EnvTestDNSAddresses = "COOLIFY_TEST_DNS_ADDRESSES"
)

// The emulator's Cloudflare: a token, its zone and the public addresses of every server
// (documentation addresses: the emulator connects nowhere).
const (
	emulatorCloudflareToken = "tfacc-cloudflare-token"
	emulatorCloudflareZone  = "example.com"
	emulatorDNSAddresses    = "203.0.113.10,2001:db8::10"
)

// NewCloudflareTestEmulator starts the emulator with the localhost server, a Cloudflare token that
// can access the zone example.com and public addresses for every server, and sets the variables
// above as for a real run.
func NewCloudflareTestEmulator(t *testing.T) *emulator.Emulator {
	t.Helper()
	emu := NewDestinationTestEmulator(t)
	emu.AcceptIntegrationToken(emulatorCloudflareToken, emulatorCloudflareZone)
	emu.SetPublicAddresses(strings.Split(emulatorDNSAddresses, ",")...)
	t.Setenv(EnvTestCloudflareToken, emulatorCloudflareToken)
	t.Setenv(EnvTestCloudflareZone, emulatorCloudflareZone)
	t.Setenv(EnvTestDNSAddresses, emulatorDNSAddresses)
	return emu
}

// CloudflareTarget returns the Cloudflare API token and its zone, and skips the test without them.
func CloudflareTarget(t *testing.T) (token, zone string) {
	t.Helper()
	token, zone = os.Getenv(EnvTestCloudflareToken), os.Getenv(EnvTestCloudflareZone)
	if token == "" || zone == "" {
		t.Skipf("%s and %s are not set: Coolify checks the token with Cloudflare and creates the records there", EnvTestCloudflareToken, EnvTestCloudflareZone)
	}
	return token, zone
}

// DNSAddresses returns the public addresses of the localhost server (EnvTestDNSAddresses).
func DNSAddresses() []string {
	var out []string
	for a := range strings.SplitSeq(os.Getenv(EnvTestDNSAddresses), ",") {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}

// CloudflareTokenConfig is the Cloudflare coolify_integration_token "test".
func CloudflareTokenConfig(name, token string) string {
	return fmt.Sprintf(`
resource "coolify_integration_token" "test" {
  type  = "cloudflare"
  name  = %q
  token = %q
}
`, name, token)
}
