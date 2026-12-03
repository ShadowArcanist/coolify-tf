package project

import (
	"context"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
)

var (
	_ datasource.DataSource                     = &projectDataSource{}
	_ datasource.DataSourceWithConfigure        = &projectDataSource{}
	_ datasource.DataSourceWithConfigValidators = &projectDataSource{}
)

// NewProjectDataSource returns the coolify_project data source.
func NewProjectDataSource() datasource.DataSource {
	return &projectDataSource{}
}

type projectDataSource struct {
	client *client.Client
}

func (d *projectDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (d *projectDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A project that exists in Coolify, found by `uuid` or by `name`.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the project. Set `uuid` or `name`.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the project. Set `uuid` or `name`. Names are not unique: when more projects have the name, use `uuid`.",
				Optional:            true,
				Computed:            true,
			},
			"description": schema.StringAttribute{MarkdownDescription: "Description of the project.", Computed: true},
		},
	}
}

func (d *projectDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("uuid"), path.MatchRoot("name")),
	}
}

func (d *projectDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *projectDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config projectResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var project *client.Project
	if config.Name.IsNull() {
		var err error
		if project, err = d.client.GetProject(ctx, config.UUID.ValueString()); err != nil {
			resp.Diagnostics.AddError("Error reading project", err.Error())
			return
		}
	} else {
		projects, err := d.client.ListProjects(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Error listing projects", err.Error())
			return
		}
		found, problem := common.FindByName(projects, func(p client.Project) string { return p.Name }, func(p client.Project) string { return p.UUID },
			config.Name.ValueString(), "project")
		if problem != "" {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Project not found", problem)
			return
		}
		project = &found // The list has the same fields as the GET.
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, projectToModel(project))...)
}
