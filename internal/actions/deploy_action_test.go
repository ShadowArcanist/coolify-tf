package actions_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/actions"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccDeploy_uuids(t *testing.T)      { accDeployTest(t, testDeployUUIDs) }
func TestAccDeploy_tags(t *testing.T)       { accDeployTest(t, testDeployTags) }
func TestAccDeploy_notFound(t *testing.T)   { accDeployTest(t, testDeployNotFound) }
func TestAccDeploy_noDeploy(t *testing.T)   { accNoDeployTest(t, testDeployNoDeploy) }
func TestAccDeploy_validation(t *testing.T) { accTest(t, testDeployValidation) }
func TestAccDeploy_cancelPrevious(t *testing.T) {
	acctest.SkipBelow(t, "4.7.0")
	accDeployTest(t, testDeployCancelPrevious)
}

func TestDeploy_uuids(t *testing.T)      { emulatorTest(t, testDeployUUIDs, true, false) }
func TestDeploy_tags(t *testing.T)       { emulatorTest(t, testDeployTags, true, false) }
func TestDeploy_notFound(t *testing.T)   { emulatorTest(t, testDeployNotFound, true, false) }
func TestDeploy_noDeploy(t *testing.T)   { emulatorTest(t, testDeployNoDeploy, false, true) }
func TestDeploy_validation(t *testing.T) { emulatorTest(t, testDeployValidation, false, false) }
func TestDeploy_cancelPrevious(t *testing.T) {
	emulatorTest(t, testDeployCancelPrevious, true, false)
}

func TestDeploy_failed(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.AllowDeploy()
	emu.FailDeployments()
	testDeployEnds(t, `wait = true`, `(?s)deployment .*ended\s+with\s+status\s+failed`)
}

func TestDeploy_timeout(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.AllowDeploy()
	emu.StallDeployments()
	testDeployEnds(t, "wait    = true\n    timeout = 1", `(?s)deployment .*did\s+not\s+finish\s+within\s+1s\s+\(last\s+status\s+"in_progress"\)`)
}

// testDeployEnds deploys an application and expects the error.
func testDeployEnds(t *testing.T, options, err string) {
	actions.FastPolling(t)
	tfresource.UnitTest(t, actionTestCase(t, tfresource.TestStep{
		Config:      deployAppConfig(tfacctest.RandomWithPrefix("tfacc"), options),
		ExpectError: regexp.MustCompile(err),
	}))
}

// deployAppConfig is an application that deploys itself after its create (the action_trigger
// that users write).
func deployAppConfig(project, options string) string {
	return acctest.ApplicationConfig(project, acctest.NginxBlock("")+`
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_deploy.test]
    }
  }
`) + fmt.Sprintf(`
action "coolify_deploy" "test" {
  config {
    uuids = [coolify_application.test.uuid]
    %s
  }
}
`, options)
}

// appAndDatabaseConfig places an application and a PostgreSQL database; extra follows.
func appAndDatabaseConfig(project, extra string) string {
	return acctest.ApplicationConfig(project, acctest.NginxBlock("")) + `
resource "coolify_postgresql" "test" {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
}
` + extra
}

// testDeployUUIDs: an application and a database by uuid, with force, waiting for the application.
func testDeployUUIDs(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config: appAndDatabaseConfig(tfacctest.RandomWithPrefix("tfacc"), `
action "coolify_deploy" "test" {
  config {
    uuids = [coolify_application.test.uuid, coolify_postgresql.test.uuid]
    force = true
    wait  = true
  }
}

resource "terraform_data" "deploy" {
  input = [coolify_application.test.uuid, coolify_postgresql.test.uuid]
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_deploy.test]
    }
  }
}
`),
		Check: tfresource.ComposeTestCheckFunc(
			checkOperations(emu,
				op("deploy applications/%s force", "coolify_application.test.uuid"),
				op("deploy databases/%s force", "coolify_postgresql.test.uuid")),
			checkDeploymentStatus(emu, "coolify_application.test.uuid", "finished"),
		),
	})
}

