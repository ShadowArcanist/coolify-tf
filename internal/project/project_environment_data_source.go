package project

import (
	"context"
	"fmt"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
)

var (
	_ datasource.DataSource                     = &projectEnvironmentDataSource{}
	_ datasource.DataSourceWithConfigure        = &projectEnvironmentDataSource{}
	_ datasource.DataSourceWithConfigValidators = &projectEnvironmentDataSource{}
)

// NewProjectEnvironmentDataSource returns the coolify_project_environment data source.
func NewProjectEnvironmentDataSource() datasource.DataSource {
	return &projectEnvironmentDataSource{}
}

type projectEnvironmentDataSource struct {
	client *client.Client
}

func (d *projectEnvironmentDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project_environment"
}

func (d *projectEnvironmentDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An environment of a project in Coolify, found by `name` (unique in the project, e.g. `production`) or by `uuid`.",
		Attributes: map[string]schema.Attribute{
			"project_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the project.",
				Required:            true,
			},
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the environment. Set `uuid` or `name`.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the environment. Set `uuid` or `name`.",
				Optional:            true,
				Computed:            true,
			},
			"description": schema.StringAttribute{MarkdownDescription: "Description of the environment.", Computed: true},
		},
	}
}

func (d *projectEnvironmentDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("uuid"), path.MatchRoot("name")),
	}
}

func (d *projectEnvironmentDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *projectEnvironmentDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config projectEnvironmentResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The route takes a name or a uuid and tries the name first.
	field, value := "uuid", config.UUID.ValueString()
	if !config.Name.IsNull() {
		field, value = "name", config.Name.ValueString()
	}
	projectUUID := config.ProjectUUID.ValueString()
	environment, err := d.client.GetEnvironment(ctx, projectUUID, value)
	if err == nil && (field == "name" && environment.Name != value || field == "uuid" && environment.UUID != value) {
		// The value matched the other field (a name that is another environment's uuid, or the reverse).
		err = fmt.Errorf("the project %s has no environment with the %s %q", projectUUID, field, value)
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading environment", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, environmentToModel(environment, projectUUID))...)
}
