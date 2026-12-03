package emulator

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/coollabsio/terraform-provider-coolify/internal/common"
)

// Server settings copy show and update of the server setting controllers of Coolify v4.7.10
// (app/Http/Controllers/Api/ServerDockerCleanupController.php, ServerLogDrainsController.php,
// ServerSentinelController.php, ServerImageScanningController.php,
// ServerCloudflareTunnelController.php, ServerProxyController.php) and the routes of
// routes/api.php#L178-L217. Every server has every setting. Nothing runs on a server (no log drain,
// Sentinel, scanner or proxy), and secrets are never returned (the emulator token has no
// read:sensitive ability), except the proxy configuration after AllowReadSensitive.

var emulatorServerSettingRoute = regexp.MustCompile(`^/servers/([^/]+)/(docker-cleanup|log-drains|sentinel|image-scanning|cloudflare-tunnel|proxy)$`)

// emulatorServerSettingFields are the ALLOWED_FIELDS of each controller (the proxy's $allowedFields).
var emulatorServerSettingFields = map[string][]string{
	"docker-cleanup": {"docker_cleanup_frequency", "docker_cleanup_threshold", "force_docker_cleanup", "delete_unused_volumes",
		"delete_unused_networks", "disable_application_image_retention"},
	"log-drains": {"is_logdrain_newrelic_enabled", "logdrain_newrelic_license_key", "logdrain_newrelic_base_uri",
		"is_logdrain_axiom_enabled", "logdrain_axiom_dataset_name", "logdrain_axiom_api_key", "logdrain_axiom_domain",
		"is_logdrain_custom_enabled", "logdrain_custom_config", "logdrain_custom_config_parser", "is_logdrain_cloudwatch_enabled",
		"logdrain_cloudwatch_region", "logdrain_cloudwatch_group", "logdrain_cloudwatch_stream_prefix"},
	"sentinel": {"is_metrics_enabled", "is_sentinel_debug_enabled", "sentinel_token", "sentinel_metrics_refresh_rate_seconds",
		"sentinel_metrics_history_days", "sentinel_push_interval_seconds", "sentinel_custom_url", "traffic_topn",
		"traffic_sample_threshold", "traffic_retention_1h_days", "traffic_retention_1d_days", "is_geoip_enabled",
		"geoip_refresh_days", "geoip_maxmind_license_key", "traffic_ip_mode"},
	"image-scanning":    {"is_image_scan_enabled", "image_scan_memory_mb", "image_scan_syft_timeout", "image_scan_grype_timeout", "image_scan_cpus"},
	"cloudflare-tunnel": {"is_cloudflare_tunnel"},
	"proxy":             {"redirect_enabled", "redirect_url", "proxy_error_page", "generate_exact_labels", "traefik_certificate_resolver", "proxy_type"},
}

// emulatorHiddenServerSettings are left out of the answers without read:sensitive.
var emulatorHiddenServerSettings = []string{"logdrain_newrelic_license_key", "logdrain_axiom_api_key", "logdrain_custom_config",
	"logdrain_custom_config_parser", "sentinel_token", "sentinel_custom_url", "geoip_maxmind_license_key"}

// emulatorCronStrings is VALID_CRON_STRINGS of bootstrap/helpers/constants.php: Coolify stores the
// cron expression of a named docker_cleanup_frequency (translate_cron_expression).
var emulatorCronStrings = map[string]string{
	"every_minute": "* * * * *", "hourly": "0 * * * *", "daily": "0 0 * * *", "weekly": "0 0 * * 0", "monthly": "0 0 1 * *",
	"yearly": "0 0 1 1 *", "@hourly": "0 * * * *", "@daily": "0 0 * * *", "@weekly": "0 0 * * 0", "@monthly": "0 0 1 * *",
	"@yearly": "0 0 1 1 *",
}

