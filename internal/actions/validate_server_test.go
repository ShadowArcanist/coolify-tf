package actions_test

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/actions"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The waiting validation runs on a second server at the SSH test host (COOLIFY_TEST_SSH_HOST, the
// CI runner), a build server with proxy NONE: Coolify only connects and checks Docker, it starts no
// proxy and no Sentinel there (those would replace the localhost server's containers). The case
// validates with the test key, rotates to a key that the host does not know, rotates back, and
// moves the server to a port where nothing listens, so its delete runs nothing on the runner. Each
// change replaces a terraform_data, whose create runs the action. The wait needs read:sensitive
// (the validation logs), so these cases run in the CI group full.

func TestAccValidateServer_wait(t *testing.T) {
	acctest.Privileged(t)
	accTest(t, testValidateServerWait)
}

func TestValidateServer_wait(t *testing.T) {
	emu := acctest.NewServerTestEmulator(t)
	emu.AllowReadSensitive()
	host, goodKey := acctest.ServerTarget(t)
	// Like sshd on the test host: only the test key logs in; nothing answers at 192.0.2.13.
	emu.RefuseSSH(func(ip string, port int64, privateKey string) string {
		switch {
		case ip == unreachableHost:
			return fmt.Sprintf("ssh: connect to host %s port %d: Connection timed out", ip, port)
		case strings.TrimSpace(privateKey) != strings.TrimSpace(goodKey):
			return fmt.Sprintf("root@%s: Permission denied (publickey).", host)
		}
		return ""
	})
	actions.FastPolling(t)
	tfresource.UnitTest(t, testValidateServerWait(t, emu))
}

// TestAccValidateServer_waitUsable: the localhost server is usable before, so a validation that
// works changes nothing; the action waits a minute for a failure and ends.
func TestAccValidateServer_waitUsable(t *testing.T) {
	acctest.Privileged(t)
	accTest(t, testValidateServerWaitUsable)
}

func TestValidateServer_waitUsable(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.AllowReadSensitive()
	actions.FastPolling(t)
	tfresource.UnitTest(t, testValidateServerWaitUsable(t, emu))
}

// TestAccValidateServer_waitHiddenLogs: Coolify gives the validation logs only to a token with
// read:sensitive. With the documented token the action cannot see a failure, so wait fails before
// the validation starts (and does not wait until the timeout).
func TestAccValidateServer_waitHiddenLogs(t *testing.T) {
	if os.Getenv("TF_ACC") != "" {
		c := acctest.Client(t)
		servers, err := c.ListServers(t.Context())
		if err != nil || len(servers) == 0 {
			t.Fatalf("list the servers: %v (%d servers)", err, len(servers))
		}
		server, err := c.GetServer(t.Context(), servers[0].UUID)
		if err != nil {
			t.Fatal(err)
		}
		if !server.ValidationLogsHidden {
			t.Skip("the token has read:sensitive: it gets the validation logs")
		}
	}
	accTest(t, testValidateServerWaitHiddenLogs)
}

func TestValidateServer_waitHiddenLogs(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testValidateServerWaitHiddenLogs(t, emu))
	for _, op := range emu.Operations() {
		if strings.HasPrefix(op, "validate ") {
			t.Errorf("the validation started: %s", op)
		}
	}
}

func testValidateServerWaitHiddenLogs(t *testing.T, _ *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config:      validateServerConfig("wait = true"),
		ExpectError: regexp.MustCompile(`Cannot wait for the server validation[\s\S]*read:sensitive`),
	})
}

func testValidateServerWaitUsable(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config: validateServerConfig("wait = true"),
		Check:  checkOperations(emu, op("validate servers/%s", "data.coolify_server.localhost.uuid")),
	})
}

// TestValidateServer_logsText: the validation logs (HTML for Coolify's UI) become plain text.
func TestValidateServer_logsText(t *testing.T) {
	logs := `Server is not reachable. Please validate your configuration and connection.<br>Check this ` +
		`<a target="_blank" class="text-black underline dark:text-white" href="https://coolify.io/docs/knowledge-base/server/openssh">documentation</a>` +
		` for further help. <br><br><div class="text-error">Error: root@10.0.0.1: Permission denied (publickey,password) &amp; &quot;more&quot;.</div>`
	want := "Server is not reachable. Please validate your configuration and connection.\n" +
		"Check this documentation for further help.\n\n" +
		`Error: root@10.0.0.1: Permission denied (publickey,password) & "more".`
	if got := actions.ValidationLogs(logs); got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}
}

