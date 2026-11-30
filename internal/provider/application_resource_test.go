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

// The application tests follow the project tests: TestAccApplication_<case> runs against a real
// Coolify, TestApplication_<case> against the Coolify emulator. Each config creates a project and
// places the application in its production environment on the localhost server. Nothing is
// deployed.

const applicationAddr = "coolify_application.test"

func TestAccApplication_basic(t *testing.T)      { tfresource.Test(t, testApplicationBasic(t)) }
func TestAccApplication_update(t *testing.T)     { tfresource.Test(t, testApplicationUpdate(t)) }
func TestAccApplication_gitPublic(t *testing.T)  { tfresource.Test(t, testApplicationGitPublic(t)) }
func TestAccApplication_replace(t *testing.T)    { tfresource.Test(t, testApplicationReplace(t)) }
func TestAccApplication_dockerfile(t *testing.T) { tfresource.Test(t, testApplicationDockerfile(t)) }
func TestAccApplication_deployKey(t *testing.T)  { tfresource.Test(t, testApplicationDeployKey(t)) }
func TestAccApplication_import(t *testing.T)     { tfresource.Test(t, testApplicationImport(t)) }
func TestAccApplication_importGit(t *testing.T)  { tfresource.Test(t, testApplicationImportGit(t)) }
func TestAccApplication_disappears(t *testing.T) { tfresource.Test(t, testApplicationDisappears(t)) }
func TestAccApplication_validation(t *testing.T) { tfresource.Test(t, testApplicationValidation(t)) }

func TestApplication_basic(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationBasic(t))
}

func TestApplication_update(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationUpdate(t))
}

func TestApplication_gitPublic(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationGitPublic(t))
}

func TestApplication_dockerfile(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationDockerfile(t))
}

func TestApplication_deployKey(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationDeployKey(t))
}

func TestApplication_replace(t *testing.T) {
	checkRequiresReplace(t, resourceSchema(t, NewApplicationResource()),
		"project_uuid", "environment_uuid", "server_uuid", "destination_uuid", "docker_image", "git_public", "dockerfile", "deploy_key")
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationReplace(t))
}

func TestApplication_import(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationImport(t))
}

func TestApplication_importGit(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationImportGit(t))
}

func TestApplication_disappears(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationDisappears(t))
}

func TestApplication_validation(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationValidation(t))
}

func TestApplication_schema(t *testing.T) {
	for name, attr := range resourceSchema(t, NewApplicationResource()).Attributes {
		if attr.IsSensitive() {
			t.Errorf("attribute %s is Sensitive; the first version of the application has no secrets", name)
		}
	}
}

func TestApplication_normalizedGitRepository(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/coollabsio/coolify-examples":      "coollabsio/coolify-examples",
		"https://github.com/coollabsio/coolify-examples.git":  "coollabsio/coolify-examples.git",
		"https://GitHub.com/coollabsio/coolify-examples/tree": "coollabsio/coolify-examples",
		"https://gitlab.com/group/project":                    "https://gitlab.com/group/project",
	} {
		if got := normalizedGitRepository(in); got != want {
			t.Errorf("normalizedGitRepository(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestApplication_readBackFails: an application whose read-back fails after create stays in the
// state (tainted) and is replaced on the next apply.
func TestApplication_readBackFails(t *testing.T) {
	emulator := newDestinationTestEmulator(t)
	emulator.expectRejections = true
	project := acctest.RandomWithPrefix("tfacc")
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
				Config:      testApplicationConfig(project, nginxBlock("")),
				ExpectError: regexp.MustCompile(`Error reading application after create`),
			},
			{
				Config: testApplicationConfig(project, nginxBlock("")),
				Check: func(*terraform.State) error {
					emulator.mu.Lock()
					defer emulator.mu.Unlock()
					if n := len(emulator.applications); n != 1 {
						return fmt.Errorf("Coolify has %d applications, want 1 (the tainted one replaced)", n)
					}
					return nil
				},
			},
		},
	})
}

