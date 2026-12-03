package scheduledtask_test

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/scheduledtask"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The scheduled task tests run the same cases for both kinds: TestAcc<Kind>ScheduledTask_<case>
// against a real Coolify, Test<Kind>ScheduledTask_<case> against the Coolify emulator. Each config
// creates the parent (an application from a Docker image, never deployed, or the it-tools service)
// and the task. The tasks are disabled: an enabled task needs the deploy permission, which the CI
// token does not have.

// taskType describes one scheduled task resource for the shared cases.
type taskType struct {
	name       string                     // resource type without coolify_
	parentAttr string                     // e.g. application_uuid
	parentType string                     // e.g. coolify_application
	path       string                     // API path of the parent, %s for its uuid
	parent     func(prefix string) string // config of the parent "test" and its placement
	other      string                     // config of a second parent "other"
	containers [2]string                  // container of the first and second update step; "" leaves it out
	newRes     func() resource.Resource   // constructor
}

var (
	applicationTaskType = taskType{
		name: "application_scheduled_task", parentAttr: "application_uuid", parentType: "coolify_application", path: "/applications/%s",
		parent: func(p string) string { return acctest.ApplicationConfig(p, acctest.NginxBlock("")) },
		other: `
resource "coolify_application" "other" {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
  docker_image = {
    image = "nginx"
  }
}
`,
		containers: [2]string{"", "web"},
		newRes:     scheduledtask.NewApplicationScheduledTaskResource,
	}
	serviceTaskType = taskType{
		name: "service_scheduled_task", parentAttr: "service_uuid", parentType: "coolify_service", path: "/services/%s",
		parent: func(p string) string { return acctest.ServiceConfig(p, `  type = "it-tools"`) },
		other: `
resource "coolify_service" "other" {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
  type             = "it-tools"
}
`,
		containers: [2]string{"it-tools", ""},
		newRes:     scheduledtask.NewServiceScheduledTaskResource,
	}
)

func (k taskType) addr() string { return "coolify_" + k.name + ".test" }

// config is the parent "test" and the task "test" in it with the attributes in body.
func (k taskType) config(prefix, body string) string {
	return k.configIn(prefix, "test", body)
}

// configIn is the parents "test" and "other" (when parent is "other") and the task in parent.
func (k taskType) configIn(prefix, parent, body string) string {
	config := k.parent(prefix)
	if parent == "other" {
		config += k.other
	}
	return config + fmt.Sprintf(`
resource "coolify_%s" "test" {
  %s = %s.%s.uuid
%s
}
`, k.name, k.parentAttr, k.parentType, parent, body)
}

// body is a disabled task with the name, command and frequency, and more attributes.
func body(name, command, frequency, more string) string {
	return fmt.Sprintf("  name      = %q\n  command   = %q\n  frequency = %q\n  enabled   = false\n%s", name, command, frequency, more)
}

// containerLine sets the container, or nothing for "".
func containerLine(container string) string {
	if container == "" {
		return ""
	}
	return fmt.Sprintf("  container = %q\n", container)
}

func (k taskType) parentPath(s *terraform.State) string {
	return fmt.Sprintf(k.path, url.PathEscape(s.RootModule().Resources[k.addr()].Primary.Attributes[k.parentAttr]))
}

func (k taskType) importID(s *terraform.State) (string, error) {
	attrs := s.RootModule().Resources[k.addr()].Primary.Attributes
	return attrs[k.parentAttr] + "/" + attrs["uuid"], nil
}

func (k taskType) testCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             k.checkDestroyed(t),
		Steps:                    steps,
	}
}

func emulatorTest(t *testing.T, k taskType, testCase func(*testing.T, taskType) tfresource.TestCase) {
	t.Helper()
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testCase(t, k))
}

