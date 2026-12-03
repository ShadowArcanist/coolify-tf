package team

import (
	"context"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &teamDataSource{}
	_ datasource.DataSourceWithConfigure = &teamDataSource{}
)

// NewTeamDataSource returns the coolify_team data source: the team of the API token (GET /team).
// GET /teams/{id} answers only the token's team too, so there is no lookup by id.
func NewTeamDataSource() datasource.DataSource {
	return &teamDataSource{}
}

type teamDataSource struct {
	client *client.Client
}

type teamDataSourceModel struct {
	ID                           types.Int64  `tfsdk:"id"`
	Name                         types.String `tfsdk:"name"`
	Description                  types.String `tfsdk:"description"`
	PersonalTeam                 types.Bool   `tfsdk:"personal_team"`
	IsBuildServerFallbackEnabled types.Bool   `tfsdk:"is_build_server_fallback_enabled"`
	ScanImagesOnNewServers       types.Bool   `tfsdk:"scan_images_on_new_servers"`
}

func (d *teamDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team"
}

func (d *teamDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The team of the API token. A token belongs to one team, and the API shows no other team. " +
			"The `coolify_team` resource changes the team's settings.",
		Attributes: map[string]schema.Attribute{
			"id":            schema.Int64Attribute{MarkdownDescription: "ID of the team (`0` is the root team of the instance).", Computed: true},
			"name":          schema.StringAttribute{MarkdownDescription: "Name of the team.", Computed: true},
			"description":   schema.StringAttribute{MarkdownDescription: "Description of the team, null when it has none.", Computed: true},
			"personal_team": schema.BoolAttribute{MarkdownDescription: "Whether it is the personal team of a user.", Computed: true},
			"is_build_server_fallback_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether deployments can fall back to the deployment server when no usable dedicated build server is available.",
				Computed:            true,
			},
			"scan_images_on_new_servers": schema.BoolAttribute{
				MarkdownDescription: "Whether the forms that add a server in the Coolify UI start with image scanning on (servers that " +
					"the API adds keep it off). Null before Coolify v4.7, which does not have the setting.",
				Computed: true,
			},
		},
	}
}

func (d *teamDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *teamDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	team, err := d.client.GetTokenTeam(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the team", err.Error())
		return
	}
	description := types.StringNull()
	if team.Description != nil {
		description = common.EmptyIsNull(*team.Description)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, teamDataSourceModel{
		ID:                           types.Int64Value(team.ID),
		Name:                         types.StringValue(team.Name),
		Description:                  description,
		PersonalTeam:                 types.BoolValue(team.PersonalTeam),
		IsBuildServerFallbackEnabled: types.BoolValue(team.IsBuildServerFallbackEnabled),
		ScanImagesOnNewServers:       types.BoolPointerValue(team.ScanImagesOnNewServers),
	})...)
}