// checkDeploymentStatus expects the status of the application's last deployment in the emulator.
func checkDeploymentStatus(emu *emulator.Emulator, addr, want string) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		if emu == nil {
			return nil
		}
		uuid, err := stateValue(s, addr)
		if err != nil {
			return err
		}
		if got := emu.DeploymentStatus(uuid); got != want {
			return fmt.Errorf("deployment status of %s = %q, want %q", uuid, got, want)
		}
		return nil
	}
}

// testDeployTags: the applications with a tag, waiting for them.
func testDeployTags(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	return actionTestCase(t, tfresource.TestStep{
		Config: acctest.ApplicationConfig(prefix, acctest.NginxBlock("")+"  tags = [coolify_tag.test.name]\n") + fmt.Sprintf(`
resource "coolify_tag" "test" {
  name = %q
}

action "coolify_deploy" "test" {
  config {
    tags = [coolify_tag.test.name]
    wait = true
  }
}

resource "terraform_data" "deploy" {
  input = coolify_application.test.uuid
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_deploy.test]
    }
  }
}
`, prefix+"-deploy"),
		Check: tfresource.ComposeTestCheckFunc(
			checkOperations(emu, op("deploy applications/%s", "coolify_application.test.uuid")),
			checkDeploymentStatus(emu, "coolify_application.test.uuid", "finished"),
		),
	})
}

// testDeployNotFound: a uuid that Coolify does not find fails the action, also next to one it
// deploys.
func testDeployNotFound(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config: acctest.ApplicationConfig(tfacctest.RandomWithPrefix("tfacc"), acctest.NginxBlock("")+`
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_deploy.test]
    }
  }
`) + `
action "coolify_deploy" "test" {
  config {
    uuids = [coolify_application.test.uuid, "tfacc-missing"]
  }
}
`,
		ExpectError: acctest.ErrorText(`Coolify found no application, service or database with the uuid "tfacc-missing".`),
	})
}

// testDeployNoDeploy: a token without the deploy permission gets a clear error.
func testDeployNoDeploy(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config:      deployAppConfig(tfacctest.RandomWithPrefix("tfacc"), ""),
		ExpectError: acctest.ErrorText("Missing required permissions: deploy The API token of the provider needs the deploy permission"),
	})
}

// testDeployValidation: plan-time checks of the configuration.
func testDeployValidation(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	step := func(config, err string) tfresource.TestStep {
		return tfresource.TestStep{Config: validationConfig("coolify_deploy", config), PlanOnly: true, ExpectError: regexp.MustCompile(err)}
	}
	return actionTestCase(t,
		step(`force = true`, "Exactly one of these attributes must be configured"),
		step("uuids = [\"a\"]\n    tags = [\"b\"]", "Exactly one of these attributes must be configured"),
		step(`uuids = []`, "list must contain at least 1 elements"),
		step(`uuids = ["a", "a"]`, "This attribute contains duplicate values"),
		step(`tags = ["a,b"]`, "must not contain a comma"),
		step("uuids = [\"a\"]\n    wait = true\n    timeout = 0", "value must be at least 1"),
		// Coolify takes any case and spaces; the provider takes only the values themselves.
		step("uuids = [\"a\"]\n    cancel_previous = \"Queued\"", `value must be one of: \["none" "queued" "building"\]`),
		// A valid configuration plans (and configures the provider, which reads the version).
		tfresource.TestStep{Config: validationConfig("coolify_deploy", `uuids = ["a"]`), PlanOnly: true, ExpectNonEmptyPlan: true},
	)
}

// testDeployCancelPrevious: cancel_previous goes to the deploy; Coolify uses it only for the
// application (DeployController.php#L567): the database starts as before.
func testDeployCancelPrevious(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config: appAndDatabaseConfig(tfacctest.RandomWithPrefix("tfacc"), `
action "coolify_deploy" "test" {
  config {
    uuids           = [coolify_application.test.uuid, coolify_postgresql.test.uuid]
    cancel_previous = "building"
    wait            = true
  }
}

resource "terraform_data" "deploy" {
  input = [coolify_application.test.uuid, coolify_postgresql.test.uuid]
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_deploy.test]
    }
  }
}
`),
		Check: checkOperations(emu,
			op("deploy applications/%s cancel_previous=building", "coolify_application.test.uuid"),
			op("deploy databases/%s", "coolify_postgresql.test.uuid")),
	})
}

