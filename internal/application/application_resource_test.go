package application_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/application"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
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
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationBasic(t))
}

func TestApplication_update(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationUpdate(t))
}

func TestApplication_gitPublic(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationGitPublic(t))
}

func TestApplication_dockerfile(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationDockerfile(t))
}

func TestApplication_deployKey(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationDeployKey(t))
}

func TestApplication_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, application.NewApplicationResource()),
		"server_uuid", "destination_uuid", "docker_image", "git_public", "dockerfile", "deploy_key",
		"github_app", "gitea_app")
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationReplace(t))
}

func TestApplication_import(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationImport(t))
}

func TestApplication_importGit(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationImportGit(t))
}

func TestApplication_disappears(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationDisappears(t))
}

func TestApplication_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationValidation(t))
}

// TestApplication_schema: only the secrets are Sensitive, and only their _wo attributes are write-only.
func TestApplication_schema(t *testing.T) {
	secrets := map[string]bool{}
	for _, name := range application.SecretNames() {
		secrets[name], secrets[name+"_wo"] = true, true
	}
	for name, attr := range acctest.ResourceSchema(t, application.NewApplicationResource()).Attributes {
		if attr.IsSensitive() != secrets[name] {
			t.Errorf("attribute %s: Sensitive = %t, want %t", name, attr.IsSensitive(), secrets[name])
		}
		if want := secrets[name] && strings.HasSuffix(name, "_wo"); attr.IsWriteOnly() != want {
			t.Errorf("attribute %s: WriteOnly = %t, want %t", name, attr.IsWriteOnly(), want)
		}
	}
}

// TestApplication_fieldsMatchClient: every flat attribute is a field that the client may send.
func TestApplication_fieldsMatchClient(t *testing.T) {
	allowed := append(slices.Clone(client.ApplicationExtraFields), client.ApplicationGitHTTPSFields...)
	for _, name := range append(application.FieldNames(), application.SecretNames()...) {
		if !slices.Contains(allowed, name) {
			t.Errorf("attribute %s is not in client.ApplicationExtraFields", name)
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
		if got := application.NormalizedGitRepository(in); got != want {
			t.Errorf("application.NormalizedGitRepository(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestApplication_readBackFails: an application whose read-back fails after create stays in the
// state (tainted) and is replaced on the next apply.
func TestApplication_readBackFails(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.ExpectRejections = true
	project := tfacctest.RandomWithPrefix("tfacc")
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{Config: acctest.PlacementConfig(project)},
			{
				PreConfig: func() {
					emu.FailNextReadBack()
				},
				Config:      acctest.ApplicationConfig(project, acctest.NginxBlock("")),
				ExpectError: regexp.MustCompile(`Error reading application after create`),
			},
			{
				Config: acctest.ApplicationConfig(project, acctest.NginxBlock("")),
				Check: func(*terraform.State) error {
					if n := emu.Count("applications"); n != 1 {
						return fmt.Errorf("Coolify has %d applications, want 1 (the tainted one replaced)", n)
					}
					return nil
				},
			},
		},
	})
}

// examplesRepoBlock is the git_public block of Coolify's public examples repository, built with Nixpacks.
func examplesRepoBlock(branch string) string {
	return fmt.Sprintf("  git_public = {\n    repository = \"https://github.com/coollabsio/coolify-examples\"\n    branch     = %q\n    build_pack = \"nixpacks\"\n  }\n", branch)
}

func applicationCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckApplicationDestroyed(t),
		Steps:                    steps,
	}
}