// serverSettings returns the settings of the server, with the defaults of a new server
// (ServerSetting columns; the default certificate resolver is not verified).
func (f *Emulator) serverSettings(srv *emulatedServer) map[string]any {
	if f.serverSettingValues == nil {
		f.serverSettingValues = map[string]map[string]any{}
	}
	if s, ok := f.serverSettingValues[srv.UUID]; ok {
		return s
	}
	s := map[string]any{
		"docker_cleanup_frequency": "0 0 * * *", "docker_cleanup_threshold": int64(80), "force_docker_cleanup": true,
		"delete_unused_volumes": false, "delete_unused_networks": false, "disable_application_image_retention": false,

		"is_logdrain_newrelic_enabled": false, "is_logdrain_axiom_enabled": false, "is_logdrain_custom_enabled": false,
		"is_logdrain_cloudwatch_enabled": false,

		"is_metrics_enabled": false, "is_sentinel_debug_enabled": false, "sentinel_token": "emulated-sentinel-token",
		"sentinel_metrics_refresh_rate_seconds": int64(10), "sentinel_metrics_history_days": int64(7),
		"sentinel_push_interval_seconds": int64(60), "traffic_topn": int64(100), "traffic_sample_threshold": int64(0),
		"traffic_retention_1h_days": int64(7), "traffic_retention_1d_days": int64(90), "is_geoip_enabled": false,
		"geoip_refresh_days": int64(7), "traffic_ip_mode": "full",

		"is_image_scan_enabled": false, "image_scan_memory_mb": int64(1024), "image_scan_syft_timeout": int64(600),
		"image_scan_grype_timeout": int64(600), "image_scan_cpus": 1.0,

		"is_cloudflare_tunnel": false,

		"redirect_enabled": true, "generate_exact_labels": false, "traefik_certificate_resolver": "letsencrypt",

		// Only update_server sets these (emulatorServerUpdateSettings).
		"concurrent_builds": int64(2), "dynamic_timeout": int64(3600), "deployment_queue_limit": int64(25),
		"server_disk_usage_notification_threshold": int64(80), "server_disk_usage_check_frequency": "0 23 * * *",
		"server_disk_usage_notification_interval_hours": int64(24), "connection_timeout": int64(10), "server_timezone": "UTC",
		"backup_compression_cpu_percentage": int64(25), "wildcard_domain": nil, "public_ipv4": nil, "public_ipv6": nil,
		"is_terminal_enabled": true,

		// The pinned SSH host key: create_server or the first connection sets it (emulatorServerHostKeys).
		"ssh_host_key": nil, "ssh_host_key_source": nil,
	}
	if srv.IP == "host.docker.internal" {
		s["sentinel_custom_url"] = "http://coolify:8080" // ServerSetting::generateSentinelUrl()
		// The proxy of the localhost server ran once, so Coolify has its configuration.
		s["configuration"] = emulatorDefaultTraefikConfiguration
	}
	f.serverSettingValues[srv.UUID] = s
	return s
}

// serverSettingJSON copies the transform() (payload() for the proxy) of the controller.
func (f *Emulator) serverSettingJSON(srv *emulatedServer, setting string) map[string]any {
	s := f.serverSettings(srv)
	out := map[string]any{}
	for _, field := range emulatorServerSettingFields[setting] {
		if !slices.Contains(emulatorHiddenServerSettings, field) {
			out[field] = s[field]
		}
	}
	switch setting {
	case "sentinel":
		out["is_sentinel_enabled"] = srv.ServerRole != "build"
		out["sentinel_updated_at"] = nil
	case "image-scanning":
		out["scanner_state"], out["scanner_failed_step"], out["scanner_built_at"], out["scanner_disk_used_bytes"] = nil, nil, nil, nil
	case "cloudflare-tunnel":
		out["ip"], out["ip_previous"] = srv.IP, nil
	case "proxy":
		delete(out, "proxy_type")
		resolver, _ := s["traefik_certificate_resolver"].(string)
		if resolver == "" || resolver == "none" { // Server::traefikCertificateResolver()
			out["traefik_certificate_resolver"] = nil
		}
		out["proxy_type"], out["status"] = srv.ProxyType, "exited"
		// ServerProxyController.php#L52-L72: the stored configuration only with read:sensitive.
		if f.readSensitiveAbility {
			out["configuration"] = s["configuration"]
		}
	}
	return out
}

