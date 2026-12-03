package cloud_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/cloud"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The cloud token tests: TestAccCloudToken_<case> runs against a real Coolify, TestCloudToken_<case>
// against the Coolify emulator. Coolify checks every new token with the cloud's API, so the
// acceptance tests need a real token (acctest.CloudTokenTarget) and skip without one.

const cloudTokenAddr = "coolify_cloud_token.test"

func TestAccCloudToken_basic(t *testing.T)      { tfresource.Test(t, testCloudTokenBasic(t)) }
func TestAccCloudToken_update(t *testing.T)     { tfresource.Test(t, testCloudTokenUpdate(t)) }
func TestAccCloudToken_import(t *testing.T)     { tfresource.Test(t, testCloudTokenImport(t)) }
func TestAccCloudToken_disappears(t *testing.T) { tfresource.Test(t, testCloudTokenDisappears(t)) }
func TestAccCloudToken_validation(t *testing.T) { tfresource.Test(t, testCloudTokenValidation(t)) }
func TestAccCloudToken_writeOnly(t *testing.T)  { tfresource.Test(t, testCloudTokenWriteOnly(t)) }

func TestCloudToken_basic(t *testing.T) {
	acctest.NewCloudTestEmulator(t)
	tfresource.UnitTest(t, testCloudTokenBasic(t))
}

func TestCloudToken_update(t *testing.T) {
	acctest.NewCloudTestEmulator(t)
	tfresource.UnitTest(t, testCloudTokenUpdate(t))
}

func TestCloudToken_import(t *testing.T) {
	acctest.NewCloudTestEmulator(t)
	tfresource.UnitTest(t, testCloudTokenImport(t))
}

func TestCloudToken_disappears(t *testing.T) {
	acctest.NewCloudTestEmulator(t)
	tfresource.UnitTest(t, testCloudTokenDisappears(t))
}

func TestCloudToken_validation(t *testing.T) {
	acctest.NewCloudTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testCloudTokenValidation(t))
}

func TestCloudToken_writeOnly(t *testing.T) {
	acctest.NewCloudTestEmulator(t)
	tfresource.UnitTest(t, testCloudTokenWriteOnly(t))
}

// TestCloudToken_readBackFails checks that a token whose read-back fails after create stays in
// the state (tainted) and is replaced on the next apply.
func TestCloudToken_readBackFails(t *testing.T) {
	emu := acctest.NewCloudTestEmulator(t)
	emu.ExpectRejections = true
	emu.FailNextReadBack()
	provider, token := acctest.CloudTokenTarget(t)
	config := testCloudTokenConfig(tfacctest.RandomWithPrefix("tfacc"), provider, token)
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudTokenDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`Error reading cloud token after create`),
			},
			{
				Config: config,
				Check: func(*terraform.State) error {
					if n := emu.Count("cloud tokens"); n != 1 {
						return fmt.Errorf("Coolify has %d cloud tokens, want 1 (the tainted one replaced)", n)
					}
					return nil
				},
			},
		},
	})
}

// TestCloudToken_replace: only the name changes in place; Coolify's update accepts nothing else.
func TestCloudToken_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, cloud.NewCloudTokenResource()),
		"cloud_provider", "token", "token_wo_version")
}

// TestCloudToken_importKeepsToken: after an import the state has no token (Coolify does not
// return it), so the configured token or version must not replace the imported cloud token.
// A token that the state has does.
func TestCloudToken_importKeepsToken(t *testing.T) {
	attrs := acctest.ResourceSchema(t, cloud.NewCloudTokenResource()).Attributes
	token, ok := attrs["token"].(schema.StringAttribute)
	version, ok2 := attrs["token_wo_version"].(schema.Int64Attribute)
	if !ok || !ok2 {
		t.Fatalf("token is %T, token_wo_version is %T", attrs["token"], attrs["token_wo_version"])
	}
	// An update: the resource has a state and a plan (only their nullness matters here).
	existing := tftypes.NewValue(tftypes.Object{}, map[string]tftypes.Value{})
	state, plan := tfsdk.State{Raw: existing}, tfsdk.Plan{Raw: existing}
	for _, c := range []struct {
		state string
		want  bool
	}{{"", false}, {"old", true}} {
		stateToken, stateVersion := types.StringNull(), types.Int64Null()
		if c.state != "" {
			stateToken, stateVersion = types.StringValue(c.state), types.Int64Value(1)
		}
		for _, m := range token.PlanModifiers {
			resp := &planmodifier.StringResponse{PlanValue: types.StringValue("new")}
			m.PlanModifyString(t.Context(), planmodifier.StringRequest{State: state, Plan: plan, StateValue: stateToken, PlanValue: types.StringValue("new"), ConfigValue: types.StringValue("new")}, resp)
			if resp.RequiresReplace != c.want {
				t.Errorf("token %q -> \"new\": RequiresReplace = %t, want %t", c.state, resp.RequiresReplace, c.want)
			}
		}
		for _, m := range version.PlanModifiers {
			resp := &planmodifier.Int64Response{PlanValue: types.Int64Value(2)}
			m.PlanModifyInt64(t.Context(), planmodifier.Int64Request{State: state, Plan: plan, StateValue: stateVersion, PlanValue: types.Int64Value(2), ConfigValue: types.Int64Value(2)}, resp)
			if resp.RequiresReplace != c.want {
				t.Errorf("token_wo_version %s -> 2: RequiresReplace = %t, want %t", stateVersion, resp.RequiresReplace, c.want)
			}
		}
	}
}

