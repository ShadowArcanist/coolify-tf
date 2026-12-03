package acctest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/provider"
)

// The proof tests check that what Terraform set works on the server, not only that the API took
// it: a deployed application serves a page, a database takes a login. They run only against a real
// Coolify with EnvTestProofs set; on the emulator their proof checks do nothing.

// EnvTestProofs says that the proof tests can run: the token has every permission (also
// EnvTestDeploy), the localhost server of Coolify is this machine, so the tests reach the
// published ports at the endpoint's host, and the test user can run docker. CI sets it in the
// group "full".
const EnvTestProofs = "COOLIFY_TEST_PROOFS"

// RequireProofs skips a proof test against a real Coolify unless EnvTestProofs is set.
func RequireProofs(t *testing.T) {
	t.Helper()
	Privileged(t)
	if os.Getenv("TF_ACC") != "" && os.Getenv(EnvTestProofs) == "" {
		t.Skipf("a proof test needs a Coolify on this machine, docker and a token with every permission: set %s=1", EnvTestProofs)
	}
}

// waitInterval is the time between two tries of WaitFor.
const waitInterval = 3 * time.Second

// WaitFor calls try every 3 seconds until it returns nil, and returns nil. When timeout has passed
// (or ctx ends), it returns the last error of try: "<what>: not after <timeout>: <error>".
func WaitFor(ctx context.Context, what string, timeout time.Duration, try func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		err := try(ctx)
		if err == nil {
			return nil
		}
		timer := time.NewTimer(waitInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("%s: not after %s: %w", what, timeout, err)
		case <-timer.C:
		}
	}
}

// ServerHost is the host of the Coolify endpoint: on a Coolify that runs on its localhost server
// (CI, a local instance), the address of the ports that the server publishes. "localhost" becomes
// 127.0.0.1: Docker publishes ports on IPv4, on IPv6 only when the daemon has IPv6.
func ServerHost(t *testing.T) string {
	t.Helper()
	u, err := url.Parse(os.Getenv(provider.EnvEndpoint))
	if err != nil || u.Hostname() == "" {
		t.Fatalf("%s is no URL with a host: %v", provider.EnvEndpoint, err)
	}
	if u.Hostname() == "localhost" {
		return "127.0.0.1"
	}
	return u.Hostname()
}

// UsableLocalhost waits until the localhost server is usable, so Coolify deploys to it. On a new
// instance Coolify may not have checked it yet: then it starts the validation and waits up to 5
// minutes. Without TF_ACC the test is skipped (see LocalhostServerUUID).
func UsableLocalhost(t *testing.T) {
	t.Helper()
	c := Client(t)
	uuid := LocalhostServerUUID(t)
	usable := func(ctx context.Context) error {
		server, err := c.GetServer(ctx, uuid)
		if err != nil {
			return err
		}
		if !server.Settings.IsUsable {
			return fmt.Errorf("is_reachable=%t, is_usable=%t", server.Settings.IsReachable, server.Settings.IsUsable)
		}
		return nil
	}
	if usable(t.Context()) == nil {
		return
	}
	if _, err := c.ValidateServer(t.Context(), uuid, false); err != nil {
		t.Fatalf("validating the localhost server: %v", err)
	}
	if err := WaitFor(t.Context(), "usable localhost server", 5*time.Minute, usable); err != nil {
		t.Fatal(err)
	}
}