func TestAccApplicationScheduledTask_basic(t *testing.T) {
	tfresource.Test(t, testScheduledTaskBasic(t, applicationTaskType))
}
func TestAccApplicationScheduledTask_update(t *testing.T) {
	tfresource.Test(t, testScheduledTaskUpdate(t, applicationTaskType))
}
func TestAccApplicationScheduledTask_replace(t *testing.T) {
	tfresource.Test(t, testScheduledTaskReplace(t, applicationTaskType))
}
func TestAccApplicationScheduledTask_import(t *testing.T) {
	tfresource.Test(t, testScheduledTaskImport(t, applicationTaskType))
}
func TestAccApplicationScheduledTask_disappears(t *testing.T) {
	tfresource.Test(t, testScheduledTaskDisappears(t, applicationTaskType))
}
func TestAccApplicationScheduledTask_validation(t *testing.T) {
	tfresource.Test(t, testScheduledTaskValidation(t, applicationTaskType))
}
func TestAccServiceScheduledTask_basic(t *testing.T) {
	tfresource.Test(t, testScheduledTaskBasic(t, serviceTaskType))
}
func TestAccServiceScheduledTask_update(t *testing.T) {
	tfresource.Test(t, testScheduledTaskUpdate(t, serviceTaskType))
}
func TestAccServiceScheduledTask_replace(t *testing.T) {
	tfresource.Test(t, testScheduledTaskReplace(t, serviceTaskType))
}
func TestAccServiceScheduledTask_import(t *testing.T) {
	tfresource.Test(t, testScheduledTaskImport(t, serviceTaskType))
}
func TestAccServiceScheduledTask_disappears(t *testing.T) {
	tfresource.Test(t, testScheduledTaskDisappears(t, serviceTaskType))
}
func TestAccServiceScheduledTask_validation(t *testing.T) {
	tfresource.Test(t, testScheduledTaskValidation(t, serviceTaskType))
}

func TestApplicationScheduledTask_basic(t *testing.T) {
	emulatorTest(t, applicationTaskType, testScheduledTaskBasic)
}
func TestApplicationScheduledTask_update(t *testing.T) {
	emulatorTest(t, applicationTaskType, testScheduledTaskUpdate)
}
func TestApplicationScheduledTask_replace(t *testing.T) {
	emulatorTest(t, applicationTaskType, testScheduledTaskReplace)
}
func TestApplicationScheduledTask_import(t *testing.T) {
	emulatorTest(t, applicationTaskType, testScheduledTaskImport)
}
func TestApplicationScheduledTask_disappears(t *testing.T) {
	emulatorTest(t, applicationTaskType, testScheduledTaskDisappears)
}
func TestApplicationScheduledTask_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testScheduledTaskValidation(t, applicationTaskType))
}
func TestServiceScheduledTask_basic(t *testing.T) {
	emulatorTest(t, serviceTaskType, testScheduledTaskBasic)
}
func TestServiceScheduledTask_update(t *testing.T) {
	emulatorTest(t, serviceTaskType, testScheduledTaskUpdate)
}
func TestServiceScheduledTask_replace(t *testing.T) {
	emulatorTest(t, serviceTaskType, testScheduledTaskReplace)
}
func TestServiceScheduledTask_import(t *testing.T) {
	emulatorTest(t, serviceTaskType, testScheduledTaskImport)
}
func TestServiceScheduledTask_disappears(t *testing.T) {
	emulatorTest(t, serviceTaskType, testScheduledTaskDisappears)
}
func TestServiceScheduledTask_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testScheduledTaskValidation(t, serviceTaskType))
}

// TestScheduledTask_replace: only a new parent replaces the task; every field can be updated.
func TestScheduledTask_replace(t *testing.T) {
	for _, k := range []taskType{applicationTaskType, serviceTaskType} {
		t.Run(k.name, func(t *testing.T) {
			acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, k.newRes()), k.parentAttr)
		})
	}
}

// testScheduledTaskBasic: create with the defaults of Coolify, read back, no changes on the second plan.
func testScheduledTaskBasic(t *testing.T, k taskType) tfresource.TestCase {
	return k.testCase(t, tfresource.TestStep{
		Config: k.config(tfacctest.RandomWithPrefix("tfacc"), body("Backup", "echo hello", "daily", containerLine(k.containers[0]))),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), plancheck.ResourceActionCreate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("uuid"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("name"), knownvalue.StringExact("Backup")),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("command"), knownvalue.StringExact("echo hello")),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("frequency"), knownvalue.StringExact("daily")),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("timeout"), knownvalue.Int64Exact(300)),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("use_shell"), knownvalue.Bool(true)),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("enabled"), knownvalue.Bool(false)),
		},
		Check: testCheckScheduledTaskMatchesAPI(t, k),
	})
}

