package notification

import (
	"context"
	"regexp"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// channel describes a notification channel of Coolify. Its attributes are its fields, then a
// toggle for each event (client.NotificationEvents), then the Telegram topics of each event.
type channel struct {
	name   string // "discord": coolify_notification_discord, /notifications/discord
	title  string // "Discord"
	fields []common.SettingsField
}

// events describes client.NotificationEvents: "when ..." for the descriptions.
var events = map[string]string{
	"deployment_success":     "a deployment succeeds",
	"deployment_failure":     "a deployment fails",
	"status_change":          "the status of a resource changes (for example, it stops)",
	"restart_limit_reached":  "a container is restarted too often and reaches its restart limit",
	"backup_success":         "a database backup succeeds",
	"backup_failure":         "a database backup fails",
	"scheduled_task_success": "a scheduled task succeeds",
	"scheduled_task_failure": "a scheduled task fails",
	"docker_cleanup_success": "a Docker cleanup of a server succeeds",
	"docker_cleanup_failure": "a Docker cleanup of a server fails",
	"server_disk_usage":      "the disk usage of a server is above its limit",
	"server_reachable":       "a server is reachable again",
	"server_unreachable":     "a server is not reachable",
	"server_patch":           "a server has package updates",
	"traefik_outdated":       "the Traefik proxy of a server is outdated",
	"image_vulnerabilities":  "an image scan finds vulnerabilities",
}

// Validators that copy the rules of NotificationsController::channelConfig.
var (
	emailAddress = common.EmailAddress()
	// SafeWebhookUrl: an http(s) URL with a host. The DNS check is Coolify's.
	webhookURL = stringvalidator.RegexMatches(regexp.MustCompile(`^(?i:https?)://[^/?#\s]+\S*$`), "must be an http or https URL")
	hostname   = common.Hostname()
)

// v47 marks a field that Coolify v4.7 added to the notification settings models ($fillable):
// older versions refuse it (422 "This field is not allowed.").
func v47(f common.SettingsField) common.SettingsField {
	f.Minimum = "4.7.0"
	return f
}

// newEvents are the events that Coolify v4.7 added (client.NotificationEvents).
var newEvents = map[string]bool{"image_vulnerabilities": true}

func boolField(name, description string) common.SettingsField {
	return common.SettingsField{Name: name, Kind: common.SettingsBool, Description: description}
}

// text is a string of up to maxChars characters (Laravel's max counts characters; 0: no limit).
func text(name, description string, maxChars int, hidden bool, validators ...validator.String) common.SettingsField {
	if maxChars > 0 {
		validators = append([]validator.String{common.Characters(1, maxChars)}, validators...)
	}
	return common.SettingsField{Name: name, Kind: common.SettingsString, Description: description, Hidden: hidden, String: validators}
}

// secret is a hidden string with a write-only pair.
func secret(name, description string, validators ...validator.String) common.SettingsField {
	return common.SettingsField{Name: name, Kind: common.SettingsSecret, Description: description, Hidden: true, String: validators}
}

func enabled(name, title string) common.SettingsField {
	return boolField(name, "Whether Coolify sends notifications by "+title+". Coolify turns it off by itself after 3 failed "+
		"deliveries in a row (a wrong URL, token or key), which then shows as a change in the plan.")
}

func webhook(name, title string) common.SettingsField {
	return secret(name, "Webhook URL of the "+title+" channel. Coolify resolves its host and refuses local and private addresses "+
		"unless an instance admin allows them (Settings, Advanced).", webhookURL)
}

var channels = map[string]channel{
	"email": {name: "email", title: "email", fields: []common.SettingsField{
		boolField("smtp_enabled", "Whether Coolify sends the team's emails with the SMTP server of this resource. Coolify turns it "+
			"(and `resend_enabled`) off by itself after 3 failed deliveries in a row."),
		text("smtp_from_address", "Sender address of the emails sent by SMTP.", 0, true, emailAddress),
		text("smtp_from_name", "Sender name of the emails sent by SMTP, up to 255 characters.", 255, true),
		text("smtp_recipients", "Recipients of the notification emails (comma separated), up to 1000 characters.", 1000, true),
		text("smtp_host", "Host name or IP address of the SMTP server, up to 255 characters. Since v4.7 Coolify resolves it and "+
			"refuses local addresses (and private ones on Coolify Cloud) unless an instance admin allows them.", 255, true),
		{Name: "smtp_port", Kind: common.SettingsInt64, Description: "Port of the SMTP server, 1 to 65535.",
			Int64: []validator.Int64{int64validator.Between(1, 65535)}},
		{Name: "smtp_encryption", Kind: common.SettingsString, Description: "Encryption of the SMTP connection: `starttls`, `tls` or `none`.",
			String: []validator.String{stringvalidator.OneOf("starttls", "tls", "none")}},
		text("smtp_username", "User name for the SMTP server, up to 255 characters.", 255, true),
		secret("smtp_password", "Password for the SMTP server, up to 255 characters.", common.Characters(1, 255)),
		{Name: "smtp_timeout", Kind: common.SettingsInt64, Description: "Timeout of the SMTP connection in seconds, 0 or more.",
			Int64: []validator.Int64{int64validator.AtLeast(0)}},
		text("smtp_ehlo_domain", "Host name that Coolify sends with SMTP `EHLO`, up to 253 characters. Coolify uses the system's "+
			"when it is not set.", 0, false, hostname),
		boolField("resend_enabled", "Whether Coolify sends the team's emails with Resend."),
		secret("resend_api_key", "API key of Resend, up to 255 characters.", common.Characters(1, 255)),
		v47(text("resend_from_address", "Sender address of the emails sent by Resend.", 0, true, emailAddress)),
		v47(text("resend_from_name", "Sender name of the emails sent by Resend, up to 255 characters.", 255, true)),
		boolField("use_instance_email_settings", "Whether Coolify sends the team's emails with the email settings of the "+
			"instance (`coolify_setting_email`) instead."),
		boolField("deployment_commit_details_email_notifications", "Whether the deployment emails include the details of the commit."),
	}},
	"discord": {name: "discord", title: "Discord", fields: []common.SettingsField{
		enabled("discord_enabled", "Discord"),
		webhook("discord_webhook_url", "Discord"),
		boolField("discord_ping_enabled", "Whether critical messages mention `@here`."),
	}},
	"slack": {name: "slack", title: "Slack", fields: []common.SettingsField{
		enabled("slack_enabled", "Slack"),
		webhook("slack_webhook_url", "Slack"),
	}},
	"telegram": {name: "telegram", title: "Telegram", fields: []common.SettingsField{
		enabled("telegram_enabled", "Telegram"),
		secret("telegram_token", "Token of the Telegram bot, up to 255 characters.", common.Characters(1, 255)),
		text("telegram_chat_id", "ID of the Telegram chat, up to 255 characters.", 255, true),
	}},
	"pushover": {name: "pushover", title: "Pushover", fields: []common.SettingsField{
		enabled("pushover_enabled", "Pushover"),
		secret("pushover_user_key", "User key of Pushover, up to 255 characters.", common.Characters(1, 255)),
		secret("pushover_api_token", "API token of the Pushover application, up to 255 characters.", common.Characters(1, 255)),
	}},
	"webhook": {name: "webhook", title: "webhook", fields: []common.SettingsField{
		enabled("webhook_enabled", "webhook"),
		secret("webhook_url", "URL that Coolify sends the notifications to. Coolify resolves its host and refuses local and "+
			"private addresses unless an instance admin allows them (Settings, Advanced).", webhookURL),
	}},
}

// allFields returns the attributes of the channel: its fields, the event toggles, the Telegram
// topics and the team id.
func (c channel) allFields() []common.SettingsField {
	fields := append([]common.SettingsField{}, c.fields...)
	add := func(event string, f common.SettingsField) {
		if newEvents[event] {
			f = v47(f)
		}
		fields = append(fields, f)
	}
	for _, event := range client.NotificationEvents {
		add(event, boolField(client.NotificationEventField(event, c.name),
			"Whether Coolify sends a notification by "+c.title+" when "+events[event]+"."))
	}
	if c.name == "telegram" {
		for _, event := range client.NotificationEvents {
			add(event, text(client.TelegramThreadField(event),
				"ID of the Telegram topic (message thread) for the notification when "+events[event]+", up to 255 characters.", 255, true))
		}
	}
	return append(fields, common.SettingsField{Name: "team_id", Kind: common.SettingsInt64, ReadOnly: true,
		Description: "ID of the team that the settings belong to: the team of the API token."})
}

func newChannelResource(name string) func() resource.Resource {
	c := channels[name]
	return common.NewSettingsResource(common.SettingsSpec{
		TypeName: "notification_" + c.name,
		ID:       c.name,
		MoveFrom: "coolify_notification_" + c.name,
		Title:    c.title + " notification settings",
		Description: "The " + c.title + " notification settings of the team of the API token: where Coolify sends notifications " +
			"and for which events. Changing them does not send a test message. The API token needs a team admin or owner to " +
			"change them.",
		Fields: c.allFields(),
		Get: func(cl *client.Client, ctx context.Context) (client.Settings, error) {
			return cl.GetNotificationSettings(ctx, c.name)
		},
		Update: func(cl *client.Client, ctx context.Context, fields map[string]any) (client.Settings, error) {
			return cl.UpdateNotificationSettings(ctx, c.name, fields)
		},
	})
}

// NewEmailResource and the others return the notification channel resources.
var (
	NewEmailResource    = newChannelResource("email")
	NewDiscordResource  = newChannelResource("discord")
	NewSlackResource    = newChannelResource("slack")
	NewTelegramResource = newChannelResource("telegram")
	NewPushoverResource = newChannelResource("pushover")
	NewWebhookResource  = newChannelResource("webhook")
)
