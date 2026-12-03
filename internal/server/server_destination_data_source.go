package server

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
	_ datasource.DataSource                     = &serverDestinationDataSource{}
	_ datasource.DataSourceWithConfigure        = &serverDestinationDataSource{}
	_ datasource.DataSourceWithConfigValidators = &serverDestinationDataSource{}
)

// NewServerDestinationDataSource returns the coolify_server_destination data source.
func NewServerDestinationDataSource() datasource.DataSource {
	return &serverDestinationDataSource{}
}

type serverDestinationDataSource struct {
	client *client.Client
}

func (d *serverDestinationDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_destination"
}

func (d *serverDestinationDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A destination (a Docker network on a server) that exists in Coolify, found by `uuid` or by `server_uuid` and `network`. " +
			"Every validated server has a destination with the network `coolify`.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the destination. Set `uuid`, or `server_uuid` and `network`.",
				Optional:            true,
				Computed:            true,
			},
			"server_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the server. Set it with `network`, or set `uuid`.",
				Optional:            true,
				Computed:            true,
			},
			"network": schema.StringAttribute{
				MarkdownDescription: "Docker network of the destination, unique on the server, e.g. `coolify`. Set it with `server_uuid`, or set `uuid`.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{MarkdownDescription: "Name of the destination.", Computed: true},
			"type": schema.StringAttribute{MarkdownDescription: "`standalone` or `swarm`.", Computed: true},
		},
	}
}

func (d *serverDestinationDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("uuid"), path.MatchRoot("server_uuid")),
		datasourcevalidator.RequiredTogether(path.MatchRoot("server_uuid"), path.MatchRoot("network")),
	}
}

func (d *serverDestinationDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *serverDestinationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config serverDestinationResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !config.UUID.IsNull() {
		destination, err := d.client.GetDestination(ctx, config.UUID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Error reading destination", err.Error())
			return
		}
		resp.Diagnostics.Append(resp.State.Set(ctx, destinationToModel(destination))...)
		return
	}

	destinations, err := d.client.ListServerDestinations(ctx, config.ServerUUID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error listing the destinations of the server", err.Error())
		return
	}
	for _, destination := range destinations {
		if destination.Network == config.Network.ValueString() {
			resp.Diagnostics.Append(resp.State.Set(ctx, destinationToModel(&destination))...)
			return
		}
	}
	resp.Diagnostics.AddAttributeError(path.Root("network"), "Destination not found",
		fmt.Sprintf("The server %s has no destination with the network %q.", config.ServerUUID.ValueString(), config.Network.ValueString()))
}
