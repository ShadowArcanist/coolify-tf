package notification_test

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/notification"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The notification tests: TestAccNotification<Channel>_<case> runs against a real Coolify,
// TestNotification<Channel>_<case> against the Coolify emulator. One case function serves all
// channels. The acceptance tests never turn a channel on: Coolify would then send the
// notifications of the other tests to the test URLs (and turn the channel off after 3 failed
// deliveries). Only the emulator tests turn channels on. The URLs and the SMTP host are public
// names (example.com), because Coolify resolves them and refuses local and private addresses.

// channelTest describes a channel for the shared cases.
type channelTest struct {
	name    string         // "discord"
	enabled string         // the on/off attribute
	secret  string         // the secret of the write-only case
	create  map[string]any // values of the create step (string, bool or int)
	update  map[string]any // values that the update step changes
	invalid [][2]string    // HCL that is refused at plan time, and the error
	refused [2]string      // HCL that Coolify refuses, and its message
	// refusedSince is the first Coolify version that refuses it ("" for all).
	refusedSince string
	new          func() resource.Resource // the resource
}

func (c channelTest) addr() string { return "coolify_notification_" + c.name + ".test" }

// secretValue is a valid value of the channel's secret: a URL for a webhook URL.
func (c channelTest) secretValue(v string) string {
	if strings.HasSuffix(c.secret, "_url") {
		return "https://example.com/" + v
	}
	return v
}

// event is the API name of an event toggle of the channel.
func (c channelTest) event(e string) string { return client.NotificationEventField(e, c.name) }

func newWebhookChannel(name, enabled, url string, extra map[string]any, newResource func() resource.Resource) channelTest {
	c := channelTest{name: name, enabled: enabled, secret: url, new: newResource}
	c.create = map[string]any{enabled: false, url: "https://example.com/tfacc-" + name,
		c.event("deployment_failure"): true, c.event("status_change"): false}
	for k, v := range extra {
		c.create[k] = v
	}
	c.update = map[string]any{url: "https://example.com/tfacc-" + name + "-2", c.event("status_change"): true}
	c.invalid = [][2]string{
		{url + ` = "ftp://example.com/x"`, `must be an http or https URL`},
		{url + ` = ""`, `string length must be at least 1`},
	}
	c.refused = [2]string{url + ` = "https://127.0.0.1/tfacc"`, `points to a local or private address`}
	return c
}

