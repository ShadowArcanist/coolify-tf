package server

import (
	"context"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &serverResourcesDataSource{}
	_ datasource.DataSourceWithConfigure = &serverResourcesDataSource{}
)

// NewServerResourcesDataSource returns the coolify_server_resources data source: the applications,
// databases and services on a server (GET /servers/{uuid}/resources).
func NewServerResourcesDataSource() datasource.DataSource {
	return &serverResourcesDataSource{}
}

type serverResourcesDataSource struct {
	client *client.Client
}

type serverResourcesDataSourceModel struct {
	ServerUUID types.String           `tfsdk:"server_uuid"`
	Resources  []common.ResourceModel `tfsdk:"resources"`
}

func (d *serverResourcesDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_resources"
}

func (d *serverResourcesDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The applications, databases and services on a server, e.g. to check that a server is empty before it is deleted " +
			"(Coolify refuses to delete a server with resources).",
		Attributes: map[string]schema.Attribute{
			"server_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the server.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"resources": common.ResourcesAttribute("The resources: first the applications, then the databases, then the services."),
		},
	}
}

func (d *serverResourcesDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *serverResourcesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config serverResourcesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resources, err := d.client.ListServerResources(ctx, config.ServerUUID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error listing the resources of the server", err.Error())
		return
	}
	config.Resources = common.ResourceModels(resources)
	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