func TestCloudToken_schema(t *testing.T) {
	for name, attr := range acctest.ResourceSchema(t, cloud.NewCloudTokenResource()).Attributes {
		if got, want := attr.IsSensitive(), name == "token" || name == "token_wo"; got != want {
			t.Errorf("attribute %s: Sensitive = %t, want %t", name, got, want)
		}
		if got, want := attr.IsWriteOnly(), name == "token_wo"; got != want {
			t.Errorf("attribute %s: WriteOnly = %t, want %t", name, got, want)
		}
	}
}

// testCloudTokenBasic: create, read back, no changes on the second plan, delete.
func testCloudTokenBasic(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	provider, token := acctest.CloudTokenTarget(t)
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudTokenDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testCloudTokenConfig(name, provider, token),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(cloudTokenAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(cloudTokenAddr, tfjsonpath.New("uuid"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(cloudTokenAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(cloudTokenAddr, tfjsonpath.New("cloud_provider"), knownvalue.StringExact(provider)),
					statecheck.ExpectKnownValue(cloudTokenAddr, tfjsonpath.New("token"), knownvalue.StringExact(token)),
					statecheck.ExpectKnownValue(cloudTokenAddr, tfjsonpath.New("token_wo_version"), knownvalue.Null()),
				},
				Check: testCheckCloudTokenMatchesAPI(t),
			},
		},
	}
}

// testCloudTokenUpdate: a rename is an update in place (same uuid).
func testCloudTokenUpdate(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	provider, token := acctest.CloudTokenTarget(t)
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(name string, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testCloudTokenConfig(name, provider, token),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(cloudTokenAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(cloudTokenAddr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(cloudTokenAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
			},
			Check: testCheckCloudTokenMatchesAPI(t),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudTokenDestroyed(t),
		Steps: []tfresource.TestStep{
			step(name, plancheck.ResourceActionCreate),
			step(name+" renamed", plancheck.ResourceActionUpdate),
		},
	}
}

// testCloudTokenImport: import by uuid gives the same state as the create, except the token,
// which Coolify does not return.
func testCloudTokenImport(t *testing.T) tfresource.TestCase {
	provider, token := acctest.CloudTokenTarget(t)
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudTokenDestroyed(t),
		Steps: []tfresource.TestStep{
			{Config: testCloudTokenConfig(tfacctest.RandomWithPrefix("tfacc"), provider, token)},
			{
				ResourceName:                         cloudTokenAddr,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "uuid",
				ImportStateVerifyIgnore:              []string{"token"},
				ImportStateIdFunc:                    acctest.StateUUID(cloudTokenAddr),
			},
		},
	}
}

// testCloudTokenDisappears: a cloud token deleted outside Terraform is created again.
func testCloudTokenDisappears(t *testing.T) tfresource.TestCase {
	provider, token := acctest.CloudTokenTarget(t)
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudTokenDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testCloudTokenConfig(tfacctest.RandomWithPrefix("tfacc"), provider, token),
				Check: func(s *terraform.State) error {
					uuid, err := acctest.StateUUID(cloudTokenAddr)(s)
					if err != nil {
						return err
					}
					return acctest.Client(t).DeleteCloudToken(t.Context(), uuid)
				},
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(cloudTokenAddr, plancheck.ResourceActionCreate)},
				},
				ExpectNonEmptyPlan: true,
			},
		},
	}
}

