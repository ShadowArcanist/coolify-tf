package provider

import (
	"fmt"
	"github.com/coollabsio/coolify-terraform/internal/emulator"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

const tagAddr = "coolify_tag.test"

func TestAccTag_basic(t *testing.T)      { tfresource.Test(t, testTagBasic(t)) }
func TestAccTag_import(t *testing.T)     { tfresource.Test(t, testTagImport(t)) }
func TestAccTag_disappears(t *testing.T) { tfresource.Test(t, testTagDisappears(t)) }
func TestAccTag_conflict(t *testing.T)   { tfresource.Test(t, testTagConflict(t)) }

func TestTag_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testTagBasic(t))
}

func TestTag_import(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testTagImport(t))
}

func TestTag_disappears(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testTagDisappears(t))
}

func TestTag_conflict(t *testing.T) {
	emulator.New(t).ExpectRejections = true
	tfresource.UnitTest(t, testTagConflict(t))
}

// TestTag_validation: names that Coolify would change fail at plan time.
func TestTag_validation(t *testing.T) {
	emulator.New(t)
	step := func(name, want string) tfresource.TestStep {
		return tfresource.TestStep{Config: testTagConfig(name), ExpectError: errorText(want)}
	}
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			step("Prod", "must be lower case"),
			step("a<b>c", "must not contain <"),
			step("x", "must be 2 to 255 characters"),
			step(" prod", "must not start or end with whitespace"),
			// A valid tag, so the emulator gets a request.
			{Config: testTagConfig(acctest.RandomWithPrefix("tfacc"))},
		},
	})
}

// TestTag_replace: a rename is an update in place.
func TestTag_replace(t *testing.T) {
	checkRequiresReplace(t, resourceSchema(t, NewTagResource()))
}

// testTagBasic: create, rename in place, no changes on the next plan.
func testTagBasic(t *testing.T) tfresource.TestCase {
	name := acctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(name string, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testTagConfig(name),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(tagAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(tagAddr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(tagAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
			},
			Check: testCheckTagMatchesAPI(t),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckTagDestroyed(t),
		Steps: []tfresource.TestStep{
			step(name, plancheck.ResourceActionCreate),
			step(name+"-renamed", plancheck.ResourceActionUpdate),
		},
	}
}

// testTagImport: import by uuid gives the same state as the create.
func testTagImport(t *testing.T) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckTagDestroyed(t),
		Steps: []tfresource.TestStep{
			{Config: testTagConfig(acctest.RandomWithPrefix("tfacc"))},
			{
				ResourceName:                         tagAddr,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "uuid",
				ImportStateIdFunc:                    stateUUID(tagAddr),
			},
		},
	}
}

// testTagDisappears: a tag deleted outside Terraform is created again.
func testTagDisappears(t *testing.T) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckTagDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testTagConfig(acctest.RandomWithPrefix("tfacc")),
				Check: func(s *terraform.State) error {
					uuid, err := stateUUID(tagAddr)(s)
					if err != nil {
						return err
					}
					return testClient(t).DeleteTag(t.Context(), uuid)
				},
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tagAddr, plancheck.ResourceActionCreate)},
				},
				ExpectNonEmptyPlan: true,
			},
		},
	}
}

// testTagConflict: a second tag with the same name shows Coolify's 409.
func testTagConflict(t *testing.T) tfresource.TestCase {
	name := acctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckTagDestroyed(t),
		Steps: []tfresource.TestStep{
			{Config: testTagConfig(name)},
			{
				Config: testTagConfig(name) + fmt.Sprintf(`
resource "coolify_tag" "again" {
  name = %q
}
`, name),
				ExpectError: errorText("HTTP 409: Tag with this name already exists."),
			},
			{Config: testTagConfig(name)},
		},
	}
}

func testTagConfig(name string) string {
	return fmt.Sprintf(`
resource "coolify_tag" "test" {
  name = %q
}
`, name)
}

// stateUUID returns the uuid of the resource at addr, for ImportStateIdFunc and checks.
func stateUUID(addr string) func(*terraform.State) (string, error) {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[addr]
		if !ok {
			return "", fmt.Errorf("%s not in state", addr)
		}
		return rs.Primary.Attributes["uuid"], nil
	}
}

// testCheckTagMatchesAPI compares the state with the tag in the list of the API.
func testCheckTagMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tagAddr]
		if !ok {
			return fmt.Errorf("%s not in state", tagAddr)
		}
		tags, err := testClient(t).ListTags(t.Context())
		if err != nil {
			return err
		}
		for _, tag := range tags {
			if tag.UUID == rs.Primary.Attributes["uuid"] {
				if got := rs.Primary.Attributes["name"]; got != tag.Name {
					return fmt.Errorf("state name = %q, API name = %q", got, tag.Name)
				}
				return nil
			}
		}
		return fmt.Errorf("tag %s not in the API list", rs.Primary.Attributes["uuid"])
	}
}

// testCheckTagDestroyed expects that no tag of the final state is in the API list.
func testCheckTagDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		tags, err := testClient(t).ListTags(t.Context())
		if err != nil {
			return err
		}
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_tag" {
				continue
			}
			for _, tag := range tags {
				if tag.UUID == rs.Primary.Attributes["uuid"] {
					return fmt.Errorf("tag %s still exists after destroy", tag.UUID)
				}
			}
		}
		return nil
	}
}
