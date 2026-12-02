package emulator

import (
	"encoding/base64"
	"encoding/json"
	"math/rand/v2"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The application fields besides the source, the domains, the health check and the limits: the
// $allowedFields of create_application and update_by_uuid, the rules of sharedDataApplications()
// (bootstrap/helpers/api.php), the mutators and the saving hook of app/Models/Application.php and
// the settings (app/Models/ApplicationSetting.php), v4.7.10. The defaults are the column defaults
// as the provider tests see them; they are not checked against the migrations.

// emulatorApplicationCreateAllowed is $allowedFields of create_application (one list for every
// variant), ApplicationsController.php#L1617.
var emulatorApplicationCreateAllowed = append([]string{"project_uuid", "environment_name", "environment_uuid", "server_uuid",
	"destination_uuid", "type", "name", "description", "is_static", "is_spa", "is_auto_deploy_enabled", "is_force_https_enabled",
	"is_preview_deployments_enabled", "domains", "noindex_domains", "git_repository", "git_branch", "git_commit_sha", "git_https_username",
	"git_https_password", "private_key_uuid", "docker_registry_image_name", "docker_registry_image_tag", "build_pack", "install_command",
	"build_command", "start_command", "ports_exposes", "ports_mappings", "custom_network_aliases", "base_directory", "publish_directory",
	"health_check_enabled", "health_check_type", "health_check_command", "health_check_path", "health_check_port", "health_check_host",
	"health_check_method", "health_check_return_code", "health_check_scheme", "health_check_response_text", "health_check_interval",
	"health_check_timeout", "health_check_retries", "health_check_start_period", "limits_memory", "limits_memory_swap",
	"limits_memory_swappiness", "limits_memory_reservation", "limits_cpus", "limits_cpuset", "limits_cpu_shares", "custom_labels",
	"custom_docker_run_options", "post_deployment_command", "post_deployment_command_container", "pre_deployment_command",
	"pre_deployment_command_container", "manual_webhook_secret_github", "manual_webhook_secret_gitlab", "manual_webhook_secret_bitbucket",
	"manual_webhook_secret_gitea", "redirect", "github_app_uuid", "gitea_app_uuid", "instant_deploy", "dockerfile", "dockerfile_location",
	"dockerfile_target_build", "docker_compose_location", "docker_compose_raw", "docker_compose_custom_start_command",
	"docker_compose_custom_build_command", "docker_compose_domains", "watch_paths", "use_build_server", "use_build_secrets", "static_image",
	"custom_nginx_configuration", "is_http_basic_auth_enabled", "http_basic_auth_username", "http_basic_auth_password",
	"http_basic_auth_hash_algorithm", "http_basic_auth_bcrypt_cost", "http_basic_auth_argon2id_memory_cost",
	"http_basic_auth_argon2id_time_cost", "connect_to_docker_network", "force_domain_override", "autogenerate_domain",
	"is_container_label_escape_enabled", "tags", "is_preserve_repository_enabled", "preview_url_template", "max_restart_count"},
	emulatorApplicationSettingFields...)

// emulatorApplicationUpdateAllowed is $allowedFields of update_by_uuid, ApplicationsController.php#L3668.
var emulatorApplicationUpdateAllowed = slices.DeleteFunc(slices.Clone(emulatorApplicationCreateAllowed), func(f string) bool {
	return slices.Contains([]string{"project_uuid", "environment_name", "environment_uuid", "server_uuid", "destination_uuid", "type",
		"private_key_uuid", "docker_compose_raw", "autogenerate_domain", "tags"}, f)
})

// emulatorApplicationSettingFields is APPLICATION_SETTING_FIELDS.
var emulatorApplicationSettingFields = []string{"is_git_submodules_enabled", "is_git_lfs_enabled", "is_git_shallow_clone_enabled",
	"is_auto_cancel_queued_deployments_enabled", "is_auto_cancel_building_deployments_enabled", "disable_build_cache",
	"inject_build_args_to_dockerfile", "include_source_commit_in_build", "include_network_hosts_in_build", "is_env_sorting_enabled",
	"redact_all_env_values_in_logs", "include_coolify_default_variables", "is_pr_deployments_public_enabled", "stop_grace_period",
	"rolling_update_drain_seconds", "docker_images_to_keep", "is_gzip_enabled", "is_stripprefix_enabled", "is_permanent_redirect_enabled",
	"traefik_certificate_resolver", "is_container_label_readonly_enabled", "is_raw_compose_deployment_enabled", "is_log_drain_enabled",
	"is_gpu_enabled", "gpu_driver", "gpu_count", "gpu_device_ids", "gpu_options", "is_consistent_container_name_enabled",
	"custom_internal_name", "custom_container_name_prefix", "is_image_scan_enabled"}

// emulatorSettingFlags are the request fields that the controller writes to the settings itself,
// with their column.
var emulatorSettingFlags = map[string]string{"is_static": "is_static", "is_spa": "is_spa", "is_auto_deploy_enabled": "is_auto_deploy_enabled",
	"is_force_https_enabled": "is_force_https_enabled", "is_preview_deployments_enabled": "is_preview_deployments_enabled",
	"connect_to_docker_network": "connect_to_docker_network", "use_build_server": "is_build_server_enabled", "use_build_secrets": "use_build_secrets",
	"is_container_label_escape_enabled": "is_container_label_escape_enabled", "is_preserve_repository_enabled": "is_preserve_repository_enabled"}

// emulatorApplicationHidden are Application::$hidden: GET leaves them out without read:sensitive.
var emulatorApplicationHidden = []string{"install_command", "build_command", "start_command", "pre_deployment_command",
	"post_deployment_command", "health_check_command", "health_check_response_text", "custom_docker_run_options",
	"docker_compose_custom_start_command", "docker_compose_custom_build_command", "custom_nginx_configuration", "http_basic_auth_password",
	"git_https_password", "manual_webhook_secret_github", "manual_webhook_secret_gitlab", "manual_webhook_secret_bitbucket",
	"manual_webhook_secret_gitea", "dockerfile", "docker_compose", "docker_compose_raw", "custom_labels", "domain_dns_statuses",
	"domain_port_overrides"}

func emulatorApplicationDefaults() map[string]any {
	secret := func() string {
		const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
		b := make([]byte, 40)
		for i := range b {
			b[i] = letters[rand.IntN(len(letters))]
		}
		return string(b)
	}
	return map[string]any{
		"base_directory": "/", "publish_directory": nil, "ports_mappings": nil, "static_image": "nginx:alpine", "custom_network_aliases": nil,
		"git_commit_sha": "HEAD", "watch_paths": nil, "pre_deployment_command_container": nil, "post_deployment_command_container": nil,
		"redirect": "both", "preview_url_template": "{{pr_id}}.{{domain}}", "max_restart_count": 10, "dockerfile_location": nil,
		"dockerfile_target_build": nil, "docker_compose_location": "/docker-compose.yaml", "is_http_basic_auth_enabled": false,
		"http_basic_auth_username": nil, "http_basic_auth_hash_algorithm": "bcrypt", "http_basic_auth_bcrypt_cost": 10,
		"http_basic_auth_argon2id_memory_cost": 65536, "http_basic_auth_argon2id_time_cost": 4, "health_check_type": "http",
		"git_https_username": nil, "noindex_domains": nil,
		// Application::booted() creating hook.
		"manual_webhook_secret_github": secret(), "manual_webhook_secret_gitlab": secret(), "manual_webhook_secret_bitbucket": secret(),
		"manual_webhook_secret_gitea": secret(),
		"settings": map[string]any{
			"is_static": false, "is_spa": false, "is_build_server_enabled": false, "is_preserve_repository_enabled": false,
			"is_container_label_escape_enabled": true, "is_container_label_readonly_enabled": true, "use_build_secrets": false,
			"inject_build_args_to_dockerfile": true, "include_source_commit_in_build": false, "include_network_hosts_in_build": true,
			"is_auto_deploy_enabled": true, "is_force_https_enabled": true, "is_debug_enabled": false, "is_preview_deployments_enabled": false,
			"is_pr_deployments_public_enabled": false, "is_git_submodules_enabled": true, "is_git_lfs_enabled": true,
			"is_git_shallow_clone_enabled": true, "docker_images_to_keep": 2, "stop_grace_period": nil, "rolling_update_drain_seconds": 5,
			"is_log_drain_enabled": false, "is_gpu_enabled": false, "gpu_driver": nil, "gpu_count": nil, "gpu_device_ids": nil, "gpu_options": nil,
			"is_include_timestamps": false, "is_swarm_only_worker_nodes": true, "is_raw_compose_deployment_enabled": false,
			"is_consistent_container_name_enabled": false, "is_gzip_enabled": true, "is_stripprefix_enabled": true,
			"is_permanent_redirect_enabled": false, "connect_to_docker_network": false, "custom_internal_name": nil,
			"custom_container_name_prefix": nil, "is_env_sorting_enabled": false, "include_coolify_default_variables": true,
			"disable_build_cache": false, "redact_all_env_values_in_logs": false, "is_image_scan_enabled": true,
			"traefik_certificate_resolver": nil, "is_auto_cancel_queued_deployments_enabled": true, // migration 2026_11_03_072701 at v4.7.10
			"is_auto_cancel_building_deployments_enabled": false,
		},
	}
}

var (
	emulatorDirectoryPath = regexp.MustCompile(`^/([a-zA-Z0-9._\-/~@+]*)?$`)
	emulatorFilePath      = regexp.MustCompile(`^/[a-zA-Z0-9._\-/~@+]+$`)
	emulatorGitCommit     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._\-/]*$`)
	emulatorContainerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
)

// applicationFieldErrors copies the rules of sharedDataApplications() and the base64 checks for
// the fields the provider sends; build pack is the build pack after the request.
func applicationFieldErrors(input map[string]any, buildPack string, current map[string]any) validationErrors {
	errs := validationErrors{}
	oneOf := func(field string, values ...string) {
		if v, ok := input[field]; ok && v != nil && !slices.Contains(values, stringOrEmpty(v)) {
			errs.add(field, "The selected "+strings.ReplaceAll(field, "_", " ")+" is invalid.")
		}
	}
	oneOf("redirect", "both", "www", "non-www")
	oneOf("static_image", "nginx:alpine")
	oneOf("health_check_type", "http", "cmd")
	oneOf("http_basic_auth_hash_algorithm", "bcrypt", "argon2id")
	between := func(field string, lo, hi int64) {
		if v, ok := input[field]; ok && v != nil {
			if n, isInt := emulatorInteger(v); !isInt || n < lo || n > hi {
				errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field must be between the given values.")
			}
		}
	}
	between("http_basic_auth_bcrypt_cost", 4, 14)
	between("http_basic_auth_argon2id_memory_cost", 8192, 262144)
	between("http_basic_auth_argon2id_time_cost", 1, 12)
	between("max_restart_count", 0, 1<<31)
	between("stop_grace_period", 1, 3600)
	between("rolling_update_drain_seconds", 0, 300)
	between("docker_images_to_keep", 0, 100)
	match := func(field string, re *regexp.Regexp) {
		if v, ok := input[field].(string); ok && !re.MatchString(v) {
			errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field format is invalid.")
		}
	}
	match("base_directory", emulatorDirectoryPath)
	match("publish_directory", emulatorDirectoryPath)
	match("dockerfile_location", emulatorFilePath)
	match("docker_compose_location", emulatorFilePath)
	match("git_commit_sha", emulatorGitCommit)
	match("pre_deployment_command_container", emulatorContainerName)
	match("post_deployment_command_container", emulatorContainerName)
	match("custom_internal_name", emulatorContainerName)
	if v, ok := input["http_basic_auth_password"].(string); ok && utf8.RuneCountInString(v) > 72 {
		errs.add("http_basic_auth_password", "The http basic auth password field must not be greater than 72 characters.")
	}
	for _, field := range []string{"manual_webhook_secret_github", "manual_webhook_secret_gitlab", "manual_webhook_secret_bitbucket", "manual_webhook_secret_gitea"} {
		// ManualWebhookSecret: at least 16 characters, unless it is the current value.
		if v, ok := input[field].(string); ok && utf8.RuneCountInString(v) < 16 && (current == nil || current[field] != v) {
			errs.add(field, "The "+field+" must be at least 16 characters.")
		}
	}
	for _, field := range []string{"custom_labels", "custom_nginx_configuration"} {
		if v, ok := input[field]; ok && v != nil {
			if decoded, err := base64.StdEncoding.DecodeString(stringOrEmpty(v)); err != nil || !utf8.Valid(decoded) {
				errs[field] = []string{"The " + field + " should be base64 encoded."}
			}
		}
	}
	if v, ok := input["domains"].(string); ok {
		for _, message := range emulatorDomainErrors(v) {
			errs.add("domains", message)
		}
	}
	if raw, _ := input["is_raw_compose_deployment_enabled"].(bool); raw && buildPack != "dockercompose" {
		errs["is_raw_compose_deployment_enabled"] = []string{"Raw compose deployment can only be enabled for Docker Compose applications."}
	}
	if name := stringOrEmpty(input["custom_internal_name"]); name != "" {
		if consistent, sent := input["is_consistent_container_name_enabled"].(bool); sent && !consistent {
			errs["custom_internal_name"] = []string{"Set is_consistent_container_name_enabled to true to use custom_internal_name. Coolify ignores the custom internal name while consistent container naming is turned off."}
		}
	}
	return errs
}

// applyApplicationFields stores the fields of the request, as fill() and the mutators do, and the
// settings, as the controller does. On create the settings come after the columns (is_static sets
// the port to 80 last); on update before them (a sent ports_exposes wins).
func applyApplicationFields(app map[string]any, input map[string]any, creating bool) {
	settings, _ := app["settings"].(map[string]any)
	applySettings := func() {
		for field, column := range emulatorSettingFlags {
			if v, ok := input[field]; ok && v != nil {
				settings[column] = v
				if field == "is_static" && v == true {
					app["ports_exposes"] = "80" // ApplicationSetting::isStatic
				}
			}
		}
		for _, field := range emulatorApplicationSettingFields {
			if v, ok := input[field]; ok {
				settings[field] = v
			}
		}
		if prefix, ok := input["custom_container_name_prefix"].(string); ok {
			settings["custom_container_name_prefix"] = emulatorSlug(prefix)
		}
		// A custom internal name alone turns on consistent container names.
		if stringOrEmpty(input["custom_internal_name"]) != "" && input["is_consistent_container_name_enabled"] == nil {
			settings["is_consistent_container_name_enabled"] = true
		}
	}
	if !creating {
		applySettings()
	}
	for field, v := range input {
		if _, isFlag := emulatorSettingFlags[field]; isFlag || slices.Contains(emulatorApplicationSettingFields, field) {
			continue
		}
		switch field {
		case "base_directory":
			app[field] = "/" + strings.TrimLeft(stringOrEmpty(v), "/")
		case "publish_directory":
			app[field] = nil
			if s := stringOrEmpty(v); s != "" {
				app[field] = "/" + strings.TrimLeft(s, "/")
			}
		case "dockerfile_location", "docker_compose_location":
			app[field] = emulatorFileLocation(field, v, app["build_pack"])
		case "custom_network_aliases":
			app[field] = emulatorNetworkAliases(v)
		case "watch_paths":
			app[field] = emulatorWatchPaths(v)
		case "custom_nginx_configuration":
			decoded, _ := base64.StdEncoding.DecodeString(stringOrEmpty(v))
			app[field] = stringOrNil(string(decoded))
		case "custom_labels":
			app[field] = v // stored base64 again
		case "health_check_command", "health_check_response_text", "install_command", "build_command", "start_command",
			"pre_deployment_command", "post_deployment_command", "custom_docker_run_options", "docker_compose_custom_start_command",
			"docker_compose_custom_build_command", "git_commit_sha", "ports_mappings", "pre_deployment_command_container",
			"post_deployment_command_container", "redirect", "static_image", "preview_url_template", "max_restart_count",
			"dockerfile_target_build", "is_http_basic_auth_enabled", "http_basic_auth_username", "http_basic_auth_password",
			"http_basic_auth_hash_algorithm", "http_basic_auth_bcrypt_cost", "http_basic_auth_argon2id_memory_cost",
			"http_basic_auth_argon2id_time_cost", "manual_webhook_secret_github", "manual_webhook_secret_gitlab",
			"manual_webhook_secret_bitbucket", "manual_webhook_secret_gitea", "git_https_username", "git_https_password", "health_check_type":
			app[field] = v
			if s, ok := v.(string); ok {
				app[field] = stringOrNil(strings.TrimSpace(s))
			}
		}
	}
	if creating {
		applySettings()
	}
}

// emulatorFileLocation copies the dockerfileLocation and dockerComposeLocation mutators.
func emulatorFileLocation(field string, v, buildPack any) any {
	s := stringOrEmpty(v)
	if s == "" {
		if field == "docker_compose_location" {
			return "/docker-compose.yaml"
		}
		if buildPack == "dockerfile" {
			return "/Dockerfile"
		}
		return nil
	}
	if s != "/" {
		s = strings.TrimSuffix(s, "/")
	}
	return "/" + strings.TrimPrefix(s, "/")
}

// emulatorNetworkAliases copies the customNetworkAliases mutator and accessor: trimmed, spaces to
// "-", duplicates removed, returned comma separated.
func emulatorNetworkAliases(v any) any {
	var out []string
	for _, alias := range strings.Split(stringOrEmpty(v), ",") {
		alias = strings.ReplaceAll(strings.TrimSpace(alias), " ", "-")
		if alias != "" && !slices.Contains(out, alias) {
			out = append(out, alias)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return strings.Join(out, ",")
}

// emulatorWatchPaths copies parseWatchPaths.
func emulatorWatchPaths(v any) any {
	var out []string
	for _, p := range strings.Split(stringOrEmpty(v), "\n") {
		p = strings.TrimSpace(p)
		if rest, negated := strings.CutPrefix(p, "!"); negated {
			p = "!" + strings.TrimLeft(strings.TrimSpace(rest), "/")
		} else {
			p = strings.TrimLeft(p, "/")
		}
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return strings.Join(out, "\n")
}

// emulatorSlug is Str::slug for ASCII: lower case, other characters become single "-".
func emulatorSlug(s string) any {
	slug := strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(s), "-"), "-")
	if slug == "" {
		return nil
	}
	return slug
}

// applicationAnswer copies the application for an answer: without the hidden fields, and without
// the settings in a list (applications() does not load them).
func applicationAnswer(fields map[string]any, withSettings bool) map[string]any {
	out := map[string]any{}
	for k, v := range fields {
		if !slices.Contains(emulatorApplicationHidden, k) && (withSettings || k != "settings") {
			out[k] = v
		}
	}
	// A deep copy of the settings, so the answer does not change with the application.
	if s, ok := out["settings"].(map[string]any); ok {
		b, _ := json.Marshal(s)
		var copied map[string]any
		_ = json.Unmarshal(b, &copied)
		out["settings"] = copied
	}
	return out
}

// applicationDomains copies normalizeApplicationDomains and DomainPortOverrides::normalize: the
// domains without their ports, and the ports by domain. A domain without a port keeps its
// existing port, and else takes the port of its www. or non-www. counterpart.
func applicationDomains(domains any, existing map[string]any) (any, any) {
	type entry struct {
		domain string
		port   any
	}
	var entries []entry
	index := map[string]int{}
	for _, d := range strings.Split(stringOrEmpty(domains), ",") {
		scheme, host, urlPort, rest, ok := emulatorDomainParts(strings.TrimSpace(d))
		if !ok {
			continue
		}
		portless := scheme + "://" + host + rest
		var port any
		if urlPort != "" {
			n, _ := strconv.Atoi(urlPort)
			port = n
		} else if p, ok := existing[portless]; ok {
			port = p
		}
		if i, seen := index[portless]; seen { // keyBy: the last one wins
			entries[i].port = port
			continue
		}
		index[portless] = len(entries)
		entries = append(entries, entry{portless, port})
	}
	if len(entries) == 0 {
		return nil, nil
	}
	explicit := map[string]any{}
	for _, e := range entries {
		if e.port != nil {
			explicit[e.domain] = e.port
		}
	}
	var out []string
	overrides := map[string]any{}
	for _, e := range entries {
		out = append(out, e.domain)
		port := e.port
		if port == nil {
			scheme, host, _, rest, _ := emulatorDomainParts(e.domain)
			counterpart := "www." + host
			if bare, ok := strings.CutPrefix(host, "www."); ok {
				counterpart = bare
			}
			port = explicit[scheme+"://"+counterpart+rest]
		}
		if port != nil {
			overrides[e.domain] = port
		}
	}
	if len(overrides) == 0 {
		return strings.Join(out, ","), nil
	}
	return strings.Join(out, ","), overrides
}

// syncNoindexDomains copies HasNoindexDomains::setNoindexDomains: the noindex domains without
// their ports that are domains of the application.
func syncNoindexDomains(app map[string]any, noindex any) {
	items, ok := noindex.([]any)
	if !ok {
		if noindex == nil {
			return
		}
		items = nil
	}
	current := strings.Split(stringOrEmpty(app["fqdn"]), ",")
	out := []any{}
	for _, item := range items {
		domain, _ := applicationDomains(item, nil)
		if d := stringOrEmpty(domain); d != "" && slices.Contains(current, d) && !slices.Contains(out, any(d)) {
			out = append(out, d)
		}
	}
	app["noindex_domains"] = out
}

// emulatorDomainParts copies DomainUrlParts::split for the URLs that validateApplicationDomains
// lets through: the scheme and the host in lower case (normalizeApplicationDomainUrl), the port,
// and the rest (path, query and fragment) as sent.
func emulatorDomainParts(domain string) (scheme, host, port, rest string, ok bool) {
	scheme, after, found := strings.Cut(domain, "://")
	if !found {
		return "", "", "", "", false
	}
	end := strings.IndexAny(after, "/?#")
	if end < 0 {
		end = len(after)
	}
	host, port, _ = strings.Cut(after[:end], ":")
	return strings.ToLower(scheme), strings.ToLower(host), port, after[end:], host != ""
}

// emulatorDomainErrors copies validateApplicationDomains: APPLICATION_DOMAIN_FORBIDDEN_PATTERN,
// isValidDomainUrl (FILTER_VALIDATE_URL drops spaces, controls and non-ASCII characters; parse_url
// fails for a port over 65535), the scheme, the port and a host name with a dot (or an IP address).
// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Support/ValidationPatterns.php#L646-L696
func emulatorDomainErrors(domains string) []string {
	var errs []string
	for _, d := range strings.Split(domains, ",") {
		if d = strings.TrimSpace(d); d == "" {
			continue
		}
		scheme, host, port, _, ok := emulatorDomainParts(d)
		n, err := strconv.Atoi(port)
		switch {
		case strings.ContainsAny(d, "`$;&|<>()\\\r\n"),
			!ok || (scheme != "http" && scheme != "https") || (port != "" && (err != nil || n > 65535)),
			strings.ContainsFunc(d, func(r rune) bool { return r <= ' ' || r >= 0x7f }):
			errs = append(errs, "Invalid URL: "+d)
		case port != "" && n < 1:
			errs = append(errs, "Invalid port for URL: "+d+". The port must be between 1 and 65535.")
		case !strings.Contains(host, ".") && net.ParseIP(strings.Trim(host, "[]")) == nil:
			errs = append(errs, "Invalid URL: "+d+". The hostname must be a fully qualified domain name.")
		}
	}
	return errs
}

// rejectArgon2id copies validateDataApplications: argon2id needs a server that runs Caddy 2.11 or
// newer (the same at v4.5.3 and v4.7.10,
// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L5465-L5473).
// The emulator's servers have no proxy version: Caddy counts as new enough.
func (f *Emulator) rejectArgon2id(w http.ResponseWriter, input map[string]any, serverUUID string) bool {
	if input["http_basic_auth_hash_algorithm"] != "argon2id" {
		return false
	}
	if srv, ok := f.servers[serverUUID]; ok && strings.EqualFold(srv.ProxyType, "CADDY") {
		return false
	}
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": map[string]any{
		"http_basic_auth_hash_algorithm": "Argon2id needs a server that runs the Caddy proxy, version 2.11 or newer.",
	}})
	return true
}