// testApplicationPlacement is a project and the lookups that place an application: the project's
// production environment and the default destination of the localhost server.
func testApplicationPlacement(project string) string {
	return fmt.Sprintf(`
resource "coolify_project" "test" {
  name = %q
}

data "coolify_project_environment" "production" {
  project_uuid = coolify_project.test.uuid
  name         = "production"
}

data "coolify_server" "localhost" {
  name = "localhost"
}

data "coolify_server_destination" "default" {
  server_uuid = data.coolify_server.localhost.uuid
  network     = "coolify"
}
`, project)
}

// testApplicationConfig places an application with the given attributes (source block and more).
func testApplicationConfig(project, body string) string {
	return testApplicationPlacement(project) + fmt.Sprintf(`
resource "coolify_application" "test" {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
%s
}
`, body)
}

// nginxBlock is the docker_image block of the nginx image; an empty tag leaves it out.
func nginxBlock(tag string) string {
	if tag == "" {
		return "  docker_image = {\n    image = \"nginx\"\n  }\n"
	}
	return fmt.Sprintf("  docker_image = {\n    image = \"nginx\"\n    tag   = %q\n  }\n", tag)
}

// examplesRepoBlock is the git_public block of Coolify's public examples repository, built with Nixpacks.
func examplesRepoBlock(branch string) string {
	return fmt.Sprintf("  git_public = {\n    repository = \"https://github.com/coollabsio/coolify-examples\"\n    branch     = %q\n    build_pack = \"nixpacks\"\n  }\n", branch)
}

func applicationCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckApplicationDestroyed(t),
		Steps:                    steps,
	}
}

// testApplicationBasic: a Docker image with Coolify's defaults (name, tag, a generated domain),
// read back, no changes on the second plan, delete.
func testApplicationBasic(t *testing.T) tfresource.TestCase {
	return applicationCase(t, tfresource.TestStep{
		Config: testApplicationConfig(acctest.RandomWithPrefix("tfacc"), nginxBlock("")),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(applicationAddr, plancheck.ResourceActionCreate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("uuid"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("name"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("domains"), knownvalue.ListSizeExact(1)),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("docker_image").AtMapKey("tag"), knownvalue.StringExact("latest")),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("git_public"), knownvalue.Null()),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("health_check").AtMapKey("path"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("limits").AtMapKey("memory"), knownvalue.NotNull()),
		},
		Check: testCheckApplicationMatchesAPI(t),
	})
}

// testApplicationUpdate: every attribute of the first version changes in place (same uuid).
func testApplicationUpdate(t *testing.T) tfresource.TestCase {
	project, name := acctest.RandomWithPrefix("tfacc"), acctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(body string, action plancheck.ResourceActionType, checks ...statecheck.StateCheck) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testApplicationConfig(project, body),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(applicationAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: append(checks, sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid"))),
			Check:             testCheckApplicationMatchesAPI(t),
		}
	}
	domain := fmt.Sprintf("https://%s.example.com", name)
	return applicationCase(t,
		step(fmt.Sprintf("  name = %q\n", name)+nginxBlock("1.27-alpine"), plancheck.ResourceActionCreate),
		step(fmt.Sprintf(`
  name          = %q
  description   = "Updated by Terraform tests"
  domains       = [%q]
  ports_exposes = "8080"
  health_check = {
    enabled = true
    path    = "/health"
  }
  limits = {
    memory = "256m"
  }
`, name+"-renamed", domain)+nginxBlock("1.27"), plancheck.ResourceActionUpdate,
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("name"), knownvalue.StringExact(name+"-renamed")),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("domains"), knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact(domain)})),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("ports_exposes"), knownvalue.StringExact("8080")),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("docker_image").AtMapKey("tag"), knownvalue.StringExact("1.27")),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("health_check").AtMapKey("enabled"), knownvalue.Bool(true)),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("health_check").AtMapKey("path"), knownvalue.StringExact("/health")),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("limits").AtMapKey("memory"), knownvalue.StringExact("256m")),
		),
		// Without the description: cleared. The other attributes keep their values.
		step(fmt.Sprintf("  name = %q\n", name+"-renamed")+nginxBlock("1.27"), plancheck.ResourceActionUpdate,
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("description"), knownvalue.Null()),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("limits").AtMapKey("memory"), knownvalue.StringExact("256m")),
		),
	)
}

