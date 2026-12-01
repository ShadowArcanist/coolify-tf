package env_test

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/env"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The environment variable tests run the same cases for every kind: TestAcc<Kind>Env_<case>
// against a real Coolify, Test<Kind>Env_<case> against the Coolify emulator. Each config creates
// the parent (an application, a database, ...) and the variable.

// envType describes one variable resource for the shared cases.
type envType struct {
	kind    env.Kind
	parent  func(prefix string) string // config of the parent objects
	parents map[string]string          // parent attribute: expression in the config
}

var (
	applicationEnvType = envType{kind: env.KindOf("application_env"),
		parent:  func(p string) string { return acctest.ApplicationConfig(p, acctest.NginxBlock("")) },
		parents: map[string]string{"application_uuid": "coolify_application.test.uuid"}}
	databaseEnvType = envType{kind: env.KindOf("database_env"),
		parent:  func(p string) string { return acctest.DatabaseConfig("coolify_postgresql", p, "") },
		parents: map[string]string{"database_uuid": "coolify_postgresql.test.uuid"}}
	serviceEnvType = envType{kind: env.KindOf("service_env"),
		parent:  func(p string) string { return acctest.ServiceConfig(p, `  type = "it-tools"`) },
		parents: map[string]string{"service_uuid": "coolify_service.test.uuid"}}
	teamEnvType    = envType{kind: env.KindOf("team_env"), parent: func(string) string { return "" }}
	projectEnvType = envType{kind: env.KindOf("project_env"),
		parent:  func(p string) string { return acctest.ProjectConfig(p, "") },
		parents: map[string]string{"project_uuid": "coolify_project.test.uuid"}}
	projectEnvironmentEnvType = envType{kind: env.KindOf("project_environment_env"),
		parent: func(p string) string { return acctest.ProjectEnvironmentConfig(p, p, "") },
		parents: map[string]string{"project_uuid": "coolify_project.test.uuid",
			"environment_uuid": "coolify_project_environment.test.uuid"}}
	serverEnvType = envType{kind: env.KindOf("server_env"),
		parent:  func(string) string { return `data "coolify_server" "localhost" { name = "localhost" }` + "\n" },
		parents: map[string]string{"server_uuid": "data.coolify_server.localhost.uuid"}}
)

func (e envType) addr() string { return "coolify_" + e.kind.Name + ".test" }

// config is the parent and the variable "test" with key and the extra body.
func (e envType) config(prefix, key, body string) string {
	var parents strings.Builder
	for name, expr := range e.parents {
		fmt.Fprintf(&parents, "  %s = %s\n", name, expr)
	}
	return e.parent(prefix) + fmt.Sprintf(`
resource "coolify_%s" "test" {
%s  key = %q
%s
}
`, e.kind.Name, parents.String(), key, body)
}

// itemPath is the API path of the variable in the state.
func (e envType) itemPath(s *terraform.State) string {
	attrs := s.RootModule().Resources[e.addr()].Primary.Attributes
	args := make([]any, len(e.kind.Parents))
	for i, p := range e.kind.Parents {
		args[i] = url.PathEscape(attrs[p.Name])
	}
	id := attrs["uuid"]
	if e.kind.Shared {
		id = attrs["id"]
	}
	return fmt.Sprintf(e.kind.List, args...) + "/" + id
}

func (e envType) importID(s *terraform.State) (string, error) {
	attrs := s.RootModule().Resources[e.addr()].Primary.Attributes
	var parts []string
	for _, p := range e.kind.Parents {
		parts = append(parts, attrs[p.Name])
	}
	if e.kind.Shared {
		return strings.Join(append(parts, attrs["id"]), "/"), nil
	}
	return strings.Join(append(parts, attrs["uuid"]), "/"), nil
}

func (e envType) testCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps:                    steps,
	}
}

// envKey returns a key that no other test uses (the team list is shared by all tests).
func envKey() string { return "TFACC_" + strings.ToUpper(tfacctest.RandString(10)) }

