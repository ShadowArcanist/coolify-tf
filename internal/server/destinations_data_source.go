package server

import (
	"context"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

var (
	_ datasource.DataSource              = &destinationsDataSource{}
	_ datasource.DataSourceWithConfigure = &destinationsDataSource{}
)

// NewDestinationsDataSource returns the coolify_destinations data source: every destination of the
// team (GET /destinations).
func NewDestinationsDataSource() datasource.DataSource {
	return &destinationsDataSource{}
}

type destinationsDataSource struct {
	client *client.Client
}

type destinationsDataSourceModel struct {
	Destinations []serverDestinationResourceModel `tfsdk:"destinations"`
}

func (d *destinationsDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_destinations"
}

func (d *destinationsDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Every destination (a Docker network on a server) of the team, on all servers. " +
			"`coolify_server_destination` finds one destination.",
		Attributes: map[string]schema.Attribute{
			"destinations": schema.ListNestedAttribute{
				MarkdownDescription: "The destinations: first the standalone Docker ones, then the Swarm ones.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"uuid":        schema.StringAttribute{MarkdownDescription: "UUID of the destination.", Computed: true},
						"name":        schema.StringAttribute{MarkdownDescription: "Name of the destination.", Computed: true},
						"network":     schema.StringAttribute{MarkdownDescription: "Docker network of the destination, unique on the server.", Computed: true},
						"type":        schema.StringAttribute{MarkdownDescription: "`standalone` or `swarm`.", Computed: true},
						"server_uuid": schema.StringAttribute{MarkdownDescription: "UUID of the server.", Computed: true},
					},
				},
			},
		},
	}
}

func (d *destinationsDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *destinationsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	destinations, err := d.client.ListDestinations(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error listing destinations", err.Error())
		return
	}
	model := destinationsDataSourceModel{Destinations: make([]serverDestinationResourceModel, len(destinations))}
	for i := range destinations {
		model.Destinations[i] = destinationToModel(&destinations[i])
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
}