// testApplicationBasic: a Docker image with Coolify's defaults (name, tag, a generated domain),
// read back, no changes on the second plan, delete.
func testApplicationBasic(t *testing.T) tfresource.TestCase {
	return applicationCase(t, tfresource.TestStep{
		Config: acctest.ApplicationConfig(tfacctest.RandomWithPrefix("tfacc"), acctest.NginxBlock("")),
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
	project, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(body string, action plancheck.ResourceActionType, checks ...statecheck.StateCheck) tfresource.TestStep {
		return tfresource.TestStep{
			Config: acctest.ApplicationConfig(project, body),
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
		step(fmt.Sprintf("  name = %q\n", name)+acctest.NginxBlock("1.27-alpine"), plancheck.ResourceActionCreate),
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
`, name+"-renamed", domain)+acctest.NginxBlock("1.27"), plancheck.ResourceActionUpdate,
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("name"), knownvalue.StringExact(name+"-renamed")),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("domains"), knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact(domain)})),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("ports_exposes"), knownvalue.StringExact("8080")),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("docker_image").AtMapKey("tag"), knownvalue.StringExact("1.27")),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("health_check").AtMapKey("enabled"), knownvalue.Bool(true)),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("health_check").AtMapKey("path"), knownvalue.StringExact("/health")),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("limits").AtMapKey("memory"), knownvalue.StringExact("256m")),
		),
		// Without the description: cleared. The other attributes keep their values.
		step(fmt.Sprintf("  name = %q\n", name+"-renamed")+acctest.NginxBlock("1.27"), plancheck.ResourceActionUpdate,
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("description"), knownvalue.Null()),
			statecheck.ExpectKnownValue(applicationAddr, tfjsonpath.New("limits").AtMapKey("memory"), knownvalue.StringExact("256m")),
		),
	)
}

// testApplicationGitPublic: a public GitHub repository keeps its configured URL in the state,
// although Coolify stores it as owner/repo; a new branch updates in place.
func testApplicationGitPublic(t *testing.T) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	const repository = "https://github.com/coollabsio/coolify-examples"
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(branch string, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: acctest.ApplicationConfig(project, examplesRepoBlock(branch)),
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
	project := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	block := func(content string) string {
		return fmt.Sprintf("  dockerfile = {\n    content = %q\n  }\n", content)
	}
	step := func(body string, action plancheck.ResourceActionType, ports string) tfresource.TestStep {
		return tfresource.TestStep{
			Config: acctest.ApplicationConfig(project, body),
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
	project := tfacctest.RandomWithPrefix("tfacc")
	keys := fmt.Sprintf(`
resource "coolify_private_key" "one" {
  name        = %q
  private_key = %q
}

resource "coolify_private_key" "two" {
  name        = %q
  private_key = %q
}
`, tfacctest.RandomWithPrefix("tfacc"), acctest.NewTestKey(t).Private, tfacctest.RandomWithPrefix("tfacc"), acctest.NewTestKey(t).Private)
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
			Config: keys + acctest.ApplicationConfig(project, block(branch, key)),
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
	project := tfacctest.RandomWithPrefix("tfacc")
	return applicationCase(t,
		tfresource.TestStep{Config: acctest.ApplicationConfig(project, acctest.NginxBlock(""))},
		tfresource.TestStep{
			Config: acctest.ApplicationConfig(project, examplesRepoBlock("main")),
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
	project := tfacctest.RandomWithPrefix("tfacc")
	return applicationCase(t,
		tfresource.TestStep{Config: acctest.ApplicationConfig(project, `  description = "Imported by Terraform tests"`+"\n"+acctest.NginxBlock(""))},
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
	config := acctest.ApplicationConfig(tfacctest.RandomWithPrefix("tfacc"), examplesRepoBlock("main"))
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
		Config: acctest.ApplicationConfig(tfacctest.RandomWithPrefix("tfacc"), acctest.NginxBlock("")),
		Check: func(s *terraform.State) error {
			return acctest.Client(t).DeleteApplication(t.Context(), s.RootModule().Resources[applicationAddr].Primary.Attributes["uuid"])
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
	project := tfacctest.RandomWithPrefix("tfacc")
	image := acctest.NginxBlock("")
	notAsStored := acctest.ErrorText("must be a lower-case http or https URL with an optional port")
	return applicationCase(t,
		tfresource.TestStep{Config: acctest.ApplicationConfig(project, `  domains = ["https://App.example.com"]`+"\n"+image), ExpectError: notAsStored},
		tfresource.TestStep{Config: acctest.ApplicationConfig(project, `  domains = ["https://app.example.com:70000"]`+"\n"+image), ExpectError: notAsStored},
		// Coolify refuses a host name without a dot, ` $ ; & | < > ( ) \ and what FILTER_VALIDATE_URL refuses.
		tfresource.TestStep{Config: acctest.ApplicationConfig(project, `  domains = ["https://localhost"]`+"\n"+image), ExpectError: notAsStored},
		tfresource.TestStep{Config: acctest.ApplicationConfig(project, `  domains = ["https://app.example.com/$${x}"]`+"\n"+image), ExpectError: notAsStored},
		tfresource.TestStep{Config: acctest.ApplicationConfig(project, `  domains = ["https://app.example.com/caf\u00e9"]`+"\n"+image), ExpectError: notAsStored},
		tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, `  domains = ["https://a.example.com", "https://a.example.com:3000"]`+"\n"+image),
			ExpectError: regexp.MustCompile(`Duplicate domain`),
		},
		tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, `  ports_exposes = "80:8080"`+"\n"+image),
			ExpectError: regexp.MustCompile(`must be port numbers separated by commas`),
		},
		tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, gitAppBlock("github_app", `{ uuid = "x" }`, "https://github.com/owner/repo", "nixpacks")),
			ExpectError: acctest.ErrorText("must be owner/name, the form in which Coolify stores it"),
		},
		tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, image+examplesRepoBlock("main")),
			ExpectError: regexp.MustCompile(`Exactly one of these attributes must be configured`),
		},
		tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, ""),
			ExpectError: regexp.MustCompile(`Exactly one of these attributes must be configured`),
		},
		// A valid plan last: the destroy at the end runs with this config.
		tfresource.TestStep{Config: acctest.ApplicationConfig(project, image), PlanOnly: true, ExpectNonEmptyPlan: true},
	)
}

