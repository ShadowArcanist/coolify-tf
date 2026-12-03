package notification_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// TestNotification_olderCoolify: the fields that Coolify v4.7 added fail at plan time on v4.6
// (which refuses them with 422); the other fields work.
func TestNotification_olderCoolify(t *testing.T) {
	emulator.New(t).SetVersion("4.6.0")
	needs := func(c channelTest, attr, value string) tfresource.TestStep {
		return tfresource.TestStep{
			Config: notificationConfig(c, attr+" = "+value),
			ExpectError: acctest.ErrorText("coolify_notification_" + c.name + "." + attr +
				" needs Coolify v4.7.0 or newer; the instance runs v4.6.0"),
		}
	}
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			needs(discordChannel, "image_vulnerabilities_discord_notifications", "false"),
			needs(telegramChannel, "telegram_notifications_image_vulnerabilities_thread_id", `"7"`),
			needs(emailChannel, "resend_from_name", `"tfacc"`),
			{
				Config: notificationConfig(discordChannel, "deployment_failure_discord_notifications = true"),
				ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue(discordChannel.addr(),
					tfjsonpath.New("deployment_failure_discord_notifications"), knownvalue.Bool(true))},
			},
		},
	})
}