func envEmulatorTest(t *testing.T, e envType, testCase func(*testing.T, envType) tfresource.TestCase) {
	t.Helper()
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testCase(t, e))
}

func TestAccApplicationEnv_basic(t *testing.T) {
	tfresource.Test(t, testEnvBasic(t, applicationEnvType))
}
func TestAccApplicationEnv_update(t *testing.T) {
	tfresource.Test(t, testEnvUpdate(t, applicationEnvType))
}
func TestAccApplicationEnv_writeOnly(t *testing.T) {
	tfresource.Test(t, testEnvWriteOnly(t, applicationEnvType))
}
func TestAccApplicationEnv_replace(t *testing.T) {
	tfresource.Test(t, testEnvReplace(t, applicationEnvType))
}
func TestAccApplicationEnv_import(t *testing.T) {
	tfresource.Test(t, testEnvImport(t, applicationEnvType))
}
func TestAccApplicationEnv_disappears(t *testing.T) {
	tfresource.Test(t, testEnvDisappears(t, applicationEnvType))
}
func TestAccApplicationEnv_validation(t *testing.T) {
	tfresource.Test(t, testEnvValidation(t, applicationEnvType))
}
func TestAccDatabaseEnv_basic(t *testing.T)  { tfresource.Test(t, testEnvBasic(t, databaseEnvType)) }
func TestAccDatabaseEnv_update(t *testing.T) { tfresource.Test(t, testEnvUpdate(t, databaseEnvType)) }
func TestAccDatabaseEnv_writeOnly(t *testing.T) {
	tfresource.Test(t, testEnvWriteOnly(t, databaseEnvType))
}
func TestAccDatabaseEnv_replace(t *testing.T) { tfresource.Test(t, testEnvReplace(t, databaseEnvType)) }
func TestAccDatabaseEnv_import(t *testing.T)  { tfresource.Test(t, testEnvImport(t, databaseEnvType)) }
func TestAccDatabaseEnv_disappears(t *testing.T) {
	tfresource.Test(t, testEnvDisappears(t, databaseEnvType))
}
func TestAccDatabaseEnv_validation(t *testing.T) {
	tfresource.Test(t, testEnvValidation(t, databaseEnvType))
}
func TestAccServiceEnv_basic(t *testing.T)  { tfresource.Test(t, testEnvBasic(t, serviceEnvType)) }
func TestAccServiceEnv_update(t *testing.T) { tfresource.Test(t, testEnvUpdate(t, serviceEnvType)) }
func TestAccServiceEnv_writeOnly(t *testing.T) {
	tfresource.Test(t, testEnvWriteOnly(t, serviceEnvType))
}
func TestAccServiceEnv_replace(t *testing.T) { tfresource.Test(t, testEnvReplace(t, serviceEnvType)) }
func TestAccServiceEnv_import(t *testing.T)  { tfresource.Test(t, testEnvImport(t, serviceEnvType)) }
func TestAccServiceEnv_disappears(t *testing.T) {
	tfresource.Test(t, testEnvDisappears(t, serviceEnvType))
}
func TestAccServiceEnv_validation(t *testing.T) {
	tfresource.Test(t, testEnvValidation(t, serviceEnvType))
}
func TestAccTeamEnv_basic(t *testing.T)      { tfresource.Test(t, testEnvBasic(t, teamEnvType)) }
func TestAccTeamEnv_update(t *testing.T)     { tfresource.Test(t, testEnvUpdate(t, teamEnvType)) }
func TestAccTeamEnv_writeOnly(t *testing.T)  { tfresource.Test(t, testEnvWriteOnly(t, teamEnvType)) }
func TestAccTeamEnv_replace(t *testing.T)    { tfresource.Test(t, testEnvReplace(t, teamEnvType)) }
func TestAccTeamEnv_import(t *testing.T)     { tfresource.Test(t, testEnvImport(t, teamEnvType)) }
func TestAccTeamEnv_disappears(t *testing.T) { tfresource.Test(t, testEnvDisappears(t, teamEnvType)) }
func TestAccTeamEnv_validation(t *testing.T) { tfresource.Test(t, testEnvValidation(t, teamEnvType)) }
func TestAccProjectEnv_basic(t *testing.T)   { tfresource.Test(t, testEnvBasic(t, projectEnvType)) }
func TestAccProjectEnv_update(t *testing.T)  { tfresource.Test(t, testEnvUpdate(t, projectEnvType)) }
func TestAccProjectEnv_writeOnly(t *testing.T) {
	tfresource.Test(t, testEnvWriteOnly(t, projectEnvType))
}
func TestAccProjectEnv_replace(t *testing.T) { tfresource.Test(t, testEnvReplace(t, projectEnvType)) }
func TestAccProjectEnv_import(t *testing.T)  { tfresource.Test(t, testEnvImport(t, projectEnvType)) }
func TestAccProjectEnv_disappears(t *testing.T) {
	tfresource.Test(t, testEnvDisappears(t, projectEnvType))
}
func TestAccProjectEnv_validation(t *testing.T) {
	tfresource.Test(t, testEnvValidation(t, projectEnvType))
}
func TestAccProjectEnvironmentEnv_basic(t *testing.T) {
	tfresource.Test(t, testEnvBasic(t, projectEnvironmentEnvType))
}
func TestAccProjectEnvironmentEnv_update(t *testing.T) {
	tfresource.Test(t, testEnvUpdate(t, projectEnvironmentEnvType))
}
func TestAccProjectEnvironmentEnv_writeOnly(t *testing.T) {
	tfresource.Test(t, testEnvWriteOnly(t, projectEnvironmentEnvType))
}
func TestAccProjectEnvironmentEnv_replace(t *testing.T) {
	tfresource.Test(t, testEnvReplace(t, projectEnvironmentEnvType))
}
func TestAccProjectEnvironmentEnv_import(t *testing.T) {
	tfresource.Test(t, testEnvImport(t, projectEnvironmentEnvType))
}
func TestAccProjectEnvironmentEnv_disappears(t *testing.T) {
	tfresource.Test(t, testEnvDisappears(t, projectEnvironmentEnvType))
}
func TestAccProjectEnvironmentEnv_validation(t *testing.T) {
	tfresource.Test(t, testEnvValidation(t, projectEnvironmentEnvType))
}
func TestAccServerEnv_basic(t *testing.T)     { tfresource.Test(t, testEnvBasic(t, serverEnvType)) }
func TestAccServerEnv_update(t *testing.T)    { tfresource.Test(t, testEnvUpdate(t, serverEnvType)) }
func TestAccServerEnv_writeOnly(t *testing.T) { tfresource.Test(t, testEnvWriteOnly(t, serverEnvType)) }
func TestAccServerEnv_replace(t *testing.T)   { tfresource.Test(t, testEnvReplace(t, serverEnvType)) }
func TestAccServerEnv_import(t *testing.T)    { tfresource.Test(t, testEnvImport(t, serverEnvType)) }
func TestAccServerEnv_disappears(t *testing.T) {
	tfresource.Test(t, testEnvDisappears(t, serverEnvType))
}
func TestAccServerEnv_validation(t *testing.T) {
	tfresource.Test(t, testEnvValidation(t, serverEnvType))
}