// testScheduledTaskUpdate: every field changes in place (same uuid); a removed container is cleared.
func testScheduledTaskUpdate(t *testing.T, k taskType) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(config string, action plancheck.ResourceActionType, checks ...statecheck.StateCheck) tfresource.TestStep {
		return tfresource.TestStep{
			Config: config,
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: append(checks, sameUUID.AddStateValue(k.addr(), tfjsonpath.New("uuid"))),
			Check:             testCheckScheduledTaskMatchesAPI(t, k),
		}
	}
	container := func(c string) knownvalue.Check {
		if c == "" {
			return knownvalue.Null()
		}
		return knownvalue.StringExact(c)
	}
	// use_shell = false needs Coolify v4.7 (TestScheduledTask_olderCoolify).
	useShellStep := step(k.config(prefix, body("Cleanup", "rm -rf /tmp/cache", "*/5 * * * *",
		containerLine(k.containers[1])+"  timeout   = 60\n  use_shell = false\n")), plancheck.ResourceActionUpdate,
		statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("use_shell"), knownvalue.Bool(false)))
	useShellStep.SkipFunc = func() (bool, error) {
		v, err := acctest.Client(t).Version(t.Context())
		return err == nil && client.VersionOlder(v, "4.7.0"), err
	}
	return k.testCase(t,
		step(k.config(prefix, body("Backup", "echo one", "daily", containerLine(k.containers[0]))), plancheck.ResourceActionCreate),
		step(k.config(prefix, body("Cleanup", "rm -rf /tmp/cache", "*/5 * * * *",
			containerLine(k.containers[1])+"  timeout   = 60\n")), plancheck.ResourceActionUpdate,
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("name"), knownvalue.StringExact("Cleanup")),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("command"), knownvalue.StringExact("rm -rf /tmp/cache")),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("frequency"), knownvalue.StringExact("*/5 * * * *")),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("container"), container(k.containers[1])),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("timeout"), knownvalue.Int64Exact(60)),
		),
		useShellStep,
		// Removed attributes go back to Coolify's defaults.
		step(k.config(prefix, body("Cleanup", "rm -rf /tmp/cache", "@hourly", "")), plancheck.ResourceActionUpdate,
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("container"), knownvalue.Null()),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("timeout"), knownvalue.Int64Exact(300)),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("use_shell"), knownvalue.Bool(true)),
		),
	)
}

// testScheduledTaskReplace: a task cannot move to another parent, so a new parent creates a new task.
func testScheduledTaskReplace(t *testing.T, k taskType) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	task := body("Backup", "echo hello", "daily", "")
	return k.testCase(t,
		tfresource.TestStep{Config: k.configIn(prefix, "other", task)},
		tfresource.TestStep{
			Config: k.configIn(prefix, "test", task) + k.other,
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), plancheck.ResourceActionDestroyBeforeCreate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: testCheckScheduledTaskMatchesAPI(t, k),
		},
	)
}

// testScheduledTaskImport: import by "<parent_uuid>/<task_uuid>" gives the same state, except the
// command, which Coolify returns only to tokens with read:sensitive.
func testScheduledTaskImport(t *testing.T, k taskType) tfresource.TestCase {
	return k.testCase(t,
		tfresource.TestStep{Config: k.config(tfacctest.RandomWithPrefix("tfacc"),
			body("Backup", "echo hello", "0 3 * * *", containerLine(k.containers[0])+"  timeout   = 120\n"))},
		tfresource.TestStep{
			ResourceName:                         k.addr(),
			ImportState:                          true,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "uuid",
			ImportStateVerifyIgnore:              []string{"command"},
			ImportStateIdFunc:                    k.importID,
		},
	)
}

