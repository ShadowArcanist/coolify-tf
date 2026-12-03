package secretmanager_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/secretmanager"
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

// The secret manager tests run the same cases for each parent kind: TestAcc<Kind>SecretManager_<case>
// against a real Coolify, Test<Kind>SecretManager_<case> against the Coolify emulator. Coolify checks
// every integration token with its secret manager, so the real runs need a Doppler, Infisical or
// Vault token in the variables below; CI sets them for the group "apps" with OpenBao (the Vault API)
// on the runner (.github/scripts/ci-services.sh). Setting a source does not contact the secret manager; only the keys data source does,
// so it also needs the place of real secrets and one of their keys. The emulator runs every case
// with a Vault token and the other types in _providers.
const (
	// envType is the type of the integration token: doppler, infisical or vault.
	envType = "COOLIFY_TEST_SECRET_MANAGER_TYPE"
	// envToken is the secret: a Doppler service (dp.st.) or service account (dp.sa.) token, the client
	// secret of an Infisical machine identity, or a Vault token.
	envToken = "COOLIFY_TEST_SECRET_MANAGER_TOKEN"
	// envBaseURL is the URL of an Infisical or Vault server. Coolify refuses a private address unless
	// its host or address is in the instance's allowed internal targets (webhook_allowed_internal_hosts).
	envBaseURL = "COOLIFY_TEST_SECRET_MANAGER_BASE_URL"
	// envClientID is the client ID of the Infisical machine identity.
	envClientID = "COOLIFY_TEST_SECRET_MANAGER_CLIENT_ID"
	// envSettings is the place of the secrets as a JSON object, e.g. {"mount":"secret","path":"web"}
	// for Vault or {"project":"web","config":"prd"} for a Doppler service account token; empty for a
	// Doppler service token.
	envSettings = "COOLIFY_TEST_SECRET_MANAGER_SETTINGS"
	// envKey is a key of the secrets at that place.
	envKey = "COOLIFY_TEST_SECRET_MANAGER_KEY"
)

// emulatorKeys are the keys of every secret manager of the emulator.
var emulatorKeys = []string{"API_KEY", "DB_PASSWORD", "db-password"}

// target is the secret manager of one run, and the prefix of its names.
type target struct {
	prefix, typ, token, baseURL, clientID, key string
	settings                                   map[string]string
}

// newTarget reads the secret manager from the environment and skips the test without one.
func newTarget(t *testing.T) target {
	t.Helper()
	tg := target{prefix: tfacctest.RandomWithPrefix("tfacc"), typ: os.Getenv(envType), token: os.Getenv(envToken),
		baseURL: os.Getenv(envBaseURL), clientID: os.Getenv(envClientID), key: os.Getenv(envKey), settings: map[string]string{}}
	if tg.typ == "" || tg.token == "" {
		t.Skipf("%s and %s are not set: Coolify checks the integration token with the secret manager", envType, envToken)
	}
	if raw := os.Getenv(envSettings); raw != "" {
		if err := json.Unmarshal([]byte(raw), &tg.settings); err != nil {
			t.Fatalf("%s: %v", envSettings, err)
		}
	}
	return tg
}

// newEmulator starts the emulator with the localhost server and a secret manager of the type that
// accepts the secret and has emulatorKeys, and sets the variables above as for a real run.
func newEmulator(t *testing.T, typ, secret string, settings map[string]string) *emulator.Emulator {
	t.Helper()
	emu := acctest.NewDestinationTestEmulator(t)
	emu.AcceptIntegrationToken(secret)
	emu.SetSecretManagerKeys(secret, emulatorKeys...)
	raw, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	baseURL := map[string]string{"infisical": "https://infisical.example.com", "vault": "https://vault.example.com"}[typ]
	clientID := map[string]string{"infisical": "tfacc-client"}[typ]
	for name, value := range map[string]string{envType: typ, envToken: secret, envBaseURL: baseURL, envClientID: clientID,
		envSettings: string(raw), envKey: emulatorKeys[0]} {
		t.Setenv(name, value)
	}
	return emu
}

