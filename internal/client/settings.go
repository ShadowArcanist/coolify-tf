package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
)

// Settings is the answer of a settings endpoint (GET and PATCH of /team, /notifications/{channel}
// and /settings/email), by field. These objects always exist: Coolify has no create or delete for
// them. A field that Coolify hides from tokens without read:sensitive is missing from the answer.
type Settings map[string]json.RawMessage

// NotificationChannels are the notification channels of a team (/notifications/{channel}).
var NotificationChannels = []string{"email", "discord", "slack", "telegram", "pushover", "webhook"}

// NotificationEvents are the events that each notification channel has a toggle for, named
// <event>_<channel>_notifications in the API (the models' $fillable, e.g.
// app/Models/DiscordNotificationSettings.php#L21-L36 at v4.7.10).
var NotificationEvents = []string{
	"deployment_success", "deployment_failure", "status_change", "restart_limit_reached",
	"backup_success", "backup_failure", "scheduled_task_success", "scheduled_task_failure",
	"docker_cleanup_success", "docker_cleanup_failure", "server_disk_usage", "server_reachable",
	"server_unreachable", "server_patch", "traefik_outdated", "image_vulnerabilities",
}

// NotificationEventField is the API name of the toggle of event on channel.
func NotificationEventField(event, channel string) string {
	return event + "_" + channel + "_notifications"
}

// TelegramThreadField is the API name of the Telegram topic (thread) id of event.
func TelegramThreadField(event string) string {
	return "telegram_notifications_" + event + "_thread_id"
}

// NotificationFields are the fields that PATCH /notifications/{channel} accepts: the model's
// $fillable without team_id (NotificationsController::allowedFields). Any other field is refused
// with 422 "This field is not allowed.".
var NotificationFields = map[string][]string{
	"email": notificationFields("email", []string{
		"smtp_enabled", "smtp_from_address", "smtp_from_name", "smtp_recipients", "smtp_host", "smtp_port",
		"smtp_encryption", "smtp_username", "smtp_password", "smtp_timeout", "smtp_ehlo_domain",
		"resend_enabled", "resend_api_key", "resend_from_address", "resend_from_name",
		"use_instance_email_settings", "deployment_commit_details_email_notifications",
	}),
	"discord":  notificationFields("discord", []string{"discord_enabled", "discord_webhook_url", "discord_ping_enabled"}),
	"slack":    notificationFields("slack", []string{"slack_enabled", "slack_webhook_url"}),
	"telegram": notificationFields("telegram", telegramFields()),
	"pushover": notificationFields("pushover", []string{"pushover_enabled", "pushover_user_key", "pushover_api_token"}),
	"webhook":  notificationFields("webhook", []string{"webhook_enabled", "webhook_url"}),
}

func notificationFields(channel string, fields []string) []string {
	for _, event := range NotificationEvents {
		fields = append(fields, NotificationEventField(event, channel))
	}
	return fields
}

func telegramFields() []string {
	fields := []string{"telegram_enabled", "telegram_token", "telegram_chat_id"}
	for _, event := range NotificationEvents {
		fields = append(fields, TelegramThreadField(event))
	}
	return fields
}

// TeamFields are the fields that PATCH /team accepts (TeamController::update_current_team). The
// name and the description of a team cannot be changed with the API.
var TeamFields = []string{"is_build_server_fallback_enabled", "scan_images_on_new_servers"}

// InstanceEmailFields are the fields of GET and PATCH /settings/email
// (InstanceEmailSettingsController::FIELDS). PATCH ignores other fields.
var InstanceEmailFields = []string{
	"smtp_enabled", "smtp_from_address", "smtp_from_name", "notification_from_address", "notification_from_name",
	"smtp_host", "smtp_port", "smtp_encryption", "smtp_username", "smtp_password", "smtp_timeout",
	"smtp_ehlo_domain", "resend_enabled", "resend_api_key", "resend_from_address", "resend_from_name",
}

// GetNotificationSettings returns the settings of a notification channel of the token's team.
func (c *Client) GetNotificationSettings(ctx context.Context, channel string) (Settings, error) {
	return c.getSettings(ctx, "/notifications/"+channel)
}

