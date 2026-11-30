package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The environment tests follow the project tests: TestAccProjectEnvironment_<case> runs against
// a real Coolify, TestProjectEnvironment_<case> against the Coolify emulator. Each test config
// also creates the project.

const projectEnvironmentAddr = "coolify_project_environment.test"

func TestAccProjectEnvironment_basic(t *testing.T) {
	tfresource.Test(t, testProjectEnvironmentBasic(t))
}
func TestAccProjectEnvironment_update(t *testing.T) {
	tfresource.Test(t, testProjectEnvironmentUpdate(t))
}
func TestAccProjectEnvironment_replace(t *testing.T) {
	tfresource.Test(t, testProjectEnvironmentReplace(t))
}
func TestAccProjectEnvironment_import(t *testing.T) {
	tfresource.Test(t, testProjectEnvironmentImport(t))
}
func TestAccProjectEnvironment_disappears(t *testing.T) {
	tfresource.Test(t, testProjectEnvironmentDisappears(t))
}
func TestAccProjectEnvironment_validation(t *testing.T) {
	tfresource.Test(t, testProjectEnvironmentValidation(t))
}

func TestProjectEnvironment_basic(t *testing.T) {
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, testProjectEnvironmentBasic(t))
}

func TestProjectEnvironment_update(t *testing.T) {
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, testProjectEnvironmentUpdate(t))
}

func TestProjectEnvironment_replace(t *testing.T) {
	checkRequiresReplace(t, resourceSchema(t, NewProjectEnvironmentResource()), "project_uuid")
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, testProjectEnvironmentReplace(t))
}

func TestProjectEnvironment_import(t *testing.T) {
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, testProjectEnvironmentImport(t))
}

func TestProjectEnvironment_disappears(t *testing.T) {
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, testProjectEnvironmentDisappears(t))
}

func TestProjectEnvironment_validation(t *testing.T) {
	newCoolifyEmulator(t).expectRejections = true
	tfresource.UnitTest(t, testProjectEnvironmentValidation(t))
}

// TestProjectEnvironment_readBackFails: an environment whose read-back fails after create stays
// in the state (tainted) and is replaced on the next apply.
func TestProjectEnvironment_readBackFails(t *testing.T) {
	emulator := newCoolifyEmulator(t)
	emulator.expectRejections = true
	project := acctest.RandomWithPrefix("tfacc")
	config := testProjectEnvironmentConfig(project, acctest.RandomWithPrefix("tfacc"), "with description")
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			// The project first, so that the failing read-back is the one of the environment.
			{Config: testProjectConfig(project, "")},
			{
				PreConfig: func() {
					emulator.mu.Lock()
					defer emulator.mu.Unlock()
					emulator.failReadAfterCreate = true
					emulator.justCreated = ""
				},
				Config:      config,
				ExpectError: regexp.MustCompile(`Error reading environment after create`),
			},
			{
				Config: config,
				Check: func(*terraform.State) error {
					emulator.mu.Lock()
					defer emulator.mu.Unlock()
					var extra int
					for _, e := range emulator.environments {
						if e.Name != "production" {
							extra++
						}
					}
					if extra != 1 {
						return fmt.Errorf("Coolify has %d environments besides production, want 1 (the tainted one replaced)", extra)
					}
					return nil
				},
			},
		},
	})
}

func TestProjectEnvironment_schema(t *testing.T) {
	for name, attr := range resourceSchema(t, NewProjectEnvironmentResource()).Attributes {
		if attr.IsSensitive() {
			t.Errorf("attribute %s is Sensitive; an environment has no secrets", name)
		}
	}
}