// newVaultEmulator is the emulator of most cases: a Vault token with the secrets at secret/tfacc/web.
func newVaultEmulator(t *testing.T) *emulator.Emulator {
	t.Helper()
	return newEmulator(t, "vault", "tfacc-vault-token", map[string]string{"mount": "secret", "path": "tfacc/web"})
}

// tokenConfig is the integration token resource "<name>" of the target.
func (tg target) tokenConfig(name string) string {
	var extra string
	if tg.baseURL != "" {
		extra += fmt.Sprintf("  base_url  = %q\n", tg.baseURL)
	}
	if tg.clientID != "" {
		extra += fmt.Sprintf("  client_id = %q\n", tg.clientID)
	}
	return fmt.Sprintf(`
resource "coolify_integration_token" %q {
  type  = %q
  name  = "%s-%s"
  token = %q
%s}
`, name, tg.typ, tg.prefix, name, tg.token, extra)
}

// settingsBlock is the settings attribute of the type, or "" without settings.
func settingsBlock(typ string, settings map[string]string) string {
	if len(settings) == 0 {
		return ""
	}
	var lines string
	for _, name := range slices.Sorted(maps.Keys(settings)) {
		lines += fmt.Sprintf("    %s = %q\n", name, settings[name])
	}
	return fmt.Sprintf("  %s = {\n%s  }\n", typ, lines)
}

// otherSettings are other settings of the same type, for an update: Coolify does not check them.
func otherSettings(typ string, settings map[string]string) map[string]string {
	if len(settings) == 0 {
		return settings // a Doppler service token has none
	}
	other := maps.Clone(settings)
	switch typ {
	case "doppler":
		other["config"] = "tfacc-other"
	case "infisical":
		other["secret_path"] = "/tfacc-other"
	case "vault":
		other["path"] = "tfacc/other"
	}
	return other
}

// parentType describes one secret manager source resource for the shared cases.
type parentType struct {
	name   string // "application": coolify_application_secret_manager
	attr   string // e.g. application_uuid
	expr   string // e.g. coolify_application.test.uuid
	hcl    func(prefix, extra string) string
	newRes func() resource.Resource
	path   string // API path of the parent, %s for its uuid
}

var (
	applicationType = parentType{name: "application", attr: "application_uuid", expr: "coolify_application.test.uuid",
		hcl:    func(p, extra string) string { return acctest.ApplicationConfig(p, acctest.NginxBlock("")+extra) },
		newRes: secretmanager.NewApplicationSecretManagerResource, path: "/applications/%s"}
	serviceType = parentType{name: "service", attr: "service_uuid", expr: "coolify_service.test.uuid",
		hcl:    func(p, extra string) string { return acctest.ServiceConfig(p, "  type = \"it-tools\"\n"+extra) },
		newRes: secretmanager.NewServiceSecretManagerResource, path: "/services/%s"}
	databaseType = parentType{name: "database", attr: "database_uuid", expr: "coolify_postgresql.test.uuid",
		hcl:    func(p, extra string) string { return acctest.DatabaseConfig("coolify_postgresql", p, extra) },
		newRes: secretmanager.NewDatabaseSecretManagerResource, path: "/databases/%s"}
)

// tokenFirst makes the parent depend on the token, so a destroy deletes the parent (and its source)
// before the token, which Coolify refuses to delete while a source uses it.
const tokenFirst = "  depends_on = [coolify_integration_token.test]\n"

func (k parentType) addr() string { return "coolify_" + k.name + "_secret_manager.test" }

func (k parentType) parentPath(uuid string) string { return fmt.Sprintf(k.path, uuid) }

// source is the resource "test" of the parent "test" with the token expression and the attribute lines in body.
func (k parentType) source(token, body string) string { return k.sourceOf(k.expr, token, body) }