// testValidateServerWait: the action waits for the result of each validation and fails with
// Coolify's reason when SSH does not work.
func testValidateServerWait(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	host, goodKey := acctest.ServerTarget(t)
	badKey := acctest.NewTestKey(t).Private
	name := tfacctest.RandomWithPrefix("tfacc")
	config := func(key string) string {
		return fmt.Sprintf(`
resource "coolify_private_key" "good" {
  name        = "%[1]s-good"
  private_key = %[2]q
}

resource "coolify_private_key" "unknown" {
  name        = "%[1]s-unknown"
  private_key = %[3]q
}

resource "coolify_server" "test" {
  name             = %[1]q
  ip               = %[4]q
  port             = 22
  private_key_uuid = coolify_private_key.%[5]s.uuid
  proxy_type       = "NONE"
  server_role      = "build" # Coolify starts no Sentinel on a build server
}

action "coolify_validate_server" "test" {
  config {
    server_uuid = coolify_server.test.uuid
    wait        = true
    timeout     = 180
  }
}

resource "terraform_data" "validate" {
  triggers_replace = [coolify_server.test.private_key_uuid]
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_validate_server.test]
    }
  }
}
`, name, goodKey, badKey, host, key)
	}
	usable := func(s *terraform.State) error {
		uuid, err := stateValue(s, "coolify_server.test.uuid")
		if err != nil {
			return err
		}
		server, err := acctest.Client(t).GetServer(t.Context(), uuid)
		if err != nil {
			return err
		}
		if !server.Settings.IsReachable || !server.Settings.IsUsable || server.ValidationLogs != nil {
			return fmt.Errorf("after the action: is_reachable=%t, is_usable=%t, validation logs %v",
				server.Settings.IsReachable, server.Settings.IsUsable, server.ValidationLogs != nil)
		}
		return nil
	}
	return actionTestCase(t,
		tfresource.TestStep{
			Config: config("good"),
			Check:  tfresource.ComposeTestCheckFunc(usable, checkOperations(emu, op("validate servers/%s", "coolify_server.test.uuid"))),
		},
		tfresource.TestStep{
			// Key rotation to a key that the host does not know: Coolify cannot log in. Only on the
			// emulator: a real Coolify keeps its SSH connection to the server open for a while
			// (connection sharing), so a validation right after the rotation still works.
			SkipFunc:    func() (bool, error) { return os.Getenv("TF_ACC") != "", nil },
			Config:      config("unknown"),
			ExpectError: regexp.MustCompile(`Server validation failed[\s\S]*Server\s+is\s+not\s+reachable[\s\S]*Permission\s+denied`),
		},
		tfresource.TestStep{
			// Back to the test key: the server is usable again.
			Config: config("good"),
			Check:  usable,
		},
		tfresource.TestStep{
			// A server at an address where nothing answers: the validation fails within the timeout.
			// A new server, not a changed one: Coolify reuses its SSH connection to a server it
			// reached before, also after a change of the port or the address.
			Config:      config("good") + unreachableConfig(name),
			ExpectError: regexp.MustCompile(`Server validation failed[\s\S]*Server\s+is\s+not\s+reachable`),
		},
	)
}

// unreachableHost is a documentation address (TEST-NET-1): nothing answers there.
const unreachableHost = "192.0.2.13"

// unreachableConfig is a second server at unreachableHost, validated after its create.
func unreachableConfig(name string) string {
	return fmt.Sprintf(`
resource "coolify_server" "unreachable" {
  name             = "%[1]s-unreachable"
  ip               = %[2]q
  private_key_uuid = coolify_private_key.good.uuid
  proxy_type       = "NONE"
  server_role      = "build"
}

action "coolify_validate_server" "unreachable" {
  config {
    server_uuid = coolify_server.unreachable.uuid
    wait        = true
    timeout     = 180
  }
}

resource "terraform_data" "validate_unreachable" {
  triggers_replace = [coolify_server.unreachable.uuid]
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_validate_server.unreachable]
    }
  }
}
`, name, unreachableHost)
}