var (
	// The write-only case sets the secret.
	// covers: coolify_notification_email.smtp_password_wo, coolify_notification_email.smtp_password_wo_version;
	emailChannel = channelTest{
		name: "email", enabled: "smtp_enabled", secret: "smtp_password", new: notification.NewEmailResource,
		create: map[string]any{
			"smtp_enabled": false, "smtp_from_address": "tfacc@example.com", "smtp_from_name": "tfacc",
			"smtp_recipients": "tfacc@example.com", "smtp_host": "example.com", "smtp_port": 587, "smtp_encryption": "starttls",
			"smtp_username": "tfacc", "smtp_password": "tfacc-password", "smtp_timeout": 30, "smtp_ehlo_domain": "tfacc.example.com",
			"resend_enabled": false, "resend_api_key": "re_tfacc", "use_instance_email_settings": false,
			"deployment_failure_email_notifications": true, "status_change_email_notifications": false,
			"deployment_commit_details_email_notifications": true,
		},
		update: map[string]any{
			"smtp_from_name": "tfacc 2", "smtp_port": 465, "smtp_encryption": "tls", "smtp_password": "tfacc-password-2",
			"status_change_email_notifications": true, "deployment_commit_details_email_notifications": false,
		},
		invalid: [][2]string{
			{`smtp_from_address = "tfacc"`, `must be an email address`},
			{`smtp_port = 70000`, `value must be between 1 and 65535`},
			{`smtp_encryption = "ssl"`, `value must be one of`},
			{`smtp_ehlo_domain = "tfacc_example.com"`, `must be a host name`},
			{`smtp_from_name = " tfacc"`, `must not start or end with whitespace`},
		},
		refused: [2]string{`smtp_host = "localhost"`, `The SMTP host points to a local or private address`},
		// Coolify before v4.7 does not check the SMTP host (versions research, docs-src/internal/coolify-versions.md).
		refusedSince: "4.7.0",
	}
	// covers: coolify_notification_discord.discord_enabled, coolify_notification_discord.discord_webhook_url,
	// coolify_notification_discord.discord_webhook_url_wo, coolify_notification_discord.discord_webhook_url_wo_version,
	// coolify_notification_discord.deployment_failure_discord_notifications,
	// coolify_notification_discord.status_change_discord_notifications,
	// coolify_notification_slack.slack_enabled, coolify_notification_slack.slack_webhook_url,
	// coolify_notification_slack.slack_webhook_url_wo, coolify_notification_slack.slack_webhook_url_wo_version,
	// coolify_notification_slack.deployment_failure_slack_notifications,
	// coolify_notification_slack.status_change_slack_notifications,
	// coolify_notification_webhook.webhook_enabled, coolify_notification_webhook.webhook_url,
	// coolify_notification_webhook.webhook_url_wo, coolify_notification_webhook.webhook_url_wo_version,
	// coolify_notification_webhook.deployment_failure_webhook_notifications,
	// coolify_notification_webhook.status_change_webhook_notifications,
	// coolify_notification_telegram.telegram_token_wo, coolify_notification_telegram.telegram_token_wo_version;
	// The webhook channels set their on/off attribute, URL, two events and the write-only URL; the
	// telegram write-only case sets the token.
	discordChannel = newWebhookChannel("discord", "discord_enabled", "discord_webhook_url",
		map[string]any{"discord_ping_enabled": false}, notification.NewDiscordResource)
	slackChannel    = newWebhookChannel("slack", "slack_enabled", "slack_webhook_url", nil, notification.NewSlackResource)
	webhookTest     = newWebhookChannel("webhook", "webhook_enabled", "webhook_url", nil, notification.NewWebhookResource)
	telegramChannel = channelTest{
		name: "telegram", enabled: "telegram_enabled", secret: "telegram_token", new: notification.NewTelegramResource,
		create: map[string]any{
			"telegram_enabled": false, "telegram_token": "123456:tfacc", "telegram_chat_id": "-100123",
			"telegram_notifications_deployment_failure_thread_id": "42",
			"deployment_failure_telegram_notifications":           true, "status_change_telegram_notifications": false,
		},
		update: map[string]any{
			"telegram_token": "123456:tfacc-2", "telegram_chat_id": "-100124",
			"telegram_notifications_deployment_failure_thread_id": "43", "status_change_telegram_notifications": true,
		},
		invalid: [][2]string{
			{`telegram_chat_id = " 1"`, `must not start or end with whitespace`},
			{`telegram_token = ""`, `string length must be at least 1`},
		},
	}
	// The write-only case sets the secret.
	// covers: coolify_notification_pushover.pushover_api_token_wo, coolify_notification_pushover.pushover_api_token_wo_version;
	pushoverChannel = channelTest{
		name: "pushover", enabled: "pushover_enabled", secret: "pushover_api_token", new: notification.NewPushoverResource,
		create: map[string]any{
			"pushover_enabled": false, "pushover_user_key": "tfacc-user", "pushover_api_token": "tfacc-token",
			"deployment_failure_pushover_notifications": true, "status_change_pushover_notifications": false,
		},
		update: map[string]any{"pushover_user_key": "tfacc-user-2", "status_change_pushover_notifications": true},
		invalid: [][2]string{
			{`pushover_user_key = ""`, `string length must be at least 1`},
			{fmt.Sprintf(`pushover_api_token = %q`, strings.Repeat("x", 256)), `must be 1 to 255 characters`},
		},
	}
	allChannels = []channelTest{emailChannel, discordChannel, slackChannel, telegramChannel, pushoverChannel, webhookTest}
)

func TestAccNotificationEmail_basic(t *testing.T) {
	tfresource.Test(t, testNotificationBasic(t, emailChannel))
}
func TestAccNotificationEmail_update(t *testing.T) {
	tfresource.Test(t, testNotificationUpdate(t, emailChannel, false))
}
func TestAccNotificationEmail_import(t *testing.T) {
	tfresource.Test(t, testNotificationImport(t, emailChannel))
}
func TestAccNotificationEmail_disappears(t *testing.T) {
	tfresource.Test(t, testNotificationDisappears(t, emailChannel))
}
func TestAccNotificationEmail_writeOnly(t *testing.T) {
	tfresource.Test(t, testNotificationWriteOnly(t, emailChannel))
}
func TestAccNotificationEmail_validation(t *testing.T) {
	tfresource.Test(t, testNotificationValidation(t, emailChannel))
}

