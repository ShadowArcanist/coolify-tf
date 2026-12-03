package dns

import (
	"context"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// kind describes the parent of a DNS record.
type kind struct {
	name   string // "application_dns": resource coolify_application_dns
	title  string // "application"
	parent string // attribute with the parent's uuid
	path   string // path of the parent, with %s for its uuid
	domain string // how the parent's domains are configured
}

var kinds = map[string]kind{
	"application_dns": {name: "application_dns", title: "application", parent: "application_uuid", path: "/applications/%s",
		domain: "one of the `domains` of the application"},
	"service_dns": {name: "service_dns", title: "service", parent: "service_uuid", path: "/services/%s",
		domain: "the host of one of the `urls` of the service"},
}

func newResource(name string) func() resource.Resource {
	return func() resource.Resource { return &dnsResource{kind: kinds[name]} }
}

// NewApplicationDNSResource and NewServiceDNSResource return the DNS record resources.
var (
	NewApplicationDNSResource = newResource("application_dns")
	NewServiceDNSResource     = newResource("service_dns")
)

var (
	_ resource.Resource                = &dnsResource{}
	_ resource.ResourceWithConfigure   = &dnsResource{}
	_ resource.ResourceWithImportState = &dnsResource{}
)

type dnsResource struct {
	kind   kind
	client *client.Client
}

// dnsModel holds the attributes; Parent is application_uuid or service_uuid.
type dnsModel struct {
	UUID, Parent, Hostname, IntegrationTokenUUID, Address, Type types.String
	ReplaceExistingRecord, Owned                                types.Bool
}

// hostnamePattern is a hostname as Coolify stores it: lower case, without a final dot
// (ResourceDnsRecords::normalizeHostname()).
var hostnamePattern = regexp.MustCompile(`^[^A-Z\s/:]*[^A-Z\s/:.]$`)

func (r *dnsResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind.name
}

func (r *dnsResource) schema() schema.Schema {
	k := r.kind
	article := map[string]string{"application": "an", "service": "a"}[k.title]
	return schema.Schema{
		MarkdownDescription: "A DNS record at Cloudflare that points a domain of " + article + " " + k.title + " to the public address of its server. " +
			"Coolify creates the record with a Cloudflare `coolify_integration_token` that can access the zone of the domain " +
			"(a token with `automatic_dns` also does this on its own when a domain is added in Coolify; this resource then adopts that record). " +
			"An existing record with the same address is adopted, not created; another record of the hostname is replaced only with " +
			"`replace_existing_record` or when Coolify manages it.\n\n" +
			"Coolify keeps a record while the " + k.title + " uses the domain: destroying this resource then only warns and leaves the record. " +
			"Coolify deletes the record (when it created it) after the domain is removed from the " + k.title + " or the " + k.title + " is deleted.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the record in Coolify.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			k.parent: schema.StringAttribute{
				MarkdownDescription: "UUID of the " + k.title + ". Changing it creates a new record.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"hostname": schema.StringAttribute{
				MarkdownDescription: "Name of the record: " + k.domain + " without scheme, port and path, in lower case, " +
					"e.g. `app.example.com`. Changing it creates a new record.",
				Required: true,
				Validators: []validator.String{common.Characters(1, 255), common.Trimmed(),
					stringvalidator.RegexMatches(hostnamePattern, "must be a lower-case host name without a final dot, because Coolify stores it in that form")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"integration_token_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the Cloudflare `coolify_integration_token` that creates the record. Default: the one token whose zone " +
					"contains the hostname (with several, set it). Changing it creates a new record.",
				Optional:   true,
				Computed:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1), common.Trimmed()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIfConfigured()},
			},
			"address": schema.StringAttribute{
				MarkdownDescription: "IP address that the record points to: a public IPv4 (an `A` record) or IPv6 address (an `AAAA` record) of the " +
					"server, e.g. its public IPv4 set in Coolify. Default: the first public address of the server (IPv4 first). " +
					"For both an `A` and an `AAAA` record, use two resources with the same hostname. Changing it creates a new record.",
				Optional:   true,
				Computed:   true,
				Validators: []validator.String{ipAddress{}},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIfConfigured()},
			},
			"replace_existing_record": schema.BoolAttribute{
				MarkdownDescription: "When Cloudflare already has another record of the hostname (e.g. pointing to an old server), point it to " +
					"this server instead of failing. Coolify does not mark a replaced record as its own (`owned`), so it never deletes it. " +
					"Records that Coolify manages are replaced without it. Default: `false`.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Type of the record: `A` or `AAAA`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"owned": schema.BoolAttribute{
				MarkdownDescription: "Whether Coolify created the record at Cloudflare, so it may delete it. An adopted or replaced record is not owned.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *dnsResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema()
}