// sourceOf is the resource "test" of the parent expression.
func (k parentType) sourceOf(parent, token, body string) string {
	return fmt.Sprintf(`
resource "coolify_%s_secret_manager" "test" {
  %s = %s
  integration_token_uuid = %s
%s}
`, k.name, k.attr, parent, token, body)
}

// config is the parent, the token "test" and the source with the target's settings.
func (k parentType) config(tg target) string {
	return k.hcl(tg.prefix, tokenFirst) + tg.tokenConfig("test") +
		k.source("coolify_integration_token.test.uuid", settingsBlock(tg.typ, tg.settings))
}

func (k parentType) testCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             k.checkDestroyed(t),
		Steps:                    steps,
	}
}

func emulatorTest(t *testing.T, k parentType, testCase func(*testing.T, parentType) tfresource.TestCase) {
	t.Helper()
	newVaultEmulator(t)
	tfresource.UnitTest(t, testCase(t, k))
}

func TestAccApplicationSecretManager_basic(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testSourceBasic(t, applicationType))
}
func TestAccApplicationSecretManager_update(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testSourceUpdate(t, applicationType))
}
func TestAccApplicationSecretManager_replace(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testSourceReplace(t, applicationType))
}
func TestAccApplicationSecretManager_import(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testSourceImport(t, applicationType))
}
func TestAccApplicationSecretManager_disappears(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testSourceDisappears(t, applicationType))
}
func TestAccApplicationSecretManager_validation(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testSourceValidation(t, applicationType))
}
func TestAccApplicationSecretManager_errors(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testSourceErrors(t, applicationType))
}
func TestAccServiceSecretManager_basic(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testSourceBasic(t, serviceType))
}
func TestAccServiceSecretManager_import(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testSourceImport(t, serviceType))
}
func TestAccServiceSecretManager_disappears(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testSourceDisappears(t, serviceType))
}
func TestAccDatabaseSecretManager_basic(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testSourceBasic(t, databaseType))
}
func TestAccDatabaseSecretManager_import(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testSourceImport(t, databaseType))
}
func TestAccDatabaseSecretManager_disappears(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testSourceDisappears(t, databaseType))
}

func TestApplicationSecretManager_basic(t *testing.T) {
	emulatorTest(t, applicationType, testSourceBasic)
}
func TestApplicationSecretManager_update(t *testing.T) {
	emulatorTest(t, applicationType, testSourceUpdate)
}
func TestApplicationSecretManager_replace(t *testing.T) {
	emulatorTest(t, applicationType, testSourceReplace)
}
func TestApplicationSecretManager_import(t *testing.T) {
	emulatorTest(t, applicationType, testSourceImport)
}
func TestApplicationSecretManager_disappears(t *testing.T) {
	emulatorTest(t, applicationType, testSourceDisappears)
}
func TestApplicationSecretManager_validation(t *testing.T) {
	newVaultEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testSourceValidation(t, applicationType))
}
func TestApplicationSecretManager_errors(t *testing.T) {
	newVaultEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testSourceErrors(t, applicationType))
}
func TestServiceSecretManager_basic(t *testing.T)  { emulatorTest(t, serviceType, testSourceBasic) }
func TestServiceSecretManager_import(t *testing.T) { emulatorTest(t, serviceType, testSourceImport) }
func TestServiceSecretManager_disappears(t *testing.T) {
	emulatorTest(t, serviceType, testSourceDisappears)
}
func TestDatabaseSecretManager_basic(t *testing.T)  { emulatorTest(t, databaseType, testSourceBasic) }
func TestDatabaseSecretManager_import(t *testing.T) { emulatorTest(t, databaseType, testSourceImport) }
func TestDatabaseSecretManager_disappears(t *testing.T) {
	emulatorTest(t, databaseType, testSourceDisappears)
}

// TestSecretManager_replaceSchema: only another parent creates a new source.
func TestSecretManager_replaceSchema(t *testing.T) {
	for _, k := range []parentType{applicationType, serviceType, databaseType} {
		t.Run(k.name, func(t *testing.T) {
			acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, k.newRes()), k.attr)
		})
	}
}

