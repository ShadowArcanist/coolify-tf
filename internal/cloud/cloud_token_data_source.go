package cloud

import (
	"context"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource                     = &cloudTokenDataSource{}
	_ datasource.DataSourceWithConfigure        = &cloudTokenDataSource{}
	_ datasource.DataSourceWithConfigValidators = &cloudTokenDataSource{}
)

// NewCloudTokenDataSource returns the coolify_cloud_token data source.
func NewCloudTokenDataSource() datasource.DataSource {
	return &cloudTokenDataSource{}
}

type cloudTokenDataSource struct {
	client *client.Client
}

type cloudTokenDataSourceModel struct {
	UUID          types.String `tfsdk:"uuid"`
	Name          types.String `tfsdk:"name"`
	CloudProvider types.String `tfsdk:"cloud_provider"`
}

func (d *cloudTokenDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloud_token"
}

func (d *cloudTokenDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A cloud token that exists in Coolify, found by `uuid` or by `name`. It never gives the token itself.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the cloud token. Set `uuid` or `name`.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the cloud token. Set `uuid` or `name`. Names are not unique: when more cloud tokens have the name, use `uuid`.",
				Optional:            true,
				Computed:            true,
			},
			"cloud_provider": schema.StringAttribute{MarkdownDescription: "The cloud of the token, e.g. `hetzner`.", Computed: true},
		},
	}
}

func (d *cloudTokenDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("uuid"), path.MatchRoot("name")),
	}
}

func (d *cloudTokenDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *cloudTokenDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config cloudTokenDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	uuid := config.UUID.ValueString()
	if !config.Name.IsNull() {
		tokens, err := d.client.ListCloudTokens(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Error listing cloud tokens", err.Error())
			return
		}
		found, problem := common.FindByName(tokens, func(k client.CloudToken) string { return k.Name }, func(k client.CloudToken) string { return k.UUID },
			config.Name.ValueString(), "cloud token")
		if problem != "" {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Cloud token not found", problem)
			return
		}
		uuid = found.UUID
	}

	token, err := d.client.GetCloudToken(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading cloud token", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, cloudTokenDataSourceModel{
		UUID:          types.StringValue(token.UUID),
		Name:          types.StringValue(token.Name),
		CloudProvider: types.StringValue(token.Provider),
	})...)
}