var allEnvTypes = map[string]envType{
	"application": applicationEnvType, "database": databaseEnvType, "service": serviceEnvType, "team": teamEnvType,
	"project": projectEnvType, "project_environment": projectEnvironmentEnvType, "server": serverEnvType,
}

func TestApplicationEnv_basic(t *testing.T)  { envEmulatorTest(t, applicationEnvType, testEnvBasic) }
func TestApplicationEnv_update(t *testing.T) { envEmulatorTest(t, applicationEnvType, testEnvUpdate) }
func TestApplicationEnv_writeOnly(t *testing.T) {
	envEmulatorTest(t, applicationEnvType, testEnvWriteOnly)
}
func TestApplicationEnv_replace(t *testing.T) { envEmulatorTest(t, applicationEnvType, testEnvReplace) }
func TestApplicationEnv_import(t *testing.T)  { envEmulatorTest(t, applicationEnvType, testEnvImport) }
func TestApplicationEnv_disappears(t *testing.T) {
	envEmulatorTest(t, applicationEnvType, testEnvDisappears)
}
func TestApplicationEnv_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testEnvValidation(t, applicationEnvType))
}

func TestDatabaseEnv_basic(t *testing.T)      { envEmulatorTest(t, databaseEnvType, testEnvBasic) }
func TestDatabaseEnv_update(t *testing.T)     { envEmulatorTest(t, databaseEnvType, testEnvUpdate) }
func TestDatabaseEnv_writeOnly(t *testing.T)  { envEmulatorTest(t, databaseEnvType, testEnvWriteOnly) }
func TestDatabaseEnv_replace(t *testing.T)    { envEmulatorTest(t, databaseEnvType, testEnvReplace) }
func TestDatabaseEnv_import(t *testing.T)     { envEmulatorTest(t, databaseEnvType, testEnvImport) }
func TestDatabaseEnv_disappears(t *testing.T) { envEmulatorTest(t, databaseEnvType, testEnvDisappears) }
func TestDatabaseEnv_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testEnvValidation(t, databaseEnvType))
}

