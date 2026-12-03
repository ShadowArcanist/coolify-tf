package database

import (
	"context"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource                     = &databaseDataSource{}
	_ datasource.DataSourceWithConfigure        = &databaseDataSource{}
	_ datasource.DataSourceWithConfigValidators = &databaseDataSource{}
)

// NewDatabaseDataSource returns the coolify_database data source, for databases of every type.
func NewDatabaseDataSource() datasource.DataSource {
	return &databaseDataSource{}
}

type databaseDataSource struct {
	client *client.Client
}

type databaseDataSourceModel struct {
	UUID        types.String `tfsdk:"uuid"`
	Name        types.String `tfsdk:"name"`
	Type        types.String `tfsdk:"type"`
	Description types.String `tfsdk:"description"`
	Image       types.String `tfsdk:"image"`
	IsPublic    types.Bool   `tfsdk:"is_public"`
	PublicPort  types.Int64  `tfsdk:"public_port"`
	Limits      types.Object `tfsdk:"limits"`
	Status      types.String `tfsdk:"status"`
}

func (d *databaseDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_database"
}

func (d *databaseDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A database of any type that exists in Coolify, found by `uuid` or by `name`. " +
			"It has the attributes that every type shares; passwords, configuration files and connection URLs are not available.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the database. Set `uuid` or `name`.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the database. Set `uuid` or `name`. Names are not unique, also not across types: " +
					"when more databases have the name, use `uuid`.",
				Optional: true,
				Computed: true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Type of the database, as in the name of its resource (`coolify_<type>`): `postgresql`, `mysql`, `mariadb`, " +
					"`mongodb`, `redis`, `keydb`, `dragonfly`, `clickhouse` or `sqlite`.",
				Computed: true,
			},
			"description": schema.StringAttribute{MarkdownDescription: "Description of the database.", Computed: true},
			"image":       schema.StringAttribute{MarkdownDescription: "Docker image with tag.", Computed: true},
			"is_public": schema.BoolAttribute{
				MarkdownDescription: "Whether Coolify makes the database reachable from outside the server on `public_port`. Null for SQLite.",
				Computed:            true,
			},
			"public_port": schema.Int64Attribute{MarkdownDescription: "Port on the server for public access. Null when not set and for SQLite.", Computed: true},
			"limits":      common.LimitsDataSourceAttribute(),
			"status": schema.StringAttribute{
				MarkdownDescription: "Status of the container as Coolify saw it last, `<state>:<health>`, e.g. `running:healthy` or `exited:unhealthy`.",
				Computed:            true,
			},
		},
	}
}

func (d *databaseDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("uuid"), path.MatchRoot("name")),
	}
}

func (d *databaseDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *databaseDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config databaseDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var db *client.Database
	if config.Name.IsNull() {
		var err error
		if db, err = d.client.GetDatabase(ctx, config.UUID.ValueString()); err != nil {
			resp.Diagnostics.AddError("Error reading database", err.Error())
			return
		}
	} else {
		dbs, err := d.client.ListDatabases(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Error listing databases", err.Error())
			return
		}
		found, problem := common.FindByName(dbs, func(d client.Database) string { return d.Name }, func(d client.Database) string { return d.UUID },
			config.Name.ValueString(), "database")
		if problem != "" {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Database not found", problem)
			return
		}
		db = &found // The list has the shared fields of the GET.
	}

	m := databaseState(ctx, db, databaseModel{}, &resp.Diagnostics)
	dbType := strings.TrimPrefix(db.DatabaseType, "standalone-")
	state := databaseDataSourceModel{
		UUID: m.UUID, Name: m.Name, Type: common.EmptyIsNull(dbType), Description: m.Description, Image: m.Image,
		IsPublic: m.IsPublic, PublicPort: m.PublicPort, Limits: m.Limits, Status: common.EmptyIsNull(db.Status),
	}
	if dbType == "sqlite" { // no public port
		state.IsPublic, state.PublicPort = types.BoolNull(), types.Int64Null()
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
