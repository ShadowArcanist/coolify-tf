package privatekey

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
	_ datasource.DataSource                     = &privateKeyDataSource{}
	_ datasource.DataSourceWithConfigure        = &privateKeyDataSource{}
	_ datasource.DataSourceWithConfigValidators = &privateKeyDataSource{}
)

// NewPrivateKeyDataSource returns the coolify_private_key data source.
func NewPrivateKeyDataSource() datasource.DataSource {
	return &privateKeyDataSource{}
}

type privateKeyDataSource struct {
	client *client.Client
}

type privateKeyDataSourceModel struct {
	UUID         types.String `tfsdk:"uuid"`
	Name         types.String `tfsdk:"name"`
	Description  types.String `tfsdk:"description"`
	PublicKey    types.String `tfsdk:"public_key"`
	Fingerprint  types.String `tfsdk:"fingerprint"`
	IsGitRelated types.Bool   `tfsdk:"is_git_related"`
}

func (d *privateKeyDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_private_key"
}

func (d *privateKeyDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A private key that exists in Coolify, found by `uuid` or by `name`. It gives the public key and the fingerprint, never the private key.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the private key. Set `uuid` or `name`.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the private key. Set `uuid` or `name`. Names are not unique: when more keys have the name, use `uuid`.",
				Optional:            true,
				Computed:            true,
			},
			"description":    schema.StringAttribute{MarkdownDescription: "Description of the private key.", Computed: true},
			"public_key":     schema.StringAttribute{MarkdownDescription: "The OpenSSH public key.", Computed: true},
			"fingerprint":    schema.StringAttribute{MarkdownDescription: "SHA-256 fingerprint of the public key, as Coolify shows it.", Computed: true},
			"is_git_related": schema.BoolAttribute{MarkdownDescription: "True when the key belongs to a Git source, e.g. the key that Coolify makes for a GitHub App. The Coolify UI does not offer these keys for servers. Set in the Coolify UI only.", Computed: true},
		},
	}
}

func (d *privateKeyDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("uuid"), path.MatchRoot("name")),
	}
}

func (d *privateKeyDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *privateKeyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config privateKeyDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	uuid := config.UUID.ValueString()
	if !config.Name.IsNull() {
		keys, err := d.client.ListPrivateKeys(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Error listing private keys", err.Error())
			return
		}
		found, problem := common.FindByName(keys, func(k client.PrivateKey) string { return k.Name }, func(k client.PrivateKey) string { return k.UUID },
			config.Name.ValueString(), "private key")
		if problem != "" {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Private key not found", problem)
			return
		}
		uuid = found.UUID
	}

	key, err := d.client.GetPrivateKey(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading private key", err.Error())
		return
	}
	description := types.StringNull()
	if key.Description != nil && *key.Description != "" {
		description = types.StringValue(*key.Description)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, privateKeyDataSourceModel{
		UUID:         types.StringValue(key.UUID),
		Name:         types.StringValue(key.Name),
		Description:  description,
		PublicKey:    types.StringValue(strings.TrimSpace(key.PublicKey)),
		Fingerprint:  types.StringPointerValue(key.Fingerprint),
		IsGitRelated: types.BoolValue(key.IsGitRelated),
	})...)
}