func TestServiceEnv_basic(t *testing.T)      { envEmulatorTest(t, serviceEnvType, testEnvBasic) }
func TestServiceEnv_update(t *testing.T)     { envEmulatorTest(t, serviceEnvType, testEnvUpdate) }
func TestServiceEnv_writeOnly(t *testing.T)  { envEmulatorTest(t, serviceEnvType, testEnvWriteOnly) }
func TestServiceEnv_replace(t *testing.T)    { envEmulatorTest(t, serviceEnvType, testEnvReplace) }
func TestServiceEnv_import(t *testing.T)     { envEmulatorTest(t, serviceEnvType, testEnvImport) }
func TestServiceEnv_disappears(t *testing.T) { envEmulatorTest(t, serviceEnvType, testEnvDisappears) }
func TestServiceEnv_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testEnvValidation(t, serviceEnvType))
}

func TestTeamEnv_basic(t *testing.T)      { envEmulatorTest(t, teamEnvType, testEnvBasic) }
func TestTeamEnv_update(t *testing.T)     { envEmulatorTest(t, teamEnvType, testEnvUpdate) }
func TestTeamEnv_writeOnly(t *testing.T)  { envEmulatorTest(t, teamEnvType, testEnvWriteOnly) }
func TestTeamEnv_replace(t *testing.T)    { envEmulatorTest(t, teamEnvType, testEnvReplace) }
func TestTeamEnv_import(t *testing.T)     { envEmulatorTest(t, teamEnvType, testEnvImport) }
func TestTeamEnv_disappears(t *testing.T) { envEmulatorTest(t, teamEnvType, testEnvDisappears) }
func TestTeamEnv_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testEnvValidation(t, teamEnvType))
}

func TestProjectEnv_basic(t *testing.T)      { envEmulatorTest(t, projectEnvType, testEnvBasic) }
func TestProjectEnv_update(t *testing.T)     { envEmulatorTest(t, projectEnvType, testEnvUpdate) }
func TestProjectEnv_writeOnly(t *testing.T)  { envEmulatorTest(t, projectEnvType, testEnvWriteOnly) }
func TestProjectEnv_replace(t *testing.T)    { envEmulatorTest(t, projectEnvType, testEnvReplace) }
func TestProjectEnv_import(t *testing.T)     { envEmulatorTest(t, projectEnvType, testEnvImport) }
func TestProjectEnv_disappears(t *testing.T) { envEmulatorTest(t, projectEnvType, testEnvDisappears) }
func TestProjectEnv_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testEnvValidation(t, projectEnvType))
}

