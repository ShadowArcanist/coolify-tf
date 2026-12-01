package emulator

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// The settings objects copy app/Http/Controllers/Api/NotificationsController.php,
// TeamController.php and InstanceEmailSettingsController.php (v4.7.10). They always exist; the
// emulator token belongs to the root team (id 0) of an instance admin and has no read:sensitive,
// like the CI token, so GET leaves out the hidden fields.

// settingRule is a validation rule of a settings field (all of them are `sometimes|nullable`,
// except the booleans, which are not nullable).
type settingRule struct {
	kind string // bool, string, email, int, in, webhook (SafeWebhookUrl), smtphost (SafeSmtpHost), hostname (ValidHostname)
	max  int    // string: max characters; int: max value (0: none)
	min  int    // int: min value
	in   []string
}

var (
	boolRule     = settingRule{kind: "bool"}
	string255    = settingRule{kind: "string", max: 255}
	emailRule    = settingRule{kind: "email"}
	webhookRule  = settingRule{kind: "webhook"}
	hostnameRule = settingRule{kind: "hostname", max: 255}
	portRule     = settingRule{kind: "int", min: 1, max: 65535}
	timeoutRule  = settingRule{kind: "int", min: 0}
	encryptRule  = settingRule{kind: "in", in: []string{"starttls", "tls", "none"}}
)

// emulatedSettings describes a settings endpoint.
type emulatedSettings struct {
	rules    map[string]settingRule
	hidden   []string       // the model's $hidden: only for tokens with read:sensitive
	defaults map[string]any // the row as Coolify creates it
	// notification: validateIncomingRequest and the allowed-fields check of updateChannel.
	notification bool
}

// emulatedNotificationEvents are the event toggles of every channel with the defaults of the
// migrations (failures on, successes off).
var emulatedNotificationEvents = map[string]bool{
	"deployment_success": false, "deployment_failure": true, "status_change": false, "restart_limit_reached": true,
	"backup_success": false, "backup_failure": true, "scheduled_task_success": false, "scheduled_task_failure": true,
	"docker_cleanup_success": false, "docker_cleanup_failure": true, "server_disk_usage": true, "server_reachable": false,
	"server_unreachable": true, "server_patch": false, "traefik_outdated": true, "image_vulnerabilities": false,
}

// notificationSettings returns the endpoint of a channel: the base rules (channelConfig) and
// a toggle per event.
func notificationSettings(channel string, rules map[string]settingRule, hidden ...string) *emulatedSettings {
	s := &emulatedSettings{rules: rules, hidden: hidden, defaults: map[string]any{"id": 1, "team_id": 0, "failure_count": 0}, notification: true}
	for event, on := range emulatedNotificationEvents {
		rules[event+"_"+channel+"_notifications"] = boolRule
		s.defaults[event+"_"+channel+"_notifications"] = on
	}
	for name, rule := range rules {
		if _, ok := s.defaults[name]; !ok {
			s.defaults[name] = nil
			if rule.kind == "bool" {
				s.defaults[name] = false
			}
		}
	}
	return s
}

func telegramRules() map[string]settingRule {
	rules := map[string]settingRule{"telegram_enabled": boolRule, "telegram_token": string255, "telegram_chat_id": string255}
	for event := range emulatedNotificationEvents {
		rules["telegram_notifications_"+event+"_thread_id"] = string255
	}
	return rules
}

func telegramHidden() []string {
	hidden := []string{"telegram_token", "telegram_chat_id"}
	for event := range emulatedNotificationEvents {
		hidden = append(hidden, "telegram_notifications_"+event+"_thread_id")
	}
	return hidden
}

