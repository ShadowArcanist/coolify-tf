package project

import (
	"context"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

var (
	_ datasource.DataSource              = &resourcesDataSource{}
	_ datasource.DataSourceWithConfigure = &resourcesDataSource{}
)

// NewResourcesDataSource returns the coolify_resources data source: every application, service
// and database in the projects of the team (GET /resources).
func NewResourcesDataSource() datasource.DataSource {
	return &resourcesDataSource{}
}

type resourcesDataSource struct {
	client *client.Client
}

type resourcesDataSourceModel struct {
	Resources []common.ResourceModel `tfsdk:"resources"`
}

func (d *resourcesDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_resources"
}

func (d *resourcesDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Every application, service and database in the projects of the team, with its type and status. " +
			"`coolify_application`, `coolify_database` and `coolify_service` find one resource with all its fields.",
		Attributes: map[string]schema.Attribute{
			"resources": common.ResourcesAttribute("The resources: first the applications, then the services, then the databases."),
		},
	}
}

func (d *resourcesDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *resourcesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	resources, err := d.client.ListResources(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error listing resources", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, resourcesDataSourceModel{Resources: common.ResourceModels(resources)})...)
}
