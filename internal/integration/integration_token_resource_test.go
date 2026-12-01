package integration_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/coollabsio/coolify-terraform/internal/emulator"
	"github.com/coollabsio/coolify-terraform/internal/integration"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The integration token tests follow the project tests: TestAccIntegrationToken_<case> runs against
// a real Coolify, TestIntegrationToken_<case> against the Coolify emulator. Coolify checks every
// token with its provider before it stores it, so the real runs need a Cloudflare API token
// (acctest.CloudflareTarget) and skip without one; only _validation runs in CI. Doppler, Infisical
// and Vault tokens are tested against the emulator only: Coolify refuses private addresses of a
// self-hosted secret manager, so CI cannot start one.

const tokenAddr = "coolify_integration_token.test"

func TestAccIntegrationToken_basic(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")
	tfresource.Test(t, testIntegrationTokenBasic(t))
}
func TestAccIntegrationToken_update(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")
	tfresource.Test(t, testIntegrationTokenUpdate(t))
}
func TestAccIntegrationToken_import(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")
	tfresource.Test(t, testIntegrationTokenImport(t))
}
func TestAccIntegrationToken_disappears(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testIntegrationTokenDisappears(t))
}
func TestAccIntegrationToken_validation(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testIntegrationTokenValidation(t))
}
func TestAccIntegrationToken_writeOnly(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testIntegrationTokenWriteOnly(t, nil))
}

func TestIntegrationToken_basic(t *testing.T) {
	acctest.NewCloudflareTestEmulator(t)
	tfresource.UnitTest(t, testIntegrationTokenBasic(t))
}

func TestIntegrationToken_update(t *testing.T) {
	acctest.NewCloudflareTestEmulator(t)
	tfresource.UnitTest(t, testIntegrationTokenUpdate(t))
}

func TestIntegrationToken_import(t *testing.T) {
	acctest.NewCloudflareTestEmulator(t)
	tfresource.UnitTest(t, testIntegrationTokenImport(t))
}

func TestIntegrationToken_disappears(t *testing.T) {
	acctest.NewCloudflareTestEmulator(t)
	tfresource.UnitTest(t, testIntegrationTokenDisappears(t))
}

func TestIntegrationToken_validation(t *testing.T) {
	acctest.NewCloudflareTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testIntegrationTokenValidation(t))
}

func TestIntegrationToken_writeOnly(t *testing.T) {
	emu := acctest.NewCloudflareTestEmulator(t)
	tfresource.UnitTest(t, testIntegrationTokenWriteOnly(t, emu))
}

// TestIntegrationToken_replace: only the type replaces the token; a new type creates a new token.
// Emulator only: it needs a token of a second provider.
func TestIntegrationToken_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, integration.NewIntegrationTokenResource()), "type")
	emu := acctest.NewCloudflareTestEmulator(t)
	emu.AcceptIntegrationToken("dp.st.tfacc")
	token, _ := acctest.CloudflareTarget(t)
	name := tfacctest.RandomWithPrefix("tfacc")
	tfresource.UnitTest(t, testCase(t,
		tfresource.TestStep{Config: acctest.CloudflareTokenConfig(name, token)},
		tfresource.TestStep{
			Config: tokenConfig(name, `type = "doppler"`, `token = "dp.st.tfacc"`),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(tokenAddr, plancheck.ResourceActionDestroyBeforeCreate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				expect("capabilities", knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("secrets")})),
				expect("automatic_dns", knownvalue.Null()),
				expect("proxied_dns", knownvalue.Null()),
			},
			Check: testCheckIntegrationTokenMatchesAPI(t),
		},
	))
}

// TestIntegrationToken_readBackFails checks that a token whose read-back fails after create stays
// in the state (tainted) and is replaced on the next apply.
func TestIntegrationToken_readBackFails(t *testing.T) {
	emu := acctest.NewCloudflareTestEmulator(t)
	emu.ExpectRejections = true
	emu.FailNextReadBack()
	token, _ := acctest.CloudflareTarget(t)
	config := acctest.CloudflareTokenConfig(tfacctest.RandomWithPrefix("tfacc"), token)
	tfresource.UnitTest(t, testCase(t,
		tfresource.TestStep{Config: config, ExpectError: regexp.MustCompile(`Error reading integration token after create`)},
		tfresource.TestStep{
			Config: config,
			Check: func(*terraform.State) error {
				if n := emu.Count("integration tokens"); n != 1 {
					return fmt.Errorf("Coolify has %d integration tokens, want 1 (the tainted one replaced)", n)
				}
				return nil
			},
		},
	))
}