// settingsChecks expect the settings in the attribute of the type and no other settings attribute.
func settingsChecks(addr, typ string, settings map[string]string) []statecheck.StateCheck {
	var checks []statecheck.StateCheck
	for _, p := range []string{"doppler", "infisical", "vault"} {
		if p != typ || len(settings) == 0 {
			checks = append(checks, statecheck.ExpectKnownValue(addr, tfjsonpath.New(p), knownvalue.Null()))
			continue
		}
		want := map[string]knownvalue.Check{}
		for _, name := range map[string][]string{"doppler": {"project", "config"}, "infisical": {"project_id", "environment", "secret_path"},
			"vault": {"mount", "path"}}[p] {
			want[name] = knownvalue.Null()
			if v, ok := settings[name]; ok {
				want[name] = knownvalue.StringExact(v)
			}
		}
		checks = append(checks, statecheck.ExpectKnownValue(addr, tfjsonpath.New(p), knownvalue.ObjectExact(want)))
	}
	return checks
}

// testSourceBasic: link the token with the place of the secrets, read back, no changes on the second plan.
func testSourceBasic(t *testing.T, k parentType) tfresource.TestCase {
	tg := newTarget(t)
	return k.testCase(t, tfresource.TestStep{
		Config: k.config(tg),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), plancheck.ResourceActionCreate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: append(settingsChecks(k.addr(), tg.typ, tg.settings),
			statecheck.CompareValuePairs(k.addr(), tfjsonpath.New(k.attr), strings.TrimSuffix(k.expr, ".uuid"), tfjsonpath.New("uuid"), compare.ValuesSame()),
			statecheck.CompareValuePairs(k.addr(), tfjsonpath.New("integration_token_uuid"),
				"coolify_integration_token.test", tfjsonpath.New("uuid"), compare.ValuesSame())),
		Check: testCheckSourceMatchesAPI(t, k, tg.typ),
	})
}

// testSourceUpdate: another token and other settings change the source in place.
func testSourceUpdate(t *testing.T, k parentType) tfresource.TestCase {
	tg := newTarget(t)
	tokens := k.hcl(tg.prefix, tokenFirst) + tg.tokenConfig("test") + tg.tokenConfig("other")
	step := func(token string, settings map[string]string, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: tokens + k.source("coolify_integration_token."+token+".uuid", settingsBlock(tg.typ, settings)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: append(settingsChecks(k.addr(), tg.typ, settings),
				statecheck.CompareValuePairs(k.addr(), tfjsonpath.New("integration_token_uuid"),
					"coolify_integration_token."+token, tfjsonpath.New("uuid"), compare.ValuesSame())),
			Check: testCheckSourceMatchesAPI(t, k, tg.typ),
		}
	}
	return k.testCase(t,
		step("test", tg.settings, plancheck.ResourceActionCreate),
		step("other", otherSettings(tg.typ, tg.settings), plancheck.ResourceActionUpdate),
		step("test", tg.settings, plancheck.ResourceActionUpdate),
	)
}

// testSourceReplace: another parent is another source; the old parent has none after it. Only for
// applications: the config adds a second application "other".
func testSourceReplace(t *testing.T, k parentType) tfresource.TestCase {
	tg := newTarget(t)
	appBlock := strings.SplitN(acctest.ApplicationConfig("", acctest.NginxBlock("")+tokenFirst), `resource "coolify_application" "test"`, 2)[1]
	twoApps := k.hcl(tg.prefix, tokenFirst) + `resource "coolify_application" "other"` + appBlock + tg.tokenConfig("test")
	settings := settingsBlock(tg.typ, tg.settings)
	var firstUUID string
	return k.testCase(t,
		tfresource.TestStep{
			Config: twoApps + k.sourceOf("coolify_application.test.uuid", "coolify_integration_token.test.uuid", settings),
			Check: func(s *terraform.State) error {
				firstUUID = s.RootModule().Resources["coolify_application.test"].Primary.Attributes["uuid"]
				return nil
			},
		},
		tfresource.TestStep{
			Config: twoApps + k.sourceOf("coolify_application.other.uuid", "coolify_integration_token.test.uuid", settings),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), plancheck.ResourceActionDestroyBeforeCreate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.CompareValuePairs(k.addr(), tfjsonpath.New(k.attr), "coolify_application.other", tfjsonpath.New("uuid"), compare.ValuesSame()),
			},
			Check: func(s *terraform.State) error {
				src, err := acctest.Client(t).GetSecretManagerSource(t.Context(), k.parentPath(firstUUID))
				if err != nil {
					return err
				}
				if src.Linked {
					return fmt.Errorf("the first application still has a source")
				}
				return nil
			},
		},
	)
}

