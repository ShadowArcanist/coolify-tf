package application

import (
	"context"
	"encoding/base64"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

var (
	_ resource.Resource                     = &applicationResource{}
	_ resource.ResourceWithConfigure        = &applicationResource{}
	_ resource.ResourceWithImportState      = &applicationResource{}
	_ resource.ResourceWithConfigValidators = &applicationResource{}
	_ resource.ResourceWithValidateConfig   = &applicationResource{}
	_ resource.ResourceWithModifyPlan       = &applicationResource{}
)

// NewApplicationResource returns the coolify_application resource.
func NewApplicationResource() resource.Resource {
	return &applicationResource{}
}

type applicationResource struct {
	client *client.Client
}

type applicationResourceModel struct {
	UUID            types.String `tfsdk:"uuid"`
	ProjectUUID     types.String `tfsdk:"project_uuid"`
	EnvironmentUUID types.String `tfsdk:"environment_uuid"`
	ServerUUID      types.String `tfsdk:"server_uuid"`
	DestinationUUID types.String `tfsdk:"destination_uuid"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	Domains         types.List   `tfsdk:"domains"`
	NoindexDomains  types.Set    `tfsdk:"noindex_domains"`
	Autogenerate    types.Bool   `tfsdk:"autogenerate_domain"`
	PortsExposes    types.String `tfsdk:"ports_exposes"`
	DockerImage     types.Object `tfsdk:"docker_image"`
	GitPublic       types.Object `tfsdk:"git_public"`
	Dockerfile      types.Object `tfsdk:"dockerfile"`
	DeployKey       types.Object `tfsdk:"deploy_key"`
	GithubApp       types.Object `tfsdk:"github_app"`
	GiteaApp        types.Object `tfsdk:"gitea_app"`
	HealthCheck     types.Object `tfsdk:"health_check"`
	Limits          types.Object `tfsdk:"limits"`
	Tags            types.Set    `tfsdk:"tags"`

	DockerComposeDomains types.Map  `tfsdk:"docker_compose_domains"`
	ForceDomainOverride  types.Bool `tfsdk:"force_domain_override"`

	DeleteConfigurations    types.Bool `tfsdk:"delete_configurations"`
	DeleteVolumes           types.Bool `tfsdk:"delete_volumes"`
	DockerCleanup           types.Bool `tfsdk:"docker_cleanup"`
	DeleteConnectedNetworks types.Bool `tfsdk:"delete_connected_networks"`
	DeleteBackups           types.Bool `tfsdk:"delete_backups"`
}

type dockerImageModel struct {
	Image types.String `tfsdk:"image"`
	Tag   types.String `tfsdk:"tag"`
}

type gitPublicModel struct {
	Repository types.String `tfsdk:"repository"`
	Branch     types.String `tfsdk:"branch"`
	BuildPack  types.String `tfsdk:"build_pack"`
}

type dockerfileModel struct {
	Content types.String `tfsdk:"content"`
}

type deployKeyModel struct {
	Repository     types.String `tfsdk:"repository"`
	Branch         types.String `tfsdk:"branch"`
	BuildPack      types.String `tfsdk:"build_pack"`
	PrivateKeyUUID types.String `tfsdk:"private_key_uuid"`
}

// gitAppModel is the github_app and the gitea_app block; AppUUID is github_app_uuid or gitea_app_uuid.
type gitAppModel struct {
	AppUUID    types.String
	Repository types.String
	Branch     types.String
	BuildPack  types.String
}

type healthCheckModel struct {
	Enabled      types.Bool   `tfsdk:"enabled"`
	Path         types.String `tfsdk:"path"`
	Port         types.String `tfsdk:"port"`
	Host         types.String `tfsdk:"host"`
	Method       types.String `tfsdk:"method"`
	ReturnCode   types.Int64  `tfsdk:"return_code"`
	Scheme       types.String `tfsdk:"scheme"`
	Interval     types.Int64  `tfsdk:"interval"`
	Timeout      types.Int64  `tfsdk:"timeout"`
	Retries      types.Int64  `tfsdk:"retries"`
	StartPeriod  types.Int64  `tfsdk:"start_period"`
	Type         types.String `tfsdk:"type"`
	Command      types.String `tfsdk:"command"`
	ResponseText types.String `tfsdk:"response_text"`
}

var (
	dockerImageAttrTypes = map[string]attr.Type{"image": types.StringType, "tag": types.StringType}
	gitPublicAttrTypes   = map[string]attr.Type{"repository": types.StringType, "branch": types.StringType, "build_pack": types.StringType}
	dockerfileAttrTypes  = map[string]attr.Type{"content": types.StringType}
	deployKeyAttrTypes   = map[string]attr.Type{
		"repository": types.StringType, "branch": types.StringType, "build_pack": types.StringType, "private_key_uuid": types.StringType,
	}
	// applicationSources are the source blocks; a configuration sets exactly one.
	applicationSources   = []string{"docker_image", "git_public", "dockerfile", "deploy_key", "github_app", "gitea_app"}
	buildPacks           = []string{"nixpacks", "railpack", "static", "dockerfile", "dockercompose"}
	healthCheckAttrTypes = map[string]attr.Type{
		"enabled": types.BoolType, "path": types.StringType, "port": types.StringType, "host": types.StringType,
		"method": types.StringType, "return_code": types.Int64Type, "scheme": types.StringType, "interval": types.Int64Type,
		"timeout": types.Int64Type, "retries": types.Int64Type, "start_period": types.Int64Type,
		"type": types.StringType, "command": types.StringType, "response_text": types.StringType,
	}
)

var (
	portsExposesPattern = regexp.MustCompile(`^\d+(,\d+)*$`)
	httpsGitURLPattern  = regexp.MustCompile(`^https?://\S+$`)
	// repositoryPathPattern is the form in which Coolify stores the repository of a GitHub or Gitea
	// app (gitRepositorySlug, giteaRepositoryPath).
	repositoryPathPattern = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)
	// sharedDataApplications() rules of health_check_command and health_check_response_text.
	healthCheckCommandPattern = regexp.MustCompile(`^[a-zA-Z0-9 \-_./:=@,+]+$`)
	noControlCharacters       = regexp.MustCompile(`^[^\x00-\x1F\x7F]*$`)
)

func (r *applicationResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_application"
}

// sourceChanges replaces the application when this source block replaces another one in the
// state. A change inside the block is an update. After an import the state can have no source
// block (Coolify's answer does not show which git source an application has): the configured
// block is then not a change of source.
func sourceChanges() planmodifier.Object {
	return objectplanmodifier.RequiresReplaceIf(
		func(ctx context.Context, req planmodifier.ObjectRequest, resp *objectplanmodifier.RequiresReplaceIfFuncResponse) {
			if req.State.Raw.IsNull() || req.PlanValue.IsNull() || !req.StateValue.IsNull() {
				return
			}
			for _, name := range applicationSources {
				var other types.Object
				resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(name), &other)...)
				if !other.IsNull() {
					resp.RequiresReplace = true
				}
			}
		},
		"Changing the source (another block) will destroy and recreate the resource.",
		"Changing the source (another block) will destroy and recreate the resource.",
	)
}

