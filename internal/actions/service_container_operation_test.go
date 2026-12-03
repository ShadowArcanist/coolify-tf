package actions_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// coolify_start, coolify_stop and coolify_restart on one container of a service
// (service_application_uuid, service_database_uuid). The proof is the status of the container in
// the API: Coolify writes exited after `docker stop` worked, and the status check of the server
// writes running:<health> for a running container.

func TestAccResourceOperation_serviceContainers(t *testing.T) {
	accDeployTest(t, testResourceOperationServiceContainers)
}
func TestAccResourceOperation_serviceContainerNoDeploy(t *testing.T) {
	accNoDeployTest(t, testResourceOperationServiceContainerNoDeploy)
}

func TestResourceOperation_serviceContainers(t *testing.T) {
	emulatorTest(t, testResourceOperationServiceContainers, true, false)
}
func TestResourceOperation_serviceContainerNoDeploy(t *testing.T) {
	emulatorTest(t, testResourceOperationServiceContainerNoDeploy, false, true)
}

const (
	webUUID   = "coolify_service.test.applications.0.uuid"
	cacheUUID = "coolify_service.test.databases.0.uuid"
)

// testResourceOperationServiceContainers starts, restarts and stops the application container web
// and the database container cache of a service, one step after the other: Coolify runs the jobs
// in the background, and two Compose starts of one service at the same time can collide.
func testResourceOperationServiceContainers(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	step1 := containerStep("1", "action.coolify_start.web")
	step2 := step1 + containerStep("2", "action.coolify_start.cache", "action.coolify_restart.web")
	step3 := step2 + containerStep("3", "action.coolify_restart.cache", "action.coolify_stop.web")
	step4 := step3 + containerStep("4", "action.coolify_stop.cache")
	c := actionTestCase(t,
		tfresource.TestStep{
			Config: serviceContainersConfig(project, step1),
			Check: tfresource.ComposeTestCheckFunc(
				checkOperations(emu, op("start services/%s/applications/%s force=true latest=true", "coolify_service.test.uuid", webUUID)),
				checkContainerStatus(t, "applications", "running"),
			),
		},
		tfresource.TestStep{
			Config: serviceContainersConfig(project, step2),
			Check: tfresource.ComposeTestCheckFunc(
				checkOperations(emu,
					op("start services/%s/databases/%s", "coolify_service.test.uuid", cacheUUID),
					op("restart services/%s/applications/%s", "coolify_service.test.uuid", webUUID)),
				checkContainerStatus(t, "databases", "running"),
				checkContainerStatus(t, "applications", "running"),
			),
		},
		tfresource.TestStep{
			Config: serviceContainersConfig(project, step3),
			Check: tfresource.ComposeTestCheckFunc(
				checkOperations(emu,
					op("restart services/%s/databases/%s", "coolify_service.test.uuid", cacheUUID),
					op("stop services/%s/applications/%s", "coolify_service.test.uuid", webUUID)),
				checkContainerStatus(t, "applications", "exited"),
				checkContainerStatus(t, "databases", "running"),
			),
		},
		tfresource.TestStep{
			Config: serviceContainersConfig(project, step4),
			Check: tfresource.ComposeTestCheckFunc(
				checkOperations(emu, op("stop services/%s/databases/%s", "coolify_service.test.uuid", cacheUUID)),
				checkContainerStatus(t, "databases", "exited"),
			),
		},
	)
	if emu == nil {
		c.PreCheck = func() {
			acctest.PreCheck(t)
			acctest.UsableLocalhost(t) // Coolify answers 400 "Server is not functional." otherwise
		}
	}
	return c
}

// testResourceOperationServiceContainerNoDeploy: a token without the deploy permission gets a
// clear error for a container too.
func testResourceOperationServiceContainerNoDeploy(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config:      serviceContainersConfig(tfacctest.RandomWithPrefix("tfacc"), containerStep("1", "action.coolify_stop.cache")),
		ExpectError: acctest.ErrorText("Missing required permissions: deploy The API token of the provider needs the deploy permission"),
	})
}

// serviceContainersConfig is a service with the application container web and the database
// container cache, the start, restart and stop actions of each, and steps (containerStep).
func serviceContainersConfig(project, steps string) string {
	config := acctest.ServiceConfig(project, `
  docker_compose = <<-EOT
    services:
      web:
        image: 'nginx:alpine'
      cache:
        image: 'redis:7-alpine'
  EOT
`)
	for _, kind := range []string{"application", "database"} {
		name := map[string]string{"application": "web", "database": "cache"}[kind]
		uuid := fmt.Sprintf(`
    service_uuid = coolify_service.test.uuid
    service_%s_uuid = coolify_service.test.%ss[0].uuid`, kind, kind)
		config += fmt.Sprintf(`
action "coolify_start" %[1]q {
  config {%[2]s
    force       = %[3]t
    pull_latest = %[3]t
  }
}

action "coolify_restart" %[1]q {
  config {%[2]s
  }
}

action "coolify_stop" %[1]q {
  config {%[2]s
  }
}
`, name, uuid, kind == "application")
	}
	return config + steps
}

// containerStep runs the actions after the create of terraform_data.step<n>.
func containerStep(n string, actions ...string) string {
	return fmt.Sprintf(`
resource "terraform_data" "step%s" {
  input = coolify_service.test.uuid
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [%s]
    }
  }
}
`, n, strings.Join(actions, ", "))
}

// checkContainerStatus waits until the status of the only container of the kind (applications or
// databases) of coolify_service.test starts with want.
func checkContainerStatus(t *testing.T, kind, want string) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		service, err := stateValue(s, "coolify_service.test.uuid")
		if err != nil {
			return err
		}
		uuid, err := stateValue(s, "coolify_service.test."+kind+".0.uuid")
		if err != nil {
			return err
		}
		return acctest.WaitFor(t.Context(), kind+" container "+uuid+" "+want, proofWait, func(ctx context.Context) error {
			var status string
			if kind == "applications" {
				a, err := acctest.Client(t).GetServiceApplication(ctx, service, uuid)
				if err != nil {
					return err
				}
				status = a.Status
			} else {
				d, err := acctest.Client(t).GetServiceDatabase(ctx, service, uuid)
				if err != nil {
					return err
				}
				status = d.Status
			}
			if !strings.HasPrefix(status, want) {
				return fmt.Errorf("status %q", status)
			}
			return nil
		})
	}
}