func newEmulatedSettings() map[string]*emulatedSettings {
	email := notificationSettings("email", map[string]settingRule{
		"smtp_enabled": boolRule, "smtp_from_address": emailRule, "smtp_from_name": string255,
		"smtp_recipients": {kind: "string", max: 1000}, "smtp_host": {kind: "smtphost", max: 255}, "smtp_port": portRule,
		"smtp_encryption": encryptRule, "smtp_username": string255, "smtp_password": string255, "smtp_timeout": timeoutRule,
		"smtp_ehlo_domain": hostnameRule, "resend_enabled": boolRule, "resend_api_key": string255,
		"resend_from_address": emailRule, "resend_from_name": string255, "use_instance_email_settings": boolRule,
		"deployment_commit_details_email_notifications": boolRule,
	}, "smtp_from_address", "smtp_from_name", "smtp_recipients", "smtp_host", "smtp_username", "smtp_password",
		"resend_api_key", "resend_from_address", "resend_from_name")
	discord := notificationSettings("discord", map[string]settingRule{
		"discord_enabled": boolRule, "discord_webhook_url": webhookRule, "discord_ping_enabled": boolRule}, "discord_webhook_url")
	discord.defaults["discord_ping_enabled"] = true
	return map[string]*emulatedSettings{
		"/notifications/email":   email,
		"/notifications/discord": discord,
		"/notifications/slack": notificationSettings("slack", map[string]settingRule{
			"slack_enabled": boolRule, "slack_webhook_url": webhookRule}, "slack_webhook_url"),
		"/notifications/telegram": notificationSettings("telegram", telegramRules(), telegramHidden()...),
		"/notifications/pushover": notificationSettings("pushover", map[string]settingRule{
			"pushover_enabled": boolRule, "pushover_user_key": string255, "pushover_api_token": string255},
			"pushover_user_key", "pushover_api_token"),
		"/notifications/webhook": notificationSettings("webhook", map[string]settingRule{
			"webhook_enabled": boolRule, "webhook_url": webhookRule}, "webhook_url"),
		"/settings/email": {
			rules: map[string]settingRule{
				"smtp_enabled": boolRule, "smtp_from_address": emailRule, "smtp_from_name": string255,
				"notification_from_address": emailRule, "notification_from_name": string255, "smtp_host": string255,
				"smtp_port": portRule, "smtp_encryption": encryptRule, "smtp_username": string255, "smtp_password": string255,
				"smtp_timeout": timeoutRule, "smtp_ehlo_domain": hostnameRule, "resend_enabled": boolRule,
				"resend_api_key": string255, "resend_from_address": emailRule, "resend_from_name": string255,
			},
			hidden: []string{"smtp_from_address", "smtp_from_name", "notification_from_address", "notification_from_name",
				"smtp_host", "smtp_username", "smtp_password", "resend_api_key", "resend_from_address", "resend_from_name"},
			defaults: map[string]any{
				"smtp_enabled": false, "smtp_from_address": nil, "smtp_from_name": nil, "notification_from_address": nil,
				"notification_from_name": nil, "smtp_host": nil, "smtp_port": nil, "smtp_encryption": nil, "smtp_username": nil,
				"smtp_password": nil, "smtp_timeout": nil, "smtp_ehlo_domain": nil, "resend_enabled": false,
				"resend_api_key": nil, "resend_from_address": nil, "resend_from_name": nil,
			},
		},
		"/team": {
			rules: map[string]settingRule{"is_build_server_fallback_enabled": boolRule, "scan_images_on_new_servers": boolRule},
			defaults: map[string]any{
				"id": 0, "name": "Root Team", "description": nil, "personal_team": false, "show_boarding": false,
				"custom_server_limit": nil, "is_mcp_server_enabled": true, "is_build_server_fallback_enabled": true,
				"is_two_factor_required": false, "scan_images_on_new_servers": false,
				"created_at": "2026-01-01T00:00:00.000000Z", "updated_at": "2026-01-01T00:00:00.000000Z",
			},
		},
	}
}

// AllowWriteSensitive gives the emulator token the write:sensitive permission, which the instance
// email update needs (the CI token does not have it).
func (f *Emulator) AllowWriteSensitive() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writeSensitiveAbility = true
}

// Setting returns a stored settings value, also a hidden one, so a test can check what the
// provider sent. path is the endpoint, e.g. "/notifications/discord".
func (f *Emulator) Setting(path, field string) any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.settingsValues(path)[field]
}

// settingsValues returns the stored row of the endpoint, created with the defaults on first use.
func (f *Emulator) settingsValues(path string) map[string]any {
	if f.settings == nil {
		f.settings = newEmulatedSettings()
		f.settingsData = map[string]map[string]any{}
	}
	if f.settingsData[path] == nil {
		f.settingsData[path] = maps.Clone(f.settings[path].defaults)
	}
	return f.settingsData[path]
}

// routeSettings handles /notifications/{channel}, /team and /settings/email. It reports false for
// other paths.
func (f *Emulator) routeSettings(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	if f.settings == nil {
		f.settingsValues("/team")
	}
	spec, ok := f.settings[path]
	if !ok {
		return false
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, f.settingsAnswer(path))
	case http.MethodPatch:
		f.updateSettings(w, r, path, spec, body)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"message": "Method not allowed."})
	}
	return true
}

// settingsAnswer is the row without the hidden fields (no read:sensitive); the instance email
// answer has only FIELDS.
func (f *Emulator) settingsAnswer(path string) map[string]any {
	out := maps.Clone(f.settingsValues(path))
	for _, name := range f.settings[path].hidden {
		delete(out, name)
	}
	return out
}