// testApplicationGitPublic: a public GitHub repository keeps its configured URL in the state,
// although Coolify stores it as owner/repo; a new branch updates in place.
func testApplicationGitPublic(t *testing.T) tfresource.TestCase {
	project := acctest.RandomWithPrefix("tfacc")
	const repository = "https://github.com/coollabsio/coolify-examples"
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(branch string, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testApplicationConfig(project, examplesRepoBlock(branch)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(applicationAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("git_public").AtMapKey("repository"), knownvalue.StringExact(repository)),
				statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("git_public").AtMapKey("branch"), knownvalue.StringExact(branch)),
				statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("docker_image"), knownvalue.Null()),
			},
			Check: testCheckApplicationMatchesAPI(t),
		}
	}
	return applicationCase(t,
		step("main", plancheck.ResourceActionCreate),
		step("v4.x", plancheck.ResourceActionUpdate),
	)
}

// testApplicationDockerfile: a configured port replaces the one that Coolify takes from EXPOSE on
// create; a new Dockerfile updates in place. Coolify does not return the Dockerfile, so the state
// keeps the configured one.
func testApplicationDockerfile(t *testing.T) tfresource.TestCase {
	project := acctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	block := func(content string) string {
		return fmt.Sprintf("  dockerfile = {\n    content = %q\n  }\n", content)
	}
	step := func(body string, action plancheck.ResourceActionType, ports string) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testApplicationConfig(project, body),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(applicationAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(applicationAddr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("ports_exposes"), knownvalue.StringExact(ports)),
				statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("git_public"), knownvalue.Null()),
			},
			Check: testCheckApplicationMatchesAPI(t),
		}
	}
	return applicationCase(t,
		step(`  ports_exposes = "3000"`+"\n"+block("FROM nginx:alpine\nEXPOSE 8080\n"), plancheck.ResourceActionCreate, "3000"),
		step(`  ports_exposes = "3000"`+"\n"+block("FROM nginx:1.27-alpine\nEXPOSE 8080\n"), plancheck.ResourceActionUpdate, "3000"),
	)
}

// testApplicationDeployKey: a private repository with a deploy key. The branch updates in place;
// another key creates a new application (Coolify cannot change the key).
func testApplicationDeployKey(t *testing.T) tfresource.TestCase {
	project := acctest.RandomWithPrefix("tfacc")
	keys := fmt.Sprintf(`
resource "coolify_private_key" "one" {
  name        = %q
  private_key = %q
}

resource "coolify_private_key" "two" {
  name        = %q
  private_key = %q
}
`, acctest.RandomWithPrefix("tfacc"), newTestKey(t).private, acctest.RandomWithPrefix("tfacc"), newTestKey(t).private)
	block := func(branch, key string) string {
		return fmt.Sprintf(`  deploy_key = {
    repository       = "git@github.com:coollabsio/coolify-examples.git"
    branch           = %q
    build_pack       = "nixpacks"
    private_key_uuid = coolify_private_key.%s.uuid
  }
`, branch, key)
	}
	step := func(branch, key string, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: keys + testApplicationConfig(project, block(branch, key)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(applicationAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("deploy_key").AtMapKey("branch"), knownvalue.StringExact(branch)),
				statecheck.CompareValuePairs(applicationAddr, tfjsonpath.New("deploy_key").AtMapKey("private_key_uuid"),
					"coolify_private_key."+key, tfjsonpath.New("uuid"), compare.ValuesSame()),
			},
			Check: testCheckApplicationMatchesAPI(t),
		}
	}
	return applicationCase(t,
		step("main", "one", plancheck.ResourceActionCreate),
		step("v4.x", "one", plancheck.ResourceActionUpdate),
		step("v4.x", "two", plancheck.ResourceActionDestroyBeforeCreate),
	)
}