// testSourceImport: import by the parent's uuid gives the same state.
func testSourceImport(t *testing.T, k parentType) tfresource.TestCase {
	tg := newTarget(t)
	return k.testCase(t,
		tfresource.TestStep{Config: k.config(tg)},
		tfresource.TestStep{
			ResourceName:                         k.addr(),
			ImportState:                          true,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: k.attr,
			ImportStateIdFunc: func(s *terraform.State) (string, error) {
				return s.RootModule().Resources[k.addr()].Primary.Attributes[k.attr], nil
			},
		},
		tfresource.TestStep{
			ResourceName:  k.addr(),
			ImportState:   true,
			ImportStateId: "a/b",
			ExpectError:   acctest.ErrorText("Expected the uuid of the " + k.name + `, got "a/b".`),
		},
	)
}

// testSourceDisappears: a source removed in Coolify is created again.
func testSourceDisappears(t *testing.T, k parentType) tfresource.TestCase {
	tg := newTarget(t)
	return k.testCase(t, tfresource.TestStep{
		Config: k.config(tg),
		Check: func(s *terraform.State) error {
			return acctest.Client(t).RemoveSecretManagerSource(t.Context(), k.parentPath(s.RootModule().Resources[k.addr()].Primary.Attributes[k.attr]))
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), plancheck.ResourceActionCreate)},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testSourceValidation: plan-time validation, and Coolify's answer for a token that the team does not
// have. It needs no secret manager, so it runs in CI.
func testSourceValidation(t *testing.T, k parentType) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	invalid := func(body, message string) tfresource.TestStep {
		return tfresource.TestStep{Config: k.hcl(prefix, "") + k.source(`"tfacc-token"`, body), ExpectError: regexp.MustCompile(message)}
	}
	return k.testCase(t,
		invalid("  vault = {\n    mount = \"secret\"\n    path = \"web\"\n  }\n  infisical = {\n    project_id = \"p\"\n    environment = \"prod\"\n  }\n",
			`These attributes cannot be configured together`),
		invalid("  vault = {\n    mount = \" secret\"\n    path = \"web\"\n  }\n", `must not start or end with whitespace`),
		invalid("  vault = {\n    mount = \"secret\"\n    path = \"\"\n  }\n", `string length must be at least 1`),
		invalid("  vault = {\n    mount = \"secret\"\n  }\n", `attribute "path" is required`),
		tfresource.TestStep{Config: k.hcl(prefix, "") + k.source(`""`, ""), ExpectError: regexp.MustCompile(`string length must be at least 1`)},
		tfresource.TestStep{
			Config:      k.hcl(prefix, "") + k.source(`"tfacc-missing-token"`, ""),
			ExpectError: acctest.ErrorText("Secret manager integration token not found."),
		},
	)
}

