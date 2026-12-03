package gitapp_test

import (
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/gitapp"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

const gitlabAddr = "coolify_gitlab_app.test"

func TestAccGitlabApp_basic(t *testing.T)        { tfresource.Test(t, testGitlabAppBasic(t)) }
func TestAccGitlabApp_update(t *testing.T)       { tfresource.Test(t, testGitlabAppUpdate(t)) }
func TestAccGitlabApp_import(t *testing.T)       { tfresource.Test(t, testGitlabAppImport(t)) }
func TestAccGitlabApp_importPublic(t *testing.T) { tfresource.Test(t, testGitlabAppImportPublic(t)) }
func TestAccGitlabApp_disappears(t *testing.T)   { tfresource.Test(t, testGitlabAppDisappears(t)) }
func TestAccGitlabApp_validation(t *testing.T)   { tfresource.Test(t, testGitlabAppValidation(t)) }
func TestAccGitlabApp_writeOnly(t *testing.T)    { tfresource.Test(t, testGitlabAppWriteOnly(t)) }

func TestGitlabApp_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGitlabAppBasic(t))
}

func TestGitlabApp_update(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGitlabAppUpdate(t))
}

func TestGitlabApp_import(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGitlabAppImport(t))
}

func TestGitlabApp_importPublic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGitlabAppImportPublic(t))
}

func TestGitlabApp_disappears(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGitlabAppDisappears(t))
}

func TestGitlabApp_validation(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGitlabAppValidation(t))
}

func TestGitlabApp_writeOnly(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGitlabAppWriteOnly(t))
}

// TestGitlabApp_replace: every change is an update in place.
func TestGitlabApp_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, gitapp.NewGitlabAppResource()))
}

func TestGitlabApp_schema(t *testing.T) {
	secret := map[string]bool{"client_secret": true, "client_secret_wo": true, "webhook_token": true, "webhook_token_wo": true}
	for name, attr := range acctest.ResourceSchema(t, gitapp.NewGitlabAppResource()).Attributes {
		if got := attr.IsSensitive(); got != secret[name] {
			t.Errorf("attribute %s: Sensitive = %t, want %t", name, got, secret[name])
		}
		if got, want := attr.IsWriteOnly(), name == "client_secret_wo" || name == "webhook_token_wo"; got != want {
			t.Errorf("attribute %s: WriteOnly = %t, want %t", name, got, want)
		}
	}
}

// TestGitlabApp_readBackFails: an app whose read-back fails after create stays in the state
// (tainted) and is replaced on the next apply.
func TestGitlabApp_readBackFails(t *testing.T) {
	emu := emulator.New(t)
	emu.ExpectRejections = true
	emu.FailNextReadBack()
	config := gitlabAppConfig(tfacctest.RandomWithPrefix("tfacc"), "")
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{Config: config, ExpectError: regexp.MustCompile(`Error reading GitLab app after create`)},
			{
				Config: config,
				Check: func(*terraform.State) error {
					if n := emu.Count("gitlab apps"); n != 1 {
						return fmt.Errorf("Coolify has %d GitLab apps, want 1 (the tainted one replaced)", n)
					}
					return nil
				},
			},
		},
	})
}

// gitlabAppConfig is the app "test" with the name and the extra attributes.
func gitlabAppConfig(name, extra string) string {
	return fmt.Sprintf(`
resource "coolify_gitlab_app" "test" {
  name     = %q
  html_url = "https://gitlab.com"
%s
}
`, name, extra)
}

func gitlabAppCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckGitlabAppDestroyed(t),
		Steps:                    steps,
	}
}

// testGitlabAppBasic: create with only the required attributes, read back, no changes on the
// second plan.
func testGitlabAppBasic(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	return gitlabAppCase(t, tfresource.TestStep{
		Config: gitlabAppConfig(name, ""),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(gitlabAddr, plancheck.ResourceActionCreate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("uuid"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
			statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("api_url"), knownvalue.StringExact("https://gitlab.com/api/v4")),
			statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("custom_user"), knownvalue.StringExact("git")),
			statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("custom_port"), knownvalue.Int64Exact(22)),
			statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("group_name"), knownvalue.Null()),
			statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("webhook_token"), knownvalue.Null()),
			statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("is_system_wide"), knownvalue.Bool(false)),
		},
		Check: testCheckGitlabAppMatchesAPI(t),
	})
}

