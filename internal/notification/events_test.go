package notification_test

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The all-events cases set every event toggle of a channel on, then off, and import the result:
// each toggle must come back from the API with the configured value. Telegram also sets the
// topic of each event, email the Resend sender and key, Pushover the user key (write-only). The
// channels stay off (see notification_resource_test.go).

func TestAccNotificationEmail_allEvents(t *testing.T) {
	tfresource.Test(t, testNotificationAllEvents(t, emailChannel))
}
func TestAccNotificationDiscord_allEvents(t *testing.T) {
	tfresource.Test(t, testNotificationAllEvents(t, discordChannel))
}
func TestAccNotificationSlack_allEvents(t *testing.T) {
	tfresource.Test(t, testNotificationAllEvents(t, slackChannel))
}
func TestAccNotificationTelegram_allEvents(t *testing.T) {
	tfresource.Test(t, testNotificationAllEvents(t, telegramChannel))
}
func TestAccNotificationPushover_allEvents(t *testing.T) {
	tfresource.Test(t, testNotificationAllEvents(t, pushoverChannel))
}
func TestAccNotificationWebhook_allEvents(t *testing.T) {
	tfresource.Test(t, testNotificationAllEvents(t, webhookTest))
}

// TestNotification_allEvents runs the case of every channel against the emulator and also checks
// the write-only secret that the provider sent (the emulator hides it, as Coolify does).
func TestNotification_allEvents(t *testing.T) {
	for _, c := range allChannels {
		t.Run(c.name, func(t *testing.T) {
			emu := emulator.New(t)
			tc := testNotificationAllEvents(t, c)
			if secret := allEventsSecret[c.name]; secret != "" {
				for i, want := range []string{"tfacc-1", "tfacc-2"} {
					check := tc.Steps[i].Check
					tc.Steps[i].Check = tfresource.ComposeTestCheckFunc(check, func(*terraform.State) error {
						if got := emu.Setting("/notifications/"+c.name, secret); got != want {
							return fmt.Errorf("stored %s = %v, want %s", secret, got, want)
						}
						return nil
					})
				}
			}
			tfresource.UnitTest(t, tc)
		})
	}
}

// allEventsSecret is the secret that the all-events case sends with its write-only pair.
var allEventsSecret = map[string]string{"email": "resend_api_key", "pushover": "pushover_user_key"}

// v47Fields are the fields of the all-events case that Coolify v4.7 added (older versions refuse
// them, and the provider refuses them at plan time).
var v47Fields = map[string]bool{
	"resend_from_address": true, "resend_from_name": true,
	client.TelegramThreadField("image_vulnerabilities"): true,
}

// allEventValues are the values of step n: every event toggle on or off, the Telegram topics and
// the Resend sender. Without v4.7 the fields that it added are left out.
func allEventValues(c channelTest, on bool, n int, v47 bool) map[string]any {
	values := map[string]any{}
	for i, event := range client.NotificationEvents {
		values[c.event(event)] = on
		if c.name == "telegram" {
			values[client.TelegramThreadField(event)] = strconv.Itoa(n*100 + i)
		}
	}
	if c.name == "email" {
		values["resend_from_address"] = fmt.Sprintf("tfacc-%d@example.com", n)
		values["resend_from_name"] = fmt.Sprintf("tfacc %d", n)
	}
	if !v47 {
		delete(values, c.event("image_vulnerabilities"))
		for name := range v47Fields {
			delete(values, name)
		}
	}
	return values
}

// checkAPIToggles compares every event toggle of values with the API: the toggles are never
// hidden, so each must be in the answer (a hidden string is compared when the token may read it).
func checkAPIToggles(t *testing.T, c channelTest, values map[string]any) tfresource.TestCheckFunc {
	return func(*terraform.State) error {
		got, err := acctest.Client(t).GetNotificationSettings(t.Context(), c.name)
		if err != nil {
			return err
		}
		for name, want := range values {
			switch want := want.(type) {
			case bool:
				v, present, err := got.Bool(name)
				if err != nil || !present || v == nil || *v != want {
					return fmt.Errorf("%s: API %s = %v (present %t, %v), want %t", c.name, name, v, present, err, want)
				}
			case string:
				v, present, err := got.String(name)
				if err != nil || (present && (v == nil || *v != want)) {
					return fmt.Errorf("%s: API %s differs from %q (%v)", c.name, name, want, err)
				}
			}
		}
		return nil
	}
}