// routeServerSetting handles the server setting routes and reports false for other paths.
func (f *Emulator) routeServerSetting(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	if m := emulatorProxyConfigurationRoute.FindStringSubmatch(path); m != nil {
		if r.Method != http.MethodPut {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"message": "Method not allowed."})
			return true
		}
		f.saveProxyConfiguration(w, r, m[1], body)
		return true
	}
	m := emulatorServerSettingRoute.FindStringSubmatch(path)
	if m == nil {
		return false
	}
	uuid, setting := m[1], m[2]
	if r.Method != http.MethodGet && r.Method != http.MethodPatch {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"message": "Method not allowed."})
		return true
	}
	// routes/api.php#L184 and #L187: api.ability:write and api.ability:deploy.
	if r.Method == http.MethodPatch && (setting == "log-drains" || setting == "sentinel") && !f.deployAbility {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy"})
		return true
	}
	srv, found := f.servers[uuid]
	if r.Method == http.MethodGet {
		if !found {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
			return true
		}
		writeJSON(w, http.StatusOK, f.serverSettingJSON(srv, setting))
		return true
	}
	input, ok := readInput(w, r, body)
	if !ok {
		return true
	}
	if !found {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return true
	}
	if setting == "cloudflare-tunnel" && srv.IP == "host.docker.internal" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Cloudflare Tunnel cannot be configured on the localhost server."})
		return true
	}
	errs := validationErrors{}
	checkServerSetting[setting](errs, input)
	errs.checkAllowed(input, emulatorServerSettingFields[setting]...)
	if errs.reject(w) {
		return true
	}
	s := f.serverSettings(srv)
	if !f.serverSettingAllowed(w, srv, setting, s, input) {
		return true
	}
	for field, v := range input {
		if field == "proxy_type" {
			continue // coolify_server changes the proxy type; the provider never sends it here
		}
		if n, ok := v.(float64); ok && field != "image_scan_cpus" {
			v = int64(n)
		}
		if field == "docker_cleanup_frequency" {
			if cron, ok := emulatorCronStrings[v.(string)]; ok {
				v = cron
			}
		}
		s[field] = v
	}
	writeJSON(w, http.StatusOK, f.serverSettingJSON(srv, setting))
	return true
}

// serverSettingAllowed copies the checks of update() that come after the validator.
func (f *Emulator) serverSettingAllowed(w http.ResponseWriter, srv *emulatedServer, setting string, s, input map[string]any) bool {
	reject := func(field, message string) bool {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": map[string][]string{field: {message}}})
		return false
	}
	switch setting {
	case "docker-cleanup":
		// ServerDockerCleanupController.php#L181-L191
		if frequency, sent := input["docker_cleanup_frequency"].(string); sent && !common.ValidFrequency(frequency) {
			return reject("docker_cleanup_frequency", "Invalid Cron / Human expression for Docker Cleanup Frequency.")
		}
		if input["delete_unused_volumes"] == true && s["delete_unused_volumes"] != true && !f.deployAbility {
			writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy. " +
				"Deleting unused volumes removes data on the server, so it needs a token with the deploy permission."})
			return false
		}
	case "log-drains":
		// ServerLogDrainsController.php#L224-L277: the merged settings are checked.
		merged := map[string]any{}
		for k, v := range s {
			merged[k] = v
		}
		for k, v := range input {
			merged[k] = v
		}
		missing := func(field string) bool { v, _ := merged[field].(string); return v == "" }
		required := func(fields map[string]string) bool {
			errs := validationErrors{}
			for _, field := range sortedKeys(fields) {
				if missing(field) {
					errs.add(field, fields[field])
				}
			}
			return !errs.reject(w)
		}
		if merged["is_logdrain_newrelic_enabled"] == true && !required(map[string]string{
			"logdrain_newrelic_license_key": "The New Relic license key is required when New Relic log drain is enabled.",
			"logdrain_newrelic_base_uri":    "The New Relic base URI is required when New Relic log drain is enabled.",
		}) {
			return false
		}
		if merged["is_logdrain_axiom_enabled"] == true && !required(map[string]string{
			"logdrain_axiom_dataset_name": "The Axiom dataset name is required when Axiom log drain is enabled.",
			"logdrain_axiom_api_key":      "The Axiom API key is required when Axiom log drain is enabled.",
		}) {
			return false
		}
		if merged["is_logdrain_custom_enabled"] == true && missing("logdrain_custom_config") {
			return reject("logdrain_custom_config", "The custom log drain config is required when custom log drain is enabled.")
		}
		if merged["is_logdrain_cloudwatch_enabled"] == true {
			if merged["is_logdrain_newrelic_enabled"] == true || merged["is_logdrain_axiom_enabled"] == true || merged["is_logdrain_custom_enabled"] == true {
				return reject("is_logdrain_cloudwatch_enabled", "Amazon CloudWatch Logs cannot be enabled together with another log drain.")
			}
			if !required(map[string]string{
				"logdrain_cloudwatch_region": "The CloudWatch region is required when Amazon CloudWatch Logs is enabled.",
				"logdrain_cloudwatch_group":  "The CloudWatch log group is required when Amazon CloudWatch Logs is enabled.",
			}) {
				return false
			}
		}
	case "proxy":
		// ServerProxyController.php#L215-L229
		if proxyType, ok := input["proxy_type"].(string); ok && !validProxyType(proxyType) {
			return reject("proxy_type", "Invalid proxy type.")
		}
		if proxyType, ok := input["proxy_type"].(string); ok && !strings.EqualFold(proxyType, srv.ProxyType) && !f.deployAbility {
			writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy. " +
				"Changing the proxy type starts the new proxy on the server, so it needs a token with the deploy permission."})
			return false
		}
	}
	return true
}

