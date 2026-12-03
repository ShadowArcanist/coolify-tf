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

const githubAddr = "coolify_github_app.test"

func TestAccGithubApp_basic(t *testing.T)        { tfresource.Test(t, testGithubAppBasic(t)) }
func TestAccGithubApp_update(t *testing.T)       { tfresource.Test(t, testGithubAppUpdate(t)) }
func TestAccGithubApp_import(t *testing.T)       { tfresource.Test(t, testGithubAppImport(t)) }
func TestAccGithubApp_importPublic(t *testing.T) { tfresource.Test(t, testGithubAppImportPublic(t)) }
func TestAccGithubApp_disappears(t *testing.T)   { tfresource.Test(t, testGithubAppDisappears(t)) }
func TestAccGithubApp_validation(t *testing.T)   { tfresource.Test(t, testGithubAppValidation(t)) }
func TestAccGithubApp_writeOnly(t *testing.T)    { tfresource.Test(t, testGithubAppWriteOnly(t)) }

func TestGithubApp_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGithubAppBasic(t))
}

func TestGithubApp_update(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGithubAppUpdate(t))
}

func TestGithubApp_import(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGithubAppImport(t))
}

func TestGithubApp_importPublic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGithubAppImportPublic(t))
}

func TestGithubApp_disappears(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGithubAppDisappears(t))
}

func TestGithubApp_validation(t *testing.T) {
	emulator.New(t).ExpectRejections = true
	tfresource.UnitTest(t, testGithubAppValidation(t))
}

func TestGithubApp_writeOnly(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testGithubAppWriteOnly(t))
}

// TestGithubApp_replace: every change is an update in place.
func TestGithubApp_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, gitapp.NewGithubAppResource()))
}

func TestGithubApp_schema(t *testing.T) {
	secret := map[string]bool{"client_secret": true, "client_secret_wo": true, "webhook_secret": true, "webhook_secret_wo": true}
	for name, attr := range acctest.ResourceSchema(t, gitapp.NewGithubAppResource()).Attributes {
		if got := attr.IsSensitive(); got != secret[name] {
			t.Errorf("attribute %s: Sensitive = %t, want %t", name, got, secret[name])
		}
		if got, want := attr.IsWriteOnly(), name == "client_secret_wo" || name == "webhook_secret_wo"; got != want {
			t.Errorf("attribute %s: WriteOnly = %t, want %t", name, got, want)
		}
	}
}

// TestGithubApp_readBackFails: an app whose read-back fails after create stays in the state
// (tainted). The replace deletes it, and Coolify deletes the unused private key with it, so the
// first apply after fails; the next one creates the key and the app again.
func TestGithubApp_readBackFails(t *testing.T) {
	emu := emulator.New(t)
	emu.ExpectRejections = true
	key := acctest.NewTestKey(t).Private
	config := githubAppConfig(key, "", githubAppBody(tfacctest.RandomWithPrefix("tfacc"), ""))
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{Config: keyConfig("test", key)},
			{
				PreConfig:   emu.FailNextReadBack,
				Config:      config,
				ExpectError: regexp.MustCompile(`Error reading GitHub app after create`),
			},
			{Config: config, ExpectError: acctest.ErrorText("Private key not found or does not belong to your team.")},
			{
				Config: config,
				Check: func(*terraform.State) error {
					if n := emu.Count("github apps"); n != 1 {
						return fmt.Errorf("Coolify has %d GitHub apps, want 1 (the tainted one replaced)", n)
					}
					return nil
				},
			},
		},
	})
}

// githubAppConfig is the private key "test" (and "other" when otherKey is set) and the app "test".
func githubAppConfig(key, otherKey, body string) string {
	config := keyConfig("test", key)
	if otherKey != "" {
		config += keyConfig("other", otherKey)
	}
	return config + fmt.Sprintf(`
resource "coolify_github_app" "test" {
%s
}
`, body)
}

// githubAppBody has the required attributes with made-up values, the plain secrets and extra.
func githubAppBody(name, extra string) string {
	return fmt.Sprintf(`  name             = %q
  html_url         = "https://github.com"
  app_id           = 123456
  installation_id  = 7891011
  client_id        = "Iv1.tfacc000000000"
  client_secret    = "tfacc-client-secret"
  webhook_secret   = "tfacc-webhook-secret"
  private_key_uuid = coolify_private_key.test.uuid
%s`, name, extra)
}

func githubAppCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckGithubAppDestroyed(t),
		Steps:                    steps,
	}
}