// testNotificationAllEvents: every toggle on (create), every toggle off (update), then an import
// that reads every toggle back. It builds the attribute names from client.NotificationEvents:
// covers: coolify_notification_email.deployment_success_email_notifications,
// coolify_notification_email.deployment_failure_email_notifications,
// coolify_notification_email.status_change_email_notifications,
// coolify_notification_email.restart_limit_reached_email_notifications,
// coolify_notification_email.backup_success_email_notifications,
// coolify_notification_email.backup_failure_email_notifications,
// coolify_notification_email.scheduled_task_success_email_notifications,
// coolify_notification_email.scheduled_task_failure_email_notifications,
// coolify_notification_email.docker_cleanup_success_email_notifications,
// coolify_notification_email.docker_cleanup_failure_email_notifications,
// coolify_notification_email.server_disk_usage_email_notifications,
// coolify_notification_email.server_reachable_email_notifications,
// coolify_notification_email.server_unreachable_email_notifications,
// coolify_notification_email.server_patch_email_notifications,
// coolify_notification_email.traefik_outdated_email_notifications,
// coolify_notification_email.image_vulnerabilities_email_notifications,
// coolify_notification_discord.deployment_success_discord_notifications,
// coolify_notification_discord.deployment_failure_discord_notifications,
// coolify_notification_discord.status_change_discord_notifications,
// coolify_notification_discord.restart_limit_reached_discord_notifications,
// coolify_notification_discord.backup_success_discord_notifications,
// coolify_notification_discord.backup_failure_discord_notifications,
// coolify_notification_discord.scheduled_task_success_discord_notifications,
// coolify_notification_discord.scheduled_task_failure_discord_notifications,
// coolify_notification_discord.docker_cleanup_success_discord_notifications,
// coolify_notification_discord.docker_cleanup_failure_discord_notifications,
// coolify_notification_discord.server_disk_usage_discord_notifications,
// coolify_notification_discord.server_reachable_discord_notifications,
// coolify_notification_discord.server_unreachable_discord_notifications,
// coolify_notification_discord.server_patch_discord_notifications,
// coolify_notification_discord.traefik_outdated_discord_notifications,
// coolify_notification_discord.image_vulnerabilities_discord_notifications,
// coolify_notification_slack.deployment_success_slack_notifications,
// coolify_notification_slack.deployment_failure_slack_notifications,
// coolify_notification_slack.status_change_slack_notifications,
// coolify_notification_slack.restart_limit_reached_slack_notifications,
// coolify_notification_slack.backup_success_slack_notifications,
// coolify_notification_slack.backup_failure_slack_notifications,
// coolify_notification_slack.scheduled_task_success_slack_notifications,
// coolify_notification_slack.scheduled_task_failure_slack_notifications,
// coolify_notification_slack.docker_cleanup_success_slack_notifications,
// coolify_notification_slack.docker_cleanup_failure_slack_notifications,
// coolify_notification_slack.server_disk_usage_slack_notifications,
// coolify_notification_slack.server_reachable_slack_notifications,
// coolify_notification_slack.server_unreachable_slack_notifications,
// coolify_notification_slack.server_patch_slack_notifications,
// coolify_notification_slack.traefik_outdated_slack_notifications,
// coolify_notification_slack.image_vulnerabilities_slack_notifications,
// coolify_notification_telegram.deployment_success_telegram_notifications,
// coolify_notification_telegram.deployment_failure_telegram_notifications,
// coolify_notification_telegram.status_change_telegram_notifications,
// coolify_notification_telegram.restart_limit_reached_telegram_notifications,
// coolify_notification_telegram.backup_success_telegram_notifications,
// coolify_notification_telegram.backup_failure_telegram_notifications,
// coolify_notification_telegram.scheduled_task_success_telegram_notifications,
// coolify_notification_telegram.scheduled_task_failure_telegram_notifications,
// coolify_notification_telegram.docker_cleanup_success_telegram_notifications,
// coolify_notification_telegram.docker_cleanup_failure_telegram_notifications,
// coolify_notification_telegram.server_disk_usage_telegram_notifications,
// coolify_notification_telegram.server_reachable_telegram_notifications,
// coolify_notification_telegram.server_unreachable_telegram_notifications,
// coolify_notification_telegram.server_patch_telegram_notifications,
// coolify_notification_telegram.traefik_outdated_telegram_notifications,
// coolify_notification_telegram.image_vulnerabilities_telegram_notifications,
// coolify_notification_pushover.deployment_success_pushover_notifications,
// coolify_notification_pushover.deployment_failure_pushover_notifications,
// coolify_notification_pushover.status_change_pushover_notifications,
// coolify_notification_pushover.restart_limit_reached_pushover_notifications,
// coolify_notification_pushover.backup_success_pushover_notifications,
// coolify_notification_pushover.backup_failure_pushover_notifications,
// coolify_notification_pushover.scheduled_task_success_pushover_notifications,
// coolify_notification_pushover.scheduled_task_failure_pushover_notifications,
// coolify_notification_pushover.docker_cleanup_success_pushover_notifications,
// coolify_notification_pushover.docker_cleanup_failure_pushover_notifications,
// coolify_notification_pushover.server_disk_usage_pushover_notifications,
// coolify_notification_pushover.server_reachable_pushover_notifications,
// coolify_notification_pushover.server_unreachable_pushover_notifications,
// coolify_notification_pushover.server_patch_pushover_notifications,
// coolify_notification_pushover.traefik_outdated_pushover_notifications,
// coolify_notification_pushover.image_vulnerabilities_pushover_notifications,
// coolify_notification_webhook.deployment_success_webhook_notifications,
// coolify_notification_webhook.deployment_failure_webhook_notifications,
// coolify_notification_webhook.status_change_webhook_notifications,
// coolify_notification_webhook.restart_limit_reached_webhook_notifications,
// coolify_notification_webhook.backup_success_webhook_notifications,
// coolify_notification_webhook.backup_failure_webhook_notifications,
// coolify_notification_webhook.scheduled_task_success_webhook_notifications,
// coolify_notification_webhook.scheduled_task_failure_webhook_notifications,
// coolify_notification_webhook.docker_cleanup_success_webhook_notifications,
// coolify_notification_webhook.docker_cleanup_failure_webhook_notifications,
// coolify_notification_webhook.server_disk_usage_webhook_notifications,
// coolify_notification_webhook.server_reachable_webhook_notifications,
// coolify_notification_webhook.server_unreachable_webhook_notifications,
// coolify_notification_webhook.server_patch_webhook_notifications,
// coolify_notification_webhook.traefik_outdated_webhook_notifications,
// coolify_notification_webhook.image_vulnerabilities_webhook_notifications,
// coolify_notification_telegram.telegram_notifications_deployment_success_thread_id,
// coolify_notification_telegram.telegram_notifications_deployment_failure_thread_id,
// coolify_notification_telegram.telegram_notifications_status_change_thread_id,
// coolify_notification_telegram.telegram_notifications_restart_limit_reached_thread_id,
// coolify_notification_telegram.telegram_notifications_backup_success_thread_id,
// coolify_notification_telegram.telegram_notifications_backup_failure_thread_id,
// coolify_notification_telegram.telegram_notifications_scheduled_task_success_thread_id,
// coolify_notification_telegram.telegram_notifications_scheduled_task_failure_thread_id,
// coolify_notification_telegram.telegram_notifications_docker_cleanup_success_thread_id,
// coolify_notification_telegram.telegram_notifications_docker_cleanup_failure_thread_id,
// coolify_notification_telegram.telegram_notifications_server_disk_usage_thread_id,
// coolify_notification_telegram.telegram_notifications_server_reachable_thread_id,
// coolify_notification_telegram.telegram_notifications_server_unreachable_thread_id,
// coolify_notification_telegram.telegram_notifications_server_patch_thread_id,
// coolify_notification_telegram.telegram_notifications_traefik_outdated_thread_id,
// coolify_notification_telegram.telegram_notifications_image_vulnerabilities_thread_id,
// coolify_notification_email.resend_from_address, coolify_notification_email.resend_from_name,
// coolify_notification_email.resend_api_key_wo, coolify_notification_email.resend_api_key_wo_version,
// coolify_notification_pushover.pushover_user_key_wo, coolify_notification_pushover.pushover_user_key_wo_version;
// the list names them for TestCoverage.
func testNotificationAllEvents(t *testing.T, c channelTest) tfresource.TestCase {
	v47 := true
	if older, err := acctest.Below(t, "4.7.0")(); err != nil {
		t.Fatal(err)
	} else if older {
		v47 = false
	}
	secret := allEventsSecret[c.name]
	config := func(values map[string]any, n int) string {
		body := hcl(values)
		if secret != "" {
			body += fmt.Sprintf("\n  %s_wo = \"tfacc-%d\"\n  %s_wo_version = %d", secret, n, secret, n)
		}
		return notificationConfig(c, body)
	}
	step := func(on bool, n int, action plancheck.ResourceActionType) tfresource.TestStep {
		values := allEventValues(c, on, n, v47)
		checks := valueChecks(c, values)
		if secret != "" {
			checks = append(checks,
				statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New(secret), knownvalue.Null()),
				statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New(secret+"_wo_version"), knownvalue.Int64Exact(int64(n))))
		}
		return tfresource.TestStep{
			Config: config(values, n),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(c.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: checks,
			Check:             tfresource.ComposeTestCheckFunc(checkMatchesAPI(t, c), checkAPIToggles(t, c, values)),
		}
	}
	// The import cannot read the hidden strings (without read:sensitive) or the write-only version.
	var ignore []string
	for name, v := range allEventValues(c, false, 2, v47) {
		if _, ok := v.(string); ok {
			ignore = append(ignore, name)
		}
	}
	if secret != "" {
		ignore = append(ignore, secret+"_wo_version")
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkMatchesAPI(t, c),
		Steps: []tfresource.TestStep{
			step(true, 1, plancheck.ResourceActionCreate),
			step(false, 2, plancheck.ResourceActionUpdate),
			{
				ResourceName:                         c.addr(),
				ImportState:                          true,
				ImportStateId:                        c.name,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "id",
				ImportStateVerifyIgnore:              ignore,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					// Each toggle comes from the API: off after the last step.
					for name, v := range allEventValues(c, false, 2, v47) {
						if b, ok := v.(bool); ok && states[0].Attributes[name] != strconv.FormatBool(b) {
							return fmt.Errorf("imported %s = %q, want %t", name, states[0].Attributes[name], b)
						}
					}
					return nil
				},
			},
		},
	}
}