// testGitlabAppUpdate: every attribute changes in place (same id). Without api_url, a new
// html_url gives a new api_url; removing group_name, client_id and redirect_uri clears them.
func testGitlabAppUpdate(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	sameID := statecheck.CompareValue(compare.ValuesSame())
	step := func(config string, action plancheck.ResourceActionType, checks ...statecheck.StateCheck) tfresource.TestStep {
		return tfresource.TestStep{
			Config: config,
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(gitlabAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: append(checks, sameID.AddStateValue(gitlabAddr, tfjsonpath.New("id"))),
			Check:             testCheckGitlabAppMatchesAPI(t),
		}
	}
	updated := step(fmt.Sprintf(`
resource "coolify_gitlab_app" "test" {
  name           = %q
  html_url       = "https://example.com"
  custom_user    = "gitter"
  custom_port    = 2222
  group_name     = "tfacc-group"
  client_id      = "tfacc-client"
  client_secret  = "tfacc-client-secret"
  webhook_token  = "tfacc-webhook-token"
  redirect_uri   = "https://coolify.example.com/source/gitlab/callback"
  is_system_wide = true
}
`, name+"-renamed"), plancheck.ResourceActionUpdate,
		statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("api_url"), knownvalue.StringExact("https://example.com/api/v4")),
		statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("group_name"), knownvalue.StringExact("tfacc-group")),
		statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("is_system_wide"), knownvalue.Bool(true)),
	)
	updated.ConfigPlanChecks.PreApply = append(updated.ConfigPlanChecks.PreApply, plancheck.ExpectUnknownValue(gitlabAddr, tfjsonpath.New("api_url")))
	return gitlabAppCase(t,
		step(gitlabAppConfig(name, ""), plancheck.ResourceActionCreate),
		updated,
		step(gitlabAppConfig(name, `  api_url        = "https://www.example.com/api/v4"
  is_system_wide = false`), plancheck.ResourceActionUpdate,
			statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("api_url"), knownvalue.StringExact("https://www.example.com/api/v4")),
			statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("group_name"), knownvalue.Null()),
			statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("client_id"), knownvalue.Null()),
			statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("redirect_uri"), knownvalue.Null()),
			statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("custom_port"), knownvalue.Int64Exact(2222)), // kept
		),
	)
}

// testGitlabAppImport: import by id gives the created state, except the secrets.
func testGitlabAppImport(t *testing.T) tfresource.TestCase {
	return gitlabAppCase(t,
		tfresource.TestStep{Config: gitlabAppConfig(tfacctest.RandomWithPrefix("tfacc"), `  group_name    = "tfacc-group"
  client_secret = "tfacc-client-secret"`)},
		tfresource.TestStep{
			ResourceName:                         gitlabAddr,
			ImportState:                          true,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "id",
			ImportStateVerifyIgnore:              []string{"client_secret"},
			ImportStateIdFunc:                    stateID(gitlabAddr),
		},
	)
}

// testGitlabAppImportPublic: Coolify's public GitLab source (id 0) cannot be imported.
func testGitlabAppImportPublic(t *testing.T) tfresource.TestCase {
	return gitlabAppCase(t,
		tfresource.TestStep{Config: gitlabAppConfig(tfacctest.RandomWithPrefix("tfacc"), "")},
		tfresource.TestStep{
			Config:        gitlabAppConfig("Public GitLab", ""),
			ResourceName:  gitlabAddr,
			ImportState:   true,
			ImportStateId: "0",
			ExpectError:   acctest.ErrorText("The GitLab app with id 0 is Coolify's public source."),
		},
	)
}

