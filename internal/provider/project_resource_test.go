package provider

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Every resource test case is a function that returns a TestCase. It runs twice:
//   - TestAccProject_<case>: against a real Coolify (TF_ACC=1, COOLIFY_ENDPOINT, COOLIFY_TOKEN).
//   - TestProject_<case>: against the Coolify emulator, in memory (coolify_emulator_test.go), always.

const projectAddr = "coolify_project.test"

// testAccProtoV6ProviderFactories starts the provider in-process for every
// Terraform command a test runs.
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"coolify": providerserver.NewProtocol6WithError(New("test")()),
}

// testAccPreCheck fails early when no Coolify API is configured.
func testAccPreCheck(t *testing.T) {
	t.Helper()
	for _, env := range []string{EnvEndpoint, EnvToken} {
		if strings.TrimSpace(os.Getenv(env)) == "" {
			t.Fatalf("%s must be set for acceptance tests", env)
		}
	}
}

func TestAccProject_basic(t *testing.T)      { tfresource.Test(t, testProjectBasic(t)) }
func TestAccProject_update(t *testing.T)     { tfresource.Test(t, testProjectUpdate(t)) }
func TestAccProject_import(t *testing.T)     { tfresource.Test(t, testProjectImport(t)) }
func TestAccProject_disappears(t *testing.T) { tfresource.Test(t, testProjectDisappears(t)) }

func TestProject_basic(t *testing.T) {
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, testProjectBasic(t))
}

func TestProject_update(t *testing.T) {
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, testProjectUpdate(t))
}

func TestProject_import(t *testing.T) {
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, testProjectImport(t))
}

func TestProject_disappears(t *testing.T) {
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, testProjectDisappears(t))
}

// TestProject_validation checks that plan-time validation catches what Coolify's nameRules() and
// descriptionRules() refuse: an empty description, whitespace around values, a short name.
func TestProject_validation(t *testing.T) {
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckProjectDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: `
resource "coolify_project" "test" {
  name        = "tfacc-valid"
  description = ""
}
`,
				ExpectError: regexp.MustCompile(`must be 1 to 255 characters`),
			},
			{
				// Coolify trims strings, so the state would not match the configuration.
				Config:      testProjectConfig("tfacc-valid ", ""),
				ExpectError: regexp.MustCompile(`must not start or end with whitespace`),
			},
			{
				Config:      testProjectConfig("tfacc-valid", "\tindented"),
				ExpectError: regexp.MustCompile(`must not start or end with whitespace`),
			},
			{
				Config:      testProjectConfig("ab", ""),
				ExpectError: regexp.MustCompile(`must be 3 to 255 characters`),
			},
			{
				Config:      testProjectConfig("tfacc;valid", ""),
				ExpectError: regexp.MustCompile(`may only contain letters, numbers, spaces`),
			},
			{
				Config:      testProjectConfig("tfacc-valid", "50% off"),
				ExpectError: regexp.MustCompile(`may only contain letters, numbers, spaces`),
			},
			{Config: testProjectConfig(acctest.RandomWithPrefix("tfacc"), "Ünïcode names and descriptions are fine")},
		},
	})
}

// TestProject_readBackFails checks that a project whose read-back fails after create
// stays in the state (tainted) and is replaced on the next apply, so no project is
// left in Coolify that Terraform does not know.
func TestProject_readBackFails(t *testing.T) {
	emulator := newCoolifyEmulator(t)
	emulator.expectRejections = true
	emulator.failReadAfterCreate = true
	config := testProjectConfig(acctest.RandomWithPrefix("tfacc"), "")
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`Error reading project after create`),
			},
			{
				Config: config,
				Check: func(*terraform.State) error {
					emulator.mu.Lock()
					defer emulator.mu.Unlock()
					if n := len(emulator.projects); n != 1 {
						return fmt.Errorf("Coolify has %d projects, want 1 (the tainted one replaced)", n)
					}
					return nil
				},
			},
		},
	})
}

// TestProject_replace: every change to a project is an update in place.
func TestProject_replace(t *testing.T) {
	checkRequiresReplace(t, resourceSchema(t, NewProjectResource()))
}

func TestProject_schema(t *testing.T) {
	// A project has no secret values; this fails if one is added without Sensitive.
	for name, attr := range resourceSchema(t, NewProjectResource()).Attributes {
		if attr.IsSensitive() {
			t.Errorf("attribute %s is Sensitive; update the sensitive contract check", name)
		}
	}
}

// testProjectBasic: create, read back, no changes on second plan, delete.
func testProjectBasic(t *testing.T) tfresource.TestCase {
	name := acctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckProjectDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testProjectConfig(name, "Created by Terraform tests"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(projectAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(projectAddr, tfjsonpath.New("uuid"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(projectAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(projectAddr, tfjsonpath.New("description"), knownvalue.StringExact("Created by Terraform tests")),
				},
				Check: testCheckProjectMatchesAPI(t),
			},
			{
				// Without a description.
				Config: testProjectConfig(name, ""),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(projectAddr, tfjsonpath.New("description"), knownvalue.Null()),
				},
				Check: testCheckProjectMatchesAPI(t),
			},
		},
	}
}