func TestProjectEnvironmentEnv_basic(t *testing.T) {
	envEmulatorTest(t, projectEnvironmentEnvType, testEnvBasic)
}
func TestProjectEnvironmentEnv_update(t *testing.T) {
	envEmulatorTest(t, projectEnvironmentEnvType, testEnvUpdate)
}
func TestProjectEnvironmentEnv_writeOnly(t *testing.T) {
	envEmulatorTest(t, projectEnvironmentEnvType, testEnvWriteOnly)
}
func TestProjectEnvironmentEnv_replace(t *testing.T) {
	envEmulatorTest(t, projectEnvironmentEnvType, testEnvReplace)
}
func TestProjectEnvironmentEnv_import(t *testing.T) {
	envEmulatorTest(t, projectEnvironmentEnvType, testEnvImport)
}
func TestProjectEnvironmentEnv_disappears(t *testing.T) {
	envEmulatorTest(t, projectEnvironmentEnvType, testEnvDisappears)
}
func TestProjectEnvironmentEnv_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testEnvValidation(t, projectEnvironmentEnvType))
}

func TestServerEnv_basic(t *testing.T)      { envEmulatorTest(t, serverEnvType, testEnvBasic) }
func TestServerEnv_update(t *testing.T)     { envEmulatorTest(t, serverEnvType, testEnvUpdate) }
func TestServerEnv_writeOnly(t *testing.T)  { envEmulatorTest(t, serverEnvType, testEnvWriteOnly) }
func TestServerEnv_replace(t *testing.T)    { envEmulatorTest(t, serverEnvType, testEnvReplace) }
func TestServerEnv_import(t *testing.T)     { envEmulatorTest(t, serverEnvType, testEnvImport) }
func TestServerEnv_disappears(t *testing.T) { envEmulatorTest(t, serverEnvType, testEnvDisappears) }
func TestServerEnv_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testEnvValidation(t, serverEnvType))
}

func TestEnv_replace(t *testing.T) {
	for kindName, e := range allEnvTypes {
		want := []string{"is_shown_once"}
		for _, p := range e.kind.Parents {
			want = append(want, p.Name)
		}
		if !e.kind.Shared {
			want = append(want, "key")
		}
		if e.kind.App {
			want = append(want, "is_preview")
		}
		t.Run(kindName, func(t *testing.T) {
			acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, env.NewResource(e.kind.Name)()), want...)
		})
	}
}

func TestEnv_schema(t *testing.T) {
	for kindName, e := range allEnvTypes {
		for name, attr := range acctest.ResourceSchema(t, env.NewResource(e.kind.Name)()).Attributes {
			if got, want := attr.IsSensitive(), name == "value" || name == "value_wo"; got != want {
				t.Errorf("%s: attribute %s: Sensitive = %t, want %t", kindName, name, got, want)
			}
			if got, want := attr.IsWriteOnly(), name == "value_wo"; got != want {
				t.Errorf("%s: attribute %s: WriteOnly = %t, want %t", kindName, name, got, want)
			}
		}
	}
}

// testEnvBasic: create with a value and a comment, read back, no changes on the second plan.
func testEnvBasic(t *testing.T, e envType) tfresource.TestCase {
	key := envKey()
	return e.testCase(t, tfresource.TestStep{
		Config: e.config(tfacctest.RandomWithPrefix("tfacc"), key, "  value   = \"one\"\n  comment = \"Created by Terraform tests\""),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(e.addr(), plancheck.ResourceActionCreate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(e.addr(), tfjsonpath.New("key"), knownvalue.StringExact(key)),
			statecheck.ExpectKnownValue(e.addr(), tfjsonpath.New("value"), knownvalue.StringExact("one")),
			statecheck.ExpectKnownValue(e.addr(), tfjsonpath.New("comment"), knownvalue.StringExact("Created by Terraform tests")),
			statecheck.ExpectKnownValue(e.addr(), tfjsonpath.New("is_literal"), knownvalue.Bool(false)),
			statecheck.ExpectKnownValue(e.addr(), tfjsonpath.New("is_shown_once"), knownvalue.Bool(false)),
		},
		Check: testCheckEnvMatchesAPI(t, e),
	})
}