var (
	emulatorLogDrainToken        = regexp.MustCompile(`^[a-zA-Z0-9_\-\.]+$`)
	emulatorCloudwatchRegion     = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-\d+$`)
	emulatorCloudwatchGroup      = regexp.MustCompile(`^[\.\-_\/#A-Za-z0-9]{1,512}$`)
	emulatorCloudwatchPrefix     = regexp.MustCompile(`^[A-Za-z0-9_\-\.\/#]*$`)
	emulatorSentinelToken        = regexp.MustCompile(`^[a-zA-Z0-9._\-+=\/]+$`)
	emulatorCertificateResolver  = regexp.MustCompile(`^[A-Za-z0-9_-]+$`) // ServerSetting::TRAEFIK_CERTIFICATE_RESOLVER_PATTERN
	emulatorHostname             = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	emulatorImageScanTimeouts    = []float64{300, 600, 1200, 1800, 3600}
	emulatorImageScanMemoryMB    = []float64{1024, 2048, 4096, 8192}
	emulatorImageScanCPUs        = []float64{0.5, 1, 2, 4}
	emulatorProxyErrorPageMaxLen = 1048576 // Server::PROXY_ERROR_PAGE_MAX_BYTES
)

// checkServerSetting copies the validator of each update().
var checkServerSetting = map[string]func(validationErrors, map[string]any){
	// ServerDockerCleanupController.php#L159-L166
	"docker-cleanup": func(errs validationErrors, input map[string]any) {
		checkSettingString(errs, input, "docker_cleanup_frequency", false, nil)
		checkBackupNumber(errs, input, "docker_cleanup_threshold", true, 1, 99)
		checkSettingBools(errs, input, "force_docker_cleanup", "delete_unused_volumes", "delete_unused_networks", "disable_application_image_retention")
	},
	// ServerLogDrainsController.php#L186-L201
	"log-drains": func(errs validationErrors, input map[string]any) {
		checkSettingBools(errs, input, "is_logdrain_newrelic_enabled", "is_logdrain_axiom_enabled", "is_logdrain_custom_enabled", "is_logdrain_cloudwatch_enabled")
		for _, field := range []string{"logdrain_newrelic_license_key", "logdrain_axiom_dataset_name", "logdrain_axiom_api_key"} {
			checkSettingString(errs, input, field, true, emulatorLogDrainToken)
		}
		checkSettingURL(errs, input, "logdrain_newrelic_base_uri")
		checkSettingString(errs, input, "logdrain_axiom_domain", true, emulatorHostname)
		checkSettingString(errs, input, "logdrain_custom_config", true, nil)
		checkSettingString(errs, input, "logdrain_custom_config_parser", true, nil)
		for field, parsersOnly := range map[string]bool{"logdrain_custom_config": false, "logdrain_custom_config_parser": true} {
			if value, ok := input[field].(string); ok {
				if reason := fluentBitConfigError(value, parsersOnly); reason != "" {
					errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" is not allowed: "+reason)
				}
			}
		}
		checkSettingString(errs, input, "logdrain_cloudwatch_region", true, emulatorCloudwatchRegion)
		checkSettingString(errs, input, "logdrain_cloudwatch_group", true, emulatorCloudwatchGroup)
		checkSettingString(errs, input, "logdrain_cloudwatch_stream_prefix", true, emulatorCloudwatchPrefix)
	},
	// ServerSentinelController.php#L192-L208 and #L223-L228
	"sentinel": func(errs validationErrors, input map[string]any) {
		checkSettingBools(errs, input, "is_metrics_enabled", "is_sentinel_debug_enabled", "is_geoip_enabled")
		checkSettingString(errs, input, "sentinel_token", false, emulatorSentinelToken)
		for field, minimum := range map[string]float64{"sentinel_metrics_refresh_rate_seconds": 1, "sentinel_metrics_history_days": 1,
			"sentinel_push_interval_seconds": 10, "traffic_sample_threshold": 0, "geoip_refresh_days": 1} {
			checkBackupNumber(errs, input, field, true, minimum, -1)
		}
		checkBackupNumber(errs, input, "traffic_topn", true, 1, 1000)
		checkBackupNumber(errs, input, "traffic_retention_1h_days", true, 1, 365)
		checkBackupNumber(errs, input, "traffic_retention_1d_days", true, 1, 3650)
		checkSettingURL(errs, input, "sentinel_custom_url")
		checkSettingString(errs, input, "geoip_maxmind_license_key", true, nil)
		if mode, sent := input["traffic_ip_mode"]; sent && mode != "full" && mode != "anonymized" && mode != "off" {
			errs.add("traffic_ip_mode", "The selected traffic ip mode is invalid.")
		}
	},
	// ServerImageScanningController.php#L166-L175: a server without known memory or CPUs allows every option.
	"image-scanning": func(errs validationErrors, input map[string]any) {
		limits := []string{"image_scan_memory_mb", "image_scan_syft_timeout", "image_scan_grype_timeout", "image_scan_cpus"}
		if !slices.ContainsFunc(limits, func(f string) bool { _, sent := input[f]; return sent }) {
			if _, sent := input["is_image_scan_enabled"]; !sent {
				errs.add("is_image_scan_enabled", "The is image scan enabled field is required when none of image scan memory mb / image scan syft timeout / image scan grype timeout / image scan cpus are present.")
			}
		}
		checkSettingBools(errs, input, "is_image_scan_enabled")
		for field, options := range map[string][]float64{"image_scan_memory_mb": emulatorImageScanMemoryMB, "image_scan_syft_timeout": emulatorImageScanTimeouts,
			"image_scan_grype_timeout": emulatorImageScanTimeouts, "image_scan_cpus": emulatorImageScanCPUs} {
			if v, sent := input[field]; sent {
				if n, ok := v.(float64); !ok || !slices.Contains(options, n) {
					errs.add(field, "The selected "+strings.ReplaceAll(field, "_", " ")+" is invalid.")
				}
			}
		}
	},
	// ServerCloudflareTunnelController.php#L126-L128
	"cloudflare-tunnel": func(errs validationErrors, input map[string]any) {
		if _, sent := input["is_cloudflare_tunnel"]; !sent {
			errs.add("is_cloudflare_tunnel", "The is cloudflare tunnel field is required.")
		}
		checkSettingBools(errs, input, "is_cloudflare_tunnel")
	},
	// ServerProxyController.php#L186-L193
	"proxy": func(errs validationErrors, input map[string]any) {
		checkSettingBools(errs, input, "redirect_enabled", "generate_exact_labels")
		checkSettingURL(errs, input, "redirect_url")
		checkSettingString(errs, input, "proxy_error_page", true, nil)
		if page, ok := input["proxy_error_page"].(string); ok && len(page) > emulatorProxyErrorPageMaxLen {
			errs.add("proxy_error_page", "The custom error page must not be larger than 1024 KB.")
		}
		checkSettingString(errs, input, "traefik_certificate_resolver", true, emulatorCertificateResolver)
		if resolver, ok := input["traefik_certificate_resolver"].(string); ok && len(resolver) > 255 {
			errs.add("traefik_certificate_resolver", "The traefik certificate resolver field must not be greater than 255 characters.")
		}
		checkSettingString(errs, input, "proxy_type", true, nil)
	},
}

