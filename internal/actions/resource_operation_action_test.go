package actions_test

import (
	"regexp"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccResourceOperation_application(t *testing.T) {
	accDeployTest(t, testResourceOperationApplication)
}
func TestAccResourceOperation_database(t *testing.T) { accDeployTest(t, testResourceOperationDatabase) }
func TestAccResourceOperation_service(t *testing.T)  { accDeployTest(t, testResourceOperationService) }
func TestAccResourceOperation_alreadyStopped(t *testing.T) {
	accDeployTest(t, testResourceOperationAlreadyStopped)
}
func TestAccResourceOperation_noDeploy(t *testing.T) {
	accNoDeployTest(t, testResourceOperationNoDeploy)
}
func TestAccResourceOperation_validation(t *testing.T) { accTest(t, testResourceOperationValidation) }

func TestResourceOperation_application(t *testing.T) {
	emulatorTest(t, testResourceOperationApplication, true, false)
}
func TestResourceOperation_database(t *testing.T) {
	emulatorTest(t, testResourceOperationDatabase, true, false)
}
func TestResourceOperation_service(t *testing.T) {
	emulatorTest(t, testResourceOperationService, true, false)
}
func TestResourceOperation_alreadyStopped(t *testing.T) {
	emulatorTest(t, testResourceOperationAlreadyStopped, true, true)
}
func TestResourceOperation_noDeploy(t *testing.T) {
	emulatorTest(t, testResourceOperationNoDeploy, false, true)
}
func TestResourceOperation_validation(t *testing.T) {
	emulatorTest(t, testResourceOperationValidation, false, false)
}

// testResourceOperationApplication: start (built without cache, waiting), restart (waiting) and
// stop of an application, in this order after its create.
func testResourceOperationApplication(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config: acctest.ApplicationConfig(tfacctest.RandomWithPrefix("tfacc"), acctest.NginxBlock("")+`
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_start.test, action.coolify_restart.test, action.coolify_stop.test]
    }
  }
`) + `
action "coolify_start" "test" {
  config {
    application_uuid = coolify_application.test.uuid
    force            = true
    wait             = true
  }
}

action "coolify_restart" "test" {
  config {
    application_uuid = coolify_application.test.uuid
    wait             = true
    timeout          = 600
  }
}

action "coolify_stop" "test" {
  config {
    application_uuid = coolify_application.test.uuid
    docker_cleanup   = false
  }
}
`,
		Check: tfresource.ComposeTestCheckFunc(
			checkOperations(emu,
				op("start applications/%s force=true", "coolify_application.test.uuid"),
				op("restart applications/%s", "coolify_application.test.uuid"),
				op("stop applications/%s docker_cleanup=false", "coolify_application.test.uuid")),
			checkDeploymentStatus(emu, "coolify_application.test.uuid", "finished"),
		),
	})
}

// testResourceOperationDatabase: start and stop of a database. Coolify stops a database only
// when its status is not exited yet, so on a real Coolify the stop can be a warning.
func testResourceOperationDatabase(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config: acctest.DatabaseConfig("coolify_postgresql", tfacctest.RandomWithPrefix("tfacc"), `
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_start.test, action.coolify_stop.test]
    }
  }
`) + `
action "coolify_start" "test" {
  config {
    database_uuid = coolify_postgresql.test.uuid
  }
}

action "coolify_stop" "test" {
  config {
    database_uuid = coolify_postgresql.test.uuid
  }
}
`,
		Check: checkOperations(emu,
			op("start databases/%s", "coolify_postgresql.test.uuid"),
			op("stop databases/%s", "coolify_postgresql.test.uuid")),
	})
}