// testCloudTokenWriteOnly: token_wo never reaches the state. A new token without a new version
// changes nothing; a new version replaces the cloud token (Coolify cannot change a token).
func testCloudTokenWriteOnly(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	provider, token := acctest.CloudTokenTarget(t)
	differentUUID := statecheck.CompareValue(compare.ValuesDiffer())
	stateChecks := func(version int64) []statecheck.StateCheck {
		return []statecheck.StateCheck{
			differentUUID.AddStateValue(cloudTokenAddr, tfjsonpath.New("uuid")),
			statecheck.ExpectKnownValue(cloudTokenAddr, tfjsonpath.New("token"), knownvalue.Null()),
			statecheck.ExpectKnownValue(cloudTokenAddr, tfjsonpath.New("token_wo"), knownvalue.Null()),
			statecheck.ExpectKnownValue(cloudTokenAddr, tfjsonpath.New("token_wo_version"), knownvalue.Int64Exact(version)),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudTokenDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testCloudTokenWriteOnlyConfig(name, provider, token, 1),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(cloudTokenAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: stateChecks(1),
				Check:             testCheckCloudTokenMatchesAPI(t),
			},
			{
				// Terraform does not see the new value of a write-only attribute.
				Config:   testCloudTokenWriteOnlyConfig(name, provider, emulator.InvalidCloudToken, 1),
				PlanOnly: true,
			},
			{
				// The same token again with a new version: a new cloud token.
				Config: testCloudTokenWriteOnlyConfig(name, provider, token, 2),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(cloudTokenAddr, plancheck.ResourceActionDestroyBeforeCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: stateChecks(2),
				Check:             testCheckCloudTokenMatchesAPI(t),
			},
		},
	}
}

// testCloudTokenValidation: plan-time validation catches a wrong cloud, an empty or untrimmed name
// and a wrong choice of token attributes, and Coolify's refusal of a token that the cloud does
// not accept reaches the user verbatim.
func testCloudTokenValidation(t *testing.T) tfresource.TestCase {
	provider, token := acctest.CloudTokenTarget(t)
	step := func(config, want string) tfresource.TestStep {
		return tfresource.TestStep{Config: config, ExpectError: regexp.MustCompile(want)}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudTokenDestroyed(t),
		Steps: []tfresource.TestStep{
			step(testCloudTokenConfig("tfacc-valid", "aws", token), `value must be one of`),
			step(testCloudTokenConfig("", provider, token), `must be 1 to 255 characters`),
			step(testCloudTokenConfig(" tfacc-valid", provider, token), `must not start or end with whitespace`),
			step(testCloudTokenConfig("tfacc-valid", provider, ""), `string length must be at least 1`),
			step(fmt.Sprintf(`
resource "coolify_cloud_token" "test" {
  name           = "tfacc-valid"
  cloud_provider = %q
}
`, provider), `Exactly one of these attributes must be configured:\s+\[token,token_wo\]`),
			step(fmt.Sprintf(`
resource "coolify_cloud_token" "test" {
  name           = "tfacc-valid"
  cloud_provider = %q
  token          = %q
  token_wo       = %q
}
`, provider, token, token), `Exactly one of these attributes must be configured:\s+\[token,token_wo\]`),
			step(fmt.Sprintf(`
resource "coolify_cloud_token" "test" {
  name           = "tfacc-valid"
  cloud_provider = %q
  token_wo       = %q
}
`, provider, token), `token_wo_version`),
			{
				Config:      testCloudTokenConfig(tfacctest.RandomWithPrefix("tfacc"), provider, emulator.InvalidCloudToken),
				ExpectError: acctest.ErrorText(fmt.Sprintf("HTTP 400: Invalid %s token. Please check your API token.", provider)),
			},
		},
	}
}

func testCloudTokenConfig(name, provider, token string) string {
	return fmt.Sprintf(`
resource "coolify_cloud_token" "test" {
  name           = %q
  cloud_provider = %q
  token          = %q
}
`, name, provider, token)
}

func testCloudTokenWriteOnlyConfig(name, provider, token string, version int) string {
	return fmt.Sprintf(`
resource "coolify_cloud_token" "test" {
  name             = %q
  cloud_provider   = %q
  token_wo         = %q
  token_wo_version = %d
}
`, name, provider, token, version)
}

// testCheckCloudTokenMatchesAPI compares the state with a GET from the API.
func testCheckCloudTokenMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		uuid, err := acctest.StateUUID(cloudTokenAddr)(s)
		if err != nil {
			return err
		}
		got, err := acctest.Client(t).GetCloudToken(t.Context(), uuid)
		if err != nil {
			return err
		}
		attrs := s.RootModule().Resources[cloudTokenAddr].Primary.Attributes
		for attr, value := range map[string]string{"name": got.Name, "cloud_provider": got.Provider} {
			if attrs[attr] != value {
				return fmt.Errorf("state %s = %q, API = %q", attr, attrs[attr], value)
			}
		}
		return nil
	}
}

// testCheckCloudTokenDestroyed expects a 404 for every cloud token left in the final state.
func testCheckCloudTokenDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_cloud_token" {
				continue
			}
			uuid := rs.Primary.Attributes["uuid"]
			_, err := acctest.Client(t).GetCloudToken(t.Context(), uuid)
			if err == nil {
				return fmt.Errorf("cloud token %s still exists after destroy", uuid)
			}
			if !client.IsNotFound(err) {
				return fmt.Errorf("checking cloud token %s after destroy: %w", uuid, err)
			}
		}
		return nil
	}
}