func (f *Emulator) updateSettings(w http.ResponseWriter, r *http.Request, path string, spec *emulatedSettings, body []byte) {
	var input map[string]any
	switch path {
	case "/settings/email":
		// The route needs api.ability:write:sensitive; the controller validates the JSON body and
		// fills only the validated fields (no allowed-fields check, an empty body is fine).
		if !f.writeSensitiveAbility {
			writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: write:sensitive"})
			return
		}
		input = trimmedJSON(body)
	case "/team":
		// update_current_team validates $request->all(): no validateIncomingRequest.
		input = trimmedJSON(body)
	default:
		var ok bool
		if input, ok = readInput(w, r, body); !ok {
			return
		}
	}

	errs := validationErrors{}
	for _, name := range sortedKeys(input) {
		if rule, ok := spec.rules[name]; ok {
			if msg := checkSettingRule(name, rule, input[name]); msg != "" {
				errs.add(name, msg)
			}
		}
	}
	if path == "/team" {
		// required_without of each other: at least one of the two.
		_, fallback := input["is_build_server_fallback_enabled"]
		_, scan := input["scan_images_on_new_servers"]
		if !fallback && !scan {
			errs.add("is_build_server_fallback_enabled", "The is build server fallback enabled field is required when scan images on new servers is not present.")
			errs.add("scan_images_on_new_servers", "The scan images on new servers field is required when is build server fallback enabled is not present.")
		}
	}
	if spec.notification || path == "/team" {
		errs.checkAllowed(input, slices.Collect(maps.Keys(spec.rules))...)
	}
	if errs.reject(w) {
		return
	}

	values := f.settingsValues(path)
	for name, v := range input {
		if rule, ok := spec.rules[name]; ok {
			values[name] = settingValue(rule, v)
		}
	}
	if spec.notification {
		values["failure_count"] = 0 // TracksDeliveryFailures: a change resets the counter
	}
	writeJSON(w, http.StatusOK, f.settingsAnswer(path))
}

// trimmedJSON decodes a JSON object with TrimStrings and ConvertEmptyStringsToNull; anything else
// is an empty input.
func trimmedJSON(body []byte) map[string]any {
	input := map[string]any{}
	_ = json.Unmarshal(body, &input)
	for k, v := range input {
		if s, ok := v.(string); ok {
			if s = strings.TrimSpace(s); s == "" {
				input[k] = nil
			} else {
				input[k] = s
			}
		}
	}
	return input
}

var emulatorHostnameLabel = regexp.MustCompile(`^[a-z0-9-]+$`)

// checkSettingRule returns Laravel's message for a value that fails the rule, or "".
func checkSettingRule(name string, rule settingRule, v any) string {
	attr := strings.ReplaceAll(name, "_", " ")
	if rule.kind == "bool" {
		switch v {
		case true, false, 0.0, 1.0, "0", "1":
			return ""
		}
		return "The " + attr + " field must be true or false."
	}
	if v == nil {
		return "" // nullable
	}
	if rule.kind == "int" {
		n, ok := v.(float64)
		if !ok || n != math.Trunc(n) {
			return "The " + attr + " field must be an integer."
		}
		if n < float64(rule.min) {
			return fmt.Sprintf("The %s field must be at least %d.", attr, rule.min)
		}
		if rule.max > 0 && n > float64(rule.max) {
			return fmt.Sprintf("The %s field must not be greater than %d.", attr, rule.max)
		}
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return "The " + attr + " field must be a string."
	}
	if rule.max > 0 && utf8.RuneCountInString(s) > rule.max {
		return fmt.Sprintf("The %s field must not be greater than %d characters.", attr, rule.max)
	}
	switch rule.kind {
	case "email":
		if !regexp.MustCompile(`^[^@\s]+@[^@\s]+$`).MatchString(s) {
			return "The " + attr + " field must be a valid email address."
		}
	case "in":
		if !slices.Contains(rule.in, s) {
			return "The selected " + attr + " is invalid."
		}
	case "webhook":
		// SafeWebhookUrl without DNS: every host name resolves to a public address here.
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return "The " + attr + " must be a valid URL."
		}
		if scheme := strings.ToLower(u.Scheme); scheme != "http" && scheme != "https" {
			return "The " + attr + " must use the http or https scheme."
		}
		if emulatedLocalHost(u.Hostname()) {
			return "The " + name + " points to a local or private address that is not allowed. Configure allowed internal targets: http://localhost:8000/settings/advanced#endpoint-section"
		}
	case "smtphost":
		// SafeSmtpHost: private networks are allowed on a self-hosted instance, loopback is not.
		host := strings.ToLower(strings.TrimSuffix(s, "."))
		addr, err := netip.ParseAddr(host)
		if host == "localhost" || (err == nil && addr.IsLoopback()) {
			return "The SMTP host points to a local or private address that is not allowed. Configure allowed internal targets: http://localhost:8000/settings/advanced#endpoint-section"
		}
		if err != nil && !regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?(\.[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?)*$`).MatchString(host) {
			return "The SMTP host must be a valid hostname or IP address."
		}
	case "hostname":
		for _, label := range strings.Split(strings.ToLower(s), ".") {
			if len(label) < 1 || len(label) > 63 || !emulatorHostnameLabel.MatchString(label) ||
				strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
				return "The " + attr + " contains invalid characters. Only letters (a-z, A-Z), numbers (0-9), hyphens (-), and dots (.) are allowed."
			}
		}
	}
	return ""
}

// emulatedLocalHost is the address check of SafeWebhookUrl without DNS.
func emulatedLocalHost(host string) bool {
	addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
	return strings.ToLower(host) == "localhost" ||
		(err == nil && (addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsUnspecified()))
}

// settingValue is the stored value: booleans as bool (the boolean casts), numbers as integers.
func settingValue(rule settingRule, v any) any {
	switch rule.kind {
	case "bool":
		return v == true || v == 1.0 || v == "1"
	case "int":
		if n, ok := v.(float64); ok {
			return int64(n)
		}
	}
	return v
}