// testProjectUpdate: changing name and description updates in place (same uuid).
func testProjectUpdate(t *testing.T) tfresource.TestCase {
	name := acctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	updateStep := func(name, description string) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testProjectConfig(name, description),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(projectAddr, plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(projectAddr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(projectAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
			},
			Check: testCheckProjectMatchesAPI(t),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckProjectDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testProjectConfig(name, "first"),
				ConfigStateChecks: []statecheck.StateCheck{
					sameUUID.AddStateValue(projectAddr, tfjsonpath.New("uuid")),
				},
			},
			updateStep(name+"-renamed", "second"),
			updateStep(name+"-renamed", ""), // clear the description
			updateStep(name+"-renamed", "third"),
		},
	}
}

// testProjectImport: import by uuid gives the same state as the create.
func testProjectImport(t *testing.T) tfresource.TestCase {
	name := acctest.RandomWithPrefix("tfacc")
	importStep := tfresource.TestStep{
		ResourceName:                         projectAddr,
		ImportState:                          true,
		ImportStateVerify:                    true,
		ImportStateVerifyIdentifierAttribute: "uuid",
		ImportStateIdFunc:                    projectUUIDFromState,
	}
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckProjectDestroyed(t),
		Steps: []tfresource.TestStep{
			{Config: testProjectConfig(name, "Imported by Terraform tests")},
			importStep,
			{Config: testProjectConfig(name, "")},
			importStep,
		},
	}
}

// testProjectDisappears: when the project is deleted outside Terraform, the
// next plan wants to create it again instead of failing.
func testProjectDisappears(t *testing.T) tfresource.TestCase {
	name := acctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckProjectDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testProjectConfig(name, ""),
				Check:  testCheckProjectDeletedOutsideTerraform(t),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(projectAddr, plancheck.ResourceActionCreate)},
				},
				ExpectNonEmptyPlan: true,
			},
		},
	}
}

func testProjectConfig(name, description string) string {
	if description == "" {
		return fmt.Sprintf(`
resource "coolify_project" "test" {
  name = %q
}
`, name)
	}
	return fmt.Sprintf(`
resource "coolify_project" "test" {
  name        = %q
  description = %q
}
`, name, description)
}

// testClient talks to the same API as the provider under test.
func testClient(t *testing.T) *client.Client {
	t.Helper()
	c, err := client.New(client.Config{
		Endpoint:  os.Getenv(EnvEndpoint),
		Token:     os.Getenv(EnvToken),
		UserAgent: "terraform-provider-coolify/test",
		DevkitRun: os.Getenv(EnvDevkitRun),
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func projectUUIDFromState(s *terraform.State) (string, error) {
	rs, ok := s.RootModule().Resources[projectAddr]
	if !ok {
		return "", fmt.Errorf("%s not in state", projectAddr)
	}
	return rs.Primary.Attributes["uuid"], nil
}

// testCheckProjectMatchesAPI compares the state with a GET from the API.
func testCheckProjectMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[projectAddr]
		if !ok {
			return fmt.Errorf("%s not in state", projectAddr)
		}
		project, err := testClient(t).GetProject(t.Context(), rs.Primary.Attributes["uuid"])
		if err != nil {
			return err
		}
		apiDescription := ""
		if project.Description != nil {
			apiDescription = *project.Description
		}
		if got, want := rs.Primary.Attributes["name"], project.Name; got != want {
			return fmt.Errorf("state name = %q, API name = %q", got, want)
		}
		if got, want := rs.Primary.Attributes["description"], apiDescription; got != want {
			return fmt.Errorf("state description = %q, API description = %q", got, want)
		}
		return nil
	}
}

// testCheckProjectDestroyed expects a 404 for every project left in the final state.
func testCheckProjectDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_project" {
				continue
			}
			_, err := testClient(t).GetProject(t.Context(), rs.Primary.Attributes["uuid"])
			if err == nil {
				return fmt.Errorf("project %s still exists after destroy", rs.Primary.Attributes["uuid"])
			}
			if !client.IsNotFound(err) {
				return fmt.Errorf("checking project %s after destroy: %w", rs.Primary.Attributes["uuid"], err)
			}
		}
		return nil
	}
}

// testCheckProjectDeletedOutsideTerraform deletes the project through the API, like a user in the Coolify UI.
func testCheckProjectDeletedOutsideTerraform(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		uuid, err := projectUUIDFromState(s)
		if err != nil {
			return err
		}
		return testClient(t).DeleteProject(t.Context(), uuid)
	}
}
