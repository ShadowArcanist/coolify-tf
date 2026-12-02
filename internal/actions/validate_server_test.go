package actions_test

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/actions"
	"github.com/coollabsio/coolify-terraform/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The waiting validation runs on a second server at the SSH test host (COOLIFY_TEST_SSH_HOST, the
// CI runner), a build server with proxy NONE: Coolify only connects and checks Docker, it starts no
// proxy and no Sentinel there (those would replace the localhost server's containers). The case
// validates with the test key, rotates to a key that the host does not know, rotates back, and
// moves the server to a port where nothing listens, so its delete runs nothing on the runner. Each
// change replaces a terraform_data, whose create runs the action.

func TestAccValidateServer_wait(t *testing.T) { accTest(t, testValidateServerWait) }

func TestValidateServer_wait(t *testing.T) {
	emu := acctest.NewServerTestEmulator(t)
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
func TestAccValidateServer_waitUsable(t *testing.T) { accTest(t, testValidateServerWaitUsable) }

func TestValidateServer_waitUsable(t *testing.T) {
	emulatorTest(t, testValidateServerWaitUsable, false, false)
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
	config := func(key string, port int) string {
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
  port             = %[5]d
  private_key_uuid = coolify_private_key.%[6]s.uuid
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
  triggers_replace = [coolify_server.test.private_key_uuid, coolify_server.test.port]
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_validate_server.test]
    }
  }
}
`, name, goodKey, badKey, host, port, key)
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
			Config: config("good", 22),
			Check:  tfresource.ComposeTestCheckFunc(usable, checkOperations(emu, op("validate servers/%s", "coolify_server.test.uuid"))),
		},
		tfresource.TestStep{
			// Key rotation to a key that the host does not know: Coolify cannot log in. Only on the
			// emulator: a real Coolify keeps its SSH connection to the server open for a while
			// (connection sharing), so a validation right after the rotation still works.
			SkipFunc:    func() (bool, error) { return os.Getenv("TF_ACC") != "", nil },
			Config:      config("unknown", 22),
			ExpectError: regexp.MustCompile(`Server validation failed[\s\S]*Server\s+is\s+not\s+reachable[\s\S]*Permission\s+denied`),
		},
		tfresource.TestStep{
			// Back to the test key: the server is usable again.
			Config: config("good", 22),
			Check:  usable,
		},
		tfresource.TestStep{
			// A server at an address where nothing answers: the validation fails within the timeout.
			// A new server, not a changed one: Coolify reuses its SSH connection to a server it
			// reached before, also after a change of the port or the address.
			Config:      config("good", 22) + unreachableConfig(name),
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
