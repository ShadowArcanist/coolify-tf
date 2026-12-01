package notification_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/emulator"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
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