func (r *applicationResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An application in Coolify. Set exactly one source: a Docker image (`docker_image`), a public git repository (`git_public`), " +
			"a Dockerfile (`dockerfile`), a private git repository with a deploy key (`deploy_key`), or a repository of a GitHub app (`github_app`) or a Gitea app (`gitea_app`); " +
			"changing to another source creates a new application. " +
			"Creating or changing it does not deploy it: deploy in the Coolify UI or with the API. " +
			"Deleting it removes its containers and configuration from the server in the background; the volumes only with `delete_volumes = true`. " +
			"A new `environment_uuid` moves it in place.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the application, set by Coolify.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": common.ComputedString("Name of the application. Coolify requires 3 to 255 characters: letters, numbers, spaces and `- _ . / @ & ( ) # , : +`. "+
				"Default: a name that Coolify makes from the image or the repository.", common.NameRules()...),
			"description": schema.StringAttribute{
				MarkdownDescription: "Description of the application, up to 255 characters: letters, numbers, spaces and `- _ . , ! ? ( ) ' \" + = * / @ &`. " +
					"Omit it for no description (`\"\"` is not allowed).",
				Optional:   true,
				Validators: common.DescriptionRules(),
			},
			"domains": schema.ListAttribute{
				MarkdownDescription: "URLs that the proxy routes to the application, e.g. `https://app.example.com`, in lower case as Coolify stores them. " +
					"A port (`https://app.example.com:3000`) routes the URL to that container port instead of the first of `ports_exposes`; " +
					"Coolify gives the `www.` counterpart of a URL the same port unless it has its own. " +
					"Default: a generated URL on the server's wildcard or sslip.io domain (see `autogenerate_domain`).",
				ElementType:   types.StringType,
				Optional:      true,
				Computed:      true,
				Validators:    []validator.List{listvalidator.SizeAtLeast(1), domainsValidator{}},
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown(), noDomainsWithoutAutogenerate{}},
			},
			"noindex_domains": schema.SetAttribute{
				MarkdownDescription: "Domains of `domains` (without the port) that the proxy serves with `X-Robots-Tag: noindex, nofollow`, " +
					"so search engines leave them out. Removing it clears them.",
				ElementType: types.StringType,
				Optional:    true,
				Validators: []validator.Set{setvalidator.SizeAtLeast(1), setvalidator.ValueStringsAre(stringvalidator.RegexMatches(common.DomainPattern,
					"must be a lower-case http or https URL without a port, as in domains"))},
			},
			"autogenerate_domain": schema.BoolAttribute{
				MarkdownDescription: "Whether Coolify generates a domain when `domains` is not set (default `true`). " +
					"With `false` and no `domains`, the application has no domain, and removing `domains` later removes all domains.",
				Optional: true,
			},
			"ports_exposes": schema.StringAttribute{
				MarkdownDescription: "Container ports that the application listens on, comma separated, e.g. `3000` or `80,443`. A static site (`is_static`) uses `80`.",
				Optional:            true, Computed: true,
				Validators:    []validator.String{stringvalidator.RegexMatches(portsExposesPattern, "must be port numbers separated by commas")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), staticPort{}},
			},
			"docker_image": schema.SingleNestedAttribute{
				MarkdownDescription: "Run a Docker image.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"image": schema.StringAttribute{
						MarkdownDescription: "Image name without the tag, e.g. `nginx` or `ghcr.io/owner/app`.",
						Required:            true,
						Validators:          []validator.String{common.Trimmed(), stringvalidator.LengthBetween(1, 255)},
					},
					"tag": common.ComputedString("Image tag. Default: `latest`.", common.Trimmed()),
				},
				PlanModifiers: []planmodifier.Object{sourceChanges()},
			},
			"git_public": schema.SingleNestedAttribute{
				MarkdownDescription: "Build a public git repository.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"repository": schema.StringAttribute{
						MarkdownDescription: "HTTPS URL of the repository, e.g. `https://github.com/owner/repo`. " +
							"On create, Coolify stores a github.com URL as `owner/repo`; the provider treats both forms as the same.",
						Required:   true,
						Validators: []validator.String{common.Trimmed(), stringvalidator.RegexMatches(httpsGitURLPattern, "must be an https URL")},
					},
					"branch": schema.StringAttribute{
						MarkdownDescription: "Branch to build.",
						Required:            true,
						Validators:          []validator.String{common.Trimmed()},
					},
					"build_pack": schema.StringAttribute{
						MarkdownDescription: "How Coolify builds it: `nixpacks`, `railpack`, `static`, `dockerfile` or `dockercompose` " +
							"(`dockercompose` does not use `domains`).",
						Required:   true,
						Validators: []validator.String{stringvalidator.OneOf(buildPacks...)},
					},
				},
				PlanModifiers: []planmodifier.Object{sourceChanges()},
			},
			"dockerfile": schema.SingleNestedAttribute{
				MarkdownDescription: "Build a Dockerfile that is not in a repository. Coolify reads the health check from its `HEALTHCHECK` " +
					"and, on create, the port from its `EXPOSE`; a configured `ports_exposes` is set after the create.",
				Optional: true,
				Attributes: map[string]schema.Attribute{
					"content": schema.StringAttribute{
						MarkdownDescription: "The Dockerfile. Coolify returns it only to tokens with `read:sensitive`, " +
							"so a change made outside Terraform does not show in the plan.",
						Required:   true,
						Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
					},
				},
				PlanModifiers: []planmodifier.Object{sourceChanges()},
			},
			"deploy_key": schema.SingleNestedAttribute{
				MarkdownDescription: "Build a private git repository that Coolify clones with a deploy key (a `coolify_private_key` whose public key the git host accepts).",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"repository": schema.StringAttribute{
						MarkdownDescription: "SSH URL of the repository, e.g. `git@github.com:owner/repo.git`.",
						Required:            true,
						Validators:          []validator.String{common.Trimmed()},
					},
					"branch": schema.StringAttribute{
						MarkdownDescription: "Branch to build.",
						Required:            true,
						Validators:          []validator.String{common.Trimmed()},
					},
					"build_pack": schema.StringAttribute{
						MarkdownDescription: "How Coolify builds it: `nixpacks`, `railpack`, `static`, `dockerfile` or `dockercompose`.",
						Required:            true,
						Validators:          []validator.String{stringvalidator.OneOf(buildPacks...)},
					},
					"private_key_uuid": schema.StringAttribute{
						MarkdownDescription: "UUID of the `coolify_private_key`. Coolify cannot change it later, so changing it creates a new application.",
						Required:            true,
						PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
					},
				},
				PlanModifiers: []planmodifier.Object{sourceChanges()},
			},
			"github_app": gitAppAttribute("github_app_uuid", "Build a repository that a GitHub app (`coolify_github_app`) can read. "+
				"Creating it needs a connected GitHub app: Coolify asks GitHub for a token and checks the repository.", "GitHub"),
			"gitea_app": gitAppAttribute("gitea_app_uuid", "Build a repository that a Gitea app (data source `coolify_gitea_app`) can read. "+
				"Coolify checks the repository with the Gitea API when it creates the application and when the app or the repository changes.", "Gitea"),
			"health_check": schema.SingleNestedAttribute{
				MarkdownDescription: "Health check of the container: an HTTP request (`type = \"http\"`) or a command (`type = \"cmd\"`). " +
					"Values that are not set keep Coolify's values.",
				Optional: true,
				Computed: true,
				Attributes: map[string]schema.Attribute{
					"enabled": schema.BoolAttribute{
						MarkdownDescription: "Whether Coolify checks the health.", Optional: true, Computed: true,
						PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
					},
					"path":         common.ComputedString("Path, e.g. `/health`."),
					"port":         common.ComputedString("Port; default: the first of `ports_exposes`."),
					"host":         common.ComputedString("Host header, e.g. `localhost`."),
					"method":       common.ComputedString("HTTP method, e.g. `GET`."),
					"return_code":  common.ComputedInt64("Expected HTTP status, e.g. `200`."),
					"scheme":       common.ComputedString("`http` or `https`."),
					"interval":     common.ComputedInt64("Seconds between checks."),
					"timeout":      common.ComputedInt64("Seconds before a check fails."),
					"retries":      common.ComputedInt64("Failed checks before the container is unhealthy."),
					"start_period": common.ComputedInt64("Seconds after the start in which failures do not count."),
					"type":         common.ComputedString("`http` (default) or `cmd`.", stringvalidator.OneOf("http", "cmd")),
					"command": schema.StringAttribute{
						MarkdownDescription: "Command of a `cmd` health check, e.g. `pg_isready`. Coolify returns it only to tokens with `read:sensitive`, " +
							"so a change made outside Terraform does not show in the plan.",
						Optional: true,
						Validators: []validator.String{stringvalidator.UTF8LengthBetween(1, 1000), common.Trimmed(), stringvalidator.RegexMatches(healthCheckCommandPattern,
							"must contain only letters, numbers, spaces and - _ . / : = @ , +")},
					},
					"response_text": schema.StringAttribute{
						MarkdownDescription: "Text that the HTTP answer must contain. Coolify returns it only to tokens with `read:sensitive`, " +
							"so a change made outside Terraform does not show in the plan.",
						Optional:   true,
						Validators: []validator.String{stringvalidator.UTF8LengthBetween(1, 255), common.Trimmed(), stringvalidator.RegexMatches(noControlCharacters, "must not contain control characters")},
					},
				},
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
			},
			"limits":                 common.LimitsAttribute(),
			"docker_compose_domains": composeDomainsAttribute(),
			"force_domain_override": schema.BoolAttribute{
				MarkdownDescription: "Whether Coolify accepts `domains` and `docker_compose_domains` that another application or service " +
					"already uses (else it answers 409 \"Domain conflicts detected\"). Two resources with one domain make the routing unpredictable. " +
					"Only affects the requests of create and update; Coolify does not store it. Default `false`.",
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
			},
		},
	}
	for name, attribute := range flatAttributes() {
		resp.Schema.Attributes[name] = attribute
	}
	resp.Schema.Attributes["tags"] = common.TagsAttribute("application")
	for name, attribute := range common.PlacementAttributes("application") {
		resp.Schema.Attributes[name] = attribute
	}
	// Coolify moves an application to another environment (of any project) and keeps its uuid.
	resp.Schema.Attributes["project_uuid"] = schema.StringAttribute{
		MarkdownDescription: "UUID of the project. Changing it (with an `environment_uuid` of that project) moves the application.", Required: true,
	}
	resp.Schema.Attributes["environment_uuid"] = schema.StringAttribute{
		MarkdownDescription: "UUID of the environment in the project. Changing it moves the application there; it keeps its uuid.", Required: true,
	}
	for name, a := range deleteOptions {
		resp.Schema.Attributes[name] = schema.BoolAttribute{
			MarkdownDescription: a.description + fmt.Sprintf(" Only affects destroy (and replace); default `%t`.", a.value),
			Optional:            true, Computed: true, Default: booldefault.StaticBool(a.value),
		}
	}
}

