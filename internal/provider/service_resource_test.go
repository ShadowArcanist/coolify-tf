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

// The service tests follow the project tests: TestAccService_<case> against a real Coolify,
// TestService_<case> against the Coolify emulator. Each config creates a project and places the
// service in its production environment on the localhost server. Nothing is started.

const serviceAddr = "coolify_service.test"

func TestAccService_template(t *testing.T)   { tfresource.Test(t, testServiceTemplate(t)) }
func TestAccService_compose(t *testing.T)    { tfresource.Test(t, testServiceCompose(t)) }
func TestAccService_replace(t *testing.T)    { tfresource.Test(t, testServiceReplace(t)) }
func TestAccService_import(t *testing.T)     { tfresource.Test(t, testServiceImport(t)) }
func TestAccService_disappears(t *testing.T) { tfresource.Test(t, testServiceDisappears(t)) }
func TestAccService_validation(t *testing.T) { tfresource.Test(t, testServiceValidation(t)) }

func serviceEmulatorTest(t *testing.T, testCase func(*testing.T) tfresource.TestCase) {
	t.Helper()
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testCase(t))
}

func TestService_template(t *testing.T)   { serviceEmulatorTest(t, testServiceTemplate) }
func TestService_compose(t *testing.T)    { serviceEmulatorTest(t, testServiceCompose) }
func TestService_import(t *testing.T)     { serviceEmulatorTest(t, testServiceImport) }
func TestService_disappears(t *testing.T) { serviceEmulatorTest(t, testServiceDisappears) }

func TestService_validation(t *testing.T) {
	newDestinationTestEmulator(t).expectRejections = true
	tfresource.UnitTest(t, testServiceValidation(t))
}

func TestService_replace(t *testing.T) {
	checkRequiresReplace(t, resourceSchema(t, NewServiceResource()), "project_uuid", "environment_uuid", "server_uuid", "destination_uuid", "type")
	serviceEmulatorTest(t, testServiceReplace)
}

func TestService_schema(t *testing.T) {
	for name, attr := range resourceSchema(t, NewServiceResource()).Attributes {
		if attr.IsSensitive() {
			t.Errorf("attribute %s is Sensitive; the first version of the service has no secrets", name)
		}
	}
}

// TestService_readBackFails: a service whose read-back fails after create stays in the state
// (tainted) and is replaced on the next apply.
func TestService_readBackFails(t *testing.T) {
	emulator := newDestinationTestEmulator(t)
	emulator.expectRejections = true
	project := acctest.RandomWithPrefix("tfacc")
	config := testServiceConfig(project, `  type = "it-tools"`)
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{Config: testApplicationPlacement(project)},
			{
				PreConfig: func() {
					emulator.mu.Lock()
					defer emulator.mu.Unlock()
					emulator.failReadAfterCreate = true
					emulator.justCreated = ""
				},
				Config:      config,
				ExpectError: regexp.MustCompile(`Error reading service after create`),
			},
			{
				Config: config,
				Check: func(*terraform.State) error {
					emulator.mu.Lock()
					defer emulator.mu.Unlock()
					if n := len(emulator.services); n != 1 {
						return fmt.Errorf("Coolify has %d services, want 1 (the tainted one replaced)", n)
					}
					return nil
				},
			},
		},
	})
}

func testServiceConfig(project, body string) string {
	return testApplicationPlacement(project) + fmt.Sprintf(`
resource "coolify_service" "test" {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
%s
}
`, body)
}

// composeBody is a Compose file with a web container and a database, and the URL of web.
func composeBody(extra, url string) string {
	return fmt.Sprintf(`
  docker_compose = <<-EOT
    services:
      web:
        image: 'nginx:alpine'
      db:
        image: 'postgres:17-alpine'
        environment:
          POSTGRES_PASSWORD: example
    %s
  EOT
  urls = {
    web = %q
  }
`, extra, url)
}

func serviceCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckServiceDestroyed(t),
		Steps:                    steps,
	}
}

