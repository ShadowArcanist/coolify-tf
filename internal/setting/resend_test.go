package setting_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The Resend case sets the Resend fields and the sender of the notification emails (Coolify
// v4.7 added resend_from_* and notification_from_*); Resend stays off.

func TestAccSettingEmail_resend(t *testing.T) {
	requireWriteSensitive(t)
	acctest.SkipBelow(t, "4.7.0")
	tfresource.Test(t, testSettingEmailResend(t))
}

func TestSettingEmail_resend(t *testing.T) {
	emu := newEmulator(t)
	tc := testSettingEmailResend(t)
	// The emulator keeps the hidden key: check what the provider sent.
	for i, want := range []string{"re_tfacc_1", "re_tfacc_2", "re_tfacc_2"} {
		check := tc.Steps[i].Check
		tc.Steps[i].Check = tfresource.ComposeTestCheckFunc(check, func(*terraform.State) error {
			if got := emu.Setting("/settings/email", "resend_api_key"); got != want {
				return fmt.Errorf("stored resend_api_key = %v, want %s", got, want)
			}
			return nil
		})
	}
	tfresource.UnitTest(t, tc)
}

// testSettingEmailResend: the Resend key in the state, then its write-only pair, then the sender
// fields removed from the configuration (Coolify keeps them: the plan is empty).
func testSettingEmailResend(t *testing.T) tfresource.TestCase {
	senders := func(n int) string {
		return fmt.Sprintf(`resend_enabled         = false
  resend_from_address    = "tfacc-resend-%[1]d@example.com"
  resend_from_name       = "tfacc resend %[1]d"
  notification_from_name = "tfacc notifications %[1]d"`, n)
	}
	senderChecks := func(n int) []statecheck.StateCheck {
		return []statecheck.StateCheck{
			statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("resend_enabled"), knownvalue.Bool(false)),
			statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("resend_from_address"), knownvalue.StringExact(fmt.Sprintf("tfacc-resend-%d@example.com", n))),
			statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("resend_from_name"), knownvalue.StringExact(fmt.Sprintf("tfacc resend %d", n))),
			statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("notification_from_name"), knownvalue.StringExact(fmt.Sprintf("tfacc notifications %d", n))),
		}
	}
	writeOnly := testSettingEmailConfig(senders(2) + `
  resend_api_key_wo         = "re_tfacc_2"
  resend_api_key_wo_version = 1`)
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkEmailMatchesAPI(t),
		Steps: []tfresource.TestStep{
			{
				Config: testSettingEmailConfig(senders(1) + `
  resend_api_key = "re_tfacc_1"`),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(emailAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: append(senderChecks(1),
					statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("resend_api_key"), knownvalue.StringExact("re_tfacc_1"))),
				Check: checkEmailMatchesAPI(t),
			},
			{
				Config: writeOnly,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(emailAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: append(senderChecks(2),
					statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("resend_api_key"), knownvalue.Null()),
					statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("resend_api_key_wo_version"), knownvalue.Int64Exact(1))),
				Check: checkEmailMatchesAPI(t),
			},
			{
				// The sender fields are Optional and Computed: without them the state keeps the
				// values that Coolify has. Only the write-only version goes away.
				Config: testSettingEmailConfig(`resend_enabled = false`),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(emailAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: append(senderChecks(2),
					statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("resend_api_key_wo_version"), knownvalue.Null())),
				Check: checkEmailMatchesAPI(t),
			},
		},
	}
}
