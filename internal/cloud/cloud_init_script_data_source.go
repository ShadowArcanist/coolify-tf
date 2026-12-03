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
	_ datasource.DataSource                     = &cloudInitScriptDataSource{}
	_ datasource.DataSourceWithConfigure        = &cloudInitScriptDataSource{}
	_ datasource.DataSourceWithConfigValidators = &cloudInitScriptDataSource{}
)

// NewCloudInitScriptDataSource returns the coolify_cloud_init_script data source.
func NewCloudInitScriptDataSource() datasource.DataSource {
	return &cloudInitScriptDataSource{}
}

type cloudInitScriptDataSource struct {
	client *client.Client
}

type cloudInitScriptDataSourceModel struct {
	UUID types.String `tfsdk:"uuid"`
	Name types.String `tfsdk:"name"`
}

func (d *cloudInitScriptDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloud_init_script"
}

func (d *cloudInitScriptDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A cloud-init script that exists in Coolify, found by `uuid` or by `name`. It does not give the script itself.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the cloud-init script. Set `uuid` or `name`.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the cloud-init script. Set `uuid` or `name`. Names are not unique: when more scripts have the name, use `uuid`.",
				Optional:            true,
				Computed:            true,
			},
		},
	}
}

func (d *cloudInitScriptDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("uuid"), path.MatchRoot("name")),
	}
}

func (d *cloudInitScriptDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *cloudInitScriptDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config cloudInitScriptDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	uuid := config.UUID.ValueString()
	if !config.Name.IsNull() {
		scripts, err := d.client.ListCloudInitScripts(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Error listing cloud-init scripts", err.Error())
			return
		}
		found, problem := common.FindByName(scripts, func(s client.CloudInitScript) string { return s.Name }, func(s client.CloudInitScript) string { return s.UUID },
			config.Name.ValueString(), "cloud-init script")
		if problem != "" {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Cloud-init script not found", problem)
			return
		}
		uuid = found.UUID
	}

	script, err := d.client.GetCloudInitScript(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading cloud-init script", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, cloudInitScriptDataSourceModel{
		UUID: types.StringValue(script.UUID),
		Name: types.StringValue(script.Name),
	})...)
}