// testSourceErrors: settings of another type than the token's are refused before Coolify ignores them,
// and an existing source is not taken over.
func testSourceErrors(t *testing.T, k parentType) tfresource.TestCase {
	tg := newTarget(t)
	wrong := map[string]string{"doppler": "  vault = {\n    mount = \"secret\"\n    path = \"web\"\n  }\n",
		"infisical": "  vault = {\n    mount = \"secret\"\n    path = \"web\"\n  }\n",
		"vault":     "  infisical = {\n    project_id = \"p\"\n    environment = \"prod\"\n  }\n"}[tg.typ]
	base := k.hcl(tg.prefix, tokenFirst) + tg.tokenConfig("test")
	return k.testCase(t,
		tfresource.TestStep{
			Config:      base + k.source("coolify_integration_token.test.uuid", wrong),
			ExpectError: regexp.MustCompile(`has the type\s+` + tg.typ),
		},
		tfresource.TestStep{
			Config: base,
			Check: func(s *terraform.State) error {
				attrs := s.RootModule().Resources[strings.TrimSuffix(k.expr, ".uuid")].Primary.Attributes
				var settings map[string]string
				if len(tg.settings) > 0 {
					settings = tg.settings
				}
				_, err := acctest.Client(t).SetSecretManagerSource(t.Context(), k.parentPath(attrs["uuid"]), client.SetSecretManagerSourceRequest{
					IntegrationTokenUUID: s.RootModule().Resources["coolify_integration_token.test"].Primary.Attributes["uuid"],
					Settings:             settings,
				})
				return err
			},
		},
		tfresource.TestStep{
			Config:      k.config(tg),
			ExpectError: acctest.ErrorText("already has a secret manager source"),
		},
		// Remove the source again, so that the token can be deleted at the end.
		tfresource.TestStep{
			Config: base,
			Check: func(s *terraform.State) error {
				attrs := s.RootModule().Resources[strings.TrimSuffix(k.expr, ".uuid")].Primary.Attributes
				return acctest.Client(t).RemoveSecretManagerSource(t.Context(), k.parentPath(attrs["uuid"]))
			},
		},
	)
}

// TestApplicationSecretManager_providers: each type of token with its settings, read back and imported.
// Emulator only: a real run has one secret manager.
func TestApplicationSecretManager_providers(t *testing.T) {
	for name, c := range map[string]struct {
		typ, secret string
		settings    map[string]string
	}{
		"doppler service token":         {"doppler", "dp.st.tfacc", nil},
		"doppler service account token": {"doppler", "dp.sa.tfacc", map[string]string{"project": "web", "config": "prd"}},
		"infisical":                     {"infisical", "tfacc-infisical-secret", map[string]string{"project_id": "p1", "environment": "prod"}},
		"infisical with path":           {"infisical", "tfacc-infisical-secret", map[string]string{"project_id": "p1", "environment": "prod", "secret_path": "/web"}},
		"vault":                         {"vault", "tfacc-vault-token", map[string]string{"mount": "kv", "path": "web"}},
	} {
		t.Run(name, func(t *testing.T) {
			newEmulator(t, c.typ, c.secret, c.settings)
			k := applicationType
			tg := newTarget(t)
			tfresource.UnitTest(t, k.testCase(t,
				tfresource.TestStep{
					Config:            k.config(tg),
					ConfigStateChecks: settingsChecks(k.addr(), c.typ, c.settings),
					Check:             testCheckSourceMatchesAPI(t, k, c.typ),
				},
				tfresource.TestStep{
					ResourceName:                         k.addr(),
					ImportState:                          true,
					ImportStateVerify:                    true,
					ImportStateVerifyIdentifierAttribute: k.attr,
					ImportStateIdFunc: func(s *terraform.State) (string, error) {
						return s.RootModule().Resources[k.addr()].Primary.Attributes[k.attr], nil
					},
				},
			))
		})
	}
}

