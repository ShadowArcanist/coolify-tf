package s3storage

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
	_ datasource.DataSource                     = &s3StorageDataSource{}
	_ datasource.DataSourceWithConfigure        = &s3StorageDataSource{}
	_ datasource.DataSourceWithConfigValidators = &s3StorageDataSource{}
)

// NewS3StorageDataSource returns the coolify_s3_storage data source.
func NewS3StorageDataSource() datasource.DataSource {
	return &s3StorageDataSource{}
}

type s3StorageDataSource struct {
	client *client.Client
}

type s3StorageDataSourceModel struct {
	UUID                 types.String `tfsdk:"uuid"`
	Name                 types.String `tfsdk:"name"`
	Type                 types.String `tfsdk:"type"`
	Description          types.String `tfsdk:"description"`
	Endpoint             types.String `tfsdk:"endpoint"`
	Bucket               types.String `tfsdk:"bucket"`
	Region               types.String `tfsdk:"region"`
	UsePathStyleEndpoint types.Bool   `tfsdk:"use_path_style_endpoint"`
	SkipTLSVerification  types.Bool   `tfsdk:"skip_tls_verification"`
	PrivateKeyUUID       types.String `tfsdk:"private_key_uuid"`
	IsUsable             types.Bool   `tfsdk:"is_usable"`
}

func (d *s3StorageDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_s3_storage"
}

func (d *s3StorageDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A backup storage (S3, SFTP, FTPS or WebDAV) that exists in Coolify, found by `uuid` or by `name`, " +
			"e.g. for the backups of a database. It never gives the key or the secret.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the storage. Set `uuid` or `name`.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the storage. Set `uuid` or `name`. Names are not unique: when more storages have the name, use `uuid`.",
				Optional:            true,
				Computed:            true,
			},
			"type":                    schema.StringAttribute{MarkdownDescription: "Protocol of the storage: `s3`, `sftp`, `ftps` or `webdav`.", Computed: true},
			"description":             schema.StringAttribute{MarkdownDescription: "Description of the storage.", Computed: true},
			"endpoint":                schema.StringAttribute{MarkdownDescription: "URL of the storage.", Computed: true},
			"bucket":                  schema.StringAttribute{MarkdownDescription: "Name of the S3 bucket (`s3` only).", Computed: true},
			"region":                  schema.StringAttribute{MarkdownDescription: "Region of the S3 bucket (`s3` only).", Computed: true},
			"use_path_style_endpoint": schema.BoolAttribute{MarkdownDescription: "Whether Coolify uses path-style URLs (`endpoint/bucket`).", Computed: true},
			"skip_tls_verification":   schema.BoolAttribute{MarkdownDescription: "Whether Coolify skips the TLS certificate check of the endpoint.", Computed: true},
			"private_key_uuid":        schema.StringAttribute{MarkdownDescription: "UUID of the private key that an `sftp` storage logs in with; null with a password.", Computed: true},
			"is_usable":               schema.BoolAttribute{MarkdownDescription: "Whether Coolify may use the storage for backups (its last connection check worked).", Computed: true},
		},
	}
}

func (d *s3StorageDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("uuid"), path.MatchRoot("name")),
	}
}

func (d *s3StorageDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *s3StorageDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config s3StorageDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	uuid := config.UUID.ValueString()
	if !config.Name.IsNull() {
		storages, err := d.client.ListS3Storages(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Error listing S3 storages", err.Error())
			return
		}
		found, problem := common.FindByName(storages, func(s client.S3Storage) string { return s.Name }, func(s client.S3Storage) string { return s.UUID },
			config.Name.ValueString(), "S3 storage")
		if problem != "" {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "S3 storage not found", problem)
			return
		}
		uuid = found.UUID
	}

	storage, err := d.client.GetS3Storage(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading S3 storage", err.Error())
		return
	}
	m := s3StorageToModel(storage, s3StorageResourceModel{})
	resp.Diagnostics.Append(resp.State.Set(ctx, s3StorageDataSourceModel{
		UUID:                 m.UUID,
		Name:                 m.Name,
		Type:                 m.Type,
		Description:          m.Description,
		Endpoint:             m.Endpoint,
		Bucket:               m.Bucket,
		Region:               m.Region,
		UsePathStyleEndpoint: m.UsePathStyleEndpoint,
		SkipTLSVerification:  m.SkipTLSVerification,
		PrivateKeyUUID:       m.PrivateKeyUUID,
		IsUsable:             m.IsUsable,
	})...)
}
