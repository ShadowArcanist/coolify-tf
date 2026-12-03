package dns

import (
	"context"
	"fmt"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &dnsZoneDataSource{}
	_ datasource.DataSourceWithConfigure = &dnsZoneDataSource{}
)

// NewDNSZoneDataSource returns the coolify_dns_zone data source.
func NewDNSZoneDataSource() datasource.DataSource {
	return &dnsZoneDataSource{}
}

type dnsZoneDataSource struct {
	client *client.Client
}

type dnsZoneDataSourceModel struct {
	Name                 types.String `tfsdk:"name"`
	IntegrationTokenUUID types.String `tfsdk:"integration_token_uuid"`
	IntegrationTokenName types.String `tfsdk:"integration_token_name"`
	AccountName          types.String `tfsdk:"account_name"`
	ManagedRecordsCount  types.Int64  `tfsdk:"managed_records_count"`
}

func (d *dnsZoneDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dns_zone"
}

func (d *dnsZoneDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A DNS zone that a Cloudflare `coolify_integration_token` of the team can access, found by its name, " +
			"e.g. to check that a token covers a domain before DNS records use it. Coolify reads the zones of a token when the token " +
			"is created and when its secret or capabilities change. Needs a token of a team admin or owner.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the zone, e.g. `example.com` (lower case, as Coolify stores it).",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"integration_token_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the Cloudflare token that can access the zone. Set it when several tokens of the team can access the zone.",
				Optional:            true,
				Computed:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"integration_token_name": schema.StringAttribute{MarkdownDescription: "Name of the Cloudflare token.", Computed: true},
			"account_name":           schema.StringAttribute{MarkdownDescription: "Name of the Cloudflare account of the zone.", Computed: true},
			"managed_records_count": schema.Int64Attribute{
				MarkdownDescription: "Number of DNS records in the zone that Coolify manages with this token.",
				Computed:            true,
			},
		},
	}
}

func (d *dnsZoneDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
	common.RequireVersion(ctx, d.client, "coolify_dns_zone", "4.6.0", &resp.Diagnostics)
}

func (d *dnsZoneDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config dnsZoneDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	zones, err := d.client.ListDNSZones(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error listing DNS zones", err.Error())
		return
	}
	var matches []client.DNSZone
	for _, z := range zones {
		if z.Zone == config.Name.ValueString() && (config.IntegrationTokenUUID.IsNull() || z.IntegrationTokenUUID == config.IntegrationTokenUUID.ValueString()) {
			matches = append(matches, z)
		}
	}
	switch len(matches) {
	case 0:
		problem := fmt.Sprintf("No Cloudflare token of the team can access the zone %q.", config.Name.ValueString())
		if !config.IntegrationTokenUUID.IsNull() {
			problem = fmt.Sprintf("The Cloudflare token %s cannot access the zone %q.", config.IntegrationTokenUUID.ValueString(), config.Name.ValueString())
		}
		resp.Diagnostics.AddAttributeError(path.Root("name"), "DNS zone not found", problem)
		return
	case 1:
	default:
		uuids := make([]string, len(matches))
		for i, z := range matches {
			uuids[i] = z.IntegrationTokenUUID
		}
		resp.Diagnostics.AddAttributeError(path.Root("name"), "DNS zone not found", fmt.Sprintf(
			"%d Cloudflare tokens can access the zone %q (uuids %s). Use integration_token_uuid to choose one.",
			len(matches), config.Name.ValueString(), strings.Join(uuids, ", ")))
		return
	}
	z := matches[0]
	resp.Diagnostics.Append(resp.State.Set(ctx, dnsZoneDataSourceModel{
		Name:                 types.StringValue(z.Zone),
		IntegrationTokenUUID: types.StringValue(z.IntegrationTokenUUID),
		IntegrationTokenName: types.StringValue(z.IntegrationTokenName),
		AccountName:          types.StringPointerValue(z.AccountName),
		ManagedRecordsCount:  types.Int64Value(z.ManagedRecordsCount),
	})...)
}
