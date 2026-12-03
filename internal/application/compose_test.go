package application_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Docker Compose applications and force_domain_override. The compose file is
// internal/double-mount/docker-compose.yaml of coollabsio/coolify-examples (services web1 and
// web2); Coolify reads it from GitHub after the create, nothing is deployed.

func TestAccApplication_compose(t *testing.T) { tfresource.Test(t, testApplicationCompose(t, nil)) }
func TestAccApplication_forceDomainOverride(t *testing.T) {
	tfresource.Test(t, testApplicationForceDomainOverride(t))
}
func TestAccApplication_composeValidation(t *testing.T) {
	tfresource.Test(t, testApplicationComposeValidation(t))
}

// TestApplication_compose also checks the ports that Coolify keeps (the API never returns them).
func TestApplication_compose(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.ExpectRejections = true // the first update of docker_compose_domains: 422 until the compose file is loaded
	tfresource.UnitTest(t, testApplicationCompose(t, emu))
}

func TestApplication_forceDomainOverride(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.ExpectRejections = true // the 409 answers
	tfresource.UnitTest(t, testApplicationForceDomainOverride(t))
}

func TestApplication_composeValidation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationComposeValidation(t))
}

// composeBlock is the git_public block and base directory of the compose example, with body.
func composeBlock(body string) string {
	return "  git_public = {\n    repository = \"https://github.com/coollabsio/coolify-examples\"\n    branch     = \"main\"\n" +
		"    build_pack = \"dockercompose\"\n  }\n  base_directory = \"/internal/double-mount\"\n" + body
}

// testApplicationCompose: domains of compose services on create; then a port removed (the provider
// clears the domains first), a second service with a redirect (the update waits for the compose
// file), and a service removed.
func testApplicationCompose(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	project, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	a, b := fmt.Sprintf("https://%s.example.com", name), fmt.Sprintf("https://%s-api.example.com", name)
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	domains := tfjsonpath.New("docker_compose_domains")
	step := func(action plancheck.ResourceActionType, hcl string, state map[string]knownvalue.Check, api map[string]string, ports map[string]any) tfresource.TestStep {
		checks := []statecheck.StateCheck{
			sameUUID.AddStateValue(applicationAddr, tfjsonpathUUID),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("domains"), knownvalue.Null()),
			statecheck.ExpectKnownValue(applicationAddr, domains, knownvalue.MapExact(state)),
		}
		s := tfresource.TestStep{
			Config: acctest.ApplicationConfig(project, composeBlock("  docker_compose_domains = {\n"+hcl+"  }\n")),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(applicationAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: checks,
			Check:             tfresource.ComposeTestCheckFunc(testCheckApplicationMatchesAPI(t), testCheckComposeDomainsMatchAPI(t, api)),
		}
		if emu != nil {
			s.Check = tfresource.ComposeTestCheckFunc(s.Check, func(st *terraform.State) error {
				got := emu.ApplicationPortOverrides(st.RootModule().Resources[applicationAddr].Primary.Attributes["uuid"])
				if !maps.Equal(got, ports) {
					return fmt.Errorf("Coolify keeps the ports %v, want %v", got, ports)
				}
				return nil
			})
		}
		return s
	}
	service := func(redirect knownvalue.Check, domains ...string) knownvalue.Check {
		return knownvalue.ObjectExact(map[string]knownvalue.Check{"domains": domainList(domains...), "redirect": redirect})
	}
	return applicationCase(t,
		step(plancheck.ResourceActionCreate, fmt.Sprintf("    web1 = { domains = [%q] }\n", a+":8080"),
			map[string]knownvalue.Check{"web1": service(knownvalue.Null(), a+":8080")}, map[string]string{"web1": a}, map[string]any{a: 8080}),
		step(plancheck.ResourceActionUpdate, fmt.Sprintf("    web1 = { domains = [%q] }\n    web2 = {\n      domains  = [%q]\n      redirect = \"www\"\n    }\n", a, b),
			map[string]knownvalue.Check{"web1": service(knownvalue.Null(), a), "web2": service(knownvalue.StringExact("www"), b)},
			map[string]string{"web1": a, "web2": b}, nil),
		step(plancheck.ResourceActionUpdate, "    web1 = { domains = [] }\n",
			map[string]knownvalue.Check{"web1": service(knownvalue.Null())}, map[string]string{"web1": ""}, nil),
	)
}

