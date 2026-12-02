package acctest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/emulator"
	"github.com/coollabsio/coolify-terraform/internal/provider"
	"golang.org/x/crypto/ssh"
)

// TestKey is a new Ed25519 key with the public key and fingerprint that Coolify must show.
type TestKey struct {
	Private, Public, Fingerprint string
}

// NewTestKey makes a new Ed25519 key.
func NewTestKey(t *testing.T) TestKey {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	pub := signer.PublicKey()
	return TestKey{
		Private:     string(pem.EncodeToMemory(block)),
		Public:      strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))),
		Fingerprint: strings.TrimPrefix(ssh.FingerprintSHA256(pub), "SHA256:"),
	}
}

const (
	EnvTestSSHHost = "COOLIFY_TEST_SSH_HOST"
	EnvTestSSHKey  = "COOLIFY_TEST_SSH_KEY"
)

// NewServerTestEmulator starts the emulator and gives the tests a host (a documentation
// address: the emulator connects nowhere) and a new key.
func NewServerTestEmulator(t *testing.T) *emulator.Emulator {
	t.Helper()
	emu := emulator.New(t)
	t.Setenv(EnvTestSSHHost, "192.0.2.10")
	t.Setenv(EnvTestSSHKey, base64.StdEncoding.EncodeToString([]byte(NewTestKey(t).Private)))
	return emu
}

// ServerTarget returns the host and the private key of the test server.
func ServerTarget(t *testing.T) (host, privateKey string) {
	t.Helper()
	host = os.Getenv(EnvTestSSHHost)
	key, err := base64.StdEncoding.DecodeString(os.Getenv(EnvTestSSHKey))
	if host == "" && os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set") // the TestAcc* functions build their config first
	}
	if host == "" || err != nil || len(key) == 0 {
		// In CI a missing host is a broken setup; on another instance (the devkit) there is often
		// no host that Coolify may log in to, so the server tests skip.
		if os.Getenv("CI") == "" {
			t.Skipf("set %s and %s (base64) to run the server tests: a host that Coolify reaches over SSH with that key", EnvTestSSHHost, EnvTestSSHKey)
		}
		t.Fatalf("%s and %s (base64) must be set for server tests; .github/scripts/coolify-up.sh prints them", EnvTestSSHHost, EnvTestSSHKey)
	}
	return host, string(key)
}

// NewDestinationTestEmulator starts the emulator with the localhost server and the server test
// target (for the test that needs a server that is not validated).
func NewDestinationTestEmulator(t *testing.T) *emulator.Emulator {
	t.Helper()
	emu := NewServerTestEmulator(t)
	emu.AddLocalhostServer()
	return emu
}

// EnvTestServer names the server that the acceptance tests read, validate and deploy to. Default
// "localhost": the server that Coolify runs on (ProductionSeeder names it so), as in CI. An
// instance without such a server, or with one that is too small, names another (the devkit sets it
// for each instance).
const EnvTestServer = "COOLIFY_TEST_SERVER"

// TestServer is the name of the server of EnvTestServer; in the emulator always "localhost".
func TestServer() string {
	if name := os.Getenv(EnvTestServer); name != "" && os.Getenv(provider.EnvDevkitRun) != emulator.DevkitRun {
		return name
	}
	return "localhost"
}

// TestServerData is the data source coolify_server.localhost for the server of EnvTestServer.
func TestServerData() string {
	return fmt.Sprintf("data \"coolify_server\" \"localhost\" {\n  name = %q\n}\n", TestServer())
}

// LocalhostServerUUID finds the server that Coolify runs on (ProductionSeeder names it
// "localhost"), or the server of EnvTestServer.
func LocalhostServerUUID(t *testing.T) string {
	t.Helper()
	if os.Getenv("TF_ACC") == "" && os.Getenv(provider.EnvDevkitRun) != emulator.DevkitRun {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set") // the TestAcc* functions build their config first
	}
	servers, err := Client(t).ListServers(t.Context())
	if err != nil {
		t.Fatalf("listing servers to find localhost: %v", err)
	}
	for _, s := range servers {
		if os.Getenv(EnvTestServer) != "" && s.Name == TestServer() {
			return s.UUID
		}
		if s.Name == "localhost" && s.IP == "host.docker.internal" {
			return s.UUID
		}
	}
	t.Fatal("no localhost server (name localhost, ip host.docker.internal) in Coolify")
	return ""
}

// EnvTestDeploy says that the token of the acceptance tests has the deploy permission (or root),
// so the tests of changes that need it run. The CI token does not have it.
const EnvTestDeploy = "COOLIFY_TEST_DEPLOY"

// WithDeploy is the SkipFunc of a test step that proves a refusal for a token without the deploy
// permission: with such a token (EnvTestDeploy set) the step is skipped.
func WithDeploy() (bool, error) {
	return os.Getenv(EnvTestDeploy) != "", nil
}

// ServerConfig is the private key "test" and the server "test" at the test host (not validated,
// so Coolify runs nothing on it); extra goes into the server block.
func ServerConfig(t *testing.T, keyName, serverName, extra string) string {
	t.Helper()
	host, privateKey := ServerTarget(t)
	return fmt.Sprintf(`
resource "coolify_private_key" "test" {
  name        = %q
  private_key = %q
}

resource "coolify_server" "test" {
  name             = %q
  ip               = %q
  private_key_uuid = coolify_private_key.test.uuid
  %s
}
`, keyName, privateKey, serverName, host, extra)
}