// testProjectEnvironmentBasic: create with a description, read back, no changes on the second
// plan; then without the description; delete.
func testProjectEnvironmentBasic(t *testing.T) tfresource.TestCase {
	project, name := acctest.RandomWithPrefix("tfacc"), acctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckProjectEnvironmentDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testProjectEnvironmentConfig(project, name, "Created by Terraform tests"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(projectEnvironmentAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(projectEnvironmentAddr, tfjsonpath.New("uuid"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(projectEnvironmentAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(projectEnvironmentAddr, tfjsonpath.New("description"), knownvalue.StringExact("Created by Terraform tests")),
					statecheck.CompareValuePairs(projectEnvironmentAddr, tfjsonpath.New("project_uuid"), "coolify_project.test", tfjsonpath.New("uuid"), compare.ValuesSame()),
				},
				Check: testCheckProjectEnvironmentMatchesAPI(t),
			},
			{
				Config: testProjectEnvironmentConfig(project, name, ""),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(projectEnvironmentAddr, tfjsonpath.New("description"), knownvalue.Null()),
				},
				Check: testCheckProjectEnvironmentMatchesAPI(t),
			},
		},
	}
}

// testProjectEnvironmentUpdate: name and description change in place (same uuid).
func testProjectEnvironmentUpdate(t *testing.T) tfresource.TestCase {
	project, name := acctest.RandomWithPrefix("tfacc"), acctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(name, description string, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testProjectEnvironmentConfig(project, name, description),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(projectEnvironmentAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(projectEnvironmentAddr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(projectEnvironmentAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
			},
			Check: testCheckProjectEnvironmentMatchesAPI(t),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckProjectEnvironmentDestroyed(t),
		Steps: []tfresource.TestStep{
			step(name, "", plancheck.ResourceActionCreate),
			step(name+"-renamed", "second", plancheck.ResourceActionUpdate),
			step(name+"-renamed", "", plancheck.ResourceActionUpdate), // clear the description
			step(name, "third", plancheck.ResourceActionUpdate),
		},
	}
}

// testProjectEnvironmentReplace: moving the environment to another project creates a new one.
func testProjectEnvironmentReplace(t *testing.T) tfresource.TestCase {
	first, second, name := acctest.RandomWithPrefix("tfacc"), acctest.RandomWithPrefix("tfacc"), acctest.RandomWithPrefix("tfacc")
	config := func(projectAddr string) string {
		return fmt.Sprintf(`
resource "coolify_project" "first" {
  name = %q
}

resource "coolify_project" "second" {
  name = %q
}

resource "coolify_project_environment" "test" {
  project_uuid = %s.uuid
  name         = %q
}
`, first, second, projectAddr, name)
	}
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckProjectEnvironmentDestroyed(t),
		Steps: []tfresource.TestStep{
			{Config: config("coolify_project.first")},
			{
				Config: config("coolify_project.second"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(projectEnvironmentAddr, plancheck.ResourceActionDestroyBeforeCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(projectEnvironmentAddr, tfjsonpath.New("project_uuid"), "coolify_project.second", tfjsonpath.New("uuid"), compare.ValuesSame()),
				},
				Check: testCheckProjectEnvironmentMatchesAPI(t),
			},
		},
	}
}

// testProjectEnvironmentImport: import by "<project_uuid>/<uuid>" gives the same state as the
// create; a wrong ID gives a clear error.
func testProjectEnvironmentImport(t *testing.T) tfresource.TestCase {
	project, name := acctest.RandomWithPrefix("tfacc"), acctest.RandomWithPrefix("tfacc")
	importStep := tfresource.TestStep{
		ResourceName:                         projectEnvironmentAddr,
		ImportState:                          true,
		ImportStateVerify:                    true,
		ImportStateVerifyIdentifierAttribute: "uuid",
		ImportStateIdFunc:                    projectEnvironmentImportID,
	}
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckProjectEnvironmentDestroyed(t),
		Steps: []tfresource.TestStep{
			{Config: testProjectEnvironmentConfig(project, name, "Imported by Terraform tests")},
			importStep,
			{
				ResourceName:  projectEnvironmentAddr,
				ImportState:   true,
				ImportStateId: "only-one-uuid",
				ExpectError:   regexp.MustCompile(`Expected <project_uuid>/<environment_uuid>`),
			},
		},
	}
}

// testProjectEnvironmentDisappears: when the environment is deleted outside Terraform, the next
// plan wants to create it again instead of failing.
func testProjectEnvironmentDisappears(t *testing.T) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckProjectEnvironmentDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testProjectEnvironmentConfig(acctest.RandomWithPrefix("tfacc"), acctest.RandomWithPrefix("tfacc"), ""),
				Check: func(s *terraform.State) error {
					attrs := s.RootModule().Resources[projectEnvironmentAddr].Primary.Attributes
					return testClient(t).DeleteEnvironment(t.Context(), attrs["project_uuid"], attrs["uuid"])
				},
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(projectEnvironmentAddr, plancheck.ResourceActionCreate)},
				},
				ExpectNonEmptyPlan: true,
			},
		},
	}
}

