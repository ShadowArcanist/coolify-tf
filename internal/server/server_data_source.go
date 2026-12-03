package server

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
	_ datasource.DataSource                     = &serverDataSource{}
	_ datasource.DataSourceWithConfigure        = &serverDataSource{}
	_ datasource.DataSourceWithConfigValidators = &serverDataSource{}
)

// NewServerDataSource returns the coolify_server data source.
func NewServerDataSource() datasource.DataSource {
	return &serverDataSource{}
}

type serverDataSource struct {
	client *client.Client
}

type serverDataSourceModel struct {
	UUID        types.String `tfsdk:"uuid"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	IP          types.String `tfsdk:"ip"`
	Port        types.Int64  `tfsdk:"port"`
	User        types.String `tfsdk:"user"`
	ProxyType   types.String `tfsdk:"proxy_type"`
	ServerRole  types.String `tfsdk:"server_role"`
	IsReachable types.Bool   `tfsdk:"is_reachable"`
	IsUsable    types.Bool   `tfsdk:"is_usable"`
}

func (d *serverDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server"
}

func (d *serverDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A server that exists in Coolify, found by `uuid` or by `name`. " +
			"`name = \"localhost\"` finds the server that Coolify runs on.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the server. Set `uuid` or `name`.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the server. Set `uuid` or `name`. Names are not unique: when more servers have the name, use `uuid`.",
				Optional:            true,
				Computed:            true,
			},
			"description":  schema.StringAttribute{MarkdownDescription: "Description of the server.", Computed: true},
			"ip":           schema.StringAttribute{MarkdownDescription: "IP address or host name that Coolify connects to over SSH.", Computed: true},
			"port":         schema.Int64Attribute{MarkdownDescription: "SSH port.", Computed: true},
			"user":         schema.StringAttribute{MarkdownDescription: "SSH user.", Computed: true},
			"proxy_type":   schema.StringAttribute{MarkdownDescription: "Proxy that Coolify runs on the server: `TRAEFIK`, `CADDY`, `NGINX` or `NONE`.", Computed: true},
			"server_role":  schema.StringAttribute{MarkdownDescription: "What the server is for: `both`, `build` or `deployment`.", Computed: true},
			"is_reachable": schema.BoolAttribute{MarkdownDescription: "Whether Coolify reached the server over SSH at its last check.", Computed: true},
			"is_usable":    schema.BoolAttribute{MarkdownDescription: "Whether the server passed Coolify's validation and can run resources.", Computed: true},
		},
	}
}

func (d *serverDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("uuid"), path.MatchRoot("name")),
	}
}

func (d *serverDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *serverDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config serverDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	uuid := config.UUID.ValueString()
	if !config.Name.IsNull() {
		// The list has no proxy type, so the server is read again by uuid.
		servers, err := d.client.ListServers(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Error listing servers", err.Error())
			return
		}
		found, problem := common.FindByName(servers, func(s client.Server) string { return s.Name }, func(s client.Server) string { return s.UUID },
			config.Name.ValueString(), "server")
		if problem != "" {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Server not found", problem)
			return
		}
		uuid = found.UUID
	}

	server, err := d.client.GetServer(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading server", err.Error())
		return
	}
	description := types.StringNull()
	if server.Description != nil && *server.Description != "" {
		description = types.StringValue(*server.Description)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, serverDataSourceModel{
		UUID:        types.StringValue(server.UUID),
		Name:        types.StringValue(server.Name),
		Description: description,
		IP:          types.StringValue(server.IP),
		Port:        types.Int64Value(server.Port),
		User:        types.StringValue(server.User),
		ProxyType:   common.EmptyIsNull(server.Proxy.Type),
		ServerRole:  common.EmptyIsNull(server.Settings.ServerRole),
		IsReachable: types.BoolValue(server.Settings.IsReachable),
		IsUsable:    types.BoolValue(server.Settings.IsUsable),
	})...)
}
