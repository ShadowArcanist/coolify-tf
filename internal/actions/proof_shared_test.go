package actions_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The proof of Coolify's rule for shared variables: the team, the project, the environment and the
// server can each have a variable with the same key; an application gets one only where its
// variable names the scope ({{team.KEY}}, {{project.KEY}}, {{environment.KEY}}, {{server.KEY}}),
// and a name that the scope does not have stays as it is: no scope falls back to another
// (EnvironmentVariable::get_real_environment_variables_internal). Needs what the other proof
// tests need (acctest.RequireProofs).

func TestAccProof_sharedVariables(t *testing.T) {
	acctest.RequireProofs(t)
	tfresource.Test(t, testProofSharedVariables(t, nil))
}

func TestProof_sharedVariables(t *testing.T) { emulatorTest(t, testProofSharedVariables, true, false) }

// sharedProofPort is the host port of the application, next to proofPort.
const sharedProofPort = 18481

// testProofSharedVariables: the page of the deployed application is GREETING with each reference
// replaced by the variable of its scope.
func testProofSharedVariables(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	key := "TFACC_" + strings.ToUpper(tfacctest.RandString(10))
	teamOnly := key + "_TEAM"
	greeting := fmt.Sprintf("{{team.%[1]s}}/{{project.%[1]s}}/{{environment.%[1]s}}/{{server.%[1]s}}/{{project.%[2]s}}", key, teamOnly)
	want := "team/project/environment/server/{{project." + teamOnly + "}}"
	config := acctest.ApplicationConfig(project, fmt.Sprintf(`  ports_exposes  = "80"
  ports_mappings = "%d:80"
  dockerfile = {
    content = %s
  }
`, sharedProofPort, acctest.HCLString(proofDockerfile))) + fmt.Sprintf(`
resource "coolify_team_env" "scope" {
  key   = %[1]q
  value = "team"
}

resource "coolify_team_env" "only" {
  key   = %[2]q
  value = "team only"
}

resource "coolify_project_env" "scope" {
  project_uuid = coolify_project.test.uuid
  key          = %[1]q
  value        = "project"
}

resource "coolify_project_environment_env" "scope" {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  key              = %[1]q
  value            = "environment"
}

resource "coolify_server_env" "scope" {
  server_uuid = data.coolify_server.localhost.uuid
  key         = %[1]q
  value       = "server"
}

resource "coolify_application_env" "greeting" {
  application_uuid = coolify_application.test.uuid
  key              = "GREETING"
  value            = %[3]s
}

action "coolify_deploy" "test" {
  config {
    uuids   = [coolify_application.test.uuid]
    wait    = true
    timeout = 900
  }
}

resource "terraform_data" "deploy" {
  input = [
    coolify_application_env.greeting.uuid, coolify_team_env.scope.id, coolify_team_env.only.id,
    coolify_project_env.scope.id, coolify_project_environment_env.scope.id, coolify_server_env.scope.id,
  ]
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_deploy.test]
    }
  }
}
`, key, teamOnly, acctest.HCLString(greeting))
	c := actionTestCase(t, tfresource.TestStep{
		Config: config,
		Check: tfresource.ComposeTestCheckFunc(
			checkOperations(emu, op("deploy applications/%s", "coolify_application.test.uuid")),
			func(*terraform.State) error {
				if emu != nil {
					return nil
				}
				return acctest.WaitFor(t.Context(), "page = "+strconv.Quote(want), proofWait, func(ctx context.Context) error {
					body, err := pageAt(ctx, t, sharedProofPort, "/")
					if err != nil {
						return err
					}
					if got := strings.TrimSpace(body); got != want {
						return fmt.Errorf("the page is %q", got)
					}
					return nil
				})
			},
		),
	})
	if emu == nil {
		c.PreCheck = func() {
			acctest.PreCheck(t)
			acctest.UsableLocalhost(t)
		}
	}
	return c
}
