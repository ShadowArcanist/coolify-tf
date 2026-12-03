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
	_ datasource.DataSource              = &serverDomainsDataSource{}
	_ datasource.DataSourceWithConfigure = &serverDomainsDataSource{}
)

// NewServerDomainsDataSource returns the coolify_server_domains data source: the domains of the
// applications and service containers on a server, by IP address (GET /servers/{uuid}/domains).
func NewServerDomainsDataSource() datasource.DataSource {
	return &serverDomainsDataSource{}
}

type serverDomainsDataSource struct {
	client *client.Client
}

type serverDomainsDataSourceModel struct {
	ServerUUID types.String         `tfsdk:"server_uuid"`
	Addresses  []serverDomainsModel `tfsdk:"addresses"`
}

type serverDomainsModel struct {
	IP      types.String `tfsdk:"ip"`
	Domains types.List   `tfsdk:"domains"`
}

func (d *serverDomainsDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_domains"
}

func (d *serverDomainsDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The domains of the applications and service containers on a server, by the IP address that they must point to, " +
			"e.g. to create DNS records for them.",
		Attributes: map[string]schema.Attribute{
			"server_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the server.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"addresses": schema.ListNestedAttribute{
				MarkdownDescription: "One entry per IP address. For the server that Coolify runs on, the IP addresses are the public IPv4 and IPv6 " +
					"address in the instance settings (`host.docker.internal` when neither is set); for other servers the server's `ip`.",
				Computed: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"ip": schema.StringAttribute{MarkdownDescription: "IP address (or host name) of the server.", Computed: true},
						"domains": schema.ListAttribute{
							MarkdownDescription: "Host names of the domains, without scheme, port and path, e.g. `app.example.com`. A host can be listed more than once, e.g. for two URLs with different paths.",
							ElementType:         types.StringType,
							Computed:            true,
						},
					},
				},
			},
		},
	}
}

func (d *serverDomainsDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *serverDomainsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config serverDomainsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	addresses, err := d.client.ListServerDomains(ctx, config.ServerUUID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error listing the domains of the server", err.Error())
		return
	}
	config.Addresses = make([]serverDomainsModel, len(addresses))
	for i, a := range addresses {
		domains, diags := types.ListValueFrom(ctx, types.StringType, append([]string{}, a.Domains...))
		resp.Diagnostics.Append(diags...)
		config.Addresses[i] = serverDomainsModel{IP: types.StringValue(a.IP), Domains: domains}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
