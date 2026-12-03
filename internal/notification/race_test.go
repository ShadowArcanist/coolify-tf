package notification_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Race tests (acctest.RaceCase): a second side changes the email notification settings at an
// exact point of an apply. Coolify cannot delete settings, and create and update answer them: only
// the plan-apply and update cases exist. The channel stays off.

func TestAccNotificationEmail_racePlanApply(t *testing.T) {
	acctest.Race(t, emailRace, acctest.RacePlanApply)
}
func TestAccNotificationEmail_raceUpdateReadBack(t *testing.T) {
	acctest.Race(t, emailRace, acctest.RaceUpdateReadBack)
}

func TestNotificationEmail_racePlanApply(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, emailRace, acctest.RacePlanApply)
}
func TestNotificationEmail_raceUpdateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, emailRace, acctest.RaceUpdateReadBack)
}

// emailRace: the configuration changes the sender name; the second side changes the port. The
// update sends only the changed fields, so a change after the plan ends in the clear error.
func emailRace(t *testing.T) acctest.RaceTarget {
	return acctest.RaceTarget{
		Addr:   emailChannel.addr(),
		Field:  "smtp_from_name",
		Values: [2]string{"tfacc race 1", "tfacc race 2"},
		Config: func(v string) string {
			return notificationConfig(emailChannel, fmt.Sprintf("smtp_enabled = false\n  smtp_from_address = \"tfacc@example.com\"\n  smtp_from_name = %q\n  smtp_port = 587", v))
		},
		Update:         acctest.RaceRequest{Method: "PATCH", Path: `/notifications/email`},
		PlanApplyFails: true,
		Change: func(t *testing.T, _ string) {
			_, err := acctest.Outside(t).UpdateNotificationSettings(t.Context(), "email", map[string]any{"smtp_port": 25})
			acctest.Must(t, "smtp_port", err)
		},
		CheckAPI: func(string) tfresource.TestCheckFunc { return checkMatchesAPI(t, emailChannel) },
	}
}

// Two configurations manage the same settings: both applies succeed (Coolify keeps the last
// value), the first configuration's next plan shows the change, and its apply sets its value
// again. The second configuration's destroy only forgets the settings.

func TestAccNotificationEmail_raceTwoConfigs(t *testing.T) {
	tfresource.Test(t, testEmailRaceTwoConfigs(t, true))
}
func TestNotificationEmail_raceTwoConfigs(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testEmailRaceTwoConfigs(t, false))
}

// The port is the value: Coolify hides the sender name and address from tokens without
// read:sensitive.
func testEmailRaceTwoConfigs(t *testing.T, acceptance bool) tfresource.TestCase {
	config := func(port int) string {
		return notificationConfig(emailChannel, fmt.Sprintf("smtp_enabled = false\n  smtp_from_address = \"tfacc@example.com\"\n  smtp_port = %d", port))
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{Config: config(587)},
			{
				PreConfig: func() {
					t.Run("second configuration", func(t *testing.T) {
						acctest.RunCase(t, acceptance, tfresource.TestCase{
							PreCheck:                 func() { acctest.PreCheck(t) },
							ProtoV6ProviderFactories: acctest.ProviderFactories,
							Steps: []tfresource.TestStep{{
								Config: config(2525),
								ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue(emailChannel.addr(),
									tfjsonpath.New("smtp_port"), knownvalue.Int64Exact(2525))},
								Check: checkMatchesAPI(t, emailChannel),
							}},
						})
					})
				},
				Config:             config(587),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(emailChannel.addr(), plancheck.ResourceActionUpdate),
				}},
			},
			{
				Config: config(587),
				ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue(emailChannel.addr(),
					tfjsonpath.New("smtp_port"), knownvalue.Int64Exact(587))},
				Check: checkMatchesAPI(t, emailChannel),
			},
		},
	}
}
