package service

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
	_ datasource.DataSource                     = &serviceDataSource{}
	_ datasource.DataSourceWithConfigure        = &serviceDataSource{}
	_ datasource.DataSourceWithConfigValidators = &serviceDataSource{}
)

// NewServiceDataSource returns the coolify_service data source.
func NewServiceDataSource() datasource.DataSource {
	return &serviceDataSource{}
}

type serviceDataSource struct {
	client *client.Client
}

type serviceDataSourceModel struct {
	UUID                   types.String `tfsdk:"uuid"`
	Name                   types.String `tfsdk:"name"`
	Description            types.String `tfsdk:"description"`
	Type                   types.String `tfsdk:"type"`
	ConnectToDockerNetwork types.Bool   `tfsdk:"connect_to_docker_network"`
	Applications           types.List   `tfsdk:"applications"`
	Databases              types.List   `tfsdk:"databases"`
	Status                 types.String `tfsdk:"status"`
}

func (d *serviceDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service"
}

func (d *serviceDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computed := func(description string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: description, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A service that exists in Coolify, found by `uuid` or by `name`. " +
			"The Docker Compose file is not available: Coolify returns it only to tokens with `read:sensitive`.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the service. Set `uuid` or `name`.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the service. Set `uuid` or `name`. Names are not unique: when more services have the name, use `uuid`.",
				Optional:            true,
				Computed:            true,
			},
			"description": computed("Description of the service."),
			"type":        computed("One-click template that the service was made from, e.g. `it-tools`; null for a service from your own Docker Compose file."),
			"connect_to_docker_network": schema.BoolAttribute{
				MarkdownDescription: "Whether the containers join the destination's network, so other resources can reach them by name.",
				Computed:            true,
			},
			"applications": schema.ListNestedAttribute{
				MarkdownDescription: "The containers that the proxy can route to, sorted by name.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name": computed("Name in the Compose file."),
					"uuid": computed("UUID of the container in Coolify."),
					"fqdn": computed("Its URLs, comma separated."),
				}},
			},
			"databases": schema.ListNestedAttribute{
				MarkdownDescription: "The database containers, sorted by name.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name": computed("Name in the Compose file."),
					"uuid": computed("UUID of the container in Coolify."),
				}},
			},
			"status": computed("Status of all containers as Coolify saw it last, e.g. `exited` or `running:healthy`."),
		},
	}
}

func (d *serviceDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("uuid"), path.MatchRoot("name")),
	}
}

func (d *serviceDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *serviceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config serviceDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	uuid := config.UUID.ValueString()
	if !config.Name.IsNull() {
		// The list does not load the containers, so the service is read again by uuid.
		services, err := d.client.ListServices(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Error listing services", err.Error())
			return
		}
		found, problem := common.FindByName(services, func(s client.Service) string { return s.Name }, func(s client.Service) string { return s.UUID },
			config.Name.ValueString(), "service")
		if problem != "" {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Service not found", problem)
			return
		}
		uuid = found.UUID
	}

	s, err := d.client.GetService(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service", err.Error())
		return
	}
	m := serviceState(ctx, s, serviceModel{}, &resp.Diagnostics)
	serviceType := types.StringNull()
	if s.ServiceType != nil {
		serviceType = common.EmptyIsNull(*s.ServiceType)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, serviceDataSourceModel{
		UUID: m.UUID, Name: m.Name, Description: m.Description, Type: serviceType,
		ConnectToDockerNetwork: m.ConnectToDockerNetwork, Applications: m.Applications, Databases: m.Databases,
		Status: common.EmptyIsNull(s.Status),
	})...)
}