// checkSettingBools copies Laravel's boolean rule (the provider sends JSON booleans).
func checkSettingBools(errs validationErrors, input map[string]any, fields ...string) {
	for _, field := range fields {
		if v, sent := input[field]; sent {
			if _, ok := v.(bool); !ok {
				errs.add(field, fmt.Sprintf("The %s field must be true or false.", strings.ReplaceAll(field, "_", " ")))
			}
		}
	}
}

// checkSettingString copies Laravel's string rule, with nullable and a regex.
func checkSettingString(errs validationErrors, input map[string]any, field string, nullable bool, pattern *regexp.Regexp) {
	v, sent := input[field]
	if !sent || (v == nil && nullable) {
		return
	}
	label := strings.ReplaceAll(field, "_", " ")
	s, ok := v.(string)
	switch {
	case !ok:
		errs.add(field, fmt.Sprintf("The %s field must be a string.", label))
	case pattern != nil && !pattern.MatchString(s):
		errs.add(field, fmt.Sprintf("The %s field format is invalid.", label))
	}
}

// checkSettingURL copies a nullable url rule (and SafeExternalUrl's scheme and host checks; the
// emulator resolves no names).
func checkSettingURL(errs validationErrors, input map[string]any, field string) {
	v, sent := input[field]
	if !sent || v == nil {
		return
	}
	s, _ := v.(string)
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs.add(field, fmt.Sprintf("The %s field must be a valid URL.", strings.ReplaceAll(field, "_", " ")))
	}
}

