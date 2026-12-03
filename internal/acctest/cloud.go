package acctest

import (
	"os"
	"testing"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
)

// The cloud token of the cloud tests. Coolify checks every new cloud token with the cloud's API,
// so the acceptance tests need a token that the cloud takes, and skip without one. CI runs them
// against the fake clouds of internal/fakeapis (EnvTestFakeClouds); a real token should be of an
// empty test project.
const (
	EnvTestCloudProvider = "COOLIFY_TEST_CLOUD_PROVIDER" // hetzner, digitalocean, vultr or hostinger
	EnvTestCloudToken    = "COOLIFY_TEST_CLOUD_TOKEN"
)

// EnvTestFakeClouds is 1 when the Coolify under test calls the fake clouds of internal/fakeapis
// (CI: .github/scripts/fake-apis.sh) instead of the real ones. Then EnvTestCloudToken is a token
// of every cloud, the catalogs are the fakes' (the same as the emulator's), and a new cloud server
// is a real server that Coolify validates.
const EnvTestFakeClouds = "COOLIFY_TEST_FAKE_CLOUDS"

// FakeClouds reports whether the tests run against the fake clouds (EnvTestFakeClouds).
func FakeClouds() bool {
	return os.Getenv(EnvTestFakeClouds) == "1"
}

// NewCloudTestEmulator starts the emulator and gives the tests a cloud token that the emulator
// accepts.
func NewCloudTestEmulator(t *testing.T) *emulator.Emulator {
	t.Helper()
	emu := emulator.New(t)
	t.Setenv(EnvTestCloudProvider, "hetzner")
	t.Setenv(EnvTestCloudToken, "emulator-cloud-token")
	return emu
}

// CloudTokenTarget returns the cloud and the token of the cloud tests, and skips the test when
// they are not set.
func CloudTokenTarget(t *testing.T) (provider, token string) {
	t.Helper()
	provider, token = os.Getenv(EnvTestCloudProvider), os.Getenv(EnvTestCloudToken)
	if provider == "" || token == "" {
		t.Skipf("Cloud token tests skipped unless %s and %s are set: Coolify checks a new token with the cloud's API", EnvTestCloudProvider, EnvTestCloudToken)
	}
	return provider, token
}

// EnvTestCloudServers must be 1 for the cloud server tests: they buy machines at the cloud of the
// test token, which costs money. The Coolify token then needs the deploy permission too, so that
// destroy can delete the machines.
const EnvTestCloudServers = "COOLIFY_TEST_CLOUD_SERVERS"

// NewCloudServerTestEmulator starts the emulator and gives the cloud server tests a token of the
// cloud (hetzner, digitalocean, vultr or hostinger) that the emulator accepts.
func NewCloudServerTestEmulator(t *testing.T, cloud string) *emulator.Emulator {
	t.Helper()
	// The emulator deletes machines at once: no need to wait before the token goes.
	wait := client.CloudDeleteWait
	client.CloudDeleteWait = 50 * time.Millisecond
	t.Cleanup(func() { client.CloudDeleteWait = wait })
	emu := emulator.New(t)
	t.Setenv(EnvTestCloudProvider, cloud)
	t.Setenv(EnvTestCloudToken, "emulator-cloud-token")
	t.Setenv(EnvTestCloudServers, "1")
	return emu
}

// CloudTarget returns the token of the cloud tests when it is a token of cloud (with the fake
// clouds: of every cloud), and skips the test otherwise: the catalogs of a cloud come from the
// cloud's API.
func CloudTarget(t *testing.T, cloud string) string {
	t.Helper()
	provider, token := CloudTokenTarget(t)
	if provider != cloud && !FakeClouds() {
		t.Skipf("%s tests skipped unless %s is %s", cloud, EnvTestCloudProvider, cloud)
	}
	return token
}

// CloudServerTarget is CloudTarget for the tests that buy machines: they also need
// COOLIFY_TEST_CLOUD_SERVERS=1.
func CloudServerTarget(t *testing.T, cloud string) string {
	t.Helper()
	token := CloudTarget(t, cloud)
	Privileged(t)
	if os.Getenv(EnvTestCloudServers) != "1" {
		t.Skipf("Cloud server tests skipped unless %s=1: they buy machines at %s", EnvTestCloudServers, cloud)
	}
	return token
}
