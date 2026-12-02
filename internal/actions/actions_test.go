package actions_test

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/actions"
	"github.com/coollabsio/coolify-terraform/internal/emulator"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// The action tests follow the resource tests: TestAcc<Action>_<case> runs against a real Coolify,
// Test<Action>_<case> against the Coolify emulator. A case gets the emulator (nil on a real
// Coolify) for checks that only the emulator can make (what the action did).
//
// The tests run actions with an action_trigger after the create of a resource: the testing
// framework has no step for `terraform apply -invoke`. Deploy, start, stop and restart need a token
// with the deploy permission, which the CI token lacks: those acceptance tests run only with
// COOLIFY_TEST_DEPLOY=1, except _noDeploy, which proves the refusal.

type actionCase func(t *testing.T, emu *emulator.Emulator) tfresource.TestCase

// accTest runs a case against a real Coolify.
func accTest(t *testing.T, c actionCase) {
	t.Helper()
	tfresource.Test(t, c(t, nil))
}

// accDeployTest runs a case against a real Coolify when the token has the deploy permission.
func accDeployTest(t *testing.T, c actionCase) {
	t.Helper()
	acctest.Privileged(t)
	if os.Getenv("TF_ACC") != "" && os.Getenv(acctest.EnvTestDeploy) == "" {
		t.Skipf("the action needs a token with the deploy permission: set %s=1 for such a token", acctest.EnvTestDeploy)
	}
	tfresource.Test(t, c(t, nil))
}

// accNoDeployTest runs a case against a real Coolify when the token lacks the deploy permission.
func accNoDeployTest(t *testing.T, c actionCase) {
	t.Helper()
	if os.Getenv(acctest.EnvTestDeploy) != "" {
		t.Skipf("the token has the deploy permission (%s is set)", acctest.EnvTestDeploy)
	}
	tfresource.Test(t, c(t, nil))
}

// emulatorTest runs a case against the emulator with the localhost server; deploy gives the token
// the deploy permission, rejections lets Coolify refuse requests.
func emulatorTest(t *testing.T, c actionCase, deploy, rejections bool) {
	t.Helper()
	emu := acctest.NewDestinationTestEmulator(t)
	if deploy {
		emu.AllowDeploy()
	}
	emu.ExpectRejections = rejections
	actions.FastPolling(t)
	tfresource.UnitTest(t, c(t, emu))
}

func actionTestCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		// Actions came with Terraform 1.14; OpenTofu (1.13 in CI) has none.
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
		Steps:                  steps,
	}
}

// checkOperations expects that the emulator ran these operations, in this order, after the
// operations before them. Each is a format with %s for the uuids of the resources (address and
// attribute, e.g. "coolify_application.test.uuid"). On a real Coolify it checks nothing.
func checkOperations(emu *emulator.Emulator, want ...[]string) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		if emu == nil {
			return nil
		}
		ops := emu.Operations()
		for _, w := range want {
			args := []any{}
			for _, addr := range w[1:] {
				v, err := stateValue(s, addr)
				if err != nil {
					return err
				}
				args = append(args, v)
			}
			op := fmt.Sprintf(w[0], args...)
			i := slices.Index(ops, op)
			if i < 0 {
				return fmt.Errorf("operation %q not run (or not in order); operations: %v", op, emu.Operations())
			}
			ops = ops[i+1:]
		}
		return nil
	}
}

// stateValue returns an attribute from the state: "<type>.<name>.<attribute>" (also for a data
// source, "data.<type>.<name>.<attribute>", and for an entry of a list, "<attribute>.0.<name>").
func stateValue(s *terraform.State, addr string) (string, error) {
	// The attribute can have dots too (a list entry: applications.0.uuid).
	for i := len(addr) - 1; i > 0; i-- {
		if rs, ok := s.RootModule().Resources[addr[:i]]; ok && addr[i] == '.' {
			return rs.Primary.Attributes[addr[i+1:]], nil
		}
	}
	return "", fmt.Errorf("no resource of %s in state", addr)
}

// op is an operation for checkOperations.
func op(format string, addrs ...string) []string {
	return append([]string{format}, addrs...)
}

// validationConfig is the action with the configuration body, triggered after the create of a
// terraform_data resource.
func validationConfig(action, body string) string {
	return fmt.Sprintf(`
action %q "test" {
  config {
    %s
  }
}

resource "terraform_data" "test" {
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.%s.test]
    }
  }
}
`, action, body, action)
}