func TestAccNotificationDiscord_basic(t *testing.T) {
	tfresource.Test(t, testNotificationBasic(t, discordChannel))
}
func TestAccNotificationDiscord_update(t *testing.T) {
	tfresource.Test(t, testNotificationUpdate(t, discordChannel, false))
}
func TestAccNotificationDiscord_import(t *testing.T) {
	tfresource.Test(t, testNotificationImport(t, discordChannel))
}
func TestAccNotificationDiscord_disappears(t *testing.T) {
	tfresource.Test(t, testNotificationDisappears(t, discordChannel))
}
func TestAccNotificationDiscord_writeOnly(t *testing.T) {
	tfresource.Test(t, testNotificationWriteOnly(t, discordChannel))
}
func TestAccNotificationDiscord_validation(t *testing.T) {
	tfresource.Test(t, testNotificationValidation(t, discordChannel))
}

func TestAccNotificationSlack_basic(t *testing.T) {
	tfresource.Test(t, testNotificationBasic(t, slackChannel))
}
func TestAccNotificationSlack_update(t *testing.T) {
	tfresource.Test(t, testNotificationUpdate(t, slackChannel, false))
}
func TestAccNotificationSlack_import(t *testing.T) {
	tfresource.Test(t, testNotificationImport(t, slackChannel))
}
func TestAccNotificationSlack_disappears(t *testing.T) {
	tfresource.Test(t, testNotificationDisappears(t, slackChannel))
}
func TestAccNotificationSlack_writeOnly(t *testing.T) {
	tfresource.Test(t, testNotificationWriteOnly(t, slackChannel))
}
func TestAccNotificationSlack_validation(t *testing.T) {
	tfresource.Test(t, testNotificationValidation(t, slackChannel))
}

func TestAccNotificationTelegram_basic(t *testing.T) {
	tfresource.Test(t, testNotificationBasic(t, telegramChannel))
}
func TestAccNotificationTelegram_update(t *testing.T) {
	tfresource.Test(t, testNotificationUpdate(t, telegramChannel, false))
}
func TestAccNotificationTelegram_import(t *testing.T) {
	tfresource.Test(t, testNotificationImport(t, telegramChannel))
}
func TestAccNotificationTelegram_disappears(t *testing.T) {
	tfresource.Test(t, testNotificationDisappears(t, telegramChannel))
}
func TestAccNotificationTelegram_writeOnly(t *testing.T) {
	tfresource.Test(t, testNotificationWriteOnly(t, telegramChannel))
}
func TestAccNotificationTelegram_validation(t *testing.T) {
	tfresource.Test(t, testNotificationValidation(t, telegramChannel))
}

func TestAccNotificationPushover_basic(t *testing.T) {
	tfresource.Test(t, testNotificationBasic(t, pushoverChannel))
}
func TestAccNotificationPushover_update(t *testing.T) {
	tfresource.Test(t, testNotificationUpdate(t, pushoverChannel, false))
}
func TestAccNotificationPushover_import(t *testing.T) {
	tfresource.Test(t, testNotificationImport(t, pushoverChannel))
}
func TestAccNotificationPushover_disappears(t *testing.T) {
	tfresource.Test(t, testNotificationDisappears(t, pushoverChannel))
}
func TestAccNotificationPushover_writeOnly(t *testing.T) {
	tfresource.Test(t, testNotificationWriteOnly(t, pushoverChannel))
}
func TestAccNotificationPushover_validation(t *testing.T) {
	tfresource.Test(t, testNotificationValidation(t, pushoverChannel))
}

func TestAccNotificationWebhook_basic(t *testing.T) {
	tfresource.Test(t, testNotificationBasic(t, webhookTest))
}
func TestAccNotificationWebhook_update(t *testing.T) {
	tfresource.Test(t, testNotificationUpdate(t, webhookTest, false))
}
func TestAccNotificationWebhook_import(t *testing.T) {
	tfresource.Test(t, testNotificationImport(t, webhookTest))
}
func TestAccNotificationWebhook_disappears(t *testing.T) {
	tfresource.Test(t, testNotificationDisappears(t, webhookTest))
}
func TestAccNotificationWebhook_writeOnly(t *testing.T) {
	tfresource.Test(t, testNotificationWriteOnly(t, webhookTest))
}
func TestAccNotificationWebhook_validation(t *testing.T) {
	tfresource.Test(t, testNotificationValidation(t, webhookTest))
}

