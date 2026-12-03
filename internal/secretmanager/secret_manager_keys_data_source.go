package secretmanager

import (
	"context"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func newKeysDataSource(name string) func() datasource.DataSource {
	return func() datasource.DataSource { return &keysDataSource{kind: kinds[name]} }
}

// NewApplicationSecretManagerKeysDataSource and the others return the data sources of the key names.
var (
	NewApplicationSecretManagerKeysDataSource = newKeysDataSource("application")
	NewServiceSecretManagerKeysDataSource     = newKeysDataSource("service")
	NewDatabaseSecretManagerKeysDataSource    = newKeysDataSource("database")
)

var (
	_ datasource.DataSource              = &keysDataSource{}
	_ datasource.DataSourceWithConfigure = &keysDataSource{}
)

type keysDataSource struct {
	kind   kind
	client *client.Client
}

func (d *keysDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.kind.name + "_secret_manager_keys"
}

func (d *keysDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	k := d.kind
	resp.Schema = schema.Schema{
		MarkdownDescription: "The key names of the secrets in the secret manager source of the " + k.name +
			" (`coolify_" + k.name + "_secret_manager`), e.g. to check that a key exists before `{{vault.KEY}}` uses it. " +
			"Coolify reads the keys from the secret manager at each read and never returns the values.\n\n" +
			"Coolify needs a token with the `write` ability for it (it sends the stored secret manager token to the secret manager), " +
			"and every read writes an audit log entry. Reading fails when the " + k.name + " has no source: when the source is " +
			"created in the same configuration, Terraform reads the keys only during the apply.",
		Attributes: map[string]schema.Attribute{
			k.parent: schema.StringAttribute{
				MarkdownDescription: "UUID of the " + k.name + ".",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"keys": schema.ListAttribute{
				MarkdownDescription: "Key names in the source, sorted. `{{vault.KEY}}` takes only keys of letters, digits and `_`.",
				ElementType:         types.StringType,
				Computed:            true,
			},
		},
	}
}

func (d *keysDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
	common.RequireVersion(ctx, d.client, "coolify_"+d.kind.name+"_secret_manager_keys", "4.6.0", &resp.Diagnostics)
}

func (d *keysDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var parent types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(d.kind.parent), &parent)...)
	if resp.Diagnostics.HasError() {
		return
	}
	keys, err := d.client.ListSecretManagerKeys(ctx, d.kind.parentPath(parent.ValueString()))
	if err != nil {
		resp.Diagnostics.AddError("Error listing secret manager keys", err.Error())
		return
	}
	values := make([]attr.Value, len(keys))
	for i, key := range keys {
		values[i] = types.StringValue(key)
	}
	list, diags := types.ListValue(types.StringType, values)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(d.kind.parent), parent)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("keys"), list)...)
}