var (
	emulatorFluentBitSection = regexp.MustCompile(`^\[\s*([A-Za-z_]+)\s*\]$`)
	emulatorFluentBitKey     = regexp.MustCompile(`^[a-z_][a-z0-9_.\-]*$`)
	emulatorFluentBitPlugin  = regexp.MustCompile(`^[a-z0-9_]+$`)
	emulatorFluentBitSpace   = regexp.MustCompile(`\s+`)
	emulatorFluentBitLines   = regexp.MustCompile(`\r\n|\r|\n`)
)

// fluentBitConfigError copies app/Rules/ValidFluentBitConfig.php::check (v4.7.10): the reason a
// custom log drain config (or, with parsersOnly, its parsers) is refused, or "". The forward input
// is required since v4.7.7.
func fluentBitConfigError(value string, parsersOnly bool) string {
	allowed := []string{"SERVICE", "INPUT", "FILTER", "OUTPUT", "PARSER", "MULTILINE_PARSER"}
	if parsersOnly {
		allowed = []string{"PARSER", "MULTILINE_PARSER"}
	}
	section, forward := "", false
	for i, raw := range emulatorFluentBitLines.Split(value, -1) {
		line, n := strings.TrimSpace(raw), i+1
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
			continue
		case strings.HasPrefix(line, "@"):
			directive := strings.ToLower(emulatorFluentBitSpace.Split(line, -1)[0])
			if parsersOnly || directive != "@set" {
				return fmt.Sprintf("line %d uses the %s directive.", n, directive)
			}
			continue
		case strings.HasPrefix(line, "["):
			m := emulatorFluentBitSection.FindStringSubmatch(line)
			if m == nil {
				return fmt.Sprintf("line %d is not a valid section header.", n)
			}
			section = strings.ToUpper(m[1])
			if !slices.Contains(allowed, section) {
				return fmt.Sprintf("line %d uses the [%s] section. Allowed sections: %s.", n, section, strings.Join(allowed, ", "))
			}
			continue
		case section == "":
			return fmt.Sprintf("line %d is outside a section.", n)
		}
		parts := emulatorFluentBitSpace.Split(line, 2)
		key := strings.ToLower(parts[0])
		if !emulatorFluentBitKey.MatchString(key) {
			return fmt.Sprintf("line %d has an invalid key.", n)
		}
		if key == "plugins_file" {
			return fmt.Sprintf("line %d uses the %s key.", n, key)
		}
		if key == "name" && slices.Contains([]string{"INPUT", "FILTER", "OUTPUT"}, section) {
			name := ""
			if len(parts) > 1 {
				name = parts[1]
			}
			plugin, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(name)), "://")
			if !emulatorFluentBitPlugin.MatchString(plugin) {
				return fmt.Sprintf("line %d must name a plugin literally.", n)
			}
			if slices.Contains([]string{"lua", "wasm", "exec", "exec_wasi", "file"}, plugin) {
				return fmt.Sprintf("line %d uses the %s plugin.", n, plugin)
			}
			forward = forward || (section == "INPUT" && plugin == "forward")
		}
	}
	if !parsersOnly && !forward {
		return `it has no [INPUT] section with "Name forward". Containers send their logs to this input on port 24224.`
	}
	return ""
}

var emulatorProxyConfigurationRoute = regexp.MustCompile(`^/servers/([^/]+)/proxy/configuration$`)