// testEnvUpdate: value, flags and comment change in place (same id); a shared variable can also be
// renamed in place.
func testEnvUpdate(t *testing.T, e envType) tfresource.TestCase {
	prefix, key := tfacctest.RandomWithPrefix("tfacc"), envKey()
	idAttr := "uuid"
	if e.kind.Shared {
		idAttr = "id"
	}
	sameID := statecheck.CompareValue(compare.ValuesSame())
	step := func(key, body string, action plancheck.ResourceActionType, checks ...statecheck.StateCheck) tfresource.TestStep {
		return tfresource.TestStep{
			Config: e.config(prefix, key, body),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(e.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: append(checks, sameID.AddStateValue(e.addr(), tfjsonpath.New(idAttr))),
			Check:             testCheckEnvMatchesAPI(t, e),
		}
	}
	steps := []tfresource.TestStep{
		step(key, "  value = \"one\"\n  comment = \"first\"", plancheck.ResourceActionCreate),
		step(key, "  value = \"two\"\n  is_literal = true\n  is_multiline = true", plancheck.ResourceActionUpdate,
			statecheck.ExpectKnownValue(e.addr(), tfjsonpath.New("value"), knownvalue.StringExact("two")),
			statecheck.ExpectKnownValue(e.addr(), tfjsonpath.New("is_literal"), knownvalue.Bool(true)),
			statecheck.ExpectKnownValue(e.addr(), tfjsonpath.New("comment"), knownvalue.Null()),
		),
	}
	if e.kind.Shared {
		steps = append(steps, step(key+"_RENAMED", "  value = \"two\"", plancheck.ResourceActionUpdate,
			statecheck.ExpectKnownValue(e.addr(), tfjsonpath.New("key"), knownvalue.StringExact(key+"_RENAMED"))))
	}
	return e.testCase(t, steps...)
}

// testEnvWriteOnly: the write-only value never reaches the state; a new version sends it.
func testEnvWriteOnly(t *testing.T, e envType) tfresource.TestCase {
	prefix, key := tfacctest.RandomWithPrefix("tfacc"), envKey()
	body := func(value string, version int) string {
		return fmt.Sprintf("  value_wo = %q\n  value_wo_version = %d", value, version)
	}
	return e.testCase(t,
		tfresource.TestStep{Config: e.config(prefix, key, body("one", 1)), ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(e.addr(), tfjsonpath.New("value"), knownvalue.Null()),
			statecheck.ExpectKnownValue(e.addr(), tfjsonpath.New("value_wo"), knownvalue.Null()),
		}},
		tfresource.TestStep{Config: e.config(prefix, key, body("two", 1)), PlanOnly: true},
		tfresource.TestStep{
			Config: e.config(prefix, key, body("two", 2)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(e.addr(), plancheck.ResourceActionUpdate)},
			},
		},
	)
}

// testEnvReplace: locking the value creates a new variable (Coolify cannot unlock it); for
// resource variables a new key does too (Coolify finds them by key).
func testEnvReplace(t *testing.T, e envType) tfresource.TestCase {
	prefix, key := tfacctest.RandomWithPrefix("tfacc"), envKey()
	replace := tfresource.ConfigPlanChecks{
		PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(e.addr(), plancheck.ResourceActionDestroyBeforeCreate)},
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}
	steps := []tfresource.TestStep{
		{Config: e.config(prefix, key, `  value = "one"`)},
		{Config: e.config(prefix, key, "  value = \"one\"\n  is_shown_once = true"), ConfigPlanChecks: replace},
	}
	if !e.kind.Shared {
		steps = append(steps, tfresource.TestStep{Config: e.config(prefix, key+"_NEW", "  value = \"one\"\n  is_shown_once = true"), ConfigPlanChecks: replace})
	}
	return e.testCase(t, steps...)
}