// gitAppAttribute is the github_app or the gitea_app block; uuidAttr names the app.
func gitAppAttribute(uuidAttr, description, host string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: description,
		Optional:            true,
		Attributes: map[string]schema.Attribute{
			uuidAttr: schema.StringAttribute{
				MarkdownDescription: "UUID of the " + host + " app. Another app updates the application in place.",
				Required:            true,
			},
			"repository": schema.StringAttribute{
				MarkdownDescription: "Repository as `owner/name`, the form Coolify stores.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.RegexMatches(repositoryPathPattern, "must be owner/name, the form in which Coolify stores it")},
			},
			"branch": schema.StringAttribute{
				MarkdownDescription: "Branch to build.",
				Required:            true,
				Validators:          []validator.String{common.Trimmed()},
			},
			"build_pack": schema.StringAttribute{
				MarkdownDescription: "How Coolify builds it: `nixpacks`, `railpack`, `static`, `dockerfile` or `dockercompose`.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.OneOf(buildPacks...)},
			},
		},
		PlanModifiers: []planmodifier.Object{sourceChanges()},
	}
}

// gitAppAttrTypes are the attribute types of the github_app or the gitea_app block.
func gitAppAttrTypes(uuidAttr string) map[string]attr.Type {
	return map[string]attr.Type{uuidAttr: types.StringType, "repository": types.StringType, "branch": types.StringType, "build_pack": types.StringType}
}

// gitAppFrom reads a configured github_app or gitea_app block; it reports false for a null or unknown block.
func gitAppFrom(v types.Object, uuidAttr string) (gitAppModel, bool) {
	if v.IsNull() || v.IsUnknown() {
		return gitAppModel{}, false
	}
	a := common.Values(v.Attributes())
	return gitAppModel{AppUUID: a.Str(uuidAttr), Repository: a.Str("repository"), Branch: a.Str("branch"), BuildPack: a.Str("build_pack")}, true
}

// gitAppState maps the answer to the github_app or gitea_app block. The app is in the answer only
// as a numeric source_id, so its uuid comes from prior.
func gitAppState(a *client.Application, prior types.Object, uuidAttr string, diags *diag.Diagnostics) types.Object {
	prev, _ := gitAppFrom(prior, uuidAttr)
	v, d := types.ObjectValue(gitAppAttrTypes(uuidAttr), map[string]attr.Value{
		uuidAttr: prev.AppUUID, "repository": types.StringValue(a.GitRepository),
		"branch": types.StringValue(a.GitBranch), "build_pack": types.StringValue(a.BuildPack),
	})
	diags.Append(d...)
	return v
}

func (r *applicationResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("docker_image"), path.MatchRoot("git_public"), path.MatchRoot("dockerfile"),
			path.MatchRoot("deploy_key"), path.MatchRoot("github_app"), path.MatchRoot("gitea_app")),
	}
}

