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
	_ datasource.DataSource              = &teamMembersDataSource{}
	_ datasource.DataSourceWithConfigure = &teamMembersDataSource{}
)

// NewTeamMembersDataSource returns the coolify_team_members data source: the users of the API
// token's team (GET /team/members).
func NewTeamMembersDataSource() datasource.DataSource {
	return &teamMembersDataSource{}
}

type teamMembersDataSource struct {
	client *client.Client
}

type teamMembersDataSourceModel struct {
	Members []teamMemberModel `tfsdk:"members"`
}

type teamMemberModel struct {
	ID    types.Int64  `tfsdk:"id"`
	Name  types.String `tfsdk:"name"`
	Email types.String `tfsdk:"email"`
}

func (d *teamMembersDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team_members"
}

func (d *teamMembersDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The users of the API token's team. The API does not give their role in the team. " +
			"The email addresses are personal data: they are in the Terraform state like every other attribute.",
		Attributes: map[string]schema.Attribute{
			"members": schema.ListNestedAttribute{
				MarkdownDescription: "The users of the team.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":    schema.Int64Attribute{MarkdownDescription: "ID of the user.", Computed: true},
						"name":  schema.StringAttribute{MarkdownDescription: "Name of the user.", Computed: true},
						"email": schema.StringAttribute{MarkdownDescription: "Email address of the user (lower case, as Coolify stores it).", Computed: true},
					},
				},
			},
		},
	}
}

func (d *teamMembersDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *teamMembersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	members, err := d.client.ListTokenTeamMembers(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error listing the team members", err.Error())
		return
	}
	model := teamMembersDataSourceModel{Members: make([]teamMemberModel, len(members))}
	for i, m := range members {
		model.Members[i] = teamMemberModel{ID: types.Int64Value(m.ID), Name: types.StringValue(m.Name), Email: types.StringValue(m.Email)}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
}