// emulatorTest runs a case of every channel against the emulator, one subtest per channel.
func emulatorTest(t *testing.T, testCase func(*testing.T, channelTest) tfresource.TestCase) {
	for _, c := range allChannels {
		t.Run(c.name, func(t *testing.T) {
			emulator.New(t)
			tfresource.UnitTest(t, testCase(t, c))
		})
	}
}

func TestNotification_basic(t *testing.T)  { emulatorTest(t, testNotificationBasic) }
func TestNotification_import(t *testing.T) { emulatorTest(t, testNotificationImport) }

// TestNotification_update also turns the channels on and off (emulator only).
func TestNotification_update(t *testing.T) {
	emulatorTest(t, func(t *testing.T, c channelTest) tfresource.TestCase { return testNotificationUpdate(t, c, true) })
}

func TestNotification_disappears(t *testing.T) { emulatorTest(t, testNotificationDisappears) }

func TestNotification_writeOnly(t *testing.T) {
	for _, c := range allChannels {
		t.Run(c.name, func(t *testing.T) {
			emu := emulator.New(t)
			tc := testNotificationWriteOnly(t, c)
			// The emulator keeps the hidden secret: check what the provider sent.
			for i, want := range []string{"tfacc-secret-1", "tfacc-secret-1", "tfacc-secret-2"} {
				check := tc.Steps[i].Check
				tc.Steps[i].Check = tfresource.ComposeTestCheckFunc(check, func(*terraform.State) error {
					if got, want := emu.Setting("/notifications/"+c.name, c.secret), c.secretValue(want); got != want {
						return fmt.Errorf("stored %s = %v, want %s", c.secret, got, want)
					}
					return nil
				})
			}
			tfresource.UnitTest(t, tc)
		})
	}
}

func TestNotification_validation(t *testing.T) {
	for _, c := range allChannels {
		t.Run(c.name, func(t *testing.T) {
			emulator.New(t).ExpectRejections = true
			tfresource.UnitTest(t, testNotificationValidation(t, c))
		})
	}
}

// TestNotification_allFields sets every attribute of every channel once: the emulator, which
// copies the controller's allowed fields and rules, accepts them all.
func TestNotification_allFields(t *testing.T) {
	for _, c := range allChannels {
		t.Run(c.name, func(t *testing.T) {
			emulator.New(t)
			var lines []string
			for name, attr := range acctest.ResourceSchema(t, c.new()).Attributes {
				if !attr.IsOptional() || strings.HasSuffix(name, "_wo") || strings.HasSuffix(name, "_wo_version") {
					continue
				}
				lines = append(lines, fmt.Sprintf("%s = %s", name, sampleValue(name, attr.GetType().String())))
			}
			sort.Strings(lines)
			tfresource.UnitTest(t, tfresource.TestCase{
				PreCheck:                 func() { acctest.PreCheck(t) },
				ProtoV6ProviderFactories: acctest.ProviderFactories,
				Steps: []tfresource.TestStep{{
					Config: notificationConfig(c, strings.Join(lines, "\n  ")),
					Check:  checkMatchesAPI(t, c),
				}},
			})
		})
	}
}

// sampleValue is a valid HCL value for the attribute.
func sampleValue(name, typ string) string {
	switch {
	case strings.Contains(typ, "Bool"):
		return "true"
	case name == "smtp_port":
		return "2525"
	case strings.Contains(typ, "Int64"):
		return "10"
	case strings.HasSuffix(name, "_address"), name == "smtp_recipients":
		return `"tfacc@example.com"`
	case strings.HasSuffix(name, "_url"):
		return `"https://example.com/tfacc"`
	case name == "smtp_encryption":
		return `"tls"`
	case name == "smtp_host", name == "smtp_ehlo_domain":
		return `"example.com"`
	}
	return `"tfacc"`
}

// TestNotification_fieldsMatchClient: the attributes that a channel sends are the fields that the
// client lets it send (client.NotificationFields, checked against the controller).
func TestNotification_fieldsMatchClient(t *testing.T) {
	for _, c := range allChannels {
		var got []string
		for name, attr := range acctest.ResourceSchema(t, c.new()).Attributes {
			if attr.IsOptional() && !strings.HasSuffix(name, "_wo") && !strings.HasSuffix(name, "_wo_version") {
				got = append(got, name)
			}
		}
		want := append([]string{}, client.NotificationFields[c.name]...)
		sort.Strings(got)
		sort.Strings(want)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: attributes %v, want the client's fields %v", c.name, got, want)
		}
	}
}