// ValidateConfig refuses combinations that Coolify refuses or silently changes.
// deleteOptions are the query options of DELETE with the provider's defaults. Unlike Coolify, the
// provider keeps the volumes by default: they hold the data of the application.
var deleteOptions = map[string]struct {
	value       bool
	description string
}{
	"delete_configurations":     {true, "Whether destroy deletes the configuration files of the application on the server."},
	"delete_volumes":            {false, "Whether destroy deletes the Docker volumes of the application, with their data."},
	"docker_cleanup":            {true, "Whether destroy runs a Docker cleanup when the disk of the server is at its cleanup threshold."},
	"delete_connected_networks": {true, "Whether destroy deletes the Docker networks of the application."},
	"delete_backups": {false, "Whether destroy deletes the volume backups of the application, on the server and on S3. " +
		"`true` needs Coolify v4.7; before, a destroy always deletes them."},
}

// deleteOptionsState keeps the options of prior, with the defaults when prior has none (after an import).
func deleteOptionsState(m *applicationResourceModel, prior applicationResourceModel) {
	for name, v := range map[string]struct {
		to   *types.Bool
		from types.Bool
	}{
		"delete_configurations": {&m.DeleteConfigurations, prior.DeleteConfigurations}, "delete_volumes": {&m.DeleteVolumes, prior.DeleteVolumes},
		"docker_cleanup": {&m.DockerCleanup, prior.DockerCleanup}, "delete_connected_networks": {&m.DeleteConnectedNetworks, prior.DeleteConnectedNetworks},
		"delete_backups": {&m.DeleteBackups, prior.DeleteBackups},
	} {
		*v.to = v.from
		if v.from.IsNull() || v.from.IsUnknown() {
			*v.to = types.BoolValue(deleteOptions[name].value)
		}
	}
}

func (r *applicationResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	c := common.ValuesFrom(ctx, req.Config.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	set := func(name string) bool { v, ok := c[name]; return ok && !v.IsNull() }
	isFalse := func(name string) bool { v := c.Bool(name); return !v.IsUnknown() && !v.IsNull() && !v.ValueBool() }
	if ports := c.Str("ports_exposes"); c.Bool("is_static").ValueBool() && !ports.IsNull() && !ports.IsUnknown() && ports.ValueString() != "80" {
		resp.Diagnostics.AddAttributeError(path.Root("ports_exposes"), "Invalid port of a static site",
			"Coolify sets the port of a static site (is_static = true) to 80: remove ports_exposes or set it to \"80\".")
	}
	if set("custom_labels") && !isFalse("is_container_label_readonly_enabled") {
		resp.Diagnostics.AddAttributeError(path.Root("custom_labels"), "Labels are read-only",
			"Coolify replaces custom_labels with its own labels unless is_container_label_readonly_enabled = false: set it.")
	}
	if set("custom_internal_name") && isFalse("is_consistent_container_name_enabled") {
		resp.Diagnostics.AddAttributeError(path.Root("custom_internal_name"), "Consistent container names are off",
			"Coolify uses custom_internal_name only with is_consistent_container_name_enabled = true.")
	}
	if noindex, ok := c["noindex_domains"].(types.Set); ok && !noindex.IsNull() {
		domains, _ := c["domains"].(types.List)
		if domains.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("noindex_domains"), "noindex_domains needs domains",
				"Coolify keeps only noindex domains that are in domains: set domains.")
		} else if !domains.IsUnknown() && !noindex.IsUnknown() {
			var portless []string
			for _, d := range listStrings(ctx, domains, &resp.Diagnostics) {
				p, _ := splitPort(d)
				portless = append(portless, p)
			}
			for _, e := range noindex.Elements() {
				if s, ok := e.(types.String); ok && !s.IsUnknown() && !slices.Contains(portless, s.ValueString()) {
					resp.Diagnostics.AddAttributeError(path.Root("noindex_domains"), "Not a domain of the application",
						fmt.Sprintf("%s is not in domains (without the port): Coolify would drop it.", s.ValueString()))
				}
			}
		}
	}
	githubCom := false
	gitPublic, _ := c["git_public"].(types.Object)
	if git, ok := gitPublicFrom(ctx, gitPublic, &resp.Diagnostics); ok && !git.Repository.IsUnknown() {
		u, err := url.Parse(git.Repository.ValueString())
		githubCom = err == nil && strings.EqualFold(u.Host, "github.com")
	}
	for _, name := range []string{"git_https_username", "git_https_password", "git_https_password_wo"} {
		if set(name) && (!set("git_public") || githubCom) {
			resp.Diagnostics.AddAttributeError(path.Root(name), "HTTPS credentials need git_public",
				"Coolify accepts HTTPS credentials only for a public git source (git_public) on a host that is not github.com.")
		}
	}
	if set("git_https_username") && !set("git_https_password") && !set("git_https_password_wo") {
		resp.Diagnostics.AddAttributeError(path.Root("git_https_username"), "git_https_username needs a password",
			"Coolify refuses git_https_username without git_https_password: set git_https_password or git_https_password_wo.")
	}
	validateComposeConfig(c, &resp.Diagnostics)
}

// portMappingsV45 is the only ports_mappings form that Coolify before v4.6 accepts
// (bootstrap/helpers/api.php at v4.5.3).
var portMappingsV45 = regexp.MustCompile(`^(\d+:\d+)(,\d+:\d+)*$`)

// versionedAttributes need a newer Coolify than client.MinimumVersion (docs-src/internal/coolify-versions.md).
var versionedAttributes = []common.VersionedAttribute{
	{Name: "gitea_app", Minimum: "4.7.0"},
	{Name: "git_https_username", Minimum: "4.6.0"},
	{Name: "git_https_password", Minimum: "4.6.0"},
	{Name: "git_https_password_wo", Minimum: "4.6.0"},
	{Name: "is_auto_cancel_queued_deployments_enabled", Minimum: "4.7.0"},
	{Name: "is_auto_cancel_building_deployments_enabled", Minimum: "4.7.0"},
	{Name: "include_network_hosts_in_build", Minimum: "4.7.0"},
	{Name: "is_image_scan_enabled", Minimum: "4.7.0"},
	{Name: "ports_mappings", Minimum: "4.6.0", Needs: func(v attr.Value) bool {
		s, ok := v.(types.String)
		return ok && !portMappingsV45.MatchString(s.ValueString())
	}},
	common.DeleteBackupsVersion,
}

func (r *applicationResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	common.RequireAttributeVersions(ctx, r.client, "coolify_application", req.Config, versionedAttributes, &resp.Diagnostics)
}

func (r *applicationResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return // The provider is not configured yet (e.g. during validation).
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. Please report this issue.", req.ProviderData))
		return
	}
	r.client = c
}