// testCheckComposeDomainsMatchAPI compares the docker_compose_domains of the GET answer (a JSON
// string) with want: the domains (without ports) by service.
func testCheckComposeDomainsMatchAPI(t *testing.T, want map[string]string) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		app, err := acctest.Client(t).GetApplication(t.Context(), s.RootModule().Resources[applicationAddr].Primary.Attributes["uuid"])
		if err != nil {
			return err
		}
		raw, _ := app.Extra["docker_compose_domains"].(string)
		var stored map[string]struct {
			Domain *string `json:"domain"`
		}
		if err := json.Unmarshal([]byte(raw), &stored); err != nil {
			return fmt.Errorf("docker_compose_domains %q: %w", raw, err)
		}
		got := map[string]string{}
		for name, entry := range stored {
			if entry.Domain != nil {
				got[name] = *entry.Domain
			} else {
				got[name] = ""
			}
		}
		if !maps.Equal(got, want) {
			return fmt.Errorf("Coolify has the compose domains %v, want %v", got, want)
		}
		return nil
	}
}

// testApplicationForceDomainOverride: a domain of another application is refused (409) without
// force_domain_override, for domains and for docker_compose_domains, and accepted with it.
func testApplicationForceDomainOverride(t *testing.T) tfresource.TestCase {
	project, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	domain := fmt.Sprintf("https://%s.example.com", name)
	app := func(resource, body string) string {
		return fmt.Sprintf(`
resource "coolify_application" %q {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
  depends_on       = [coolify_application.test]
%s}
`, resource, body)
	}
	config := func(other, compose string) string {
		c := acctest.ApplicationConfig(project, acctest.NginxBlock("")+fmt.Sprintf("  domains = [%q]\n", domain)) +
			app("other", acctest.NginxBlock("")+fmt.Sprintf("  domains = [%q]\n", domain)+other)
		if compose != "" {
			c += app("compose", composeBlock(fmt.Sprintf("  docker_compose_domains = { web1 = { domains = [%q] } }\n", domain)+compose))
		}
		return c
	}
	conflict := regexp.MustCompile(`Domain conflicts detected`)
	force := "  force_domain_override = true\n"
	return applicationCase(t,
		tfresource.TestStep{Config: config("", ""), ExpectError: conflict},
		tfresource.TestStep{
			Config: config(force, ""),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("coolify_application.other", tfjsonpath.New("domains"), domainList(domain)),
				statecheck.ExpectKnownValue("coolify_application.other", tfjsonpath.New("force_domain_override"), knownvalue.Bool(true)),
				statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("force_domain_override"), knownvalue.Bool(false)),
			},
			ConfigPlanChecks: tfresource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
		},
		tfresource.TestStep{Config: config(force, "  "), ExpectError: conflict},
		tfresource.TestStep{
			Config: config(force, force),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("coolify_application.compose", tfjsonpath.New("docker_compose_domains").AtMapKey("web1").AtMapKey("domains"), domainList(domain)),
			},
			ConfigPlanChecks: tfresource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
		},
	)
}

// testApplicationComposeValidation: what Coolify refuses or changes is refused at plan time.
func testApplicationComposeValidation(t *testing.T) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	return applicationCase(t,
		tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, composeBlock(`  domains = ["https://a.example.com"]`+"\n")),
			ExpectError: regexp.MustCompile(`Domains of a Docker Compose application`),
		},
		tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, examplesRepoBlock("main")+`  docker_compose_domains = { web1 = { domains = ["https://a.example.com"] } }`+"\n"),
			ExpectError: regexp.MustCompile(`Compose domains need the build pack dockercompose`),
		},
		tfresource.TestStep{
			Config: acctest.ApplicationConfig(project, composeBlock(
				`  docker_compose_domains = { web1 = { domains = ["https://a.example.com"] }, web2 = { domains = ["https://a.example.com"] } }`+"\n")),
			ExpectError: regexp.MustCompile(`Duplicate compose domain`),
		},
		tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, composeBlock(`  docker_compose_domains = { web1 = { domains = ["https://A.example.com"] } }`+"\n")),
			ExpectError: acctest.ErrorText("must be a lower-case http or https URL with an optional port"),
		},
		tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, composeBlock(`  docker_compose_domains = { web1 = { domains = ["https://a.example.com"], redirect = "both-ways" } }`+"\n")),
			ExpectError: regexp.MustCompile(`value must be one of`),
		},
		// A valid plan last: the destroy at the end runs with this config.
		tfresource.TestStep{
			Config: acctest.ApplicationConfig(project, composeBlock(
				`  force_domain_override  = true`+"\n"+
					`  docker_compose_domains = { web1 = { domains = ["https://a.example.com"] }, web2 = { domains = ["https://a.example.com"] } }`+"\n")),
			PlanOnly: true, ExpectNonEmptyPlan: true,
		},
	)
}
