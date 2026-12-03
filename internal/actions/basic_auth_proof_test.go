package actions_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The proof that the proxy asks for the basic auth password that Terraform set: a deployed
// application with a domain answers 401 through the proxy of the localhost server (port 80, the
// domain in the Host header, so no DNS) without the password or with a wrong one, and 200 with it.
// A new write-only password works after the next deploy, and the old one no more. It needs what
// TestAccProof_application needs, and the proxy of the localhost server running: Coolify starts it
// on a usable server (ServerCheckJob). On the emulator the page checks do nothing.

func TestAccProof_basicAuth(t *testing.T) {
	acctest.RequireProofs(t)
	tfresource.Test(t, testProofBasicAuth(t, nil))
}

func TestProof_basicAuth(t *testing.T) { emulatorTest(t, testProofBasicAuth, true, false) }

func testProofBasicAuth(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	host := tfacctest.RandomWithPrefix("tfacc") + ".basic-auth.example.com"
	first, second := tfacctest.RandomWithPrefix("tfacc-pw"), tfacctest.RandomWithPrefix("tfacc-pw")
	c := actionTestCase(t,
		tfresource.TestStep{
			Config: basicAuthConfig(project, host, first, 1),
			Check: tfresource.ComposeTestCheckFunc(
				checkOperations(emu, op("deploy applications/%s", "coolify_application.test.uuid")),
				checkBasicAuth(t, emu, host, first, "tfacc-wrong-password"),
			),
		},
		tfresource.TestStep{
			// A new write-only password and a deploy: the proxy takes the new one only.
			Config: basicAuthConfig(project, host, second, 2),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("coolify_application.test", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("terraform_data.deploy", plancheck.ResourceActionUpdate),
				},
			},
			Check: tfresource.ComposeTestCheckFunc(
				checkOperations(emu,
					op("deploy applications/%s", "coolify_application.test.uuid"),
					op("deploy applications/%s", "coolify_application.test.uuid")),
				checkBasicAuth(t, emu, host, second, first),
			),
		},
	)
	if emu == nil {
		c.PreCheck = func() {
			acctest.PreCheck(t)
			acctest.UsableLocalhost(t)
		}
	}
	return c
}

// basicAuthConfig is nginx behind the proxy at http://host with the basic auth user tfacc and the
// write-only password of the version, deployed (waiting for the deployment) after the create of
// terraform_data.deploy and after each new version.
func basicAuthConfig(project, host, password string, version int) string {
	return acctest.ApplicationConfig(project, fmt.Sprintf(`  domains                             = ["http://%s"]
  ports_exposes                       = "80"
  is_force_https_enabled              = false
  is_http_basic_auth_enabled          = true
  http_basic_auth_username            = "tfacc"
  http_basic_auth_password_wo         = %s
  http_basic_auth_password_wo_version = %d
  http_basic_auth_bcrypt_cost         = 5
`, host, acctest.HCLString(password), version)+acctest.NginxBlock("alpine")) + fmt.Sprintf(`
action "coolify_deploy" "test" {
  config {
    uuids   = [coolify_application.test.uuid]
    wait    = true
    timeout = 900
  }
}

resource "terraform_data" "deploy" {
  input = {
    uuid    = coolify_application.test.uuid
    version = %d
  }
  lifecycle {
    action_trigger {
      events  = [after_create, after_update]
      actions = [action.coolify_deploy.test]
    }
  }
}
`, version)
}

// checkBasicAuth waits until the proxy routes host to the application and asks for a password,
// then expects 200 with the password and 401 without one or with the wrong one. Not on the
// emulator.
func checkBasicAuth(t *testing.T, emu *emulator.Emulator, host, password, wrong string) tfresource.TestCheckFunc {
	return func(*terraform.State) error {
		if emu != nil {
			return nil
		}
		status := func(ctx context.Context, user, password string) (int, error) {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(acctest.ServerHost(t), "80")+"/", nil)
			if err != nil {
				return 0, err
			}
			req.Host = host
			if user != "" {
				req.SetBasicAuth(user, password)
			}
			resp, err := proofHTTP.Do(req)
			if err != nil {
				return 0, err
			}
			resp.Body.Close()
			return resp.StatusCode, nil
		}
		// The new container starts at once after the deployment; the proxy reads its labels a
		// moment later, and until then it may still serve the old container.
		err := acctest.WaitFor(t.Context(), "basic auth of "+host, 3*time.Minute, func(ctx context.Context) error {
			if code, err := status(ctx, "tfacc", password); err != nil || code != http.StatusOK {
				return fmt.Errorf("with the password: %d %v", code, err)
			}
			if code, err := status(ctx, "tfacc", wrong); err != nil || code != http.StatusUnauthorized {
				return fmt.Errorf("with the wrong password: %d %v", code, err)
			}
			return nil
		})
		if err != nil {
			return err
		}
		if code, err := status(t.Context(), "", ""); err != nil || code != http.StatusUnauthorized {
			return fmt.Errorf("without a password: %d %v, want 401", code, err)
		}
		return nil
	}
}