func (r *applicationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan, planFlat := splitModel(ctx, req.Plan.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	fields := applicationFields(ctx, plan, &resp.Diagnostics)
	maps.Copy(fields.Extra, flatRequest(ctx, req.Config, planFlat, nil, &resp.Diagnostics))
	addHealthCheckHidden(fields.Extra, plan.HealthCheck, types.ObjectNull(healthCheckAttrTypes))
	if v, ok := noindexRequest(ctx, plan.NoindexDomains, nil, true, &resp.Diagnostics); ok {
		fields.Extra["noindex_domains"] = v
	}
	if !plan.Autogenerate.IsNull() && !plan.Autogenerate.IsUnknown() {
		fields.Extra["autogenerate_domain"] = plan.Autogenerate.ValueBool()
	}
	if !plan.DockerComposeDomains.IsNull() && !plan.DockerComposeDomains.IsUnknown() {
		fields.Extra["docker_compose_domains"] = composeDomainsRequest(plan.DockerComposeDomains, true)
	}
	if plan.ForceDomainOverride.ValueBool() {
		fields.Extra["force_domain_override"] = true
	}
	if resp.Diagnostics.HasError() {
		return
	}
	placement := common.PlacementFrom(ctx, plan.ProjectUUID, plan.EnvironmentUUID, plan.ServerUUID, plan.DestinationUUID, plan.Tags, &resp.Diagnostics)

	var uuid string
	var err error
	if image, ok := dockerImageFrom(ctx, plan.DockerImage, &resp.Diagnostics); ok {
		uuid, err = r.client.CreateDockerImageApplication(ctx, client.CreateDockerImageApplicationRequest{
			Placement: placement, ApplicationFields: fields,
			DockerRegistryImageName: image.Image.ValueString(), DockerRegistryImageTag: common.KnownStringPointer(image.Tag),
		})
	} else if git, ok := gitPublicFrom(ctx, plan.GitPublic, &resp.Diagnostics); ok {
		uuid, err = r.client.CreatePublicApplication(ctx, client.CreatePublicApplicationRequest{
			Placement: placement, ApplicationFields: fields,
			GitRepository: git.Repository.ValueString(), GitBranch: git.Branch.ValueString(), BuildPack: git.BuildPack.ValueString(),
		})
	} else if dockerfile, ok := objectFrom[dockerfileModel](ctx, plan.Dockerfile, &resp.Diagnostics); ok {
		uuid, err = r.client.CreateDockerfileApplication(ctx, client.CreateDockerfileApplicationRequest{
			Placement: placement, ApplicationFields: fields,
			Dockerfile: base64.StdEncoding.EncodeToString([]byte(dockerfile.Content.ValueString())),
		})
	} else if key, ok := objectFrom[deployKeyModel](ctx, plan.DeployKey, &resp.Diagnostics); ok {
		uuid, err = r.client.CreateDeployKeyApplication(ctx, client.CreateDeployKeyApplicationRequest{
			Placement: placement, ApplicationFields: fields,
			GitRepository: key.Repository.ValueString(), GitBranch: key.Branch.ValueString(), BuildPack: key.BuildPack.ValueString(),
			PrivateKeyUUID: key.PrivateKeyUUID.ValueString(),
		})
	} else if app, ok := gitAppFrom(plan.GithubApp, "github_app_uuid"); ok {
		uuid, err = r.client.CreateGithubAppApplication(ctx, client.CreateGithubAppApplicationRequest{
			Placement: placement, ApplicationFields: fields, GithubAppUUID: app.AppUUID.ValueString(),
			GitRepository: app.Repository.ValueString(), GitBranch: app.Branch.ValueString(), BuildPack: app.BuildPack.ValueString(),
		})
	} else if app, ok := gitAppFrom(plan.GiteaApp, "gitea_app_uuid"); ok {
		uuid, err = r.client.CreateGiteaAppApplication(ctx, client.CreateGiteaAppApplicationRequest{
			Placement: placement, ApplicationFields: fields, GiteaAppUUID: app.AppUUID.ValueString(),
			GitRepository: app.Repository.ValueString(), GitBranch: app.Branch.ValueString(), BuildPack: app.BuildPack.ValueString(),
		})
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error creating application", err.Error())
		return
	}
	if uuid == "" {
		resp.Diagnostics.AddError("Error creating application", "Coolify answered without the uuid of the new application.")
		return
	}

	// The application exists now. Save it before the read-back: if that fails, Terraform keeps it
	// (tainted, replaced on the next apply) instead of losing track of it. A state holds no unknown
	// values, so the values that only the read-back knows are null until then.
	saved := plan
	saved.UUID = types.StringValue(uuid)
	nullUnknown(&saved)
	savedFlat := flatOnly(planFlat)
	nullUnknownFlat(ctx, savedFlat)
	resp.Diagnostics.Append(resp.State.Set(ctx, joinModel(ctx, saved, savedFlat, &resp.Diagnostics))...)
	if resp.Diagnostics.HasError() {
		return
	}

	app, err := r.client.GetApplication(ctx, uuid)
	if err == nil && fields.PortsExposes != nil && *fields.PortsExposes != app.PortsExposes {
		// Create from a Dockerfile takes the port from EXPOSE: set the configured one now.
		if err = r.client.UpdateApplication(ctx, uuid, client.UpdateApplicationRequest{
			ApplicationFields: client.ApplicationFields{PortsExposes: fields.PortsExposes},
		}); err == nil {
			app, err = r.client.GetApplication(ctx, uuid)
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading application after create", err.Error())
		return
	}
	model := applicationToModel(ctx, app, plan, &resp.Diagnostics)
	missingComposeServices(plan.DockerComposeDomains, model.DockerComposeDomains, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, joinModel(ctx, model, flatState(ctx, app, planFlat, &resp.Diagnostics), &resp.Diagnostics))...)
}

func (r *applicationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state, stateFlat := splitModel(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	app, err := r.client.GetApplication(ctx, state.UUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading application", err.Error())
		return
	}
	state.Tags = common.ReadTags(ctx, r.client, common.ResourcePath("application", app.UUID), &resp.Diagnostics)
	model := joinModel(ctx, applicationToModel(ctx, app, state, &resp.Diagnostics), flatState(ctx, app, stateFlat, &resp.Diagnostics), &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
	}
}

func (r *applicationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan, planFlat := splitModel(ctx, req.Plan.Get, &resp.Diagnostics)
	state, stateFlat := splitModel(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	update := client.UpdateApplicationRequest{ApplicationFields: applicationFields(ctx, plan, &resp.Diagnostics)}
	maps.Copy(update.Extra, flatRequest(ctx, req.Config, planFlat, stateFlat, &resp.Diagnostics))
	addHealthCheckHidden(update.Extra, plan.HealthCheck, state.HealthCheck)
	if v, ok := noindexRequest(ctx, plan.NoindexDomains, state.NoindexDomains, false, &resp.Diagnostics); ok {
		update.Extra["noindex_domains"] = v
	}
	if plan.Domains.IsNull() && !state.Domains.IsNull() {
		none := "" // Coolify turns "" into null: no domains (autogenerate_domain = false).
		update.Domains = &none
	}
	if pack, _ := buildPackOf(planFlat); pack == "dockercompose" {
		// Coolify refuses domains for Docker Compose; its own parser may still set some (SERVICE_FQDN_*).
		update.Domains = nil
	}
	// Sent only when changed: Coolify refuses it until it has loaded the compose file.
	if !plan.DockerComposeDomains.IsNull() && !plan.DockerComposeDomains.IsUnknown() && !plan.DockerComposeDomains.Equal(state.DockerComposeDomains) {
		update.Extra["docker_compose_domains"] = composeDomainsRequest(plan.DockerComposeDomains, false)
	}
	if plan.ForceDomainOverride.ValueBool() {
		update.Extra["force_domain_override"] = true
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if update.Description == nil && !state.Description.IsNull() {
		empty := "" // Coolify turns "" into null: this clears the description.
		update.Description = &empty
	}
	if image, ok := dockerImageFrom(ctx, plan.DockerImage, &resp.Diagnostics); ok {
		update.DockerRegistryImageName = image.Image.ValueStringPointer()
		update.DockerRegistryImageTag = common.KnownStringPointer(image.Tag)
	} else if git, ok := gitPublicFrom(ctx, plan.GitPublic, &resp.Diagnostics); ok {
		update.GitRepository = git.Repository.ValueStringPointer()
		update.GitBranch = git.Branch.ValueStringPointer()
		update.BuildPack = git.BuildPack.ValueStringPointer()
	} else if dockerfile, ok := objectFrom[dockerfileModel](ctx, plan.Dockerfile, &resp.Diagnostics); ok {
		// Coolify does not return the Dockerfile, so it is sent only when it changed.
		if prev, _ := objectFrom[dockerfileModel](ctx, state.Dockerfile, &resp.Diagnostics); !prev.Content.Equal(dockerfile.Content) {
			encoded := base64.StdEncoding.EncodeToString([]byte(dockerfile.Content.ValueString()))
			update.Dockerfile = &encoded
		}
	} else if key, ok := objectFrom[deployKeyModel](ctx, plan.DeployKey, &resp.Diagnostics); ok {
		update.GitRepository = key.Repository.ValueStringPointer()
		update.GitBranch = key.Branch.ValueStringPointer()
		update.BuildPack = key.BuildPack.ValueStringPointer()
	} else if app, ok := gitAppFrom(plan.GithubApp, "github_app_uuid"); ok {
		update.GitRepository, update.GitBranch, update.BuildPack = app.Repository.ValueStringPointer(), app.Branch.ValueStringPointer(), app.BuildPack.ValueStringPointer()
		if prev, _ := gitAppFrom(state.GithubApp, "github_app_uuid"); !prev.AppUUID.Equal(app.AppUUID) {
			update.GithubAppUUID = app.AppUUID.ValueStringPointer()
		}
	} else if app, ok := gitAppFrom(plan.GiteaApp, "gitea_app_uuid"); ok {
		update.GitBranch, update.BuildPack = app.Branch.ValueStringPointer(), app.BuildPack.ValueStringPointer()
		// Coolify checks a Gitea repository with the Gitea API only together with the app, so
		// both go only when one of them changed.
		if prev, _ := gitAppFrom(state.GiteaApp, "gitea_app_uuid"); !prev.AppUUID.Equal(app.AppUUID) || !prev.Repository.Equal(app.Repository) {
			update.GiteaAppUUID, update.GitRepository = app.AppUUID.ValueStringPointer(), app.Repository.ValueStringPointer()
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	uuid := state.UUID.ValueString()
	if !plan.ProjectUUID.Equal(state.ProjectUUID) || !plan.EnvironmentUUID.Equal(state.EnvironmentUUID) {
		// The move takes any environment of the team: check first that it is in the project.
		if _, err := r.client.GetEnvironment(ctx, plan.ProjectUUID.ValueString(), plan.EnvironmentUUID.ValueString()); err != nil {
			if client.IsNotFound(err) {
				resp.Diagnostics.AddAttributeError(path.Root("environment_uuid"), "Environment not in the project",
					fmt.Sprintf("Coolify has no environment %s in the project %s.", plan.EnvironmentUUID.ValueString(), plan.ProjectUUID.ValueString()))
			} else {
				resp.Diagnostics.AddError("Error reading the new environment", err.Error())
			}
			return
		}
		if err := r.client.MoveApplication(ctx, uuid, client.MoveApplicationRequest{EnvironmentUUID: plan.EnvironmentUUID.ValueString()}); err != nil {
			resp.Diagnostics.AddError("Error moving application", err.Error())
			return
		}
	}
	if update.Domains != nil && portRemoved(ctx, plan.Domains, state.Domains, &resp.Diagnostics) {
		// Coolify keeps the port of a domain that comes again without one: clear the domains first.
		none := ""
		if err := r.client.UpdateApplication(ctx, uuid, client.UpdateApplicationRequest{ApplicationFields: client.ApplicationFields{Domains: &none}}); err != nil {
			resp.Diagnostics.AddError("Error updating application", "Clearing the domains to remove a port: "+err.Error())
			return
		}
	}
	if update.Extra["docker_compose_domains"] != nil && composePortRemoved(plan.DockerComposeDomains, state.DockerComposeDomains) {
		// As for domains: clear the compose domains first, or Coolify would keep the ports.
		if err := r.updateApplication(ctx, uuid, client.UpdateApplicationRequest{ApplicationFields: client.ApplicationFields{
			Extra: map[string]any{"docker_compose_domains": composeDomainsCleared(plan.DockerComposeDomains)},
		}}); err != nil {
			resp.Diagnostics.AddError("Error updating application", "Clearing the compose domains to remove a port: "+err.Error())
			return
		}
	}
	if err := r.updateApplication(ctx, uuid, update); err != nil {
		resp.Diagnostics.AddError("Error updating application", err.Error())
		return
	}
	if !plan.Tags.Equal(state.Tags) {
		if common.SyncTags(ctx, r.client, common.ResourcePath("application", uuid), plan.Tags, &resp.Diagnostics); resp.Diagnostics.HasError() {
			return
		}
	}
	app, err := r.client.GetApplication(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading application after update", err.Error())
		return
	}
	model := applicationToModel(ctx, app, plan, &resp.Diagnostics)
	missingComposeServices(plan.DockerComposeDomains, model.DockerComposeDomains, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, joinModel(ctx, model, flatState(ctx, app, planFlat, &resp.Diagnostics), &resp.Diagnostics))...)
}

func (r *applicationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	state, _ := splitModel(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	var opts applicationResourceModel
	deleteOptionsState(&opts, state)
	err := r.client.DeleteApplicationWithOptions(ctx, state.UUID.ValueString(), client.DeleteApplicationOptions{
		DeleteConfigurations: opts.DeleteConfigurations.ValueBool(), DeleteVolumes: opts.DeleteVolumes.ValueBool(),
		DockerCleanup: opts.DockerCleanup.ValueBool(), DeleteConnectedNetworks: opts.DeleteConnectedNetworks.ValueBool(),
		DeleteBackups: opts.DeleteBackups.ValueBool(),
	})
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting application", err.Error())
	}
}

// ImportState takes "<project_uuid>/<environment_uuid>/<server_uuid>/<application_uuid>": Coolify
// returns the placement only as numeric ids.
func (r *applicationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	common.ImportPlacement(ctx, req, resp, "application")
}

// applicationFields returns the fields of the plan that every variant and the update share.
// Unknown and null values are not sent: Coolify keeps its value.
func applicationFields(ctx context.Context, plan applicationResourceModel, diags *diag.Diagnostics) client.ApplicationFields {
	fields := client.ApplicationFields{
		Name:         common.KnownStringPointer(plan.Name),
		Description:  common.KnownStringPointer(plan.Description),
		PortsExposes: common.KnownStringPointer(plan.PortsExposes),
		Extra:        map[string]any{},
	}
	if !plan.Domains.IsNull() && !plan.Domains.IsUnknown() {
		var domains []string
		diags.Append(plan.Domains.ElementsAs(ctx, &domains, false)...)
		joined := strings.Join(domains, ",")
		fields.Domains = &joined
	}
	if !plan.HealthCheck.IsNull() && !plan.HealthCheck.IsUnknown() {
		var h healthCheckModel
		diags.Append(plan.HealthCheck.As(ctx, &h, basetypes.ObjectAsOptions{UnhandledUnknownAsEmpty: true})...)
		fields.HealthCheckEnabled = common.KnownBoolPointer(h.Enabled)
		fields.HealthCheckPath, fields.HealthCheckPort, fields.HealthCheckHost = common.KnownStringPointer(h.Path), common.KnownStringPointer(h.Port), common.KnownStringPointer(h.Host)
		fields.HealthCheckMethod, fields.HealthCheckScheme = common.KnownStringPointer(h.Method), common.KnownStringPointer(h.Scheme)
		fields.HealthCheckReturnCode, fields.HealthCheckInterval = common.KnownInt64Pointer(h.ReturnCode), common.KnownInt64Pointer(h.Interval)
		fields.HealthCheckTimeout, fields.HealthCheckRetries = common.KnownInt64Pointer(h.Timeout), common.KnownInt64Pointer(h.Retries)
		fields.HealthCheckStartPeriod = common.KnownInt64Pointer(h.StartPeriod)
		if t := common.KnownStringPointer(h.Type); t != nil {
			fields.Extra["health_check_type"] = *t
		}
	}
	fields.LimitsFields = common.LimitsRequest(ctx, plan.Limits, diags)
	return fields
}

// objectFrom reads a configured object; it reports false for a null or unknown object.
func objectFrom[T any](ctx context.Context, v types.Object, diags *diag.Diagnostics) (T, bool) {
	var m T
	if v.IsNull() || v.IsUnknown() {
		return m, false
	}
	diags.Append(v.As(ctx, &m, basetypes.ObjectAsOptions{UnhandledUnknownAsEmpty: true})...)
	return m, true
}

func dockerImageFrom(ctx context.Context, v types.Object, diags *diag.Diagnostics) (dockerImageModel, bool) {
	var m dockerImageModel
	if v.IsNull() || v.IsUnknown() {
		return m, false
	}
	diags.Append(v.As(ctx, &m, basetypes.ObjectAsOptions{UnhandledUnknownAsEmpty: true})...)
	return m, true
}

func gitPublicFrom(ctx context.Context, v types.Object, diags *diag.Diagnostics) (gitPublicModel, bool) {
	var m gitPublicModel
	if v.IsNull() || v.IsUnknown() {
		return m, false
	}
	diags.Append(v.As(ctx, &m, basetypes.ObjectAsOptions{UnhandledUnknownAsEmpty: true})...)
	return m, true
}

// nullUnknown sets the values that only the read-back knows to null, for the state that Create
// saves before the read-back.
func nullUnknown(m *applicationResourceModel) {
	for _, v := range []*types.String{&m.Name, &m.PortsExposes} {
		if v.IsUnknown() {
			*v = types.StringNull()
		}
	}
	if m.Domains.IsUnknown() {
		m.Domains = types.ListNull(types.StringType)
	}
	if m.DockerComposeDomains.IsUnknown() {
		m.DockerComposeDomains = types.MapNull(composeDomainType)
	}
	if !common.FullyKnown(m.HealthCheck) {
		m.HealthCheck = types.ObjectNull(healthCheckAttrTypes)
	}
	if !common.FullyKnown(m.Limits) {
		m.Limits = types.ObjectNull(common.LimitsAttrTypes)
	}
	if !common.FullyKnown(m.DockerImage) {
		m.DockerImage = types.ObjectNull(dockerImageAttrTypes)
	}
}

// normalizedGitRepository returns the repository as Coolify stores it: a github.com URL becomes
// "owner/repo" (ApplicationsController::create_application).
func normalizedGitRepository(repository string) string {
	repository = strings.TrimSpace(repository)
	u, err := url.Parse(repository)
	if err != nil || !strings.EqualFold(u.Host, "github.com") {
		return repository
	}
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segments) < 2 {
		return repository
	}
	return segments[0] + "/" + segments[1]
}

// applicationToModel maps the API answer to the Terraform model. The placement is not in the
// answer (only numeric ids), so it comes from prior (the plan or the state). The repository keeps
// the configured form when Coolify stored the same repository in its own form.
func applicationToModel(ctx context.Context, a *client.Application, prior applicationResourceModel, diags *diag.Diagnostics) applicationResourceModel {
	m := applicationResourceModel{
		UUID:            types.StringValue(a.UUID),
		ProjectUUID:     prior.ProjectUUID,
		EnvironmentUUID: prior.EnvironmentUUID,
		ServerUUID:      prior.ServerUUID,
		DestinationUUID: prior.DestinationUUID,
		Tags:            prior.Tags,
		Name:            types.StringValue(a.Name),
		Description:     types.StringNull(),
		PortsExposes:    types.StringValue(a.PortsExposes),
		DockerImage:     types.ObjectNull(dockerImageAttrTypes),
		GitPublic:       types.ObjectNull(gitPublicAttrTypes),
		Dockerfile:      types.ObjectNull(dockerfileAttrTypes),
		DeployKey:       types.ObjectNull(deployKeyAttrTypes),
		GithubApp:       types.ObjectNull(gitAppAttrTypes("github_app_uuid")),
		GiteaApp:        types.ObjectNull(gitAppAttrTypes("gitea_app_uuid")),
	}
	if a.Description != nil && *a.Description != "" {
		m.Description = types.StringValue(*a.Description)
	}

	deleteOptionsState(&m, prior)
	m.Domains = domainsState(ctx, a.FQDN, prior.Domains, diags)
	m.NoindexDomains, m.Autogenerate = noindexState(ctx, a.Extra["noindex_domains"], diags), prior.Autogenerate
	m.DockerComposeDomains = composeDomainsState(ctx, a.Extra["docker_compose_domains"], prior.DockerComposeDomains, diags)
	m.ForceDomainOverride = prior.ForceDomainOverride
	if m.ForceDomainOverride.IsNull() || m.ForceDomainOverride.IsUnknown() {
		m.ForceDomainOverride = types.BoolValue(false) // after an import
	}
	var d diag.Diagnostics

	// Coolify's answer does not tell the git sources apart (the private key id and the Dockerfile
	// are hidden), so the source comes from prior; after an import only a Docker image is known.
	var d2 diag.Diagnostics
	switch {
	case a.BuildPack == "dockerimage":
		image := dockerImageModel{Image: types.StringValue(derefString(a.DockerRegistryImageName)), Tag: types.StringValue(derefString(a.DockerRegistryImageTag))}
		m.DockerImage, d2 = types.ObjectValueFrom(ctx, dockerImageAttrTypes, image)
	case !prior.Dockerfile.IsNull():
		m.Dockerfile = prior.Dockerfile // not in the answer
	case !prior.DeployKey.IsNull():
		prev, _ := objectFrom[deployKeyModel](ctx, prior.DeployKey, diags)
		key := deployKeyModel{Repository: types.StringValue(a.GitRepository), Branch: types.StringValue(a.GitBranch),
			BuildPack: types.StringValue(a.BuildPack), PrivateKeyUUID: prev.PrivateKeyUUID}
		m.DeployKey, d2 = types.ObjectValueFrom(ctx, deployKeyAttrTypes, key)
	case !prior.GithubApp.IsNull():
		m.GithubApp = gitAppState(a, prior.GithubApp, "github_app_uuid", diags)
	case !prior.GiteaApp.IsNull():
		m.GiteaApp = gitAppState(a, prior.GiteaApp, "gitea_app_uuid", diags)
	case !prior.GitPublic.IsNull():
		repository := a.GitRepository
		if prev, ok := gitPublicFrom(ctx, prior.GitPublic, diags); ok && normalizedGitRepository(prev.Repository.ValueString()) == repository {
			repository = prev.Repository.ValueString()
		}
		git := gitPublicModel{Repository: types.StringValue(repository), Branch: types.StringValue(a.GitBranch), BuildPack: types.StringValue(a.BuildPack)}
		m.GitPublic, d2 = types.ObjectValueFrom(ctx, gitPublicAttrTypes, git)
	}
	diags.Append(d2...)

	// The command and the response text are hidden without read:sensitive: they come from prior.
	priorHealthCheck := healthCheckModel{Command: types.StringNull(), ResponseText: types.StringNull()}
	if !prior.HealthCheck.IsNull() && !prior.HealthCheck.IsUnknown() {
		h := common.Values(prior.HealthCheck.Attributes())
		priorHealthCheck.Command, priorHealthCheck.ResponseText = h.Str("command"), h.Str("response_text")
	}
	m.HealthCheck, d = types.ObjectValueFrom(ctx, healthCheckAttrTypes, healthCheckModel{
		Enabled: types.BoolValue(a.HealthCheckEnabled), Path: types.StringValue(a.HealthCheckPath),
		Port: types.StringPointerValue(a.HealthCheckPort), Host: types.StringPointerValue(a.HealthCheckHost),
		Method: types.StringValue(a.HealthCheckMethod), ReturnCode: types.Int64Value(a.HealthCheckReturnCode),
		Scheme: types.StringValue(a.HealthCheckScheme), Interval: types.Int64Value(a.HealthCheckInterval),
		Timeout: types.Int64Value(a.HealthCheckTimeout), Retries: types.Int64Value(a.HealthCheckRetries),
		StartPeriod: types.Int64Value(a.HealthCheckStartPeriod), Type: types.StringValue(a.HealthCheckType),
		Command: priorHealthCheck.Command, ResponseText: priorHealthCheck.ResponseText,
	})
	diags.Append(d...)
	m.Limits = common.LimitsState(ctx, a.Limits, diags)
	return m
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// appAttrTypes are the attribute types of the whole schema.
var appAttrTypes = sync.OnceValue(func() map[string]attr.Type {
	resp := &resource.SchemaResponse{}
	(&applicationResource{}).Schema(context.Background(), resource.SchemaRequest{}, resp)
	t, ok := resp.Schema.Type().(attr.TypeWithAttributeTypes)
	if !ok {
		panic(fmt.Sprintf("the schema type %T has no attribute types", resp.Schema.Type()))
	}
	return t.AttributeTypes()
})

// typedAttrTypes are the attribute types of applicationResourceModel: the schema without the flat attributes.
var typedAttrTypes = sync.OnceValue(func() map[string]attr.Type {
	out := map[string]attr.Type{}
	for name, t := range appAttrTypes() {
		if !isFlat(name) {
			out[name] = t
		}
	}
	return out
})

// splitModel reads a plan or state (get is its Get method): the typed attributes as
// applicationResourceModel, and all attributes by name (for the flat ones).
func splitModel(ctx context.Context, get func(context.Context, any) diag.Diagnostics, diags *diag.Diagnostics) (applicationResourceModel, common.Values) {
	var m applicationResourceModel
	all := common.ValuesFrom(ctx, get, diags)
	if diags.HasError() {
		return m, all
	}
	typed := map[string]attr.Value{}
	for name := range typedAttrTypes() {
		typed[name] = all[name]
	}
	obj, d := types.ObjectValue(typedAttrTypes(), typed)
	diags.Append(d...)
	if !diags.HasError() {
		diags.Append(obj.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	}
	return m, all
}

// joinModel is the whole state: the typed attributes and the flat ones.
func joinModel(ctx context.Context, m applicationResourceModel, flat map[string]attr.Value, diags *diag.Diagnostics) types.Object {
	typed, d := types.ObjectValueFrom(ctx, typedAttrTypes(), m)
	diags.Append(d...)
	all := maps.Clone(typed.Attributes())
	maps.Copy(all, flat)
	obj, d := types.ObjectValue(appAttrTypes(), all)
	diags.Append(d...)
	return obj
}

// flatOnly returns the flat attributes of all.
func flatOnly(all common.Values) map[string]attr.Value {
	out := map[string]attr.Value{}
	for name, v := range all {
		if isFlat(name) {
			out[name] = v
		}
	}
	return out
}

// addHealthCheckHidden adds the health check command and response text to the request: like the
// hidden flat fields, on create when set, on update when changed (null clears).
func addHealthCheckHidden(out map[string]any, plan, state types.Object) {
	if plan.IsNull() || plan.IsUnknown() {
		return
	}
	p := common.Values(plan.Attributes())
	s := common.Values(nil)
	if !state.IsNull() && !state.IsUnknown() {
		s = state.Attributes()
	}
	for attrName, field := range map[string]string{"command": "health_check_command", "response_text": "health_check_response_text"} {
		v := p.Str(attrName)
		if v.IsUnknown() || v.Equal(s.Str(attrName)) {
			continue
		}
		out[field] = v.ValueStringPointer()
	}
}

// staticPort plans ports_exposes = "80" for a static site when the port is not configured:
// Coolify sets it when is_static is turned on (ApplicationSetting::isStatic).
type staticPort struct{}

func (staticPort) Description(context.Context) string {
	return "Coolify sets the port of a static site to 80."
}

func (m staticPort) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (staticPort) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	var static types.Bool
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("is_static"), &static)...)
	if static.ValueBool() {
		resp.PlanValue = types.StringValue("80")
	}
}

var _ resource.ResourceWithMoveState = &applicationResource{}

// MoveState takes the application from the community providers (`moved {}` blocks,
// docs-src/internal/migration.md). coolify-terraform has one type per source; the source block comes from
// the configuration, like after an import.
func (r *applicationResource) MoveState(ctx context.Context) []resource.StateMover {
	placement := map[string]string{"uuid": "uuid", "project_uuid": "project_uuid", "environment_uuid": "environment_uuid", "server_uuid": "server_uuid"}
	destination := map[string]string{"destination_uuid": "destination_uuid"}
	var sources []common.MoveSource
	for _, typ := range []string{"coolify_application", "coolify_application_docker_image", "coolify_application_dockerfile",
		"coolify_application_private_git", "coolify_application_github_app", "coolify_application_gitea_app"} {
		sources = append(sources, common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: typ, Copy: placement, Optional: destination})
	}
	return common.MoveFrom(sources...)
}