func TestIntegrationToken_schema(t *testing.T) {
	for name, attr := range acctest.ResourceSchema(t, integration.NewIntegrationTokenResource()).Attributes {
		if got, want := attr.IsSensitive(), name == "token" || name == "token_wo"; got != want {
			t.Errorf("attribute %s: Sensitive = %t, want %t", name, got, want)
		}
		if got, want := attr.IsWriteOnly(), strings.HasSuffix(name, "_wo"); got != want {
			t.Errorf("attribute %s: WriteOnly = %t, want %t", name, got, want)
		}
	}
}

// TestIntegrationToken_secretManagers: Doppler, Infisical and Vault tokens with their settings. A
// changed connection setting sends the token again (Coolify asks for it); a removed setting is removed.
func TestIntegrationToken_secretManagers(t *testing.T) {
	emu := emulator.New(t)
	for _, secret := range []string{"dp.sa.tfacc", "tfacc-infisical-secret", "tfacc-vault-token"} {
		emu.AcceptIntegrationToken(secret)
	}
	name := tfacctest.RandomWithPrefix("tfacc")
	other := func(attrs ...string) string {
		return fmt.Sprintf("\nresource \"coolify_integration_token\" \"infisical\" {\n  name = %q\n  %s\n}\n", name+"-infisical", strings.Join(attrs, "\n  "))
	}
	infisical := other(`type = "infisical"`, `token = "tfacc-infisical-secret"`, `base_url = "https://app.infisical.com"`, `client_id = "tfacc-client"`)
	vault := func(attrs ...string) string {
		return tokenConfig(name, append([]string{`type = "vault"`, `base_url = "https://vault.example.com"`,
			`token_wo = "tfacc-vault-token"`, `token_wo_version = 1`}, attrs...)...)
	}
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	tfresource.UnitTest(t, testCase(t,
		tfresource.TestStep{
			Config: tokenConfig(name, `type = "doppler"`, `token = "dp.sa.tfacc"`) + infisical,
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				expect("capabilities", knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("secrets")})),
				expect("automatic_dns", knownvalue.Null()),
			},
			Check: testCheckIntegrationTokenMatchesAPI(t),
		},
		tfresource.TestStep{
			Config:            vault(`namespace = "team-a"`, `timeout = 30`) + infisical,
			ConfigStateChecks: []statecheck.StateCheck{sameUUID.AddStateValue(tokenAddr, tfjsonpath.New("uuid")), expect("timeout", knownvalue.Int64Exact(30))},
		},
		tfresource.TestStep{
			// A new namespace needs the token again: the provider reads token_wo from the configuration.
			Config: vault(`namespace = "team-b"`) + other(`type = "infisical"`, `token = "tfacc-infisical-secret"`,
				`base_url = "https://eu.infisical.com"`, `client_id = "tfacc-client"`),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(tokenAddr, plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{sameUUID.AddStateValue(tokenAddr, tfjsonpath.New("uuid")), expect("timeout", knownvalue.Null())},
		},
	))
}

func testCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckIntegrationTokenDestroyed(t),
		Steps:                    steps,
	}
}

// tokenConfig is the token "test" with the given attribute lines.
func tokenConfig(name string, attrs ...string) string {
	return fmt.Sprintf(`
resource "coolify_integration_token" "test" {
  name = %q
  %s
}
`, name, strings.Join(attrs, "\n  "))
}

// cloudflare is the token "test" of type cloudflare with the token and more attribute lines.
func cloudflare(name, token string, attrs ...string) string {
	return tokenConfig(name, append([]string{`type = "cloudflare"`, fmt.Sprintf("token = %q", token)}, attrs...)...)
}

func expect(attr string, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(tokenAddr, tfjsonpath.New(attr), value)
}

// testIntegrationTokenBasic: create with Coolify's defaults, read back, no changes on the second plan.
func testIntegrationTokenBasic(t *testing.T) tfresource.TestCase {
	token, _ := acctest.CloudflareTarget(t)
	name := tfacctest.RandomWithPrefix("tfacc")
	return testCase(t, tfresource.TestStep{
		Config: acctest.CloudflareTokenConfig(name, token),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(tokenAddr, plancheck.ResourceActionCreate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: []statecheck.StateCheck{
			expect("uuid", knownvalue.NotNull()),
			expect("type", knownvalue.StringExact("cloudflare")),
			expect("name", knownvalue.StringExact(name)),
			expect("token", knownvalue.StringExact(token)),
			expect("capabilities", knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("dns")})),
			expect("automatic_dns", knownvalue.Bool(true)),
			expect("proxied_dns", knownvalue.Bool(false)),
			expect("base_url", knownvalue.Null()),
		},
		Check: testCheckIntegrationTokenMatchesAPI(t),
	})
}

