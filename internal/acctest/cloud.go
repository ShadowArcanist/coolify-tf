package acctest

import (
	"os"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/emulator"
)

// The cloud token of the cloud tests. Coolify checks every new cloud token with the cloud's API,
// so the acceptance tests need a real token (of an empty test project: the tests never buy a
// server) and skip without one. CI has none.
const (
	EnvTestCloudProvider = "COOLIFY_TEST_CLOUD_PROVIDER" // hetzner, digitalocean, vultr or hostinger
	EnvTestCloudToken    = "COOLIFY_TEST_CLOUD_TOKEN"
)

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