// TestDeploy_cancelPreviousOlderCoolify: Coolify before v4.7 ignores cancel_previous, so queued
// and building fail at plan time (or at apply when the value is unknown at plan time); none is
// what every version does and plans.
func TestDeploy_cancelPreviousOlderCoolify(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).SetVersion("4.6.0")
	step := func(value string) tfresource.TestStep {
		return tfresource.TestStep{
			Config:      validationConfig("coolify_deploy", "uuids = [\"a\"]\n    cancel_previous = \""+value+"\""),
			PlanOnly:    true,
			ExpectError: acctest.ErrorText("coolify_deploy.cancel_previous needs Coolify v4.7.0 or newer; the instance runs v4.6.0"),
		}
	}
	none := step("none")
	none.ExpectError, none.ExpectNonEmptyPlan = nil, true
	// A value that is unknown at plan time fails when the action runs.
	unknown := step("")
	unknown.PlanOnly = false
	unknown.Config = validationConfig("coolify_deploy", "uuids = [\"a\"]\n    cancel_previous = terraform_data.mode.output") + `
resource "terraform_data" "mode" {
  input = "queued"
}
`
	tfresource.UnitTest(t, actionTestCase(t, step("queued"), step("building"), none, unknown))
}

// TestDeploy_cancelPreviousEmulator: the emulator reads cancel_previous like Coolify: trimmed, in
// any case, and refuses other values (DeployController.php#L395-L398).
func TestDeploy_cancelPreviousEmulator(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.AllowDeploy()
	emu.ExpectRejections = true
	c := acctest.Client(t)
	for value, want := range map[string]string{
		" Building ": "No resources found.", // accepted: the uuid is not found
		"all":        "cancel_previous must be one of: none, queued, building.",
		" ":          "cancel_previous must be one of: none, queued, building.",
	} {
		_, err := c.DeployByUUIDs(t.Context(), []string{"tfacc-missing"}, false, value)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("cancel_previous %q: error %v, want %q", value, err, want)
		}
	}
}

// TestUnsavedDeployment: before v4.7, Coolify answers a skipped deploy with a deployment uuid that
// does not exist; the action must not wait for it. From v4.7 on the uuid is the queued deployment.
func TestUnsavedDeployment(t *testing.T) {
	const skipped = "Deployment already queued for this commit."
	for _, c := range []struct {
		version, message string
		want             bool
	}{
		{"4.5.3", skipped, true},
		{"4.6.0", skipped, true},
		{"4.7.0-beta.1", skipped, true},
		{"4.7.0", skipped, false},
		{"4.7.10", skipped, false},
		{"4.6.0", "Application web deployment queued.", false},
		{"", skipped, false}, // an unknown version: wait as on the tested version
	} {
		if got := actions.UnsavedDeployment(c.version, c.message); got != c.want {
			t.Errorf("UnsavedDeployment(%q, %q) = %v, want %v", c.version, c.message, got, c.want)
		}
	}
}

// TestDetailMessages: the messages of a deploy by tag pair with its details in order; services,
// refusals and missing tags have a message but no detail.
func TestDetailMessages(t *testing.T) {
	const skipped = "Deployment already queued for this commit."
	messages := []string{
		"Application web deployment queued.",
		"Service db started. It could take a while, be patient.",
		"Unauthorized to deploy this application.",
		"No resources found for tag empty.",
		skipped,
	}
	want := []string{"Application web deployment queued.", skipped}
	if got := actions.DetailMessages(messages, 2); !slices.Equal(got, want) {
		t.Errorf("DetailMessages() = %q, want %q", got, want)
	}
	if got := actions.DetailMessages(messages, 3); got != nil {
		t.Errorf("DetailMessages() with 3 details = %q, want nil (no pairs)", got)
	}
}