// emulatorDefaultTraefikConfiguration is a short form of generateDefaultProxyConfiguration()
// (bootstrap/helpers/proxy.php#L719) for Traefik.
const emulatorDefaultTraefikConfiguration = `name: coolify-proxy
networks:
  coolify:
    external: true
services:
  traefik:
    container_name: coolify-proxy
    image: 'traefik:v3.8'
    restart: unless-stopped
    networks:
      - coolify
    ports:
      - '80:80'
      - '443:443'
      - '443:443/udp'
      - '8080:8080'
    volumes:
      - '/var/run/docker.sock:/var/run/docker.sock:ro'
      - '/data/coolify/proxy/:/traefik'
    command:
      - '--ping=true'
      - '--providers.docker=true'
      - '--providers.docker.exposedbydefault=false'
`

// saveProxyConfiguration copies ServerProxyController::saveConfiguration (#L339-L419) and the
// checks of SaveProxyConfiguration::handle (app/Actions/Proxy/SaveProxyConfiguration.php#L19-L30).
// The emulator has no YAML parser: it refuses tab indentation as invalid YAML, finds the
// container_name of the traefik and caddy services line by line and does not check the ports.
func (f *Emulator) saveProxyConfiguration(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	if !f.deployAbility {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy. " +
			"Coolify applies the proxy configuration on the server, so it needs a token with the deploy permission."})
		return
	}
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	configuration, isString := input["configuration"].(string)
	switch {
	case input["configuration"] == nil:
		errs.add("configuration", "The configuration field is required.")
	case !isString:
		errs.add("configuration", "The configuration field must be a string.")
	}
	errs.checkAllowed(input, "configuration")
	if errs.reject(w) {
		return
	}
	srv, found := f.servers[uuid]
	if !found {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return
	}
	reject := func(message string) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": message, "errors": map[string][]string{"configuration": {message}}})
	}
	// isBase64Encoded(): base64_encode(base64_decode($value, true)) === $value.
	if decoded, err := base64.StdEncoding.DecodeString(configuration); err == nil && base64.StdEncoding.EncodeToString(decoded) == configuration {
		if !utf8.Valid(decoded) {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string][]string{"configuration": {"The configuration should be valid base64-encoded UTF-8 text."}}})
			return
		}
		configuration = string(decoded)
	}
	if strings.Trim(configuration, " \t\n\r\x00\x0B") == "" { // PHP trim()
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"configuration": {"The configuration field is required."}}})
		return
	}
	if !srv.IsReachable || !srv.IsUsable {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Server is not functional."})
		return
	}
	// A ValidationException of the action: Laravel answers its first message.
	if emulatorTabIndent.MatchString(configuration) {
		reject("The proxy configuration must contain valid YAML.")
		return
	}
	names := emulatorProxyContainerNames(configuration)
	for _, service := range []string{"traefik", "caddy"} {
		if name, ok := names[service]; ok && name != "coolify-proxy" {
			reject("The " + service + " container_name must be coolify-proxy. Coolify uses this name to manage the proxy.")
			return
		}
	}
	f.serverSettings(srv)["configuration"] = configuration
	out := f.serverSettingJSON(srv, "proxy")
	out["message"] = "Proxy configuration saved."
	writeJSON(w, http.StatusOK, out)
}

// emulatorProxyContainerNames returns the container_name of the traefik and caddy services of the
// top-level services mapping ("" for a service without one). It reads block-style YAML line by line.
func emulatorProxyContainerNames(configuration string) map[string]string {
	names := map[string]string{}
	inServices, serviceIndent, service := false, -1, ""
	for line := range strings.SplitSeq(configuration, "\n") {
		line = strings.TrimRight(line, " \r")
		text := strings.TrimLeft(line, " ")
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		indent := len(line) - len(text)
		switch {
		case indent == 0:
			inServices, serviceIndent, service = text == "services:", -1, ""
		case !inServices:
		case serviceIndent == -1 || indent <= serviceIndent:
			serviceIndent, service = indent, strings.TrimSuffix(text, ":")
			if service == "traefik" || service == "caddy" {
				names[service] = ""
			}
		default:
			if value, ok := strings.CutPrefix(text, "container_name:"); ok && names[service] == "" && (service == "traefik" || service == "caddy") {
				names[service] = strings.Trim(strings.TrimSpace(value), `'"`)
			}
		}
	}
	return names
}
