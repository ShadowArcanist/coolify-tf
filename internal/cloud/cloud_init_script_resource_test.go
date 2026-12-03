package cloud_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/cloud"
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

// The cloud-init script tests: TestAccCloudInitScript_<case> runs against a real Coolify,
// TestCloudInitScript_<case> against the Coolify emulator.

const cloudInitScriptAddr = "coolify_cloud_init_script.test"

// The scripts end with a newline, like a heredoc: Coolify stores them trimmed, and the plan must
// stay empty.
const (
	cloudConfigScript = "#cloud-config\npackages:\n  - curl\n"
	shellScript       = "#!/bin/sh\necho hello > /tmp/hello\n"
)

func TestAccCloudInitScript_basic(t *testing.T)  { tfresource.Test(t, testCloudInitScriptBasic(t)) }
func TestAccCloudInitScript_update(t *testing.T) { tfresource.Test(t, testCloudInitScriptUpdate(t)) }
func TestAccCloudInitScript_import(t *testing.T) { tfresource.Test(t, testCloudInitScriptImport(t)) }

func TestAccCloudInitScript_disappears(t *testing.T) {
	tfresource.Test(t, testCloudInitScriptDisappears(t))
}

func TestAccCloudInitScript_validation(t *testing.T) {
	tfresource.Test(t, testCloudInitScriptValidation(t))
}

func TestAccCloudInitScript_writeOnly(t *testing.T) {
	tfresource.Test(t, testCloudInitScriptWriteOnly(t))
}

func TestCloudInitScript_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testCloudInitScriptBasic(t))
}

func TestCloudInitScript_update(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testCloudInitScriptUpdate(t))
}

func TestCloudInitScript_import(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testCloudInitScriptImport(t))
}

func TestCloudInitScript_disappears(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testCloudInitScriptDisappears(t))
}

func TestCloudInitScript_validation(t *testing.T) {
	emulator.New(t).ExpectRejections = true
	tfresource.UnitTest(t, testCloudInitScriptValidation(t))
}

func TestCloudInitScript_writeOnly(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testCloudInitScriptWriteOnly(t))
}

// TestCloudInitScript_replace: the name and the script change in place.
func TestCloudInitScript_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, cloud.NewCloudInitScriptResource()))
}

func TestCloudInitScript_schema(t *testing.T) {
	for name, attr := range acctest.ResourceSchema(t, cloud.NewCloudInitScriptResource()).Attributes {
		if got, want := attr.IsSensitive(), name == "script" || name == "script_wo"; got != want {
			t.Errorf("attribute %s: Sensitive = %t, want %t", name, got, want)
		}
		if got, want := attr.IsWriteOnly(), name == "script_wo"; got != want {
			t.Errorf("attribute %s: WriteOnly = %t, want %t", name, got, want)
		}
	}
}

// testCloudInitScriptBasic: create, read back, no changes on the second plan, delete.
func testCloudInitScriptBasic(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudInitScriptDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testCloudInitScriptConfig(name, cloudConfigScript),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(cloudInitScriptAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(cloudInitScriptAddr, tfjsonpath.New("uuid"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(cloudInitScriptAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(cloudInitScriptAddr, tfjsonpath.New("script"), knownvalue.StringExact(cloudConfigScript)),
				},
				Check: testCheckCloudInitScriptMatchesAPI(t),
			},
		},
	}
}

// testCloudInitScriptUpdate: the name and the script change in place (same uuid).
func testCloudInitScriptUpdate(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(name, script string, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testCloudInitScriptConfig(name, script),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(cloudInitScriptAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(cloudInitScriptAddr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(cloudInitScriptAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
				statecheck.ExpectKnownValue(cloudInitScriptAddr, tfjsonpath.New("script"), knownvalue.StringExact(script)),
			},
			Check: testCheckCloudInitScriptMatchesAPI(t),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudInitScriptDestroyed(t),
		Steps: []tfresource.TestStep{
			step(name, cloudConfigScript, plancheck.ResourceActionCreate),
			step(name+" renamed", cloudConfigScript, plancheck.ResourceActionUpdate),
			step(name+" renamed", shellScript, plancheck.ResourceActionUpdate),
		},
	}
}

// testCloudInitScriptImport: import by uuid gives the same state as the create, except the
// script, which Coolify does not return.
func testCloudInitScriptImport(t *testing.T) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudInitScriptDestroyed(t),
		Steps: []tfresource.TestStep{
			{Config: testCloudInitScriptConfig(tfacctest.RandomWithPrefix("tfacc"), shellScript)},
			{
				ResourceName:                         cloudInitScriptAddr,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "uuid",
				ImportStateVerifyIgnore:              []string{"script"},
				ImportStateIdFunc:                    acctest.StateUUID(cloudInitScriptAddr),
			},
		},
	}
}

// testCloudInitScriptDisappears: a script deleted outside Terraform is created again.
func testCloudInitScriptDisappears(t *testing.T) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudInitScriptDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testCloudInitScriptConfig(tfacctest.RandomWithPrefix("tfacc"), shellScript),
				Check: func(s *terraform.State) error {
					uuid, err := acctest.StateUUID(cloudInitScriptAddr)(s)
					if err != nil {
						return err
					}
					return acctest.Client(t).DeleteCloudInitScript(t.Context(), uuid)
				},
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(cloudInitScriptAddr, plancheck.ResourceActionCreate)},
				},
				ExpectNonEmptyPlan: true,
			},
		},
	}
}