// TestNotification_replace: every change is an update in place.
func TestNotification_replace(t *testing.T) {
	for _, c := range allChannels {
		acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, c.new()))
	}
}

// TestNotification_schema: the secrets (webhook URLs, tokens, keys, passwords) are sensitive.
func TestNotification_schema(t *testing.T) {
	secrets := []string{"smtp_password", "resend_api_key", "discord_webhook_url", "slack_webhook_url", "telegram_token",
		"pushover_user_key", "pushover_api_token", "webhook_url"}
	for _, c := range allChannels {
		for name, attr := range acctest.ResourceSchema(t, c.new()).Attributes {
			secret := strings.TrimSuffix(name, "_wo")
			want := false
			for _, s := range secrets {
				want = want || s == secret
			}
			if attr.IsSensitive() != want {
				t.Errorf("%s: attribute %s: Sensitive = %t, want %t", c.name, name, attr.IsSensitive(), want)
			}
			if attr.IsWriteOnly() != (want && strings.HasSuffix(name, "_wo")) {
				t.Errorf("%s: attribute %s: WriteOnly = %t", c.name, name, attr.IsWriteOnly())
			}
		}
	}
}

func checkMatchesAPI(t *testing.T, c channelTest) tfresource.TestCheckFunc {
	return acctest.CheckSettingsMatchAPI(t, c.addr(), func(cl *client.Client, ctx context.Context) (client.Settings, error) {
		return cl.GetNotificationSettings(ctx, c.name)
	})
}

// valueChecks expects the configured values in the state (secrets too: they come from the
// configuration).
func valueChecks(c channelTest, values map[string]any) []statecheck.StateCheck {
	checks := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("id"), knownvalue.StringExact(c.name)),
		statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New("team_id"), knownvalue.NotNull()),
	}
	for name, v := range values {
		var want knownvalue.Check
		switch v := v.(type) {
		case bool:
			want = knownvalue.Bool(v)
		case int:
			want = knownvalue.Int64Exact(int64(v))
		case string:
			want = knownvalue.StringExact(v)
		}
		checks = append(checks, statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New(name), want))
	}
	return checks
}

// merged returns the values of base with the values of change.
func merged(base, change map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range change {
		out[k] = v
	}
	return out
}

// testNotificationBasic: create sends the configured values, the second plan is empty, and
// destroy leaves the settings in Coolify.
func testNotificationBasic(t *testing.T, c channelTest) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkMatchesAPI(t, c),
		Steps: []tfresource.TestStep{
			{
				Config: notificationConfig(c, hcl(c.create)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(c.addr(), plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: valueChecks(c, c.create),
				Check:             checkMatchesAPI(t, c),
			},
		},
	}
}

// testNotificationUpdate: the values change in place. With enable, the middle step also turns the
// channel on; the last step turns it off again.
func testNotificationUpdate(t *testing.T, c channelTest, enable bool) tfresource.TestCase {
	step := func(values map[string]any, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: notificationConfig(c, hcl(values)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(c.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: valueChecks(c, values),
			Check:             checkMatchesAPI(t, c),
		}
	}
	updated := merged(c.create, c.update)
	if enable {
		updated[c.enabled] = true
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkMatchesAPI(t, c),
		Steps: []tfresource.TestStep{
			step(c.create, plancheck.ResourceActionCreate),
			step(updated, plancheck.ResourceActionUpdate),
			step(c.create, plancheck.ResourceActionUpdate),
		},
	}
}

// testNotificationImport: import with the channel name as ID gives the same state as the create,
// except the secrets and the fields that Coolify hides (they come from the configuration).
func testNotificationImport(t *testing.T, c channelTest) tfresource.TestCase {
	// Every string of the test values is a secret or hidden, except these two.
	var hidden []string
	for name := range c.create {
		if v, ok := c.create[name].(string); ok && v != "" && name != "smtp_encryption" && name != "smtp_ehlo_domain" {
			hidden = append(hidden, name)
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkMatchesAPI(t, c),
		Steps: []tfresource.TestStep{
			{Config: notificationConfig(c, hcl(c.create))},
			{
				ResourceName:                         c.addr(),
				ImportState:                          true,
				ImportStateId:                        c.name,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "id",
				ImportStateVerifyIgnore:              hidden,
			},
		},
	}
}

// testNotificationDisappears: a toggle changed outside Terraform shows as an update, and the next
// apply sets it again. (Coolify cannot delete the settings: this is the drift check.)
func testNotificationDisappears(t *testing.T, c channelTest) tfresource.TestCase {
	config := notificationConfig(c, hcl(c.create))
	toggle := c.event("deployment_failure")
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkMatchesAPI(t, c),
		Steps: []tfresource.TestStep{
			{
				Config: config,
				Check: func(*terraform.State) error {
					_, err := acctest.Client(t).UpdateNotificationSettings(t.Context(), c.name, map[string]any{toggle: false})
					return err
				},
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(c.addr(), plancheck.ResourceActionUpdate)},
				},
				ExpectNonEmptyPlan: true,
			},
			{
				Config:            config,
				ConfigStateChecks: valueChecks(c, c.create),
				Check:             checkMatchesAPI(t, c),
			},
		},
	}
}

