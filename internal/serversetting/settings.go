package serversetting

import (
	"context"
	"regexp"

	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The fields and rules come from the controllers of Coolify v4.7.10
// (app/Http/Controllers/Api/Server*Controller.php): ALLOWED_FIELDS, the validator of update() and
// transform() (what GET answers).

func boolean(name, description string) settingField {
	return settingField{name: name, description: description, typ: boolField}
}

func integer(name, description string, validators ...validator.Int64) settingField {
	return settingField{name: name, description: description, typ: intField, ints: validators}
}

func text(name, description string, validators ...validator.String) settingField {
	return settingField{name: name, description: description, typ: stringField, strings: append([]validator.String{common.Trimmed()}, validators...)}
}

// withMinimum sets the first Coolify version that has the field.
func withMinimum(minimum string, f settingField) settingField {
	f.minimum = minimum
	return f
}

func pattern(re, message string) validator.String {
	return stringvalidator.RegexMatches(regexp.MustCompile(re), message)
}

// logDrainToken is the rule of the New Relic license key, the Axiom dataset and the Axiom API key.
var logDrainToken = pattern(`^[a-zA-Z0-9_\-\.]+$`, "may only contain letters, numbers, `_`, `-` and `.`")

var dockerCleanup = settingKind{
	name: "docker_cleanup", path: "docker-cleanup", title: "Docker cleanup settings",
	description: "Coolify removes unused Docker images, containers and build caches on the server on a schedule. " +
		"Turning on `delete_unused_volumes` needs a token with the `deploy` permission.",
	fields: []settingField{
		{
			name: "docker_cleanup_frequency", typ: stringField, cron: true,
			description: "When the cleanup runs: a cron expression with 5 fields, e.g. `0 3 * * *`, or one of `every_minute`, `hourly`, " +
				"`daily`, `weekly`, `monthly`, `yearly` (also with `@`). Coolify stores the cron expression of a name; the provider treats both as the same value.",
			strings: []validator.String{common.Trimmed(), common.Frequency()},
		},
		integer("docker_cleanup_threshold", "Disk usage in percent (1 to 99) from which a scheduled cleanup runs.", int64validator.Between(1, 99)),
		boolean("force_docker_cleanup", "Clean up at every scheduled run, also below `docker_cleanup_threshold`."),
		boolean("delete_unused_volumes", "Also delete unused Docker volumes (their data is lost). Turning it on needs a token with the `deploy` permission."),
		boolean("delete_unused_networks", "Also delete unused Docker networks."),
		boolean("disable_application_image_retention", "Also delete the older images of applications that Coolify keeps for rollbacks."),
	},
}

var logDrain = settingKind{
	name: "log_drain", path: "log-drains", title: "log drain settings",
	description: "A log drain sends the logs of the server's containers to New Relic, Axiom, Amazon CloudWatch Logs or a custom " +
		"Fluent Bit output. Every change needs a token with the `deploy` permission: when the server is reachable, Coolify starts, " +
		"restarts or stops the log drain container on it at once.",
	fields: []settingField{
		boolean("is_logdrain_newrelic_enabled", "Send the logs to New Relic. Needs `logdrain_newrelic_license_key` and `logdrain_newrelic_base_uri` (here or already in Coolify)."),
		{name: "logdrain_newrelic_license_key", typ: stringField, secret: true, description: "License key of New Relic.",
			strings: []validator.String{common.Trimmed(), logDrainToken}},
		text("logdrain_newrelic_base_uri", "URL of the New Relic log API, e.g. `https://log-api.newrelic.com/log/v1`.", stringvalidator.LengthAtLeast(1)),
		boolean("is_logdrain_axiom_enabled", "Send the logs to Axiom. Needs `logdrain_axiom_dataset_name` and `logdrain_axiom_api_key` (here or already in Coolify)."),
		text("logdrain_axiom_dataset_name", "Name of the Axiom dataset.", logDrainToken),
		{name: "logdrain_axiom_api_key", typ: stringField, secret: true, description: "API token of Axiom.",
			strings: []validator.String{common.Trimmed(), logDrainToken}},
		text("logdrain_axiom_domain", "Host name of the Axiom edge deployment, e.g. `eu-central-1.aws.edge.axiom.co`.", stringvalidator.LengthAtLeast(1)),
		boolean("is_logdrain_custom_enabled", "Send the logs with your own Fluent Bit configuration. Needs `logdrain_custom_config` (here or already in Coolify)."),
		{name: "logdrain_custom_config", typ: stringField, secret: true,
			description: "Fluent Bit configuration (outputs) of the custom log drain. Coolify refuses the `lua`, `wasm`, `exec`, `exec_wasi` and `file` plugins, `@INCLUDE` and `plugins_file`.",
			strings:     []validator.String{stringvalidator.LengthAtLeast(1)}},
		{name: "logdrain_custom_config_parser", typ: stringField, hidden: true,
			description: "Fluent Bit parsers of the custom log drain: only `[PARSER]` and `[MULTILINE_PARSER]` sections.",
			strings:     []validator.String{stringvalidator.LengthAtLeast(1)}},
		boolean("is_logdrain_cloudwatch_enabled", "Send the logs to Amazon CloudWatch Logs. Needs `logdrain_cloudwatch_region` and `logdrain_cloudwatch_group`, and no other log drain may be on."),
		text("logdrain_cloudwatch_region", "AWS region, e.g. `eu-central-1`.", stringvalidator.LengthAtMost(64),
			pattern(`^[a-z]{2}(-[a-z]+)+-\d+$`, "must be an AWS region such as eu-central-1")),
		text("logdrain_cloudwatch_group", "CloudWatch log group: 1 to 512 letters, numbers and `. - _ / #`.",
			pattern(`^[\.\-_\/#A-Za-z0-9]{1,512}$`, "must be 1 to 512 letters, numbers and . - _ / #")),
		text("logdrain_cloudwatch_stream_prefix", "Prefix of the CloudWatch log streams: up to 256 letters, numbers and `_ - . / #`.", stringvalidator.LengthBetween(1, 256),
			pattern(`^[A-Za-z0-9_\-\.\/#]*$`, "may only contain letters, numbers and _ - . / #")),
	},
	validate: func(ctx context.Context, config tfsdk.Config, diags *diag.Diagnostics) {
		enabled := func(name string) bool {
			var v types.Bool
			diags.Append(config.GetAttribute(ctx, path.Root(name), &v)...)
			return v.ValueBool()
		}
		if enabled("is_logdrain_cloudwatch_enabled") && (enabled("is_logdrain_newrelic_enabled") || enabled("is_logdrain_axiom_enabled") || enabled("is_logdrain_custom_enabled")) {
			diags.AddAttributeError(path.Root("is_logdrain_cloudwatch_enabled"), "Invalid log drains",
				"Amazon CloudWatch Logs cannot be enabled together with another log drain.")
		}
	},
}

var sentinel = settingKind{
	name: "sentinel", path: "sentinel", title: "Sentinel settings",
	description: "Sentinel is Coolify's agent on the server: it reports the state of the containers, metrics and traffic. Every change needs a " +
		"token with the `deploy` permission, and a change restarts Sentinel on the server when Sentinel runs. Coolify v4.7.10 has no API to turn " +
		"Sentinel on or off.",
	fields: []settingField{
		boolean("is_metrics_enabled", "Collect CPU and memory metrics of the server and its containers."),
		boolean("is_sentinel_debug_enabled", "Run Sentinel with debug logging."),
		{name: "sentinel_token", typ: stringField, secret: true, description: "Token that Sentinel sends with its reports. Coolify makes one for each server.",
			strings: []validator.String{common.Trimmed(), common.Characters(1, 500), pattern(`^[a-zA-Z0-9._\-+=/]+$`, "may only contain letters, numbers and . _ - + = /")}},
		integer("sentinel_metrics_refresh_rate_seconds", "Seconds between two metrics samples (at least 1).", int64validator.AtLeast(1)),
		integer("sentinel_metrics_history_days", "Days that Sentinel keeps metrics (at least 1).", int64validator.AtLeast(1)),
		integer("sentinel_push_interval_seconds", "Seconds between two reports to Coolify (at least 10).", int64validator.AtLeast(10)),
		{name: "sentinel_custom_url", typ: stringField, hidden: true,
			description: "URL at which Sentinel reaches Coolify. Coolify sets one from the instance URL.",
			strings:     []validator.String{common.Trimmed(), stringvalidator.LengthAtLeast(1)}},
		integer("traffic_topn", "Number of top entries that the traffic analytics keep (1 to 1000).", int64validator.Between(1, 1000)),
		integer("traffic_sample_threshold", "Sample threshold of the traffic analytics (0 or more).", int64validator.AtLeast(0)),
		integer("traffic_retention_1h_days", "Days that hourly traffic data is kept (1 to 365).", int64validator.Between(1, 365)),
		integer("traffic_retention_1d_days", "Days that daily traffic data is kept (1 to 3650).", int64validator.Between(1, 3650)),
		boolean("is_geoip_enabled", "Add the country of the clients to the traffic data (GeoIP)."),
		integer("geoip_refresh_days", "Days between two downloads of the GeoIP database (at least 1).", int64validator.AtLeast(1)),
		{name: "geoip_maxmind_license_key", typ: stringField, secret: true, description: "MaxMind license key for the GeoIP database.",
			strings: []validator.String{common.Trimmed(), common.Characters(1, 255)}},
		text("traffic_ip_mode", "What the traffic data keeps of client IP addresses: `full`, `anonymized` or `off`.",
			stringvalidator.OneOf("full", "anonymized", "off")),
	},
}

var imageScanning = settingKind{
	name: "image_scanning", path: "image-scanning", title: "image scanning settings",
	description: "Coolify scans the images of the server's resources for vulnerabilities with Syft and Grype. Turning scanning on makes Coolify " +
		"pull the scanner on the server in the background. Needs a team admin or owner.",
	// The route came in v4.7.0 (with is_image_scan_enabled only), the memory limit in v4.7.2 and the
	// other limits in v4.7.3 (ServerImageScanningController ALLOWED_FIELDS at each tag).
	minimum: "4.7.0",
	fields: []settingField{
		boolean("is_image_scan_enabled", "Scan the images of the server's resources."),
		withMinimum("4.7.2", integer("image_scan_memory_mb", "Memory limit of each scanner step in MB: 1024, 2048, 4096 or 8192. Coolify refuses more than the server has.",
			int64validator.OneOf(1024, 2048, 4096, 8192))),
		withMinimum("4.7.3", integer("image_scan_syft_timeout", "Time limit of one Syft run (package list of an image) in seconds: 300, 600, 1200, 1800 or 3600.",
			int64validator.OneOf(300, 600, 1200, 1800, 3600))),
		withMinimum("4.7.3", integer("image_scan_grype_timeout", "Time limit of one Grype run (vulnerability match) in seconds: 300, 600, 1200, 1800 or 3600.",
			int64validator.OneOf(300, 600, 1200, 1800, 3600))),
		{name: "image_scan_cpus", typ: floatField, floats: []validator.Float64{float64validator.OneOf(0.5, 1, 2, 4)}, minimum: "4.7.3",
			description: "CPU limit of each scanner step: 0.5, 1, 2 or 4. Coolify refuses more than the server has."},
	},
}

var cloudflareTunnel = settingKind{
	name: "cloudflare_tunnel", path: "cloudflare-tunnel", title: "Cloudflare Tunnel setting",
	description: "Coolify only stores whether it reaches the server over a Cloudflare Tunnel (SSH through `cloudflared`): it does not install or " +
		"configure the tunnel. The localhost server cannot use one.",
	fields: []settingField{{
		name: "is_cloudflare_tunnel", typ: boolField, required: true,
		description: "Whether Coolify connects to the server through a Cloudflare Tunnel; set the server's `ip` to the SSH host name of the tunnel. " +
			"A change makes Coolify forget the pinned SSH host key of the server. Turning it off sets the server's `ip` back to the address " +
			"before the last change, when Coolify has one.",
	}},
}

var proxy = settingKind{
	name: "proxy", path: "proxy", title: "proxy settings",
	description: "When the server is reachable, Coolify writes a change of the redirect, the error page or the certificate resolver to the proxy " +
		"configuration on the server at once. The proxy type is `proxy_type` of `coolify_server`; the `coolify_restart_proxy` action restarts " +
		"the proxy. Setting `configuration` needs a token with the `deploy` permission.",
	fields: []settingField{
		boolean("redirect_enabled", "Whether Coolify writes the catch-all rule of the proxy for requests to unknown hosts: to `redirect_url`, else to the error page. Off removes the rule, so you can write your own."),
		{name: "redirect_url", typ: stringField, nullAs: []string{""},
			description: "Public http(s) URL for requests to unknown hosts. Coolify checks that the host name resolves to a public address. `\"\"` removes it.",
			strings:     []validator.String{common.Trimmed()}},
		{name: "proxy_error_page", typ: stringField, nullAs: []string{""},
			description: "HTML page that the proxy shows for unknown hosts (without `redirect_url`) and for resources in maintenance mode, up to 1 MiB. " +
				"`\"\"` restores Coolify's page. Coolify trims it: use `chomp()` or `trimspace()` on a file.",
			strings: []validator.String{common.Trimmed(), stringvalidator.LengthAtMost(1048576)}},
		boolean("generate_exact_labels", "Give containers labels only for the proxy that the server runs (Traefik or Caddy), not for both."),
		{name: "traefik_certificate_resolver", typ: stringField, nullAs: []string{"", "none"},
			description: "Traefik certificate resolver of the HTTPS routers that Coolify makes, e.g. `letsencrypt`. `\"none\"` (or `\"\"`) uses no " +
				"resolver: your own certificates. Redeploy the resources to apply a change.",
			strings: []validator.String{common.Trimmed(), stringvalidator.LengthAtMost(255), pattern(`^[A-Za-z0-9_-]*$`, "may only contain letters, numbers, _ and -")}},
		{name: "configuration", typ: stringField, configuration: true,
			description: "The raw proxy configuration: the Docker Compose file (`docker-compose.yml`) of the proxy. Coolify writes it to the server " +
				"at once (`/data/coolify/proxy`, the old file goes to `backups`), and the proxy uses it at its next start: restart it with the " +
				"`coolify_restart_proxy` action. Needs a token with the `deploy` permission and a server that Coolify validated. Coolify refuses " +
				"invalid YAML, invalid `ports` and, except on Docker Swarm, a `traefik` or `caddy` service whose `container_name` is not `coolify-proxy`. " +
				"Without it Coolify keeps its own configuration (it makes one when it starts the proxy the first time). Coolify returns it only " +
				"to tokens with `read:sensitive`: then a change outside Terraform shows in the plan; without, the state keeps the last value. " +
				"Coolify drops it when `proxy_type` of `coolify_server` changes, and makes a new default at the next start when it has no " +
				"service for the server's proxy type. Destroying the resource keeps it.",
			strings: []validator.String{stringvalidator.LengthAtLeast(1),
				pattern(`[^ \t\n\r\x00\x0B]`, "must contain more than white space")}},
	},
}

// The server setting resources.
var (
	NewDockerCleanupResource    = newSettingResource(dockerCleanup)
	NewLogDrainResource         = newSettingResource(logDrain)
	NewSentinelResource         = newSettingResource(sentinel)
	NewImageScanningResource    = newSettingResource(imageScanning)
	NewCloudflareTunnelResource = newSettingResource(cloudflareTunnel)
	NewProxyResource            = newSettingResource(proxy)
)