// testApplicationReplace: another source creates a new application.
func testApplicationReplace(t *testing.T) tfresource.TestCase {
	project := acctest.RandomWithPrefix("tfacc")
	return applicationCase(t,
		tfresource.TestStep{Config: testApplicationConfig(project, nginxBlock(""))},
		tfresource.TestStep{
			Config: testApplicationConfig(project, examplesRepoBlock("main")),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(applicationAddr, plancheck.ResourceActionDestroyBeforeCreate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: testCheckApplicationMatchesAPI(t),
		},
	)
}

// testApplicationImport: import by "<project>/<environment>/<server>/<uuid>" gives the same state,
// except the destination, which Coolify returns only as a number.
func testApplicationImport(t *testing.T) tfresource.TestCase {
	project := acctest.RandomWithPrefix("tfacc")
	return applicationCase(t,
		tfresource.TestStep{Config: testApplicationConfig(project, `  description = "Imported by Terraform tests"`+"\n"+nginxBlock(""))},
		tfresource.TestStep{
			ResourceName:                         applicationAddr,
			ImportState:                          true,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "uuid",
			ImportStateVerifyIgnore:              []string{"destination_uuid"},
			ImportStateIdFunc: func(s *terraform.State) (string, error) {
				a := s.RootModule().Resources[applicationAddr].Primary.Attributes
				return a["project_uuid"] + "/" + a["environment_uuid"] + "/" + a["server_uuid"] + "/" + a["uuid"], nil
			},
		},
		tfresource.TestStep{
			ResourceName:  applicationAddr,
			ImportState:   true,
			ImportStateId: "only/three/parts",
			ExpectError:   regexp.MustCompile(`Expected <project_uuid>/<environment_uuid>/<server_uuid>/<application_uuid>`),
		},
	)
}

// testApplicationImportGit: Coolify's answer does not show which git source an application has,
// so an import leaves the source block empty and the first plan updates the application from the
// configured block, instead of replacing it.
func testApplicationImportGit(t *testing.T) tfresource.TestCase {
	config := testApplicationConfig(acctest.RandomWithPrefix("tfacc"), examplesRepoBlock("main"))
	return applicationCase(t,
		tfresource.TestStep{Config: config},
		tfresource.TestStep{
			Config:          config,
			ResourceName:    applicationAddr,
			ImportState:     true,
			ImportStateKind: tfresource.ImportBlockWithID,
			ImportStateIdFunc: func(s *terraform.State) (string, error) {
				a := s.RootModule().Resources[applicationAddr].Primary.Attributes
				return a["project_uuid"] + "/" + a["environment_uuid"] + "/" + a["server_uuid"] + "/" + a["uuid"], nil
			},
			ImportPlanChecks: tfresource.ImportPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(applicationAddr, plancheck.ResourceActionUpdate)},
			},
			ExpectNonEmptyPlan: true,
		},
	)
}

