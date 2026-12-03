package env_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestAccApplicationEnv_flags(t *testing.T) { tfresource.Test(t, testApplicationEnvFlags(t)) }

func TestApplicationEnv_flags(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true // the 409 of the preview copy
	tfresource.UnitTest(t, testApplicationEnvFlags(t))
}

// testApplicationEnvFlags: is_runtime and is_buildtime change in place, and the API has the flags
// of the state; is_preview = true on the same key fails clearly (Coolify's preview copy exists).
func testApplicationEnvFlags(t *testing.T) tfresource.TestCase {
	e := applicationEnvType
	prefix, key := tfacctest.RandomWithPrefix("tfacc"), envKey()
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(body string, action plancheck.ResourceActionType, preview, runtime, buildtime bool) tfresource.TestStep {
		checks := []statecheck.StateCheck{
			statecheck.ExpectKnownValue(e.addr(), tfjsonpath.New("is_preview"), knownvalue.Bool(preview)),
			statecheck.ExpectKnownValue(e.addr(), tfjsonpath.New("is_runtime"), knownvalue.Bool(runtime)),
			statecheck.ExpectKnownValue(e.addr(), tfjsonpath.New("is_buildtime"), knownvalue.Bool(buildtime)),
		}
		if !preview {
			checks = append(checks, sameUUID.AddStateValue(e.addr(), tfjsonpath.New("uuid")))
		}
		return tfresource.TestStep{
			Config: e.config(prefix, key, "  value = \"one\"\n"+body),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(e.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: checks,
			Check:             tfresource.ComposeTestCheckFunc(testCheckEnvMatchesAPI(t, e), testCheckApplicationEnvFlags(t, e)),
		}
	}
	return e.testCase(t,
		step("  is_runtime   = false\n  is_buildtime = true\n", plancheck.ResourceActionCreate, false, false, true),
		step("  is_runtime   = true\n  is_buildtime = false\n", plancheck.ResourceActionUpdate, false, true, false),
		// is_preview replaces the variable, but Coolify copied the normal variable to a preview
		// variable of the same key when it was created and keeps that copy when the normal one is
		// deleted: the create of the preview variable gets 409, and the error says to import it.
		tfresource.TestStep{
			Config:      e.config(prefix, key, "  value = \"one\"\n  is_preview   = true\n"),
			ExpectError: regexp.MustCompile(`(?s)already exists in Coolify.*preview variable with the same key`),
		},
	)
}

// testCheckApplicationEnvFlags compares is_preview, is_runtime and is_buildtime with the list.
func testCheckApplicationEnvFlags(t *testing.T, e envType) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[e.addr()].Primary.Attributes
		path := e.itemPath(s)
		envs, err := acctest.Client(t).ListEnvs(t.Context(), path[:strings.LastIndex(path, "/")])
		if err != nil {
			return err
		}
		for _, env := range envs {
			if env.UUID != attrs["uuid"] {
				continue
			}
			for attr, value := range map[string]bool{"is_preview": env.IsPreview, "is_runtime": env.IsRuntime, "is_buildtime": env.IsBuildtime} {
				if attrs[attr] != fmt.Sprint(value) {
					return fmt.Errorf("state %s = %q, API %t", attr, attrs[attr], value)
				}
			}
			return nil
		}
		return fmt.Errorf("variable %s not in the list of %s", attrs["key"], path)
	}
}
