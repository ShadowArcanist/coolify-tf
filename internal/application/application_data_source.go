package application

import (
	"context"
	"maps"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource                     = &applicationDataSource{}
	_ datasource.DataSourceWithConfigure        = &applicationDataSource{}
	_ datasource.DataSourceWithConfigValidators = &applicationDataSource{}
)

// NewApplicationDataSource returns the coolify_application data source.
func NewApplicationDataSource() datasource.DataSource {
	return &applicationDataSource{}
}

type applicationDataSource struct {
	client *client.Client
}

type applicationDataSourceModel struct {
	UUID          types.String `tfsdk:"uuid"`
	Name          types.String `tfsdk:"name"`
	Description   types.String `tfsdk:"description"`
	Domains       types.List   `tfsdk:"domains"`
	PortsExposes  types.String `tfsdk:"ports_exposes"`
	BuildPack     types.String `tfsdk:"build_pack"`
	GitRepository types.String `tfsdk:"git_repository"`
	GitBranch     types.String `tfsdk:"git_branch"`
	DockerImage   types.Object `tfsdk:"docker_image"`
	HealthCheck   types.Object `tfsdk:"health_check"`
	Limits        types.Object `tfsdk:"limits"`
	Status        types.String `tfsdk:"status"`
}

func (d *applicationDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_application"
}

func (d *applicationDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computed := func(description string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: description, Computed: true}
	}
	number := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{MarkdownDescription: description, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "An application that exists in Coolify, found by `uuid` or by `name`. " +
			"Commands, the Dockerfile and secrets are not available: Coolify returns them only to tokens with `read:sensitive`.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the application. Set `uuid` or `name`.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the application. Set `uuid` or `name`. Names are not unique: when more applications have the name, use `uuid`.",
				Optional:            true,
				Computed:            true,
			},
			"description": computed("Description of the application."),
			"domains": schema.ListAttribute{
				MarkdownDescription: "URLs that the proxy routes to the application.",
				ElementType:         types.StringType,
				Computed:            true,
			},
			"ports_exposes": computed("Container ports that the application listens on, comma separated."),
			"build_pack":    computed("How Coolify builds the application: `nixpacks`, `railpack`, `static`, `dockerfile`, `dockercompose`, or `dockerimage` for a Docker image."),
			"git_repository": computed("Git repository, e.g. `owner/repo` for github.com or a URL. Null for a Docker image. " +
				"For an application made from a Dockerfile, Coolify shows `coollabsio/coolify` here."),
			"git_branch": computed("Git branch. Null for a Docker image."),
			"docker_image": schema.SingleNestedAttribute{
				MarkdownDescription: "The Docker image that the application runs (`build_pack = \"dockerimage\"`); null for the other build packs.",
				Computed:            true,
				Attributes: map[string]schema.Attribute{
					"image": computed("Image name without the tag."),
					"tag":   computed("Image tag."),
				},
			},
			"health_check": schema.SingleNestedAttribute{
				MarkdownDescription: "HTTP health check of the container.",
				Computed:            true,
				Attributes: map[string]schema.Attribute{
					"enabled":      schema.BoolAttribute{MarkdownDescription: "Whether Coolify checks the health.", Computed: true},
					"path":         computed("Path, e.g. `/health`."),
					"port":         computed("Port; null means the first of `ports_exposes`."),
					"host":         computed("Host header."),
					"method":       computed("HTTP method."),
					"return_code":  number("Expected HTTP status."),
					"scheme":       computed("`http` or `https`."),
					"interval":     number("Seconds between checks."),
					"timeout":      number("Seconds before a check fails."),
					"retries":      number("Failed checks before the container is unhealthy."),
					"start_period": number("Seconds after the start in which failures do not count."),
					"type":         computed("`http` or `cmd` (a command, which Coolify returns only to tokens with `read:sensitive`)."),
				},
			},
			"limits": common.LimitsDataSourceAttribute(),
			"status": computed("Status of the containers as Coolify saw it last, `<state>:<health>`, e.g. `running:healthy` or `exited:unhealthy`."),
		},
	}
}

func (d *applicationDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("uuid"), path.MatchRoot("name")),
	}
}

func (d *applicationDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *applicationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config applicationDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var app *client.Application
	if config.Name.IsNull() {
		var err error
		if app, err = d.client.GetApplication(ctx, config.UUID.ValueString()); err != nil {
			resp.Diagnostics.AddError("Error reading application", err.Error())
			return
		}
	} else {
		apps, err := d.client.ListApplications(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Error listing applications", err.Error())
			return
		}
		found, problem := common.FindByName(apps, func(a client.Application) string { return a.Name }, func(a client.Application) string { return a.UUID },
			config.Name.ValueString(), "application")
		if problem != "" {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Application not found", problem)
			return
		}
		app = &found // The list has the same fields as the GET.
	}

	// The resource's mapping, without a prior state: only a Docker image source is known.
	m := applicationToModel(ctx, app, applicationResourceModel{}, &resp.Diagnostics)
	state := applicationDataSourceModel{
		UUID: m.UUID, Name: m.Name, Description: m.Description, Domains: m.Domains, PortsExposes: m.PortsExposes,
		BuildPack: common.EmptyIsNull(app.BuildPack), GitRepository: types.StringNull(), GitBranch: types.StringNull(),
		DockerImage: m.DockerImage, Limits: m.Limits, Status: common.EmptyIsNull(app.Status),
	}
	// The data source leaves out the hidden command and response text of the resource's health check.
	healthCheck, healthCheckTypes := maps.Clone(m.HealthCheck.Attributes()), maps.Clone(healthCheckAttrTypes)
	for _, hidden := range []string{"command", "response_text"} {
		delete(healthCheck, hidden)
		delete(healthCheckTypes, hidden)
	}
	var diags diag.Diagnostics
	state.HealthCheck, diags = types.ObjectValue(healthCheckTypes, healthCheck)
	resp.Diagnostics.Append(diags...)
	if app.BuildPack != "dockerimage" { // Coolify stores coollabsio/coolify and main for Docker images.
		state.GitRepository, state.GitBranch = common.EmptyIsNull(app.GitRepository), common.EmptyIsNull(app.GitBranch)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