// testGithubAppBasic: create with Coolify's defaults, read back, no changes on the second plan.
func testGithubAppBasic(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	return githubAppCase(t, tfresource.TestStep{
		Config: githubAppConfig(acctest.NewTestKey(t).Private, "", githubAppBody(name, "")),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(githubAddr, plancheck.ResourceActionCreate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("uuid"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
			statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("organization"), knownvalue.Null()),
			statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("api_url"), knownvalue.StringExact("https://api.github.com")),
			statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("custom_user"), knownvalue.StringExact("git")),
			statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("custom_port"), knownvalue.Int64Exact(22)),
			statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("app_id"), knownvalue.Int64Exact(123456)),
			statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("installation_id"), knownvalue.Int64Exact(7891011)),
			statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("is_system_wide"), knownvalue.Bool(false)),
			statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("client_secret"), knownvalue.StringExact("tfacc-client-secret")),
		},
		Check: testCheckGithubAppMatchesAPI(t),
	})
}

// testGithubAppUpdate: every attribute changes in place (same id). Without api_url, a new
// html_url gives a new api_url; removing organization clears it.
func testGithubAppUpdate(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	key, other := acctest.NewTestKey(t).Private, acctest.NewTestKey(t).Private
	sameID := statecheck.CompareValue(compare.ValuesSame())
	step := func(body string, action plancheck.ResourceActionType, checks ...statecheck.StateCheck) tfresource.TestStep {
		return tfresource.TestStep{
			Config: githubAppConfig(key, other, body),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(githubAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: append(checks, sameID.AddStateValue(githubAddr, tfjsonpath.New("id"))),
			Check:             testCheckGithubAppMatchesAPI(t),
		}
	}
	changed := fmt.Sprintf(`  name             = %q
  organization     = "tfacc-org"
  html_url         = "https://example.com"
  custom_user      = "gitter"
  custom_port      = 2222
  app_id           = 654321
  installation_id  = 1101987
  client_id        = "Iv1.tfacc111111111"
  client_secret    = "tfacc-client-secret-2"
  webhook_secret   = "tfacc-webhook-secret-2"
  private_key_uuid = coolify_private_key.other.uuid
  is_system_wide   = true
`, name+"-renamed")
	updated := step(changed, plancheck.ResourceActionUpdate,
		statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("organization"), knownvalue.StringExact("tfacc-org")),
		statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("api_url"), knownvalue.StringExact("https://example.com/api/v3")),
		statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("custom_port"), knownvalue.Int64Exact(2222)),
		statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("app_id"), knownvalue.Int64Exact(654321)),
		statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("is_system_wide"), knownvalue.Bool(true)),
	)
	updated.ConfigPlanChecks.PreApply = append(updated.ConfigPlanChecks.PreApply, plancheck.ExpectUnknownValue(githubAddr, tfjsonpath.New("api_url")))
	return githubAppCase(t,
		step(githubAppBody(name, ""), plancheck.ResourceActionCreate),
		updated,
		step(githubAppBody(name, `  api_url        = "https://www.example.com/api/v3"
  is_system_wide = false
`), plancheck.ResourceActionUpdate,
			statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("organization"), knownvalue.Null()),
			statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("api_url"), knownvalue.StringExact("https://www.example.com/api/v3")),
			statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("custom_port"), knownvalue.Int64Exact(2222)), // kept
			statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("is_system_wide"), knownvalue.Bool(false)),
		),
	)
}

// testGithubAppImport: import by id gives the created state, except what Coolify does not return.
func testGithubAppImport(t *testing.T) tfresource.TestCase {
	return githubAppCase(t,
		tfresource.TestStep{Config: githubAppConfig(acctest.NewTestKey(t).Private, "", githubAppBody(tfacctest.RandomWithPrefix("tfacc"), `  organization = "tfacc-org"`))},
		tfresource.TestStep{
			ResourceName:                         githubAddr,
			ImportState:                          true,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "id",
			ImportStateVerifyIgnore:              []string{"client_secret", "webhook_secret", "private_key_uuid"},
			ImportStateIdFunc:                    stateID(githubAddr),
		},
	)
}

// testGithubAppImportPublic: Coolify's public GitHub source (id 0) cannot be imported, so
// Terraform never deletes it.
func testGithubAppImportPublic(t *testing.T) tfresource.TestCase {
	key := acctest.NewTestKey(t).Private
	return githubAppCase(t,
		tfresource.TestStep{Config: keyConfig("test", key)},
		tfresource.TestStep{
			Config:        githubAppConfig(key, "", githubAppBody("Public GitHub", "")),
			ResourceName:  githubAddr,
			ImportState:   true,
			ImportStateId: "0",
			ExpectError:   acctest.ErrorText("The GitHub app with id 0 is Coolify's public source."),
		},
	)
}