// testCheckApplicationMatchesAPI compares the state with a GET from the API.
func testCheckApplicationMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[applicationAddr].Primary.Attributes
		app, err := acctest.Client(t).GetApplication(t.Context(), attrs["uuid"])
		if err != nil {
			return err
		}
		want := map[string]string{"name": app.Name, "ports_exposes": app.PortsExposes, "limits.memory": app.LimitsMemory}
		switch {
		case app.BuildPack == "dockerimage":
			want["docker_image.image"], want["docker_image.tag"] = application.DerefString(app.DockerRegistryImageName), application.DerefString(app.DockerRegistryImageTag)
		case attrs["deploy_key.repository"] != "":
			want["deploy_key.repository"], want["deploy_key.branch"], want["deploy_key.build_pack"] = app.GitRepository, app.GitBranch, app.BuildPack
		case attrs["github_app.repository"] != "":
			want["github_app.repository"], want["github_app.branch"], want["github_app.build_pack"] = app.GitRepository, app.GitBranch, app.BuildPack
		case attrs["gitea_app.repository"] != "":
			want["gitea_app.repository"], want["gitea_app.branch"], want["gitea_app.build_pack"] = app.GitRepository, app.GitBranch, app.BuildPack
		case attrs["dockerfile.content"] != "":
			want["dockerfile.content"] = attrs["dockerfile.content"] // Coolify does not return it
		default:
			want["git_public.branch"], want["git_public.build_pack"] = app.GitBranch, app.BuildPack
			// Create stores a github.com URL as owner/repo; an update stores the URL as sent.
			if repo := attrs["git_public.repository"]; repo != app.GitRepository && application.NormalizedGitRepository(repo) != app.GitRepository {
				return fmt.Errorf("state repository %q, API repository %q", repo, app.GitRepository)
			}
		}
		if app.FQDN != nil { // Coolify returns a domain without its port
			first := regexp.MustCompile(`,.*`).ReplaceAllString(*app.FQDN, "")
			if got := regexp.MustCompile(`:\d+($|/)`).ReplaceAllString(attrs["domains.0"], "$1"); got != first {
				return fmt.Errorf("state domains.0 = %q, API %q", attrs["domains.0"], first)
			}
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
			_, err := acctest.Client(t).GetApplication(t.Context(), uuid)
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