// testServiceTemplate: a one-click template; Coolify names it and gives its container a URL.
func testServiceTemplate(t *testing.T) tfresource.TestCase {
	return serviceCase(t, tfresource.TestStep{
		Config: testServiceConfig(acctest.RandomWithPrefix("tfacc"), `  type = "it-tools"`),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serviceAddr, plancheck.ResourceActionCreate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(serviceAddr, tfjsonpath.New("uuid"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue(serviceAddr, tfjsonpath.New("name"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue(serviceAddr, tfjsonpath.New("applications"), knownvalue.ListExact([]knownvalue.Check{
				knownvalue.ObjectPartial(map[string]knownvalue.Check{"name": knownvalue.StringExact("it-tools"), "fqdn": knownvalue.NotNull()}),
			})),
		},
		Check: testCheckServiceMatchesAPI(t),
	})
}

// testServiceCompose: a Compose file with a URL; name, description, the file and the URL change
// in place (same uuid), and a new container shows in applications.
func testServiceCompose(t *testing.T) tfresource.TestCase {
	project, name := acctest.RandomWithPrefix("tfacc"), acctest.RandomWithPrefix("tfacc")
	first, second := fmt.Sprintf("https://%s.example.com", name), fmt.Sprintf("https://%s-2.example.com", name)
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	return serviceCase(t,
		tfresource.TestStep{
			Config: testServiceConfig(project, fmt.Sprintf("  name = %q\n", name)+composeBody("", first)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(serviceAddr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(serviceAddr, tfjsonpath.New("urls").AtMapKey("web"), knownvalue.StringExact(first)),
				statecheck.ExpectKnownValue(serviceAddr, tfjsonpath.New("applications"), knownvalue.ListExact([]knownvalue.Check{
					knownvalue.ObjectPartial(map[string]knownvalue.Check{"name": knownvalue.StringExact("web"), "fqdn": knownvalue.StringExact(first)}),
				})),
				statecheck.ExpectKnownValue(serviceAddr, tfjsonpath.New("databases"), knownvalue.ListExact([]knownvalue.Check{
					knownvalue.ObjectPartial(map[string]knownvalue.Check{"name": knownvalue.StringExact("db")}),
				})),
			},
			Check: testCheckServiceMatchesAPI(t),
		},
		tfresource.TestStep{
			Config: testServiceConfig(project, fmt.Sprintf("  name = %q\n  description = \"Updated by Terraform tests\"\n", name+"-renamed")+
				composeBody("  api:\n        image: 'traefik/whoami'", second)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serviceAddr, plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(serviceAddr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(serviceAddr, tfjsonpath.New("name"), knownvalue.StringExact(name+"-renamed")),
				statecheck.ExpectKnownValue(serviceAddr, tfjsonpath.New("urls").AtMapKey("web"), knownvalue.StringExact(second)),
				statecheck.ExpectKnownValue(serviceAddr, tfjsonpath.New("applications"), knownvalue.ListSizeExact(2)),
			},
			Check: testCheckServiceMatchesAPI(t),
		},
	)
}

// testServiceReplace: another template, or a template instead of a Compose file, creates a new service.
func testServiceReplace(t *testing.T) tfresource.TestCase {
	project := acctest.RandomWithPrefix("tfacc")
	return serviceCase(t,
		tfresource.TestStep{Config: testServiceConfig(project, composeBody("", fmt.Sprintf("https://%s.example.com", project)))},
		tfresource.TestStep{
			Config: testServiceConfig(project, `  type = "it-tools"`),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serviceAddr, plancheck.ResourceActionDestroyBeforeCreate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
		},
	)
}

// testServiceImport: an import cannot know the Compose file (Coolify hides it), so the first plan
// updates the service from the configuration instead of replacing it.
func testServiceImport(t *testing.T) tfresource.TestCase {
	project := acctest.RandomWithPrefix("tfacc")
	config := testServiceConfig(project, `  description = "Imported by Terraform tests"`+"\n"+composeBody("", fmt.Sprintf("https://%s.example.com", project)))
	importID := func(s *terraform.State) (string, error) {
		a := s.RootModule().Resources[serviceAddr].Primary.Attributes
		return a["project_uuid"] + "/" + a["environment_uuid"] + "/" + a["server_uuid"] + "/" + a["uuid"], nil
	}
	return serviceCase(t,
		tfresource.TestStep{Config: config},
		tfresource.TestStep{
			ResourceName:                         serviceAddr,
			ImportState:                          true,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "uuid",
			ImportStateVerifyIgnore:              []string{"destination_uuid", "docker_compose", "urls"},
			ImportStateIdFunc:                    importID,
		},
		tfresource.TestStep{
			Config: config, ResourceName: serviceAddr, ImportState: true, ImportStateKind: tfresource.ImportBlockWithID,
			ImportStateIdFunc: importID, ExpectNonEmptyPlan: true,
			ImportPlanChecks: tfresource.ImportPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(serviceAddr, plancheck.ResourceActionUpdate)},
			},
		},
	)
}

// testServiceDisappears: when the service is deleted outside Terraform, the next plan wants to
// create it again instead of failing.
func testServiceDisappears(t *testing.T) tfresource.TestCase {
	return serviceCase(t, tfresource.TestStep{
		Config: testServiceConfig(acctest.RandomWithPrefix("tfacc"), `  type = "it-tools"`),
		Check: func(s *terraform.State) error {
			return testClient(t).DeleteService(t.Context(), s.RootModule().Resources[serviceAddr].Primary.Attributes["uuid"])
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(serviceAddr, plancheck.ResourceActionCreate)},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testServiceValidation: plan-time validation catches a wrong choice of source and URLs that
// Coolify would change; an unknown template reaches the user verbatim.
func testServiceValidation(t *testing.T) tfresource.TestCase {
	project := acctest.RandomWithPrefix("tfacc")
	exactlyOne := regexp.MustCompile(`Exactly one of these attributes must be configured`)
	return serviceCase(t,
		tfresource.TestStep{Config: testServiceConfig(project, ""), ExpectError: exactlyOne},
		tfresource.TestStep{Config: testServiceConfig(project, `  type = "it-tools"`+"\n"+composeBody("", "https://a.example.com")), ExpectError: exactlyOne},
		tfresource.TestStep{
			Config:      testServiceConfig(project, composeBody("", "https://a.example.com:8080")),
			ExpectError: regexp.MustCompile(`must be a lower-case http or https URL without a port`),
		},
		tfresource.TestStep{
			Config:      testServiceConfig(project, `  type = "tfacc-no-such-template"`),
			ExpectError: errorText("HTTP 404: Invalid service type."),
		},
		tfresource.TestStep{Config: testApplicationPlacement(project)}, // the destroy at the end runs with this config
	)
}

// testCheckServiceMatchesAPI compares the state with a GET from the API.
func testCheckServiceMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[serviceAddr].Primary.Attributes
		service, err := testClient(t).GetService(t.Context(), attrs["uuid"])
		if err != nil {
			return err
		}
		if attrs["name"] != service.Name {
			return fmt.Errorf("state name = %q, API name = %q", attrs["name"], service.Name)
		}
		if got, want := attrs["applications.#"], fmt.Sprint(len(service.Applications)); got != want {
			return fmt.Errorf("state has %s applications, API %s", got, want)
		}
		return nil
	}
}

// testCheckServiceDestroyed expects a 404 for every service left in the final state.
func testCheckServiceDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_service" {
				continue
			}
			uuid := rs.Primary.Attributes["uuid"]
			_, err := testClient(t).GetService(t.Context(), uuid)
			if err == nil {
				return fmt.Errorf("service %s still exists after destroy", uuid)
			}
			if !client.IsNotFound(err) {
				return fmt.Errorf("checking service %s after destroy: %w", uuid, err)
			}
		}
		return nil
	}
}
