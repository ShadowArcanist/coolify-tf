package application

import (
	"context"
	"encoding/base64"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The flat attributes of coolify_application that have the name of their API field (most of
// create_application's and update_by_uuid's $allowedFields). Each is a row of appFields or
// appSecrets: the schema, the request and the state come from the rows. The rules copy
// sharedDataApplications() (bootstrap/helpers/api.php) and app/Support/ValidationPatterns.php.

type fieldKind int

const (
	stringField fieldKind = iota
	boolField
	int64Field
	listField // a list of strings that the API joins with sep
)

// appField is a flat attribute. A visible field is Optional + Computed: Coolify sets a default
// and GET returns it. A hidden field (GET leaves it out without read:sensitive) is Optional only and
// comes from the plan or the state.
type appField struct {
	name        string
	kind        fieldKind
	setting     string // GET returns it in "settings" under this name ("" when it is a column of the application)
	hidden      bool
	base64      bool // sent base64 encoded
	sep         string
	description string
	str         []validator.String
	i64         []validator.Int64
	list        []validator.List
}

// appSecret is a secret that Coolify never returns: <name> (Sensitive, in the state), <name>_wo
// (write-only) and <name>_wo_version.
type appSecret struct {
	name        string
	description string
	str         []validator.String
}

var (
	// ValidationPatterns.
	directoryPathPattern = regexp.MustCompile(`^/([a-zA-Z0-9._\-/~@+]*)?$`)
	filePathPattern      = regexp.MustCompile(`^/[a-zA-Z0-9._\-/~@+]*[a-zA-Z0-9._\-~@+]$`) // FILE_PATH_PATTERN without a final "/", which Coolify removes
	dockerTargetPattern  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
	containerNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
	shellSafePattern     = regexp.MustCompile(`^(?:[ \t]+|&&|\|\||"[^"$` + "`" + `\\\n\r]*"|'[^'\n\r]*'|[a-zA-Z0-9._\-/=:@,+\[\]{}#%^~*?!]+)+$`)
	portMappingPattern   = regexp.MustCompile(`^` + portMapping + `(,` + portMapping + `)*$`)
	gitCommitPattern     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._\-/]*$`)
	// ServerSetting::TRAEFIK_CERTIFICATE_RESOLVER_PATTERN, ApplicationSetting::GPU_COUNT_PATTERN.
	resolverPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	gpuCountPattern = regexp.MustCompile(`^(all|\d+)$`)
	// Str::slug() of custom_container_name_prefix keeps only this form.
	slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	// An alias or a watch path in the form Coolify stores it.
	aliasPattern     = regexp.MustCompile(`^[^,\s]+$`)
	watchPathPattern = regexp.MustCompile(`^!?[^/!\s][^\n]*[^\s]$|^!?[^/!\s]$`)
	noNewline        = regexp.MustCompile(`^[^\r\n]*$`)
)

// portMapping is one entry of ValidationPatterns::PORT_MAPPINGS_PATTERN.
const portMapping = `(?:(?:\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}|\[[\da-fA-F:]+\]):)?(?:\d+(?:-\d+)?(?:/(?:tcp|udp|sctp))?)?:` +
	`(?:(?:\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}|\[[\da-fA-F:]+\]):)?\d+(?:-\d+)?(?:/(?:tcp|udp|sctp))?`

func shellSafe(maxLength int) []validator.String {
	return []validator.String{stringvalidator.UTF8LengthBetween(1, maxLength), common.Trimmed(),
		stringvalidator.RegexMatches(shellSafePattern, "must be a command without shell expansions ($, backticks, pipes to other commands), as Coolify allows")}
}

func pattern(re *regexp.Regexp, message string, maxLength int) []validator.String {
	return []validator.String{stringvalidator.UTF8LengthBetween(1, maxLength), common.Trimmed(), stringvalidator.RegexMatches(re, message)}
}

func flag(name, setting, description string) appField {
	return appField{name: name, kind: boolField, setting: setting, description: description}
}

// A string column of the applications table (varchar(255)) refuses a longer value with a database
// error, also where the controller only checks 'string': common.Characters(1, 255).
var appFields = []appField{
	{name: "base_directory", description: "Directory in the repository to build, starting with `/`. Default: `/`.",
		str: pattern(directoryPathPattern, "must start with / and contain only letters, numbers and . _ - / ~ @ +", 255)},
	{name: "publish_directory", description: "Directory of the build output that a static site serves, starting with `/`, e.g. `/dist`.",
		str: pattern(directoryPathPattern, "must start with / and contain only letters, numbers and . _ - / ~ @ +", 255)},
	{name: "install_command", hidden: true, description: "Command that installs the dependencies (Nixpacks, Railpack).", str: shellSafe(1000)},
	{name: "build_command", hidden: true, description: "Command that builds the application (Nixpacks, Railpack).", str: shellSafe(1000)},
	{name: "start_command", hidden: true, description: "Command that starts the application (Nixpacks, Railpack).", str: shellSafe(1000)},
	{name: "ports_mappings", description: "Ports that the server publishes, `host:container`, comma separated, e.g. `8080:80,127.0.0.1:5432:5432`.",
		str: pattern(portMappingPattern, "must be port pairs like 8080:80, with an optional IP and /tcp, /udp or /sctp, separated by commas", 65535)},
	{name: "static_image", description: "Web server image of a static site. Coolify allows only `nginx:alpine`.",
		str: []validator.String{stringvalidator.OneOf("nginx:alpine")}},
	{name: "custom_labels", hidden: true, base64: true, description: "Container labels, one per line, instead of the ones Coolify generates. " +
		"Needs `is_container_label_readonly_enabled = false`: otherwise Coolify writes its own labels."},
	{name: "custom_docker_run_options", hidden: true, description: "Extra `docker run` options, e.g. `--cap-add SYS_ADMIN`.", str: shellSafe(2000)},
	{name: "custom_network_aliases", kind: listField, sep: ",", description: "Extra network aliases of the container in the Docker network.",
		list: []validator.List{listvalidator.SizeAtLeast(1), listvalidator.UniqueValues(),
			listvalidator.ValueStringsAre(stringvalidator.RegexMatches(aliasPattern, "must have no spaces and no commas (Coolify replaces spaces with -)"))}},
	{name: "custom_nginx_configuration", hidden: true, base64: true, description: "Nginx configuration of a static site, instead of Coolify's.",
		str: []validator.String{stringvalidator.LengthAtLeast(1)}},
	{name: "git_commit_sha", description: "Commit to build. Default: `HEAD`, the newest commit of the branch.",
		str: pattern(gitCommitPattern, "must be a commit, a tag or HEAD (letters, numbers and . _ - /)", 255)},
	{name: "watch_paths", kind: listField, sep: "\n", description: "Paths in the repository whose changes start an automatic deployment, " +
		"e.g. `src/**`; `!` excludes a path. Without a leading `/` (Coolify removes it).",
		list: []validator.List{listvalidator.SizeAtLeast(1),
			listvalidator.ValueStringsAre(stringvalidator.RegexMatches(watchPathPattern, "must be a path without a leading / and without spaces around it, as Coolify stores it"))}},
	{name: "pre_deployment_command", hidden: true, description: "Command that Coolify runs in the old container before a deployment.",
		str: []validator.String{stringvalidator.LengthAtLeast(1), common.Trimmed()}},
	{name: "pre_deployment_command_container", description: "Container of the pre-deployment command (for Docker Compose).",
		str: pattern(containerNamePattern, "must be a container name (letters, numbers and . _ -)", 255)},
	{name: "post_deployment_command", hidden: true, description: "Command that Coolify runs in the new container after a deployment.",
		str: []validator.String{stringvalidator.LengthAtLeast(1), common.Trimmed()}},
	{name: "post_deployment_command_container", description: "Container of the post-deployment command (for Docker Compose).",
		str: pattern(containerNamePattern, "must be a container name (letters, numbers and . _ -)", 255)},
	{name: "redirect", description: "Redirect between `www.` and the domain without it: `both` (default, no redirect), `www` or `non-www`.",
		str: []validator.String{stringvalidator.OneOf("both", "www", "non-www")}},
	{name: "preview_url_template", description: "URL template of preview deployments, e.g. `{{pr_id}}.{{domain}}`.",
		str: []validator.String{common.Characters(1, 255), common.Trimmed()}},
	{name: "max_restart_count", kind: int64Field, description: "Restarts after which Coolify stops a crashing container; `0` never stops it.",
		i64: []validator.Int64{int64validator.AtLeast(0)}},
	{name: "dockerfile_location", description: "Path of the Dockerfile in the repository (build pack `dockerfile`). Default: `/Dockerfile`.",
		str: pattern(filePathPattern, "must start with /, not end with /, and contain only letters, numbers and . _ - / ~ @ +", 255)},
	{name: "dockerfile_target_build", description: "Build stage of the Dockerfile (`--target`).",
		str: pattern(dockerTargetPattern, "must be a build stage name (letters, numbers and . _ -)", 128)},
	{name: "docker_compose_location", description: "Path of the Compose file in the repository (build pack `dockercompose`). Default: `/docker-compose.yaml`.",
		str: pattern(filePathPattern, "must start with /, not end with /, and contain only letters, numbers and . _ - / ~ @ +", 255)},
	{name: "docker_compose_custom_start_command", hidden: true, description: "Command instead of `docker compose up` (build pack `dockercompose`).", str: shellSafe(1000)},
	{name: "docker_compose_custom_build_command", hidden: true, description: "Command instead of `docker compose build` (build pack `dockercompose`).", str: shellSafe(1000)},
	{name: "is_http_basic_auth_enabled", kind: boolField, description: "Whether the proxy asks for a user name and password. Needs `http_basic_auth_username` and a password."},
	{name: "http_basic_auth_username", description: "User name of the HTTP basic authentication.",
		str: []validator.String{common.Characters(1, 255), common.Trimmed()}},
	{name: "http_basic_auth_hash_algorithm", description: "Hash of the basic authentication password in the proxy labels: `bcrypt` or `argon2id` (Caddy 2.11 or newer only).",
		str: []validator.String{stringvalidator.OneOf("bcrypt", "argon2id")}},
	{name: "http_basic_auth_bcrypt_cost", kind: int64Field, description: "Bcrypt cost, 4 to 14.", i64: []validator.Int64{int64validator.Between(4, 14)}},
	{name: "http_basic_auth_argon2id_memory_cost", kind: int64Field, description: "Argon2id memory cost in KiB, 8192 to 262144.",
		i64: []validator.Int64{int64validator.Between(8192, 262144)}},
	{name: "http_basic_auth_argon2id_time_cost", kind: int64Field, description: "Argon2id time cost (iterations), 1 to 12.",
		i64: []validator.Int64{int64validator.Between(1, 12)}},
	{name: "git_https_username", description: "User name for a private repository over HTTPS on a git host that is not github.com (`git_public` only).",
		str: []validator.String{stringvalidator.UTF8LengthBetween(1, 255), common.Trimmed(), stringvalidator.RegexMatches(regexp.MustCompile(`^[^:\r\n]*$`), "must not contain : or a line break")}},

	flag("is_static", "is_static", "Serve the build output as a static site (with `static_image`). Coolify then sets `ports_exposes` to `80`."),
	flag("is_spa", "is_spa", "The static site is a single-page application: unknown paths serve `index.html`."),
	flag("is_auto_deploy_enabled", "is_auto_deploy_enabled", "Deploy when the branch gets new commits (webhooks)."),
	flag("is_force_https_enabled", "is_force_https_enabled", "Redirect HTTP to HTTPS."),
	flag("is_preview_deployments_enabled", "is_preview_deployments_enabled", "Deploy pull requests as previews."),
	flag("connect_to_docker_network", "connect_to_docker_network", "Connect the container to the predefined Docker network of the destination too."),
	flag("is_container_label_escape_enabled", "is_container_label_escape_enabled", "Escape `$` in labels."),
	flag("use_build_server", "is_build_server_enabled", "Build on a build server of the team."),
	flag("use_build_secrets", "use_build_secrets", "Pass build-time variables as Docker build secrets instead of build arguments."),
	flag("is_preserve_repository_enabled", "is_preserve_repository_enabled", "Keep the cloned repository in the container."),
	flag("is_git_submodules_enabled", "is_git_submodules_enabled", "Clone git submodules."),
	flag("is_git_lfs_enabled", "is_git_lfs_enabled", "Fetch Git LFS files."),
	flag("is_git_shallow_clone_enabled", "is_git_shallow_clone_enabled", "Clone only the newest commit."),
	flag("is_auto_cancel_queued_deployments_enabled", "is_auto_cancel_queued_deployments_enabled", "Cancel queued deployments when a newer one starts."),
	flag("is_auto_cancel_building_deployments_enabled", "is_auto_cancel_building_deployments_enabled", "Cancel a running build when a newer deployment starts."),
	flag("disable_build_cache", "disable_build_cache", "Build without the Docker build cache."),
	flag("inject_build_args_to_dockerfile", "inject_build_args_to_dockerfile", "Add the build arguments to the Dockerfile."),
	flag("include_source_commit_in_build", "include_source_commit_in_build", "Pass the commit as `SOURCE_COMMIT` to the build."),
	flag("include_network_hosts_in_build", "include_network_hosts_in_build", "Add the containers of the destination network as build hosts."),
	flag("is_env_sorting_enabled", "is_env_sorting_enabled", "Sort the environment variables."),
	flag("redact_all_env_values_in_logs", "redact_all_env_values_in_logs", "Hide every environment variable value in logs, not only locked ones."),
	flag("include_coolify_default_variables", "include_coolify_default_variables", "Add Coolify's variables (`COOLIFY_URL`, ...) to the container."),
	flag("is_pr_deployments_public_enabled", "is_pr_deployments_public_enabled", "Deploy previews of pull requests from anyone, not only team members."),
	flag("is_gzip_enabled", "is_gzip_enabled", "Compress answers in the proxy."),
	flag("is_stripprefix_enabled", "is_stripprefix_enabled", "Remove the path of the domain before the request reaches the container."),
	flag("is_permanent_redirect_enabled", "is_permanent_redirect_enabled", "Use permanent (301/308) instead of temporary proxy redirects."),
	flag("is_container_label_readonly_enabled", "is_container_label_readonly_enabled", "Coolify generates the container labels (on by default); set it to `false` to use `custom_labels`."),
	flag("is_raw_compose_deployment_enabled", "is_raw_compose_deployment_enabled", "Deploy the Compose file as written (build pack `dockercompose` only)."),
	flag("is_log_drain_enabled", "is_log_drain_enabled", "Send the logs to the log drain of the server."),
	flag("is_gpu_enabled", "is_gpu_enabled", "Give the container GPUs."),
	flag("is_consistent_container_name_enabled", "is_consistent_container_name_enabled", "Keep the container name across deployments (needed for `custom_internal_name`)."),
	flag("is_image_scan_enabled", "is_image_scan_enabled", "Scan the image for vulnerabilities after a build."),
	{name: "traefik_certificate_resolver", setting: "traefik_certificate_resolver", description: "Traefik certificate resolver; `none` uses none. Default: the server's.",
		str: pattern(resolverPattern, "must contain only letters, numbers, - and _", 255)},
	{name: "gpu_driver", setting: "gpu_driver", description: "GPU driver, e.g. `nvidia`.", str: []validator.String{common.Characters(1, 255), common.Trimmed()}},
	{name: "gpu_count", setting: "gpu_count", description: "Number of GPUs, or `all`.", str: pattern(gpuCountPattern, "must be a number or all", 255)},
	{name: "gpu_device_ids", setting: "gpu_device_ids", description: "GPU device IDs, comma separated (when `gpu_count` is not set).",
		str: []validator.String{common.Characters(1, 255), common.Trimmed()}},
	{name: "gpu_options", setting: "gpu_options", description: "GPU driver options: `key=value` lines or a YAML mapping.",
		str: []validator.String{stringvalidator.LengthAtLeast(1), common.Trimmed()}},
	{name: "custom_internal_name", setting: "custom_internal_name", description: "Container name instead of the uuid; turns on `is_consistent_container_name_enabled`.",
		str: pattern(containerNamePattern, "must be a container name (letters, numbers and . _ -)", 255)},
	{name: "custom_container_name_prefix", setting: "custom_container_name_prefix", description: "Prefix of the container names, unique on the server; lower-case letters, numbers and `-`.",
		str: pattern(slugPattern, "must be lower-case letters and numbers separated by single - (Coolify stores it as a slug)", 30)},
	{name: "stop_grace_period", kind: int64Field, setting: "stop_grace_period", description: "Seconds that a container gets to stop, 1 to 3600. Default: 30.",
		i64: []validator.Int64{int64validator.Between(1, 3600)}},
	{name: "rolling_update_drain_seconds", kind: int64Field, setting: "rolling_update_drain_seconds", description: "Seconds between the new container being healthy and the old one stopping, 0 to 300.",
		i64: []validator.Int64{int64validator.Between(0, 300)}},
	{name: "docker_images_to_keep", kind: int64Field, setting: "docker_images_to_keep", description: "Images of earlier deployments to keep for rollbacks, 0 to 100.",
		i64: []validator.Int64{int64validator.Between(0, 100)}},
}

var appSecrets = []appSecret{
	{name: "http_basic_auth_password", description: "Password of the HTTP basic authentication (up to 72 characters: bcrypt ignores the rest).",
		str: []validator.String{stringvalidator.UTF8LengthBetween(1, 72)}},
	{name: "manual_webhook_secret_github", description: "Secret of the manual GitHub webhook, at least 16 characters. Default: a random one.",
		str: []validator.String{stringvalidator.UTF8LengthAtLeast(16)}},
	{name: "manual_webhook_secret_gitlab", description: "Secret of the manual GitLab webhook, at least 16 characters. Default: a random one.",
		str: []validator.String{stringvalidator.UTF8LengthAtLeast(16)}},
	{name: "manual_webhook_secret_bitbucket", description: "Secret of the manual Bitbucket webhook, at least 16 characters. Default: a random one.",
		str: []validator.String{stringvalidator.UTF8LengthAtLeast(16)}},
	{name: "manual_webhook_secret_gitea", description: "Secret of the manual Gitea webhook, at least 16 characters. Default: a random one.",
		str: []validator.String{stringvalidator.UTF8LengthAtLeast(16)}},
	{name: "git_https_password", description: "Password or token for a private repository over HTTPS on a git host that is not github.com (`git_public` only).",
		str: []validator.String{stringvalidator.UTF8LengthBetween(1, 2048), stringvalidator.RegexMatches(noNewline, "must not contain a line break")}},
}

// flatAttributes are the schema attributes of appFields and appSecrets.
func flatAttributes() map[string]schema.Attribute {
	attrs := map[string]schema.Attribute{}
	for _, f := range appFields {
		switch f.kind {
		case boolField:
			attrs[f.name] = schema.BoolAttribute{MarkdownDescription: f.description + " Default: Coolify's.", Optional: true, Computed: true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}}
		case int64Field:
			a := common.ComputedInt64(f.description)
			a.Validators = f.i64
			attrs[f.name] = a
		case listField:
			attrs[f.name] = schema.ListAttribute{MarkdownDescription: f.description, ElementType: types.StringType, Optional: true, Computed: true,
				Validators: f.list, PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()}}
		case stringField:
			if f.hidden {
				attrs[f.name] = schema.StringAttribute{MarkdownDescription: f.description + " Coolify returns it only to tokens with `read:sensitive`, " +
					"so a change made outside Terraform does not show in the plan; removing it clears it.", Optional: true, Validators: f.str}
			} else {
				attrs[f.name] = common.ComputedString(f.description, f.str...)
			}
		}
	}
	for _, s := range appSecrets {
		attrs[s.name] = schema.StringAttribute{
			MarkdownDescription: s.description + " Terraform stores it in the state; use `" + s.name + "_wo` to keep it out. " +
				"Coolify does not return it, so a change made outside Terraform does not show in the plan.",
			Optional: true, Sensitive: true,
			Validators: append([]validator.String{stringvalidator.ConflictsWith(path.MatchRoot(s.name + "_wo"))}, s.str...),
		}
		attrs[s.name+"_wo"] = schema.StringAttribute{
			MarkdownDescription: "Like `" + s.name + "`, but write-only: Terraform never stores it. Needs `" + s.name + "_wo_version`; change the version to send a new value.",
			Optional:            true, Sensitive: true, WriteOnly: true,
			Validators: append([]validator.String{stringvalidator.AlsoRequires(path.MatchRoot(s.name + "_wo_version"))}, s.str...),
		}
		attrs[s.name+"_wo_version"] = schema.Int64Attribute{
			MarkdownDescription: "Any number that you change together with `" + s.name + "_wo`: a new version sends the value.",
			Optional:            true,
			Validators:          []validator.Int64{int64validator.AlsoRequires(path.MatchRoot(s.name + "_wo"))},
		}
	}
	return attrs
}

// isFlat reports whether the attribute is a row of appFields or appSecrets.
func isFlat(name string) bool {
	for _, f := range appFields {
		if f.name == name {
			return true
		}
	}
	for _, s := range appSecrets {
		if name == s.name || name == s.name+"_wo" || name == s.name+"_wo_version" {
			return true
		}
	}
	return false
}

// flatRequest returns the flat fields to send. On create (state is nil) the configured values;
// on update the values that changed, and null for a hidden field that is no longer configured
// (Coolify then clears it). Unchanged values are not sent: some of them have side effects (a
// setting regenerates the labels, is_static sets the port).
func flatRequest(ctx context.Context, config tfsdk.Config, plan, state common.Values, diags *diag.Diagnostics) map[string]any {
	creating := state == nil
	out := map[string]any{}
	for _, f := range appFields {
		v := plan[f.name]
		if v == nil || v.IsUnknown() || (!creating && v.Equal(state[f.name])) || (v.IsNull() && (creating || !f.hidden)) {
			continue
		}
		out[f.name] = requestValue(ctx, f, v, diags)
	}
	for _, s := range appSecrets {
		v, d := common.SecretToSend(ctx, config, s.name, plan.Str(s.name), state.Str(s.name), plan.Int64(s.name+"_wo_version"), state.Int64(s.name+"_wo_version"), creating)
		diags.Append(d...)
		if v != nil {
			out[s.name] = *v
		}
	}
	return out
}

func requestValue(ctx context.Context, f appField, v attr.Value, diags *diag.Diagnostics) any {
	if v.IsNull() {
		return nil
	}
	switch x := v.(type) {
	case types.Bool:
		return x.ValueBool()
	case types.Int64:
		return x.ValueInt64()
	case types.List:
		var items []string
		diags.Append(x.ElementsAs(ctx, &items, false)...)
		return strings.Join(items, f.sep)
	case types.String:
		if f.base64 {
			return base64.StdEncoding.EncodeToString([]byte(x.ValueString()))
		}
		return x.ValueString()
	}
	diags.AddError("Unexpected value", fmt.Sprintf("attribute %s has the type %T. Please report this issue.", f.name, v))
	return nil
}

// flatState maps the GET answer to the flat attributes; hidden fields and secrets come from prior.
func flatState(ctx context.Context, a *client.Application, prior common.Values, diags *diag.Diagnostics) map[string]attr.Value {
	out := map[string]attr.Value{}
	settings, _ := a.Extra["settings"].(map[string]any)
	for _, f := range appFields {
		if f.hidden {
			out[f.name] = prior.Str(f.name)
			continue
		}
		v := a.Extra[f.name]
		if f.setting != "" {
			v = settings[f.setting]
		}
		out[f.name] = stateValue(ctx, f, v, diags)
	}
	for _, s := range appSecrets {
		out[s.name], out[s.name+"_wo"], out[s.name+"_wo_version"] = prior.Str(s.name), types.StringNull(), prior.Int64(s.name+"_wo_version")
	}
	return out
}

func stateValue(ctx context.Context, f appField, v any, diags *diag.Diagnostics) attr.Value {
	switch f.kind {
	case boolField:
		if b, ok := v.(bool); ok {
			return types.BoolValue(b)
		}
		return types.BoolNull()
	case int64Field:
		switch n := v.(type) {
		case float64:
			return types.Int64Value(int64(n))
		case string:
			if i, err := strconv.ParseInt(n, 10, 64); err == nil {
				return types.Int64Value(i)
			}
		}
		return types.Int64Null()
	case listField:
		s, _ := v.(string)
		if s == "" {
			return types.ListNull(types.StringType)
		}
		l, d := types.ListValueFrom(ctx, types.StringType, strings.Split(s, f.sep))
		diags.Append(d...)
		return l
	}
	switch s := v.(type) {
	case string:
		return common.EmptyIsNull(s)
	case nil:
		return types.StringNull()
	default:
		return types.StringValue(fmt.Sprint(s))
	}
}

// nullUnknownFlat sets unknown flat values to null, for the state that Create saves before the read-back.
func nullUnknownFlat(ctx context.Context, values map[string]attr.Value) {
	for name, v := range values {
		if v.IsUnknown() {
			values[name] = common.NullValue(ctx, v.Type(ctx))
		}
	}
}