// TestApplicationSecretManager_ignoredSettings: Coolify ignores the doppler settings of a Doppler
// service token; the create fails and removes the source again. A missing setting is Coolify's 422.
func TestApplicationSecretManager_ignoredSettings(t *testing.T) {
	newEmulator(t, "doppler", "dp.st.tfacc", nil).ExpectRejections = true
	k := applicationType
	tg := newTarget(t)
	base := k.hcl(tg.prefix, tokenFirst) + tg.tokenConfig("test")
	tfresource.UnitTest(t, k.testCase(t,
		tfresource.TestStep{
			Config:      base + k.source("coolify_integration_token.test.uuid", settingsBlock("doppler", map[string]string{"project": "web", "config": "prd"})),
			ExpectError: acctest.ErrorText("is a Doppler service token (dp.st.)"),
		},
		tfresource.TestStep{
			Config: base,
			Check: func(s *terraform.State) error {
				src, err := acctest.Client(t).GetSecretManagerSource(t.Context(),
					k.parentPath(s.RootModule().Resources["coolify_application.test"].Primary.Attributes["uuid"]))
				if err != nil {
					return err
				}
				if src.Linked {
					return fmt.Errorf("the failed create left a source")
				}
				return nil
			},
		},
	))
}

// TestApplicationSecretManager_missingSettings: a Vault token without vault answers Coolify's 422
// after the plan-time check found the type of the token.
func TestApplicationSecretManager_missingSettings(t *testing.T) {
	newVaultEmulator(t).ExpectRejections = true
	k := applicationType
	tg := newTarget(t)
	tfresource.UnitTest(t, k.testCase(t,
		tfresource.TestStep{
			Config:      k.hcl(tg.prefix, tokenFirst) + tg.tokenConfig("test") + k.source("coolify_integration_token.test.uuid", ""),
			ExpectError: acctest.ErrorText("has the type vault: set vault to the place of the secrets."),
		},
	))
}

// TestSecretManager_tokenInUse: Coolify refuses to delete a token while a source uses it.
func TestSecretManager_tokenInUse(t *testing.T) {
	newVaultEmulator(t).ExpectRejections = true
	k := applicationType
	tg := newTarget(t)
	tfresource.UnitTest(t, k.testCase(t,
		tfresource.TestStep{
			Config: k.config(tg),
			Check: func(s *terraform.State) error {
				err := acctest.Client(t).DeleteIntegrationToken(t.Context(), s.RootModule().Resources["coolify_integration_token.test"].Primary.Attributes["uuid"])
				if err == nil || !strings.Contains(err.Error(), "used by one or more resources as a secret manager source") {
					return fmt.Errorf("delete of the token: %v, want 409", err)
				}
				return nil
			},
		},
	))
}

// testCheckSourceMatchesAPI compares the state with the source that Coolify returns.
func testCheckSourceMatchesAPI(t *testing.T, k parentType, typ string) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[k.addr()].Primary.Attributes
		src, err := acctest.Client(t).GetSecretManagerSource(t.Context(), k.parentPath(attrs[k.attr]))
		if err != nil {
			return err
		}
		if !src.Linked || src.IntegrationTokenUUID == nil || *src.IntegrationTokenUUID != attrs["integration_token_uuid"] {
			return fmt.Errorf("API source %+v, state token %s", src, attrs["integration_token_uuid"])
		}
		if src.Provider == nil || *src.Provider != typ {
			return fmt.Errorf("API provider %v, want %s", src.Provider, typ)
		}
		for name, value := range src.Settings {
			if got := attrs[typ+"."+name]; got != fmt.Sprint(value) {
				return fmt.Errorf("state %s.%s = %q, API %q", typ, name, got, value)
			}
		}
		for name, value := range attrs {
			if setting, ok := strings.CutPrefix(name, typ+"."); ok && setting != "%" && value != "" {
				if _, inAPI := src.Settings[setting]; !inAPI {
					return fmt.Errorf("state %s = %q, not in the API", name, value)
				}
			}
		}
		return nil
	}
}

// checkDestroyed: after destroy the parent has no source (or is gone).
func (k parentType) checkDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_"+k.name+"_secret_manager" {
				continue
			}
			src, err := acctest.Client(t).GetSecretManagerSource(t.Context(), k.parentPath(rs.Primary.Attributes[k.attr]))
			if client.IsNotFound(err) {
				continue
			}
			if err != nil {
				return err
			}
			if src.Linked {
				return fmt.Errorf("%s still has a secret manager source", rs.Primary.Attributes[k.attr])
			}
		}
		return nil
	}
}