// testEnvImport: import by parents and id gives the same state, except the value, which Coolify
// does not return.
func testEnvImport(t *testing.T, e envType) tfresource.TestCase {
	idAttr := "uuid"
	if e.kind.Shared {
		idAttr = "id"
	}
	return e.testCase(t,
		tfresource.TestStep{Config: e.config(tfacctest.RandomWithPrefix("tfacc"), envKey(), "  value = \"one\"\n  comment = \"Imported by Terraform tests\"")},
		tfresource.TestStep{
			ResourceName:                         e.addr(),
			ImportState:                          true,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: idAttr,
			ImportStateVerifyIgnore:              []string{"value"},
			ImportStateIdFunc:                    e.importID,
		},
	)
}

// testEnvDisappears: when the variable is deleted outside Terraform, the next plan wants to create
// it again instead of failing.
func testEnvDisappears(t *testing.T, e envType) tfresource.TestCase {
	return e.testCase(t, tfresource.TestStep{
		Config: e.config(tfacctest.RandomWithPrefix("tfacc"), envKey(), `  value = "one"`),
		Check: func(s *terraform.State) error {
			return acctest.Client(t).DeleteEnv(t.Context(), e.itemPath(s))
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(e.addr(), plancheck.ResourceActionCreate)},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testEnvValidation: plan-time validation catches bad keys and two values; a key that exists
// reaches the user verbatim.
func testEnvValidation(t *testing.T, e envType) tfresource.TestCase {
	prefix, key := tfacctest.RandomWithPrefix("tfacc"), envKey()
	var parents strings.Builder
	for name, expr := range e.parents {
		fmt.Fprintf(&parents, "  %s = %s\n", name, expr)
	}
	var noValue []tfresource.TestStep
	if e.kind.Shared {
		noValue = append(noValue, tfresource.TestStep{Config: e.config(prefix, key, ""), ExpectError: regexp.MustCompile(`Exactly one of these attributes must be configured`)})
	}
	return e.testCase(t, append(noValue,
		tfresource.TestStep{Config: e.config(prefix, "1BAD", `  value = "one"`), ExpectError: regexp.MustCompile(`must contain only letters, numbers, _ and \.`)},
		// Coolify trims the comment, so the state would not match the configuration.
		tfresource.TestStep{Config: e.config(prefix, key, "  value = \"one\"\n  comment = \"note \""), ExpectError: regexp.MustCompile(`must not start or end with whitespace`)},
		tfresource.TestStep{
			Config:      e.config(prefix, key, "  value = \"one\"\n  value_wo = \"two\"\n  value_wo_version = 1"),
			ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
		},
		tfresource.TestStep{
			// Two resources with one key: Coolify stores the first and refuses the second.
			Config: e.config(prefix, key, `  value = "one"`) + fmt.Sprintf(`
resource "coolify_%s" "same" {
%s  key        = %q
  value      = "two"
  depends_on = [coolify_%s.test]
}
`, e.kind.Name, parents.String(), key, e.kind.Name),
			ExpectError: acctest.ErrorText("HTTP 409: Environment variable already exists. Use PATCH request to update it."),
		},
		tfresource.TestStep{Config: e.config(prefix, key, `  value = "one"`)}, // the destroy at the end runs with this config
	)...)
}

// testCheckEnvMatchesAPI compares the state with the list from the API.
func testCheckEnvMatchesAPI(t *testing.T, e envType) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[e.addr()].Primary.Attributes
		path := e.itemPath(s)
		envs, err := acctest.Client(t).ListEnvs(t.Context(), path[:strings.LastIndex(path, "/")])
		if err != nil {
			return err
		}
		for _, env := range envs {
			if fmt.Sprint(env.ID) == attrs["id"] || (env.UUID != "" && env.UUID == attrs["uuid"]) {
				want := map[string]string{"key": env.Key, "is_literal": fmt.Sprint(env.IsLiteral), "is_multiline": fmt.Sprint(env.IsMultiline),
					"is_shown_once": fmt.Sprint(env.IsShownOnce)}
				for attr, value := range want {
					if attrs[attr] != value {
						return fmt.Errorf("state %s = %q, API %q", attr, attrs[attr], value)
					}
				}
				return nil
			}
		}
		return fmt.Errorf("variable %s not in the list of %s", attrs["key"], path)
	}
}