// UpdateNotificationSettings changes the given fields of a notification channel (the token needs
// a team admin) and returns the settings. Coolify does not send a test message.
func (c *Client) UpdateNotificationSettings(ctx context.Context, channel string, fields map[string]any) (Settings, error) {
	return c.updateSettings(ctx, "/notifications/"+channel, fields, NotificationFields[channel])
}

// GetTeam returns the team of the token.
func (c *Client) GetTeam(ctx context.Context) (Settings, error) {
	return c.getSettings(ctx, "/team")
}

// UpdateTeam changes the given fields of the token's team (the token needs a team admin) and
// returns the team.
func (c *Client) UpdateTeam(ctx context.Context, fields map[string]any) (Settings, error) {
	return c.updateSettings(ctx, "/team", fields, TeamFields)
}

// GetInstanceEmailSettings returns the email settings of the instance. Only a token of the root
// team (id 0) of an instance admin may read them (403 otherwise).
func (c *Client) GetInstanceEmailSettings(ctx context.Context) (Settings, error) {
	return c.getSettings(ctx, "/settings/email")
}

// UpdateInstanceEmailSettings changes the given fields of the instance email settings and returns
// them. It needs a root-team token with the write:sensitive (or root) ability.
func (c *Client) UpdateInstanceEmailSettings(ctx context.Context, fields map[string]any) (Settings, error) {
	return c.updateSettings(ctx, "/settings/email", fields, InstanceEmailFields)
}

func (c *Client) getSettings(ctx context.Context, path string) (Settings, error) {
	var out Settings
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// updateSettings sends a PATCH with fields, which must all be in allowed.
func (c *Client) updateSettings(ctx context.Context, path string, fields map[string]any, allowed []string) (Settings, error) {
	for name := range fields {
		if !slices.Contains(allowed, name) {
			return nil, fmt.Errorf("PATCH %s: field %q is not accepted by Coolify (provider bug)", path, name)
		}
	}
	var out Settings
	if err := c.do(ctx, http.MethodPatch, path, fields, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Bool returns the field; present is false when the answer does not have it. Coolify sends a
// boolean, or 0/1 for a column without a boolean cast.
func (s Settings) Bool(name string) (value *bool, present bool, err error) {
	raw, ok := s[name]
	if !ok {
		return nil, false, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, true, fmt.Errorf("field %s: %w", name, err)
	}
	var b bool
	switch v := v.(type) {
	case nil:
		return nil, true, nil
	case bool:
		b = v
	case float64:
		b = v != 0
	case string:
		if b, err = strconv.ParseBool(v); err != nil {
			return nil, true, fmt.Errorf("field %s: %q is not a boolean", name, v)
		}
	default:
		return nil, true, fmt.Errorf("field %s: %s is not a boolean", name, raw)
	}
	return &b, true, nil
}

// String returns the field; present is false when the answer does not have it. A number is
// returned in its JSON form.
func (s Settings) String(name string) (value *string, present bool, err error) {
	raw, ok := s[name]
	if !ok {
		return nil, false, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, true, fmt.Errorf("field %s: %w", name, err)
	}
	switch v := v.(type) {
	case nil:
		return nil, true, nil
	case string:
		return &v, true, nil
	case float64:
		str := string(raw)
		return &str, true, nil
	default:
		return nil, true, fmt.Errorf("field %s: %s is not a string", name, raw)
	}
}

// Int64 returns the field; present is false when the answer does not have it. A number in a
// string is accepted too.
func (s Settings) Int64(name string) (value *int64, present bool, err error) {
	raw, ok := s[name]
	if !ok {
		return nil, false, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, true, fmt.Errorf("field %s: %w", name, err)
	}
	var text string
	switch v := v.(type) {
	case nil:
		return nil, true, nil
	case float64:
		text = string(raw)
	case string:
		text = v
	default:
		return nil, true, fmt.Errorf("field %s: %s is not a number", name, raw)
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return nil, true, fmt.Errorf("field %s: %s is not an integer", name, raw)
	}
	return &n, true, nil
}