// testIntegrationTokenUpdate: name and flags change in place (same uuid); removed flags go back to
// the defaults.
func testIntegrationTokenUpdate(t *testing.T) tfresource.TestCase {
	token, _ := acctest.CloudflareTarget(t)
	name := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(config string, action plancheck.ResourceActionType, checks ...statecheck.StateCheck) tfresource.TestStep {
		return tfresource.TestStep{
			Config: config,
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(tokenAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: append(checks, sameUUID.AddStateValue(tokenAddr, tfjsonpath.New("uuid"))),
			Check:             testCheckIntegrationTokenMatchesAPI(t),
		}
	}
	return testCase(t,
		step(cloudflare(name, token), plancheck.ResourceActionCreate),
		step(cloudflare(name+"-renamed", token, `automatic_dns = false`, `proxied_dns = true`, `capabilities = ["dns"]`), plancheck.ResourceActionUpdate,
			expect("name", knownvalue.StringExact(name+"-renamed")),
			expect("automatic_dns", knownvalue.Bool(false)),
			expect("proxied_dns", knownvalue.Bool(true)),
		),
		step(cloudflare(name, token), plancheck.ResourceActionUpdate,
			expect("automatic_dns", knownvalue.Bool(true)),
			expect("proxied_dns", knownvalue.Bool(false)),
		),
	)
}

// testIntegrationTokenImport: import by uuid gives the same state, except the token, which
// Coolify never returns.
func testIntegrationTokenImport(t *testing.T) tfresource.TestCase {
	token, _ := acctest.CloudflareTarget(t)
	return testCase(t,
		tfresource.TestStep{Config: cloudflare(tfacctest.RandomWithPrefix("tfacc"), token, `proxied_dns = true`)},
		tfresource.TestStep{
			ResourceName:                         tokenAddr,
			ImportState:                          true,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "uuid",
			ImportStateIdFunc:                    acctest.StateUUID(tokenAddr),
			ImportStateVerifyIgnore:              []string{"token"},
		},
	)
}

// testIntegrationTokenDisappears: when the token is deleted outside Terraform, the next plan wants
// to create it again instead of failing.
func testIntegrationTokenDisappears(t *testing.T) tfresource.TestCase {
	token, _ := acctest.CloudflareTarget(t)
	return testCase(t, tfresource.TestStep{
		Config: acctest.CloudflareTokenConfig(tfacctest.RandomWithPrefix("tfacc"), token),
		Check: func(s *terraform.State) error {
			uuid, err := acctest.StateUUID(tokenAddr)(s)
			if err != nil {
				return err
			}
			return acctest.Client(t).DeleteIntegrationToken(t.Context(), uuid)
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tokenAddr, plancheck.ResourceActionCreate)},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testIntegrationTokenWriteOnly: token_wo never reaches the state. A new value without a new
// version changes nothing; a new version sends it. Against the emulator, the secret that Coolify
// stored is compared (the API never shows it).
func testIntegrationTokenWriteOnly(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	token, _ := acctest.CloudflareTarget(t)
	second := token
	if emu != nil {
		second = token + "-rotated"
		emu.AcceptIntegrationToken(second, "example.com")
	}
	name := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	config := func(secret string, version int) string {
		return tokenConfig(name, `type = "cloudflare"`, fmt.Sprintf("token_wo = %q", secret), fmt.Sprintf("token_wo_version = %d", version))
	}
	stored := func(want string) tfresource.TestCheckFunc {
		return func(s *terraform.State) error {
			if emu == nil {
				return nil
			}
			uuid, err := acctest.StateUUID(tokenAddr)(s)
			if err != nil {
				return err
			}
			if got := emu.IntegrationTokenSecret(uuid); got != want {
				return fmt.Errorf("Coolify has the secret %q, want %q", got, want)
			}
			return nil
		}
	}
	step := func(secret string, version int64, action plancheck.ResourceActionType, want string) tfresource.TestStep {
		return tfresource.TestStep{
			Config: config(secret, int(version)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(tokenAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{sameUUID.AddStateValue(tokenAddr, tfjsonpath.New("uuid")),
				expect("token", knownvalue.Null()), expect("token_wo", knownvalue.Null()), expect("token_wo_version", knownvalue.Int64Exact(version))},
			Check: tfresource.ComposeTestCheckFunc(testCheckIntegrationTokenMatchesAPI(t), stored(want)),
		}
	}
	return testCase(t,
		step(token, 1, plancheck.ResourceActionCreate, token),
		// Terraform does not see the new value of a write-only attribute.
		tfresource.TestStep{Config: config(second, 1), PlanOnly: true},
		step(second, 2, plancheck.ResourceActionUpdate, second),
	)
}

// testIntegrationTokenValidation: plan-time validation copies Coolify's rules; a token that the
// provider refuses reaches the user with Coolify's message. It needs no real Cloudflare token.
func testIntegrationTokenValidation(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	invalid := func(message string, attrs ...string) tfresource.TestStep {
		return tfresource.TestStep{Config: tokenConfig(name, attrs...), ExpectError: acctest.ErrorText(message)}
	}
	return testCase(t,
		invalid(`value must be one of`, `type = "aws"`, `token = "x"`),
		invalid(`Exactly one of these attributes must be configured: [token,token_wo]`, `type = "cloudflare"`),
		invalid(`A token of type cloudflare can have the capabilities [dns tunnel], not "secrets"`, `type = "cloudflare"`, `token = "x"`, `capabilities = ["secrets"]`),
		invalid(`Cloudflare Tunnel also needs the DNS capability`, `type = "cloudflare"`, `token = "x"`, `capabilities = ["tunnel"]`),
		invalid(`Coolify accepts automatic_dns only for a token of type cloudflare, not doppler`, `type = "doppler"`, `token = "dp.st.x"`, `automatic_dns = false`),
		invalid(`A Doppler token is a service token`, `type = "doppler"`, `token = "x"`),
		invalid(`A token of type infisical needs client_id`, `type = "infisical"`, `token = "x"`, `base_url = "https://app.infisical.com"`),
		invalid(`The base URL must be an http or https URL with a host`, `type = "vault"`, `token = "x"`, `base_url = "vault.example.com"`),
		invalid(`Coolify accepts base_url only for a token of type infisical or vault, not cloudflare`, `type = "cloudflare"`, `token = "x"`, `base_url = "https://example.com"`),
		invalid(`value must be between 1 and 300`, `type = "vault"`, `token = "x"`, `base_url = "https://vault.example.com"`, `timeout = 0`),
		invalid(`must not start or end with whitespace`, `type = "cloudflare"`, `token = "x "`),
		// Coolify asks Cloudflare, which refuses the token.
		invalid(`HTTP 400: The token could not access the selected Cloudflare capabilities`, `type = "cloudflare"`, `token = "tfacc-invalid-token"`),
	)
}

// testCheckIntegrationTokenMatchesAPI compares the state with the API.
func testCheckIntegrationTokenMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[tokenAddr].Primary.Attributes
		token, err := acctest.Client(t).GetIntegrationToken(t.Context(), attrs["uuid"])
		if err != nil {
			return err
		}
		want := map[string]string{"name": token.Name, "type": token.Provider, "automatic_dns": "", "proxied_dns": "",
			"capabilities.#": fmt.Sprint(len(token.Capabilities))}
		if token.AutomaticDNS != nil {
			want["automatic_dns"], want["proxied_dns"] = fmt.Sprint(*token.AutomaticDNS), fmt.Sprint(*token.ProxiedDNS)
		}
		for attr, value := range want {
			if attrs[attr] != value {
				return fmt.Errorf("state %s = %q, API %q", attr, attrs[attr], value)
			}
		}
		for _, c := range token.Capabilities {
			if !slices.ContainsFunc(stateList(attrs, "capabilities"), func(v string) bool { return v == c }) {
				return fmt.Errorf("state capabilities lack %q", c)
			}
		}
		return nil
	}
}

func stateList(attrs map[string]string, name string) []string {
	var out []string
	for k, v := range attrs {
		if strings.HasPrefix(k, name+".") && k != name+".#" {
			out = append(out, v)
		}
	}
	return out
}

// testCheckIntegrationTokenDestroyed: after destroy, GET answers 404.
func testCheckIntegrationTokenDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_integration_token" {
				continue
			}
			_, err := acctest.Client(t).GetIntegrationToken(t.Context(), rs.Primary.Attributes["uuid"])
			if !client.IsNotFound(err) {
				return fmt.Errorf("integration token %s still exists (err %v)", rs.Primary.Attributes["uuid"], err)
			}
		}
		return nil
	}
}