// ipAddress refuses a value that is not an IP address in the form Coolify returns: the server's
// address as stored, which is the short form for IPv6.
type ipAddress struct{}

func (ipAddress) Description(context.Context) string {
	return "must be an IPv4 or IPv6 address, IPv6 in its short lower-case form"
}

func (v ipAddress) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v ipAddress) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	addr, err := netip.ParseAddr(value)
	if err != nil || addr.Zone() != "" || addr.Is4In6() || addr.String() != value {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid address", fmt.Sprintf("%q %s.", value, v.Description(ctx)))
	}
}

func (r *dnsResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return // The provider is not configured yet (e.g. during validation).
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. Please report this issue.", req.ProviderData))
		return
	}
	r.client = c
	common.RequireVersion(ctx, c, "coolify_"+r.kind.name, "4.6.0", &resp.Diagnostics)
}

// read reads a plan or state (get is its Get method); the parent attribute has another name per kind.
func (r *dnsResource) read(ctx context.Context, get func(context.Context, any) diag.Diagnostics, diags *diag.Diagnostics) dnsModel {
	v := common.ValuesFrom(ctx, get, diags)
	return dnsModel{UUID: v.Str("uuid"), Parent: v.Str(r.kind.parent), Hostname: v.Str("hostname"),
		IntegrationTokenUUID: v.Str("integration_token_uuid"), Address: v.Str("address"),
		ReplaceExistingRecord: v.Bool("replace_existing_record"), Type: v.Str("type"), Owned: v.Bool("owned")}
}

// write sets the state (set is its Set method).
func (r *dnsResource) write(ctx context.Context, m dnsModel, set func(context.Context, any) diag.Diagnostics, diags *diag.Diagnostics) {
	attrTypes := map[string]attr.Type{}
	for name, attribute := range r.schema().Attributes {
		attrTypes[name] = attribute.GetType()
	}
	obj, d := types.ObjectValue(attrTypes, map[string]attr.Value{
		"uuid": m.UUID, r.kind.parent: m.Parent, "hostname": m.Hostname, "integration_token_uuid": m.IntegrationTokenUUID,
		"address": m.Address, "replace_existing_record": m.ReplaceExistingRecord, "type": m.Type, "owned": m.Owned,
	})
	diags.Append(d...)
	if !diags.HasError() {
		diags.Append(set(ctx, obj)...)
	}
}

func (r *dnsResource) parentPath(m dnsModel) string {
	return fmt.Sprintf(r.kind.path, url.PathEscape(m.Parent.ValueString()))
}