// testCloudInitScriptWriteOnly: script_wo never reaches the state. A new script without a new
// version changes nothing; a new version sends it in place.
func testCloudInitScriptWriteOnly(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	stateChecks := func(version int64) []statecheck.StateCheck {
		return []statecheck.StateCheck{
			sameUUID.AddStateValue(cloudInitScriptAddr, tfjsonpath.New("uuid")),
			statecheck.ExpectKnownValue(cloudInitScriptAddr, tfjsonpath.New("script"), knownvalue.Null()),
			statecheck.ExpectKnownValue(cloudInitScriptAddr, tfjsonpath.New("script_wo"), knownvalue.Null()),
			statecheck.ExpectKnownValue(cloudInitScriptAddr, tfjsonpath.New("script_wo_version"), knownvalue.Int64Exact(version)),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudInitScriptDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testCloudInitScriptWriteOnlyConfig(name, cloudConfigScript, 1),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(cloudInitScriptAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: stateChecks(1),
				Check:             testCheckCloudInitScriptMatchesAPI(t),
			},
			{
				// Terraform does not see the new value of a write-only attribute.
				Config:   testCloudInitScriptWriteOnlyConfig(name, shellScript, 1),
				PlanOnly: true,
			},
			{
				Config: testCloudInitScriptWriteOnlyConfig(name, shellScript, 2),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(cloudInitScriptAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: stateChecks(2),
				Check:             testCheckCloudInitScriptMatchesAPI(t),
			},
		},
	}
}

// testCloudInitScriptValidation: plan-time validation catches an empty or untrimmed name, an
// empty script and a wrong choice of script attributes, and Coolify's refusal of YAML it cannot
// parse reaches the user.
func testCloudInitScriptValidation(t *testing.T) tfresource.TestCase {
	step := func(config, want string) tfresource.TestStep {
		return tfresource.TestStep{Config: config, ExpectError: regexp.MustCompile(want)}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckCloudInitScriptDestroyed(t),
		Steps: []tfresource.TestStep{
			step(testCloudInitScriptConfig("", shellScript), `must be 1 to 255 characters`),
			step(testCloudInitScriptConfig("tfacc-valid ", shellScript), `must not start or end with whitespace`),
			step(testCloudInitScriptConfig("tfacc-valid", ""), `string length must be at least 1`),
			step(`
resource "coolify_cloud_init_script" "test" {
  name = "tfacc-valid"
}
`, `Exactly one of these attributes must be configured:\s+\[script,script_wo\]`),
			step(fmt.Sprintf(`
resource "coolify_cloud_init_script" "test" {
  name      = "tfacc-valid"
  script    = %[1]q
  script_wo = %[1]q
}
`, shellScript), `Exactly one of these attributes must be configured:\s+\[script,script_wo\]`),
			step(fmt.Sprintf(`
resource "coolify_cloud_init_script" "test" {
  name      = "tfacc-valid"
  script_wo = %q
}
`, shellScript), `script_wo_version`),
			{
				// Symfony's YAML parser refuses a tab as indentation.
				Config:      testCloudInitScriptConfig(tfacctest.RandomWithPrefix("tfacc"), "#cloud-config\npackages: [curl]\n\truncmd: []\n"),
				ExpectError: acctest.ErrorText("HTTP 422: Validation failed. script: The script must be valid YAML format."),
			},
		},
	}
}

func testCloudInitScriptConfig(name, script string) string {
	return fmt.Sprintf(`
resource "coolify_cloud_init_script" "test" {
  name   = %q
  script = %q
}
`, name, script)
}

func testCloudInitScriptWriteOnlyConfig(name, script string, version int) string {
	return fmt.Sprintf(`
resource "coolify_cloud_init_script" "test" {
  name              = %q
  script_wo         = %q
  script_wo_version = %d
}
`, name, script, version)
}

// testCheckCloudInitScriptMatchesAPI compares the state with a GET from the API.
func testCheckCloudInitScriptMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		uuid, err := acctest.StateUUID(cloudInitScriptAddr)(s)
		if err != nil {
			return err
		}
		got, err := acctest.Client(t).GetCloudInitScript(t.Context(), uuid)
		if err != nil {
			return err
		}
		if name := s.RootModule().Resources[cloudInitScriptAddr].Primary.Attributes["name"]; name != got.Name {
			return fmt.Errorf("state name = %q, API = %q", name, got.Name)
		}
		return nil
	}
}

// testCheckCloudInitScriptDestroyed expects a 404 for every cloud-init script left in the final state.
func testCheckCloudInitScriptDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_cloud_init_script" {
				continue
			}
			uuid := rs.Primary.Attributes["uuid"]
			_, err := acctest.Client(t).GetCloudInitScript(t.Context(), uuid)
			if err == nil {
				return fmt.Errorf("cloud-init script %s still exists after destroy", uuid)
			}
			if !client.IsNotFound(err) {
				return fmt.Errorf("checking cloud-init script %s after destroy: %w", uuid, err)
			}
		}
		return nil
	}
}