// testProjectEnvironmentValidation: plan-time validation catches names that Coolify would change
// and an empty description; the refusals of Coolify (an existing name, also "production")
// reach the user verbatim.
func testProjectEnvironmentValidation(t *testing.T) tfresource.TestCase {
	project := acctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckProjectEnvironmentDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config:      testProjectEnvironmentConfig(project, "Staging", ""),
				ExpectError: regexp.MustCompile(`must be lower case and must not contain /`),
			},
			{
				Config:      testProjectEnvironmentConfig(project, "team/staging", ""),
				ExpectError: regexp.MustCompile(`must be lower case and must not contain /`),
			},
			{
				Config:      testProjectEnvironmentConfig(project, "staging ", ""),
				ExpectError: regexp.MustCompile(`must not start or end with whitespace`),
			},
			{
				Config: fmt.Sprintf(`
resource "coolify_project" "test" {
  name = %q
}

resource "coolify_project_environment" "test" {
  project_uuid = coolify_project.test.uuid
  name         = "staging"
  description  = ""
}
`, project),
				ExpectError: regexp.MustCompile(`string length must be at least 1`),
			},
			{
				// Every project has a production environment already.
				Config:      testProjectEnvironmentConfig(project, "production", ""),
				ExpectError: regexp.MustCompile(`HTTP 409: Environment\s+with\s+this\s+name\s+already\s+exists\.`),
			},
		},
	}
}

func testProjectEnvironmentConfig(project, name, description string) string {
	config := fmt.Sprintf(`
resource "coolify_project" "test" {
  name = %q
}
`, project)
	if description == "" {
		return config + fmt.Sprintf(`
resource "coolify_project_environment" "test" {
  project_uuid = coolify_project.test.uuid
  name         = %q
}
`, name)
	}
	return config + fmt.Sprintf(`
resource "coolify_project_environment" "test" {
  project_uuid = coolify_project.test.uuid
  name         = %q
  description  = %q
}
`, name, description)
}

func projectEnvironmentImportID(s *terraform.State) (string, error) {
	rs, ok := s.RootModule().Resources[projectEnvironmentAddr]
	if !ok {
		return "", fmt.Errorf("%s not in state", projectEnvironmentAddr)
	}
	return rs.Primary.Attributes["project_uuid"] + "/" + rs.Primary.Attributes["uuid"], nil
}

// testCheckProjectEnvironmentMatchesAPI compares the state with a GET from the API.
func testCheckProjectEnvironmentMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[projectEnvironmentAddr]
		if !ok {
			return fmt.Errorf("%s not in state", projectEnvironmentAddr)
		}
		attrs := rs.Primary.Attributes
		environment, err := testClient(t).GetEnvironment(t.Context(), attrs["project_uuid"], attrs["uuid"])
		if err != nil {
			return err
		}
		apiDescription := ""
		if environment.Description != nil {
			apiDescription = *environment.Description
		}
		if attrs["name"] != environment.Name {
			return fmt.Errorf("state name = %q, API name = %q", attrs["name"], environment.Name)
		}
		if attrs["description"] != apiDescription {
			return fmt.Errorf("state description = %q, API description = %q", attrs["description"], apiDescription)
		}
		return nil
	}
}

// testCheckProjectEnvironmentDestroyed expects a 404 for every environment left in the final state.
func testCheckProjectEnvironmentDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_project_environment" {
				continue
			}
			attrs := rs.Primary.Attributes
			_, err := testClient(t).GetEnvironment(t.Context(), attrs["project_uuid"], attrs["uuid"])
			if err == nil {
				return fmt.Errorf("environment %s still exists after destroy", attrs["uuid"])
			}
			if !client.IsNotFound(err) {
				return fmt.Errorf("checking environment %s after destroy: %w", attrs["uuid"], err)
			}
		}
		return nil
	}
}