// testScheduledTaskDisappears: when the task is deleted outside Terraform, the next plan wants to
// create it again instead of failing.
func testScheduledTaskDisappears(t *testing.T, k taskType) tfresource.TestCase {
	return k.testCase(t, tfresource.TestStep{
		Config: k.config(tfacctest.RandomWithPrefix("tfacc"), body("Backup", "echo hello", "daily", "")),
		Check: func(s *terraform.State) error {
			uuid := s.RootModule().Resources[k.addr()].Primary.Attributes["uuid"]
			return acctest.Client(t).DeleteScheduledTask(t.Context(), k.parentPath(s), uuid)
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), plancheck.ResourceActionCreate)},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testScheduledTaskValidation: plan-time validation copies Coolify's rules; an enabled task without
// the deploy permission reaches the user with Coolify's message.
func testScheduledTaskValidation(t *testing.T, k taskType) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	invalid := func(b string, message *regexp.Regexp) tfresource.TestStep {
		return tfresource.TestStep{Config: k.config(prefix, b), ExpectError: message}
	}
	return k.testCase(t,
		invalid(body("Backup", "echo hello", "every_day", ""), regexp.MustCompile(`Invalid frequency`)),
		invalid(body("Backup", "echo hello", "0 0 31 2 *", ""), regexp.MustCompile(`Invalid frequency`)),
		invalid(body("Backup", "echo hello", "daily", "  timeout   = 36001\n"), acctest.ErrorText("value must be between 1 and 36000")),
		invalid(body("<b>Backup</b>", "echo hello", "daily", ""), acctest.ErrorText("must not contain <")),
		invalid(body("Backup", "", "daily", ""), acctest.ErrorText("must be 1 to 255 characters")),
		invalid(body("Backup", "echo hello\n", "daily", ""), acctest.ErrorText("must not start or end with whitespace")),
		tfresource.TestStep{
			// Without enabled = false the task is enabled: the CI token has no deploy permission.
			SkipFunc: acctest.WithDeploy,
			Config: k.config(prefix, `  name      = "Backup"
  command   = "echo hello"
  frequency = "daily"
`),
			ExpectError: acctest.ErrorText("HTTP 403: Missing required permissions: deploy. An enabled scheduled task runs commands in the resource containers"),
		},
	)
}

// findTask returns the task at addr from the list of its parent.
func (k taskType) findTask(t *testing.T, s *terraform.State) (*client.ScheduledTask, error) {
	uuid := s.RootModule().Resources[k.addr()].Primary.Attributes["uuid"]
	tasks, err := acctest.Client(t).ListScheduledTasks(t.Context(), k.parentPath(s))
	if err != nil {
		return nil, err
	}
	for i := range tasks {
		if tasks[i].UUID == uuid {
			return &tasks[i], nil
		}
	}
	return nil, fmt.Errorf("task %s not in the list of %s", uuid, k.parentPath(s))
}

// testCheckScheduledTaskMatchesAPI compares the state with the list from the API (the command only
// when the token may read it).
func testCheckScheduledTaskMatchesAPI(t *testing.T, k taskType) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		task, err := k.findTask(t, s)
		if err != nil {
			return err
		}
		attrs := s.RootModule().Resources[k.addr()].Primary.Attributes
		want := map[string]string{"name": task.Name, "frequency": task.Frequency, "timeout": strconv.FormatInt(task.Timeout, 10),
			"use_shell": "true", "enabled": strconv.FormatBool(task.Enabled), "container": ""} // no use_shell before v4.7: a shell
		if task.UseShell != nil {
			want["use_shell"] = strconv.FormatBool(*task.UseShell)
		}
		if task.Container != nil {
			want["container"] = *task.Container
		}
		if task.Command != nil {
			want["command"] = *task.Command
		}
		for attr, value := range want {
			if attrs[attr] != value {
				return fmt.Errorf("state %s = %q, API %q", attr, attrs[attr], value)
			}
		}
		return nil
	}
}

// checkDestroyed: after destroy the parent is gone (404) or has no task of the test.
func (k taskType) checkDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_"+k.name {
				continue
			}
			tasks, err := acctest.Client(t).ListScheduledTasks(t.Context(), fmt.Sprintf(k.path, url.PathEscape(rs.Primary.Attributes[k.parentAttr])))
			if client.IsNotFound(err) {
				continue
			}
			if err != nil {
				return err
			}
			for _, task := range tasks {
				if task.UUID == rs.Primary.Attributes["uuid"] {
					return fmt.Errorf("scheduled task %s still exists", task.UUID)
				}
			}
		}
		return nil
	}
}
