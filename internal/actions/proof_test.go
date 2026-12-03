package actions_test

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The proof that Terraform's configuration works on the server, not only in the API: a deployed
// application serves what Terraform set, a scheduled task runs in its container, a stop closes its
// port. On a real Coolify it needs the deploy permission (COOLIFY_TEST_DEPLOY=1) and a Coolify on
// its own localhost server, whose published ports the test reaches at the endpoint's host (CI).
// On the emulator the steps run the same actions, but nothing serves a page: the page checks do
// nothing there.

func TestAccProof_application(t *testing.T) {
	acctest.RequireProofs(t)
	tfresource.Test(t, testProofApplication(t, nil))
}

func TestProof_application(t *testing.T) { emulatorTest(t, testProofApplication, true, false) }

// proofPort is the host port of the application: not used by another test (the public ports of
// the database tests are 20000 to 29999, the login tests use 54329 and 56379).
const proofPort = 18480

// proofDockerfile builds nginx whose page is the value of GREETING when the container starts.
const proofDockerfile = `FROM nginx:alpine
CMD ["sh", "-c", "echo \"$GREETING\" > /usr/share/nginx/html/index.html && exec nginx -g 'daemon off;'"]
`

// testProofApplication: the page is the GREETING that Terraform set; a new value reaches the
// container with the next deploy, not before; a scheduled task writes a file that the page then
// serves; after a stop the port answers no more.
func testProofApplication(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	first, second := "hello from the first deployment", "hello from the second deployment"
	marker := tfacctest.RandomWithPrefix("tfacc-task")
	task := proofTaskConfig(marker)
	stop := proofStopConfig()
	c := actionTestCase(t,
		tfresource.TestStep{
			Config: proofApplicationConfig(project, first, 1, ""),
			Check: tfresource.ComposeTestCheckFunc(
				checkOperations(emu, op("deploy applications/%s", "coolify_application.test.uuid")),
				checkServes(t, emu, "/", first),
			),
		},
		tfresource.TestStep{
			// A new value without a deploy: the running container keeps the old one.
			Config: proofApplicationConfig(project, second, 1, ""),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("coolify_application_env.greeting", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("terraform_data.deploy", plancheck.ResourceActionNoop),
				},
			},
			Check: checkServesNow(t, emu, "/", first),
		},
		tfresource.TestStep{
			Config: proofApplicationConfig(project, second, 2, ""),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("terraform_data.deploy", plancheck.ResourceActionUpdate)},
			},
			Check: tfresource.ComposeTestCheckFunc(
				checkOperations(emu,
					op("deploy applications/%s", "coolify_application.test.uuid"),
					op("deploy applications/%s", "coolify_application.test.uuid")),
				checkServes(t, emu, "/", second),
			),
		},
		tfresource.TestStep{
			Config: proofApplicationConfig(project, second, 2, task),
			Check: tfresource.ComposeTestCheckFunc(
				checkOperations(emu, op("run scheduled-tasks/%s", "coolify_application_scheduled_task.marker.uuid")),
				checkServes(t, emu, "/task.txt", marker),
			),
		},
		tfresource.TestStep{
			Config: proofApplicationConfig(project, second, 2, task+stop),
			Check: tfresource.ComposeTestCheckFunc(
				checkOperations(emu, op("stop applications/%s docker_cleanup=false", "coolify_application.test.uuid")),
				checkClosed(t, emu),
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

// proofApplicationConfig is the application from proofDockerfile with the variable GREETING,
// deployed (waiting for the deployment) after the create of terraform_data.deploy and after each
// change of deploy; extra follows.
func proofApplicationConfig(project, greeting string, deploy int, extra string) string {
	return acctest.ApplicationConfig(project, fmt.Sprintf(`  ports_exposes  = "80"
  ports_mappings = "%d:80"
  dockerfile = {
    content = %s
  }
`, proofPort, acctest.HCLString(proofDockerfile))) + fmt.Sprintf(`
resource "coolify_application_env" "greeting" {
  application_uuid = coolify_application.test.uuid
  key              = "GREETING"
  value            = %s
}

action "coolify_deploy" "test" {
  config {
    uuids   = [coolify_application.test.uuid]
    wait    = true
    timeout = 900
  }
}

resource "terraform_data" "deploy" {
  input = {
    env    = coolify_application_env.greeting.uuid
    deploy = %d
  }
  lifecycle {
    action_trigger {
      events  = [after_create, after_update]
      actions = [action.coolify_deploy.test]
    }
  }
}
`, acctest.HCLString(greeting), deploy) + extra
}

// proofTaskConfig is an enabled task that writes the marker into the page directory, run once
// after its create. Its schedule (once a year) does not run it during the test.
func proofTaskConfig(marker string) string {
	return fmt.Sprintf(`
resource "coolify_application_scheduled_task" "marker" {
  application_uuid = coolify_application.test.uuid
  name             = "tfacc-marker"
  command          = "echo %s > /usr/share/nginx/html/task.txt"
  frequency        = "0 0 1 1 *"
  enabled          = true
  depends_on       = [terraform_data.deploy]
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_run_scheduled_task.marker]
    }
  }
}

action "coolify_run_scheduled_task" "marker" {
  config {
    application_uuid = coolify_application.test.uuid
    task_uuid        = coolify_application_scheduled_task.marker.uuid
  }
}
`, marker)
}

// proofStopConfig stops the application after the create of terraform_data.stop.
func proofStopConfig() string {
	return `
action "coolify_stop" "test" {
  config {
    application_uuid = coolify_application.test.uuid
    docker_cleanup   = false
  }
}

resource "terraform_data" "stop" {
  input      = coolify_application.test.uuid
  depends_on = [coolify_application_scheduled_task.marker]
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_stop.test]
    }
  }
}
`
}

// proofWait is how long a page check waits for the container: the deploy action has waited for
// the deployment, so the container starts at once; a stop runs in the background.
const proofWait = 3 * time.Minute

// checkServes waits until the application serves want (trimmed) at path. Not on the emulator.
func checkServes(t *testing.T, emu *emulator.Emulator, path, want string) tfresource.TestCheckFunc {
	return func(*terraform.State) error {
		if emu != nil {
			return nil
		}
		return acctest.WaitFor(t.Context(), "page "+path+" = "+strconv.Quote(want), proofWait, func(ctx context.Context) error {
			return pageIs(ctx, t, path, want)
		})
	}
}

// checkServesNow expects that the application serves want (trimmed) at path at once. Not on the
// emulator.
func checkServesNow(t *testing.T, emu *emulator.Emulator, path, want string) tfresource.TestCheckFunc {
	return func(*terraform.State) error {
		if emu != nil {
			return nil
		}
		return pageIs(t.Context(), t, path, want)
	}
}

// checkClosed waits until the application's port answers no more. Not on the emulator.
func checkClosed(t *testing.T, emu *emulator.Emulator) tfresource.TestCheckFunc {
	return func(*terraform.State) error {
		if emu != nil {
			return nil
		}
		return acctest.WaitFor(t.Context(), "closed port", proofWait, func(ctx context.Context) error {
			if body, err := page(ctx, t, "/"); err == nil {
				return fmt.Errorf("the port still answers %q", body)
			}
			return nil
		})
	}
}

func pageIs(ctx context.Context, t *testing.T, path, want string) error {
	body, err := page(ctx, t, path)
	if err != nil {
		return err
	}
	if got := strings.TrimSpace(body); got != want {
		return fmt.Errorf("the page is %q", got)
	}
	return nil
}

// proofHTTP is a client without proxy and without kept connections: each request opens a new
// connection to the port, so a closed port shows at once.
var proofHTTP = &http.Client{
	Timeout:   5 * time.Second,
	Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
}

// page returns the body of GET path at proofPort of the server, or an error when nothing answers
// there with 200.
func page(ctx context.Context, t *testing.T, path string) (string, error) {
	return pageAt(ctx, t, proofPort, path)
}

// pageAt is page at another port.
func pageAt(ctx context.Context, t *testing.T, port int, path string) (string, error) {
	url := "http://" + net.JoinHostPort(acctest.ServerHost(t), strconv.Itoa(port)) + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := proofHTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return string(body), nil
}
