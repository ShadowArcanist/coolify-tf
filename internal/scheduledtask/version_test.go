package scheduledtask_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// TestScheduledTask_olderCoolify: Coolify v4.6 has no use_shell and refuses the field. use_shell =
// false fails at plan time; the default (true, what v4.6 does) works and is never sent.
func TestScheduledTask_olderCoolify(t *testing.T) {
	f := acctest.NewDestinationTestEmulator(t)
	f.SetVersion("4.6.0")
	k := applicationTaskType
	prefix := tfacctest.RandomWithPrefix("tfacc")
	noUseShell := func(*terraform.State) error {
		bodies := f.ScheduledTaskBodies()
		if len(bodies) == 0 {
			return fmt.Errorf("the provider sent no scheduled task")
		}
		for _, b := range bodies {
			if strings.Contains(b, "use_shell") {
				return fmt.Errorf("the provider sent use_shell to Coolify v4.6.0: %s", b)
			}
		}
		return nil
	}
	tfresource.UnitTest(t, k.testCase(t,
		tfresource.TestStep{
			Config:      k.config(prefix, body("Backup", "echo hello", "daily", "  use_shell = false\n")),
			ExpectError: acctest.ErrorText("coolify_application_scheduled_task.use_shell needs Coolify v4.7.0 or newer; the instance runs v4.6.0"),
		},
		tfresource.TestStep{
			Config: k.config(prefix, body("Backup", "echo hello", "daily", "")),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("use_shell"), knownvalue.Bool(true)),
			},
			Check: noUseShell,
		},
		tfresource.TestStep{
			Config: k.config(prefix, body("Cleanup", "echo hello", "daily", "  use_shell = true\n")),
			Check:  noUseShell,
		},
	))
}