// testGitlabAppDisappears: an app deleted outside Terraform is created again.
func testGitlabAppDisappears(t *testing.T) tfresource.TestCase {
	return gitlabAppCase(t, tfresource.TestStep{
		Config: gitlabAppConfig(tfacctest.RandomWithPrefix("tfacc"), ""),
		Check: func(s *terraform.State) error {
			id, err := stateIDNumber(s, gitlabAddr)
			if err != nil {
				return err
			}
			return acctest.Client(t).DeleteGitlabApp(t.Context(), id)
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(gitlabAddr, plancheck.ResourceActionCreate)},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testGitlabAppValidation: plan-time validation copies Coolify's rules.
func testGitlabAppValidation(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	step := func(config, want string) tfresource.TestStep {
		return tfresource.TestStep{Config: config, ExpectError: acctest.ErrorText(want)}
	}
	return gitlabAppCase(t,
		step(gitlabAppConfig(name+" ", ""), "must not start or end with whitespace"),
		step(fmt.Sprintf(`
resource "coolify_gitlab_app" "test" {
  name     = %q
  html_url = "https://gitlab.com/"
}
`, name), "must not end with /, because Coolify removes it"),
		step(gitlabAppConfig(name, `  group_name = ""`), "must be 1 to 255 characters"),
		step(gitlabAppConfig(name, `  redirect_uri = "callback"`), "must be an http or https URL"),
		step(gitlabAppConfig(name, `  webhook_token_wo = "x"`), "Attribute \"webhook_token_wo_version\" must be specified when \"webhook_token_wo\" is specified"),
		// A valid app, so the case ends with a config that applies.
		tfresource.TestStep{Config: gitlabAppConfig(name, "")},
	)
}

// testGitlabAppWriteOnly: the _wo secrets never reach the state; a new version sends them.
func testGitlabAppWriteOnly(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	step := func(version int, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: gitlabAppConfig(name, fmt.Sprintf(`  client_secret_wo         = "secret-%[1]d"
  client_secret_wo_version = %[1]d
  webhook_token_wo         = "token-%[1]d"
  webhook_token_wo_version = %[1]d`, version)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(gitlabAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("client_secret"), knownvalue.Null()),
				statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("client_secret_wo"), knownvalue.Null()),
				statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("webhook_token_wo"), knownvalue.Null()),
				statecheck.ExpectKnownValue(gitlabAddr, tfjsonpath.New("webhook_token_wo_version"), knownvalue.Int64Exact(int64(version))),
			},
		}
	}
	return gitlabAppCase(t, step(1, plancheck.ResourceActionCreate), step(2, plancheck.ResourceActionUpdate))
}

// testCheckGitlabAppMatchesAPI compares the state with the app in the list of the API.
func testCheckGitlabAppMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := stateIDNumber(s, gitlabAddr)
		if err != nil {
			return err
		}
		apps, err := acctest.Client(t).ListGitlabApps(t.Context())
		if err != nil {
			return err
		}
		for _, a := range apps {
			if a.ID != id {
				continue
			}
			return compareAttrs(s.RootModule().Resources[gitlabAddr].Primary.Attributes, map[string]string{
				"uuid": a.UUID, "name": a.Name, "api_url": a.APIURL, "html_url": a.HTMLURL, "custom_user": a.CustomUser,
				"custom_port": strconv.FormatInt(a.CustomPort, 10), "group_name": ptrString(a.GroupName),
				"client_id": ptrString(a.ClientID), "redirect_uri": ptrString(a.RedirectURI),
				"is_system_wide": strconv.FormatBool(a.IsSystemWide),
			})
		}
		return fmt.Errorf("GitLab app %d not in the API list", id)
	}
}

// testCheckGitlabAppDestroyed expects that no GitLab app of the final state is in the API list.
func testCheckGitlabAppDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		apps, err := acctest.Client(t).ListGitlabApps(t.Context())
		if err != nil {
			return err
		}
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_gitlab_app" {
				continue
			}
			for _, a := range apps {
				if strconv.FormatInt(a.ID, 10) == rs.Primary.Attributes["id"] {
					return fmt.Errorf("GitLab app %d still exists after destroy", a.ID)
				}
			}
		}
		return nil
	}
}