// testResourceOperationService: start, restart with the latest images and stop of a service.
func testResourceOperationService(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config: acctest.ServiceConfig(tfacctest.RandomWithPrefix("tfacc"), `
  docker_compose = <<-EOT
    services:
      web:
        image: 'nginx:alpine'
  EOT
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_start.test, action.coolify_restart.test, action.coolify_stop.test]
    }
  }
`) + `
action "coolify_start" "test" {
  config {
    service_uuid = coolify_service.test.uuid
  }
}

action "coolify_restart" "test" {
  config {
    service_uuid = coolify_service.test.uuid
    pull_latest  = true
  }
}

action "coolify_stop" "test" {
  config {
    service_uuid   = coolify_service.test.uuid
    docker_cleanup = true
  }
}
`,
		Check: checkOperations(emu,
			op("start services/%s", "coolify_service.test.uuid"),
			op("restart services/%s latest=true", "coolify_service.test.uuid"),
			op("stop services/%s docker_cleanup=true", "coolify_service.test.uuid")),
	})
}

// testResourceOperationAlreadyStopped: Coolify refuses to stop a new database (status exited); the
// action warns and does not fail.
func testResourceOperationAlreadyStopped(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config: acctest.DatabaseConfig("coolify_postgresql", tfacctest.RandomWithPrefix("tfacc"), `
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_stop.test]
    }
  }
`) + `
action "coolify_stop" "test" {
  config {
    database_uuid = coolify_postgresql.test.uuid
  }
}
`,
	})
}

// testResourceOperationNoDeploy: a token without the deploy permission gets a clear error.
func testResourceOperationNoDeploy(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config: acctest.ApplicationConfig(tfacctest.RandomWithPrefix("tfacc"), acctest.NginxBlock("")+`
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_restart.test]
    }
  }
`) + `
action "coolify_restart" "test" {
  config {
    application_uuid = coolify_application.test.uuid
  }
}
`,
		ExpectError: acctest.ErrorText("Missing required permissions: deploy The API token of the provider needs the deploy permission"),
	})
}

// testResourceOperationValidation: plan-time checks of the configuration.
func testResourceOperationValidation(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	step := func(action, config, err string) tfresource.TestStep {
		return tfresource.TestStep{Config: validationConfig(action, config), PlanOnly: true, ExpectError: regexp.MustCompile(err)}
	}
	return actionTestCase(t,
		step("coolify_start", ``, "Exactly one of these attributes must be configured"),
		step("coolify_stop", "application_uuid = \"a\"\n    service_uuid = \"b\"", "Exactly one of these attributes must be configured"),
		step("coolify_start", "service_uuid = \"a\"\n    force = true", "`force` works only with `application_uuid`"),
		step("coolify_restart", "database_uuid = \"a\"\n    wait = true", "`wait` works only with `application_uuid`"),
		step("coolify_restart", "application_uuid = \"a\"\n    pull_latest = true", "`pull_latest` works only with `service_uuid`"),
		step("coolify_stop", "database_uuid = \"a\"\n    wait = true", `An argument named "wait" is not expected here`),
		tfresource.TestStep{Config: validationConfig("coolify_stop", `database_uuid = "a"`), PlanOnly: true, ExpectNonEmptyPlan: true},
		// One container of a service.
		step("coolify_stop", "application_uuid = \"a\"\n    service_application_uuid = \"b\"",
			`Attribute "service_uuid" must be specified when "service_application_uuid" is\s+specified`),
		step("coolify_start", "service_uuid = \"a\"\n    service_application_uuid = \"b\"\n    service_database_uuid = \"c\"",
			`Attribute "service_database_uuid" cannot be specified when\s+"service_application_uuid" is specified`),
		step("coolify_stop", "service_uuid = \"a\"\n    service_database_uuid = \"b\"\n    docker_cleanup = false",
			"`docker_cleanup` works only with `application_uuid`, `service_uuid`"),
		step("coolify_restart", "service_uuid = \"a\"\n    service_application_uuid = \"b\"\n    pull_latest = true",
			"`pull_latest` works only with `service_uuid`"),
		step("coolify_start", "service_uuid = \"a\"\n    pull_latest = true", "`pull_latest` works only with\\s+`service_application_uuid`"),
		step("coolify_start", "database_uuid = \"a\"\n    force = true", "`force` works only with `application_uuid`"),
		tfresource.TestStep{
			Config:   validationConfig("coolify_start", "service_uuid = \"a\"\n    service_database_uuid = \"b\"\n    force = true\n    pull_latest = true"),
			PlanOnly: true, ExpectNonEmptyPlan: true,
		},
	)
}
