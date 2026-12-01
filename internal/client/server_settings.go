package client

import (
	"context"
	"net/http"
	"net/url"
)

// ServerSettingFields are the fields that the provider sends to PATCH /servers/{uuid}/<setting>
// (operationId update-server-<setting>), by setting. Each PATCH answers 422 for other fields. The
// proxy route also takes proxy_type, which coolify_server manages.
var ServerSettingFields = map[string][]string{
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
	"proxy":             {"redirect_enabled", "redirect_url", "proxy_error_page", "generate_exact_labels", "traefik_certificate_resolver"},
}

// ServerSetting is the answer of GET and PATCH /servers/{uuid}/<setting>: the settings by field
// name (numbers are float64). Secrets are left out for tokens without read:sensitive.
type ServerSetting map[string]any

// GetServerSetting reads a setting of the server (e.g. "docker-cleanup"). 404 "Server not
// found." when the server is gone.
func (c *Client) GetServerSetting(ctx context.Context, serverUUID, setting string) (ServerSetting, error) {
	var out ServerSetting
	if err := c.do(ctx, http.MethodGet, "/servers/"+url.PathEscape(serverUUID)+"/"+setting, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateServerSetting changes the given fields of a setting (fields of ServerSettingFields[setting];
// at least one) and returns the setting as GET returns it. log-drains and sentinel need the deploy
// ability.
func (c *Client) UpdateServerSetting(ctx context.Context, serverUUID, setting string, fields map[string]any) (ServerSetting, error) {
	var out ServerSetting
	if err := c.do(ctx, http.MethodPatch, "/servers/"+url.PathEscape(serverUUID)+"/"+setting, fields, &out); err != nil {
		return nil, err
	}
	return out, nil
}