func (r *dnsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan := r.read(ctx, req.Plan.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	parent := r.parentPath(plan)
	create := client.DNSRecordRequest{
		Hostname:             plan.Hostname.ValueString(),
		IntegrationTokenUUID: common.KnownStringPointer(plan.IntegrationTokenUUID),
		Address:              common.KnownStringPointer(plan.Address),
	}
	record, conflict, err := r.client.CreateDNSRecord(ctx, parent, create)
	if conflict != nil {
		replace := plan.ReplaceExistingRecord.ValueBool()
		if !replace {
			// A record that Coolify manages (e.g. of the same domain on another resource, or one this
			// resource pointed to an older server address) may be replaced.
			status, statusErr := r.client.GetDNSStatus(ctx, parent)
			if statusErr != nil {
				resp.Diagnostics.AddError("Error reading DNS records", statusErr.Error())
				return
			}
			if h := status.Hostname(plan.Hostname.ValueString()); h != nil {
				for _, rec := range h.Records {
					replace = replace || sameAddress(rec.Address, conflict.Current)
				}
			}
		}
		if !replace {
			resp.Diagnostics.AddError("Error creating DNS record", err.Error()+
				"\n\nCloudflare already has a record of this hostname that Coolify does not manage. Set replace_existing_record = true "+
				"to point it to this server, or change it in Cloudflare.")
			return
		}
		record, err = r.client.ReplaceDNSRecord(ctx, parent, client.ReplaceDNSRecordRequest{
			Hostname:             create.Hostname,
			IntegrationTokenUUID: create.IntegrationTokenUUID,
			RecordID:             conflict.RecordID,
			Current:              conflict.Current,
			Address:              create.Address,
		})
	}
	if err != nil {
		resp.Diagnostics.AddError("Error creating DNS record", err.Error())
		return
	}
	// Create and replace answer with the record, so no read-back is needed.
	r.write(ctx, recordToModel(record, plan), resp.State.Set, &resp.Diagnostics)
}

func (r *dnsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state := r.read(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	status, err := r.client.GetDNSStatus(ctx, r.parentPath(state))
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // The parent was deleted.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading DNS record", err.Error())
		return
	}
	// The status lists only the hostnames that the parent uses now: a removed domain releases its record.
	var found *client.DNSRecord
	if h := status.Hostname(state.Hostname.ValueString()); h != nil {
		found = r.find(h, state, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	if found == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	if state.ReplaceExistingRecord.IsNull() {
		state.ReplaceExistingRecord = types.BoolValue(false) // after an import
	}
	r.write(ctx, recordToModel(found, state), resp.State.Set, &resp.Diagnostics)
}

// find returns the record of the state in the hostname's records: by uuid, and after an import (no
// uuid yet) by the address of the import ID or the only record of the hostname.
func (r *dnsResource) find(h *client.DNSHostname, state dnsModel, diags *diag.Diagnostics) *client.DNSRecord {
	for i, rec := range h.Records {
		switch {
		case !state.UUID.IsNull():
			if rec.UUID == state.UUID.ValueString() {
				return &h.Records[i]
			}
		case !state.Address.IsNull():
			if sameAddress(rec.Address, state.Address.ValueString()) {
				return &h.Records[i]
			}
		case len(h.Records) == 1:
			return &h.Records[i]
		default:
			diags.AddError("Several DNS records", fmt.Sprintf("Coolify manages %d records of %s (an A and an AAAA record). "+
				"Import one by \"<%s>/<hostname>/<address>\".", len(h.Records), h.Hostname, r.kind.parent))
			return nil
		}
	}
	return nil
}

// Update changes only replace_existing_record, which is not stored in Coolify: every other field
// creates a new record.
func (r *dnsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan := r.read(ctx, req.Plan.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, plan, resp.State.Set, &resp.Diagnostics)
}

func (r *dnsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	state := r.read(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	parent := r.parentPath(state)
	// Coolify refuses (422) to release a record while the parent uses the hostname, and releases it
	// on its own when the domain is removed or the parent is deleted.
	status, err := r.client.GetDNSStatus(ctx, parent)
	if client.IsNotFound(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error deleting DNS record", err.Error())
		return
	}
	if status.Hostname(state.Hostname.ValueString()) != nil {
		resp.Diagnostics.AddWarning("DNS record kept", fmt.Sprintf("The %s still uses %s, so Coolify keeps its DNS record. "+
			"Coolify releases it (and deletes it at Cloudflare when it created it) when the domain is removed from the %s or the %s is deleted.",
			r.kind.title, state.Hostname.ValueString(), r.kind.title, r.kind.title))
		return
	}
	release, err := r.client.ReleaseDNSRecord(ctx, parent, state.Hostname.ValueString())
	if client.IsNotFound(err) {
		return // Already released.
	}
	if err != nil {
		resp.Diagnostics.AddError("Error deleting DNS record", err.Error())
		return
	}
	if release.Result != "deleted" && release.Result != "already_gone" {
		resp.Diagnostics.AddWarning("DNS record kept at Cloudflare", release.Message)
	}
}

// ImportState takes "<parent_uuid>/<hostname>", or "<parent_uuid>/<hostname>/<address>" when the
// hostname has an A and an AAAA record.
func (r *dnsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if (len(parts) != 2 && len(parts) != 3) || common.ContainsEmpty(parts) {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected <%s>/<hostname> or <%s>/<hostname>/<address>, got %q.",
			r.kind.parent, r.kind.parent, req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(r.kind.parent), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("hostname"), parts[1])...)
	if len(parts) == 3 {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("address"), parts[2])...)
	}
}

// sameAddress copies DnsRecordHints::sameAddress(): IP addresses compare in binary form.
func sameAddress(a, b string) bool {
	x, errA := netip.ParseAddr(strings.TrimSpace(a))
	y, errB := netip.ParseAddr(strings.TrimSpace(b))
	if errA == nil && errB == nil {
		return x == y
	}
	return a == b
}

// recordToModel maps the record to the model; the parent and replace_existing_record come from prior.
func recordToModel(rec *client.DNSRecord, prior dnsModel) dnsModel {
	m := prior
	m.UUID = types.StringValue(rec.UUID)
	m.Hostname = types.StringValue(rec.Hostname)
	m.IntegrationTokenUUID = types.StringPointerValue(rec.IntegrationTokenUUID)
	m.Address = types.StringValue(rec.Address)
	m.Type = types.StringValue(rec.Type)
	m.Owned = types.BoolValue(rec.Owned)
	return m
}