// testNotificationWriteOnly: the secret's write-only pair never reaches the state. A new value
// without a new version changes nothing; a new version sends it.
func testNotificationWriteOnly(t *testing.T, c channelTest) tfresource.TestCase {
	config := func(secret string, version int) string {
		values := merged(c.create, nil)
		delete(values, c.secret)
		return notificationConfig(c, hcl(values)+fmt.Sprintf("\n  %s_wo = %q\n  %s_wo_version = %d", c.secret, c.secretValue(secret), c.secret, version))
	}
	stateChecks := func(version int64) []statecheck.StateCheck {
		return []statecheck.StateCheck{
			statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New(c.secret), knownvalue.Null()),
			statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New(c.secret+"_wo"), knownvalue.Null()),
			statecheck.ExpectKnownValue(c.addr(), tfjsonpath.New(c.secret+"_wo_version"), knownvalue.Int64Exact(version)),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkMatchesAPI(t, c),
		Steps: []tfresource.TestStep{
			{
				Config: config("tfacc-secret-1", 1),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(c.addr(), plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: stateChecks(1),
				Check:             checkMatchesAPI(t, c),
			},
			{
				// Terraform does not see the new value of a write-only attribute.
				Config:   config("tfacc-secret-2", 1),
				PlanOnly: true,
				Check:    checkMatchesAPI(t, c),
			},
			{
				Config: config("tfacc-secret-2", 2),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(c.addr(), plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: stateChecks(2),
				Check:             checkMatchesAPI(t, c),
			},
		},
	}
}

// testNotificationValidation: plan-time validation copies the controller's rules, Coolify's own
// refusals reach the user, and the import ID is fixed.
func testNotificationValidation(t *testing.T, c channelTest) tfresource.TestCase {
	var steps []tfresource.TestStep
	for _, invalid := range c.invalid {
		steps = append(steps, tfresource.TestStep{Config: notificationConfig(c, invalid[0]), ExpectError: regexp.MustCompile(invalid[1])})
	}
	steps = append(steps,
		tfresource.TestStep{
			Config:      notificationConfig(c, fmt.Sprintf("%s_wo = \"x\"", c.secret)),
			ExpectError: regexp.MustCompile(c.secret + `_wo_version`),
		},
		tfresource.TestStep{
			Config:        notificationConfig(c, ""),
			ResourceName:  c.addr(),
			ImportState:   true,
			ImportStateId: "team",
			ExpectError:   regexp.MustCompile(`Import the .* notification settings with the ID "` + c.name + `"`),
		},
	)
	if c.refused[0] != "" {
		step := tfresource.TestStep{
			Config:      notificationConfig(c, c.refused[0]),
			ExpectError: acctest.ErrorText(c.refused[1]),
		}
		if c.refusedSince != "" {
			step.SkipFunc = acctest.Below(t, c.refusedSince)
		}
		steps = append(steps, step)
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps:                    steps,
	}
}

// hcl writes the values as attributes, in a stable order.
func hcl(values map[string]any) string {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	lines := make([]string, 0, len(names))
	for _, name := range names {
		switch v := values[name].(type) {
		case string:
			lines = append(lines, fmt.Sprintf("%s = %q", name, v))
		default:
			lines = append(lines, fmt.Sprintf("%s = %v", name, v))
		}
	}
	return strings.Join(lines, "\n  ")
}

func notificationConfig(c channelTest, body string) string {
	return fmt.Sprintf(`
resource "coolify_notification_%s" "test" {
  %s
}
`, c.name, body)
}