// testApplicationDisappears: when the application is deleted outside Terraform, the next plan
// wants to create it again instead of failing.
func testApplicationDisappears(t *testing.T) tfresource.TestCase {
	return applicationCase(t, tfresource.TestStep{
		Config: testApplicationConfig(acctest.RandomWithPrefix("tfacc"), nginxBlock("")),
		Check: func(s *terraform.State) error {
			return testClient(t).DeleteApplication(t.Context(), s.RootModule().Resources[applicationAddr].Primary.Attributes["uuid"])
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(applicationAddr, plancheck.ResourceActionCreate)},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testApplicationValidation: plan-time validation catches values that Coolify would change and a
// wrong choice of source.
func testApplicationValidation(t *testing.T) tfresource.TestCase {
	project := acctest.RandomWithPrefix("tfacc")
	image := nginxBlock("")
	notAsStored := regexp.MustCompile(`must be a lower-case http or https URL without a port`)
	return applicationCase(t,
		tfresource.TestStep{Config: testApplicationConfig(project, `  domains = ["https://App.example.com"]`+"\n"+image), ExpectError: notAsStored},
		tfresource.TestStep{Config: testApplicationConfig(project, `  domains = ["https://app.example.com:3000"]`+"\n"+image), ExpectError: notAsStored},
		tfresource.TestStep{
			Config:      testApplicationConfig(project, `  domains = ["https://a.example.com", "https://a.example.com"]`+"\n"+image),
			ExpectError: regexp.MustCompile(`Duplicate List Value`),
		},
		tfresource.TestStep{
			Config:      testApplicationConfig(project, `  ports_exposes = "80:8080"`+"\n"+image),
			ExpectError: regexp.MustCompile(`must be port numbers separated by commas`),
		},
		tfresource.TestStep{
			Config:      testApplicationConfig(project, image+examplesRepoBlock("main")),
			ExpectError: regexp.MustCompile(`Exactly one of these attributes must be configured`),
		},
		tfresource.TestStep{
			Config:      testApplicationConfig(project, ""),
			ExpectError: regexp.MustCompile(`Exactly one of these attributes must be configured`),
		},
		// A valid plan last: the destroy at the end runs with this config.
		tfresource.TestStep{Config: testApplicationConfig(project, image), PlanOnly: true, ExpectNonEmptyPlan: true},
	)
}

// testCheckApplicationMatchesAPI compares the state with a GET from the API.
func testCheckApplicationMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[applicationAddr].Primary.Attributes
		app, err := testClient(t).GetApplication(t.Context(), attrs["uuid"])
		if err != nil {
			return err
		}
		want := map[string]string{"name": app.Name, "ports_exposes": app.PortsExposes, "limits.memory": app.LimitsMemory}
		switch {
		case app.BuildPack == "dockerimage":
			want["docker_image.image"], want["docker_image.tag"] = derefString(app.DockerRegistryImageName), derefString(app.DockerRegistryImageTag)
		case attrs["deploy_key.repository"] != "":
			want["deploy_key.repository"], want["deploy_key.branch"], want["deploy_key.build_pack"] = app.GitRepository, app.GitBranch, app.BuildPack
		case attrs["dockerfile.content"] != "":
			want["dockerfile.content"] = attrs["dockerfile.content"] // Coolify does not return it
		default:
			want["git_public.branch"], want["git_public.build_pack"] = app.GitBranch, app.BuildPack
			// Create stores a github.com URL as owner/repo; an update stores the URL as sent.
			if repo := attrs["git_public.repository"]; repo != app.GitRepository && normalizedGitRepository(repo) != app.GitRepository {
				return fmt.Errorf("state repository %q, API repository %q", repo, app.GitRepository)
			}
		}
		if app.FQDN != nil {
			want["domains.0"] = regexp.MustCompile(`,.*`).ReplaceAllString(*app.FQDN, "")
		}
		for attr, value := range want {
			if attrs[attr] != value {
				return fmt.Errorf("state %s = %q, API %q", attr, attrs[attr], value)
			}
		}
		return nil
	}
}

// testCheckApplicationDestroyed expects a 404 for every application left in the final state.
func testCheckApplicationDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_application" {
				continue
			}
			uuid := rs.Primary.Attributes["uuid"]
			_, err := testClient(t).GetApplication(t.Context(), uuid)
			if err == nil {
				return fmt.Errorf("application %s still exists after destroy", uuid)
			}
			if !client.IsNotFound(err) {
				return fmt.Errorf("checking application %s after destroy: %w", uuid, err)
			}
		}
		return nil
	}
}