// testGithubAppDisappears: an app deleted outside Terraform is created again. Coolify deletes its
// private key with it, so the key is created again too.
func testGithubAppDisappears(t *testing.T) tfresource.TestCase {
	return githubAppCase(t, tfresource.TestStep{
		Config: githubAppConfig(acctest.NewTestKey(t).Private, "", githubAppBody(tfacctest.RandomWithPrefix("tfacc"), "")),
		Check: func(s *terraform.State) error {
			id, err := stateIDNumber(s, githubAddr)
			if err != nil {
				return err
			}
			return acctest.Client(t).DeleteGithubApp(t.Context(), id)
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(githubAddr, plancheck.ResourceActionCreate),
				plancheck.ExpectResourceAction("coolify_private_key.test", plancheck.ResourceActionCreate),
			},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testGithubAppValidation: plan-time validation copies Coolify's rules, and Coolify's refusal of an
// unknown private key reaches the user.
func testGithubAppValidation(t *testing.T) tfresource.TestCase {
	key := acctest.NewTestKey(t).Private
	step := func(body, want string) tfresource.TestStep {
		return tfresource.TestStep{Config: githubAppConfig(key, "", body), ExpectError: acctest.ErrorText(want)}
	}
	name := tfacctest.RandomWithPrefix("tfacc")
	return githubAppCase(t,
		step(githubAppBody(" "+name, ""), "must not start or end with whitespace"),
		step(githubAppBody(name, `  organization = "org/team"`), "must not contain whitespace, /, ? or #"),
		step(githubAppBody(name, `  api_url = "api.github.com"`), "must be an http or https URL"),
		step(githubAppBody(name, `  custom_port = 0`), "value must be between 1 and 65535"),
		step(githubAppBody(name, `  client_secret_wo = "x"`), "Attribute \"client_secret_wo\" cannot be specified when \"client_secret\" is specified"),
		step(fmt.Sprintf(`  name             = %q
  html_url         = "https://github.com"
  app_id           = 1
  installation_id  = 1
  client_id        = "x"
  webhook_secret   = "x"
  private_key_uuid = coolify_private_key.test.uuid
`, name), "Exactly one of these attributes must be configured: [client_secret,client_secret_wo]"),
		tfresource.TestStep{
			Config: keyConfig("test", key) + fmt.Sprintf(`
resource "coolify_github_app" "test" {
%s
}
`, regexp.MustCompile(`private_key_uuid = .*`).ReplaceAllString(githubAppBody(name, ""), `private_key_uuid = "tfacc-no-such-key"`)),
			ExpectError: acctest.ErrorText("HTTP 404: Private key not found or does not belong to your team."),
		},
	)
}

// testGithubAppWriteOnly: the _wo secrets never reach the state; a new version sends them.
func testGithubAppWriteOnly(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	key := acctest.NewTestKey(t).Private
	body := func(version int) string {
		return fmt.Sprintf(`  name                      = %q
  html_url                  = "https://github.com"
  app_id                    = 1
  installation_id           = 2
  client_id                 = "Iv1.tfacc"
  client_secret_wo          = "secret-%[2]d"
  client_secret_wo_version  = %[2]d
  webhook_secret_wo         = "webhook-%[2]d"
  webhook_secret_wo_version = %[2]d
  private_key_uuid          = coolify_private_key.test.uuid
`, name, version)
	}
	step := func(version int, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: githubAppConfig(key, "", body(version)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(githubAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("client_secret"), knownvalue.Null()),
				statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("client_secret_wo"), knownvalue.Null()),
				statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("webhook_secret_wo"), knownvalue.Null()),
				statecheck.ExpectKnownValue(githubAddr, tfjsonpath.New("client_secret_wo_version"), knownvalue.Int64Exact(int64(version))),
			},
		}
	}
	return githubAppCase(t, step(1, plancheck.ResourceActionCreate), step(2, plancheck.ResourceActionUpdate))
}

// testCheckGithubAppMatchesAPI compares the state with the app in the list of the API.
func testCheckGithubAppMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := stateIDNumber(s, githubAddr)
		if err != nil {
			return err
		}
		apps, err := acctest.Client(t).ListGithubApps(t.Context())
		if err != nil {
			return err
		}
		for _, a := range apps {
			if a.ID != id {
				continue
			}
			return compareAttrs(s.RootModule().Resources[githubAddr].Primary.Attributes, map[string]string{
				"uuid": a.UUID, "name": a.Name, "organization": ptrString(a.Organization), "api_url": a.APIURL, "html_url": a.HTMLURL,
				"custom_user": a.CustomUser, "custom_port": strconv.FormatInt(a.CustomPort, 10), "app_id": ptrString(a.AppID),
				"installation_id": ptrString(a.InstallationID), "client_id": ptrString(a.ClientID),
				"is_system_wide": strconv.FormatBool(a.IsSystemWide),
			})
		}
		return fmt.Errorf("GitHub app %d not in the API list", id)
	}
}

// testCheckGithubAppDestroyed expects that no GitHub app of the final state is in the API list.
func testCheckGithubAppDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		apps, err := acctest.Client(t).ListGithubApps(t.Context())
		if err != nil {
			return err
		}
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_github_app" {
				continue
			}
			for _, a := range apps {
				if strconv.FormatInt(a.ID, 10) == rs.Primary.Attributes["id"] {
					return fmt.Errorf("GitHub app %d still exists after destroy", a.ID)
				}
			}
		}
		return nil
	}
}
