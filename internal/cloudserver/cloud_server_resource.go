package cloudserver

import (
	"context"
	"fmt"
	"regexp"
	"slices"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// One implementation serves the servers of every cloud: a cloudKind describes the create of a
// cloud (POST /servers/<cloud>). After the create the server is a normal Coolify server: GET, PATCH
// and DELETE /servers/{uuid}.

// cloudKind describes a cloud.
type cloudKind struct {
	name      string // "hetzner": coolify_hetzner_server, POST /servers/hetzner
	title     string // "Hetzner"
	machine   string // what Coolify buys: "Hetzner Cloud server"
	machineID string // attribute and API field with the id of the machine, e.g. hetzner_server_id
	stringID  bool   // the machine id is a string (Vultr)
	// deleteFromProvider: Coolify can delete the machine (delete_from_provider): Hetzner,
	// DigitalOcean and Vultr, not Hostinger.
	deleteFromProvider bool
	cloudInit          bool // the create takes cloud_init_script
	// attributes are the create fields of the cloud; each has a createOnly plan modifier.
	attributes map[string]schema.Attribute
	// request builds the body of the create from the plan.
	request func(ctx context.Context, plan common.Values, base client.CloudServerBase, cloudInit *string, diags *diag.Diagnostics) any
	// validate checks the configuration (rules of the create that join two fields).
	validate func(config common.Values, diags *diag.Diagnostics)
	notes    string // more of the resource description
}

var (
	_ resource.Resource                   = &cloudServerResource{}
	_ resource.ResourceWithConfigure      = &cloudServerResource{}
	_ resource.ResourceWithImportState    = &cloudServerResource{}
	_ resource.ResourceWithValidateConfig = &cloudServerResource{}
)

type cloudServerResource struct {
	kind   cloudKind
	client *client.Client
}

func newCloudServerResource(kind cloudKind) func() resource.Resource {
	return func() resource.Resource { return &cloudServerResource{kind: kind} }
}

// NewHetznerServerResource and the others return the cloud server resources.
var (
	NewHetznerServerResource      = newCloudServerResource(hetznerKind)
	NewDigitalOceanServerResource = newCloudServerResource(digitalOceanKind)
	NewVultrServerResource        = newCloudServerResource(vultrKind)
	NewHostingerServerResource    = newCloudServerResource(hostingerKind)
)

func (r *cloudServerResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind.name + "_server"
}

// createOnlyDescription contains "destroy and recreate", so acctest.CheckRequiresReplace finds the
// create fields.
const createOnlyDescription = "Changing it makes Terraform destroy and recreate the server, so Coolify buys a new machine. " +
	"After an import the state has no value: the configured one is taken without a change."

// imported reports whether the state is that of an import that no apply has completed yet: the
// state has no cloud token (Coolify does not return it, and it is required in the configuration).
// Then the configured create fields are taken as they are: Coolify does not return them either.
func imported(ctx context.Context, state tfsdk.State) bool {
	var token types.String
	state.GetAttribute(ctx, path.Root("cloud_token_uuid"), &token)
	return token.IsNull()
}

func createOnlyString() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace = !imported(ctx, req.State)
	}, createOnlyDescription, createOnlyDescription)
}

func createOnlyInt64() planmodifier.Int64 {
	return int64planmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.Int64Request, resp *int64planmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace = !imported(ctx, req.State)
	}, createOnlyDescription, createOnlyDescription)
}

// The machine is not reachable at once; Coolify uses these placeholders until the cloud gives it an
// address (Server::PLACEHOLDER_IPS).
var placeholderIPs = []string{"1.2.3.4", "0.0.0.0", "::"}

// cloudServerNamePattern: Coolify stores the name of a new cloud server in lower case
// (strtolower), and the update refuses control characters.
var cloudServerNamePattern = regexp.MustCompile(`^[^A-Z]*$`)

func (r *cloudServerResource) schema() schema.Schema {
	k := r.kind
	attrs := map[string]schema.Attribute{
		"uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the server, set by Coolify.",
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"cloud_token_uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the `coolify_cloud_token` (cloud `" + k.name + "`) that Coolify buys the machine with. " +
				"Coolify keeps the link to this token and its API cannot change it, so a new value changes only the Terraform state " +
				"and never replaces the server (a new `coolify_cloud_token` after a token rotation does not buy a new machine). " +
				"Coolify refuses to delete a cloud token while servers use it: move the servers to the new token in the Coolify UI first.",
			Required:   true,
			Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"private_key_uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the `coolify_private_key` for SSH. Coolify gives its public key to " + k.title +
				" for `root` of the machine (a key that Coolify uploads stays in the " + k.title + " account after destroy). " +
				"A new value changes only the key that Coolify uses (in place): " +
				"the machine must trust the new key already. Coolify does not return it, so a change made outside Terraform does not show in the plan.",
			Required:   true,
			Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"name": schema.StringAttribute{
			MarkdownDescription: "Name of the server in Coolify and host name of the machine: 3 to 253 characters, lower-case letters, digits, " +
				"hyphens and dots (RFC 1123). Default: a random name. A new name renames the server in Coolify only (in place); the machine keeps its host name.",
			Optional: true,
			Computed: true,
			Validators: []validator.String{
				common.Characters(3, 253), common.Hostname(),
				stringvalidator.RegexMatches(cloudServerNamePattern, "must be lower case, because Coolify stores the name in lower case"),
			},
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"description": schema.StringAttribute{
			MarkdownDescription: "Description of the server, up to 255 characters: letters, numbers, spaces and `- _ . , ! ? ( ) ' \" + = * / @ &`. " +
				"Omit it for no description (`\"\"` is not allowed). The create does not take it: the provider sets it right after.",
			Optional:   true,
			Validators: common.DescriptionRules(),
		},
		"server_role": schema.StringAttribute{
			MarkdownDescription: "What the server is for: `both` (Coolify's default: build and run), `build` (builds only; a server with resources cannot become one) " +
				"or `deployment` (runs only; needs a build server in the team). The create does not take it: the provider sets it right after.",
			Optional:      true,
			Computed:      true,
			Validators:    []validator.String{stringvalidator.OneOf("both", "build", "deployment")},
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"proxy_type": schema.StringAttribute{
			MarkdownDescription: "Proxy that Coolify runs on the server: `TRAEFIK` (what Coolify sets for a cloud server), `CADDY`, `NGINX` or `NONE`. " +
				"Another value than `TRAEFIK` starts the new proxy, so the API token then needs the `deploy` permission.",
			Optional:      true,
			Computed:      true,
			Validators:    []validator.String{stringvalidator.OneOf("TRAEFIK", "CADDY", "NGINX", "NONE")},
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"instant_validate": schema.BoolAttribute{
			MarkdownDescription: "Validate the server: Coolify waits in the background until the machine runs and accepts SSH (up to 20 minutes), " +
				"then installs Docker and starts the proxy. `true` needs the `deploy` permission. Not set: Coolify validates when the API token has " +
				"the `deploy` permission. After create, `true` validates again after every update. `is_reachable` and `is_usable` show the result on a later refresh.",
			Optional: true,
		},
		"ip": schema.StringAttribute{
			MarkdownDescription: "Public address of the machine (IPv4, or IPv6 without IPv4). Null while the cloud has not given the machine an address: " +
				"Coolify fills it in later, and a refresh shows it.",
			Computed:      true,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"is_reachable": schema.BoolAttribute{
			MarkdownDescription: "Whether Coolify reached the server over SSH at its last check.",
			Computed:            true,
		},
		"is_usable": schema.BoolAttribute{
			MarkdownDescription: "Whether the server passed Coolify's validation and can run resources.",
			Computed:            true,
		},
	}
	idDescription := "ID of the machine at " + k.title + "."
	if k.stringID {
		attrs[k.machineID] = schema.StringAttribute{
			MarkdownDescription: idDescription, Computed: true,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		}
	} else {
		attrs[k.machineID] = schema.Int64Attribute{
			MarkdownDescription: idDescription, Computed: true,
			PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
		}
	}
	if k.deleteFromProvider {
		attrs["delete_from_provider"] = schema.BoolAttribute{
			MarkdownDescription: "Delete the machine at " + k.title + " when Terraform destroys the server. Default: `true`. This needs the `deploy` " +
				"permission of the API token (403 without it); `false` removes the server from Coolify only and keeps the machine (and its bill). " +
				"Coolify deletes the machine in the background after it answers, with the cloud token: when the same apply destroys " +
				"the `coolify_cloud_token` too, Terraform waits 30 seconds before it deletes the token, so that Coolify still finds it.",
			Optional: true,
			Computed: true,
			Default:  booldefault.StaticBool(true),
		}
	}
	if k.cloudInit {
		attrs["cloud_init_script"] = schema.StringAttribute{
			MarkdownDescription: "Script that the machine runs at its first start: a shell script that starts with `#!`, or cloud-config YAML " +
				"(e.g. the `script` of a `coolify_cloud_init_script`). Needs the `deploy` permission. Terraform stores it in the state; " +
				"use `cloud_init_script_wo` to keep it out. " + createOnlyDescription,
			Optional:      true,
			Sensitive:     true,
			Validators:    []validator.String{stringvalidator.LengthAtLeast(1), stringvalidator.ConflictsWith(path.MatchRoot("cloud_init_script_wo"))},
			PlanModifiers: []planmodifier.String{createOnlyString()},
		}
		attrs["cloud_init_script_wo"] = schema.StringAttribute{
			MarkdownDescription: "The script like `cloud_init_script`, but write-only: Terraform never stores it in the plan or the state. " +
				"Needs `cloud_init_script_wo_version`.",
			Optional:   true,
			Sensitive:  true,
			WriteOnly:  true,
			Validators: []validator.String{stringvalidator.AlsoRequires(path.MatchRoot("cloud_init_script_wo_version"))},
		}
		attrs["cloud_init_script_wo_version"] = schema.Int64Attribute{
			MarkdownDescription: "Any number that you change together with `cloud_init_script_wo`. " + createOnlyDescription,
			Optional:            true,
			Validators:          []validator.Int64{int64validator.AlsoRequires(path.MatchRoot("cloud_init_script_wo"))},
			PlanModifiers:       []planmodifier.Int64{createOnlyInt64()},
		}
	}
	for name, a := range k.attributes {
		attrs[name] = a
	}
	deleteNote := "Destroy deletes the server in Coolify and the machine at " + k.title + " (`delete_from_provider`, needs the `deploy` permission)."
	if !k.deleteFromProvider {
		deleteNote = "**Destroy does not end the " + k.machine + "**: Coolify cannot cancel it, so destroy only removes the server from Coolify. Cancel the VPS in hPanel."
	}
	return schema.Schema{
		MarkdownDescription: "A server that Coolify buys at " + k.title + " (a " + k.machine + ", **this costs money**) and adds to the team with a " +
			"`coolify_private_key`. The machine fields (everything that the create takes) cannot change: a new value buys a new machine. " +
			"Name, description, role, proxy and key change in place. " + deleteNote + " Coolify refuses to delete a server that still has resources. " +
			"Coolify answers once the machine is ordered; its validation (`instant_validate`), Docker, the proxy and Sentinel follow in the background. " + k.notes,
		Attributes: attrs,
	}
}

func (r *cloudServerResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema()
}

// attrTypes are the types of the attributes, for building a state value.
func (r *cloudServerResource) attrTypes() map[string]attr.Type {
	out := map[string]attr.Type{}
	for name, attribute := range r.schema().Attributes {
		out[name] = attribute.GetType()
	}
	return out
}

func (r *cloudServerResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	if r.kind.validate == nil {
		return
	}
	config := common.ValuesFrom(ctx, req.Config.Get, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		r.kind.validate(config, &resp.Diagnostics)
	}
}

func (r *cloudServerResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return // The provider is not configured yet (e.g. during validation).
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. Please report this issue.", req.ProviderData))
		return
	}
	r.client = c
}

func (r *cloudServerResource) title() string { return r.kind.title + " server" }

func (r *cloudServerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	var cloudInit *string
	if r.kind.cloudInit {
		var d diag.Diagnostics
		cloudInit, d = common.SecretToSend(ctx, req.Config, "cloud_init_script", plan.Str("cloud_init_script"), types.StringNull(),
			plan.Int64("cloud_init_script_wo_version"), types.Int64Null(), true)
		resp.Diagnostics.Append(d...)
	}
	body := r.kind.request(ctx, plan, client.CloudServerBase{
		CloudProviderTokenUUID: plan.Str("cloud_token_uuid").ValueString(),
		Name:                   common.KnownStringPointer(plan.Str("name")),
		PrivateKeyUUID:         plan.Str("private_key_uuid").ValueString(),
		InstantValidate:        common.KnownBoolPointer(plan.Bool("instant_validate")),
	}, cloudInit, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.CreateCloudServer(ctx, r.kind.name, body)
	if err != nil {
		resp.Diagnostics.AddError("Error creating "+r.title(), err.Error())
		return
	}

	// The machine is bought. Save it before anything else can fail, with the values that only the
	// read-back knows as null (a state holds no unknown values). From here on a failure is only a
	// warning: an error would taint the server, and the next apply would buy a new machine. The next
	// refresh reads what is missing, and the next apply sends what did not reach Coolify.
	attrTypes := r.attrTypes()
	saved := common.Values{}
	for name, v := range plan {
		saved[name] = v
		if !common.FullyKnown(v) {
			saved[name] = common.NullValue(ctx, attrTypes[name])
		}
	}
	saved["uuid"] = types.StringValue(created.UUID)
	saved["ip"] = ipValue(created.IP)
	saved[r.kind.machineID] = r.machineIDValue(created.HetznerServerID, created.DigitalOceanDropletID, created.VultrInstanceID, created.HostingerVirtualMachineID, saved[r.kind.machineID])
	r.setState(ctx, saved, &resp.State, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// The create takes no description, role or proxy: set them now.
	update := client.UpdateCloudServerRequest{
		Description: plan.Str("description").ValueStringPointer(),
		ServerRole:  common.KnownStringPointer(plan.Str("server_role")),
		ProxyType:   common.KnownStringPointer(plan.Str("proxy_type")),
	}
	if update.Description != nil || update.ServerRole != nil || update.ProxyType != nil {
		if err := r.client.UpdateCloudServer(ctx, created.UUID, update); err != nil {
			resp.Diagnostics.AddWarning(r.title()+" created, but not its description, role or proxy",
				err.Error()+"\n\nThe next apply sends them again.")
			return
		}
	}
	server, err := r.client.GetCloudServer(ctx, created.UUID)
	if err != nil {
		resp.Diagnostics.AddWarning(r.title()+" created, but reading it failed", err.Error()+"\n\nThe next refresh reads it again.")
		return
	}
	r.setState(ctx, r.stateFrom(server, plan), &resp.State, &resp.Diagnostics)
}

func (r *cloudServerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	uuid := state.Str("uuid").ValueString()
	server, err := r.client.GetCloudServer(ctx, uuid)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.title(), err.Error())
		return
	}
	if r.machineIDValue(server.HetznerServerID, server.DigitalOceanDropletID, server.VultrInstanceID, server.HostingerVirtualMachineID, nil) == nil {
		resp.Diagnostics.AddError("Not a "+r.title(), fmt.Sprintf("Server %s has no %s: Coolify did not buy it at %s. Use coolify_server for it.",
			uuid, r.kind.machineID, r.kind.title))
		return
	}
	r.setState(ctx, r.stateFrom(server, state), &resp.State, &resp.Diagnostics)
}

func (r *cloudServerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	uuid := state.Str("uuid").ValueString()

	// Only these fields reach Coolify; the others are create fields or only the provider's (an
	// import, cloud_token_uuid, delete_from_provider): they change in the state only.
	changed := func(name string) *string {
		if plan.Str(name).Equal(state.Str(name)) {
			return nil
		}
		return common.KnownStringPointer(plan.Str(name))
	}
	update := client.UpdateCloudServerRequest{
		Name:           changed("name"),
		Description:    plan.Str("description").ValueStringPointer(), // null clears the description
		PrivateKeyUUID: changed("private_key_uuid"),
		ServerRole:     changed("server_role"),
		ProxyType:      changed("proxy_type"),
	}
	if update.Name != nil || !plan.Str("description").Equal(state.Str("description")) || update.PrivateKeyUUID != nil ||
		update.ServerRole != nil || update.ProxyType != nil {
		if plan.Bool("instant_validate").ValueBool() {
			update.InstantValidate = plan.Bool("instant_validate").ValueBoolPointer()
		}
		if err := r.client.UpdateCloudServer(ctx, uuid, update); err != nil {
			resp.Diagnostics.AddError("Error updating "+r.title(), err.Error())
			return
		}
	}
	server, err := r.client.GetCloudServer(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.title()+" after update", err.Error())
		return
	}
	r.setState(ctx, r.stateFrom(server, plan), &resp.State, &resp.Diagnostics)
}

func (r *cloudServerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// After an import no apply has set delete_from_provider: null is its default, true.
	fromProvider := r.kind.deleteFromProvider && !state.Bool("delete_from_provider").Equal(types.BoolValue(false))
	err := r.client.DeleteCloudServer(ctx, state.Str("uuid").ValueString(), fromProvider)
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting "+r.title(), err.Error())
		return
	}
	if fromProvider && err == nil {
		r.client.NoteCloudServerDelete(state.Str("cloud_token_uuid").ValueString())
	}
	if !r.kind.deleteFromProvider && err == nil {
		resp.Diagnostics.AddWarning("The "+r.kind.machine+" still exists",
			fmt.Sprintf("Coolify removed the server, but it cannot cancel the %s (id %s). Cancel it in hPanel, or it stays billed.",
				r.kind.machine, state[r.kind.machineID]))
	}
}

func (r *cloudServerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
}

var _ resource.ResourceWithMoveState = &cloudServerResource{}

// MoveState takes the server from coolify-terraform's coolify_server_<cloud> (`moved {}` blocks,
// docs-src/internal/migration.md). The cloud token does not move: without it the state is that of an import,
// so the configured machine fields are taken without a replace (a replace would buy a new machine).
func (r *cloudServerResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_server_" + r.kind.name,
		Copy: map[string]string{"uuid": "uuid"}, Optional: map[string]string{"private_key_uuid": "private_key_uuid"}})
}

// setState writes the values as the state.
func (r *cloudServerResource) setState(ctx context.Context, v common.Values, state *tfsdk.State, diags *diag.Diagnostics) {
	obj, d := types.ObjectValue(r.attrTypes(), v)
	diags.Append(d...)
	if !diags.HasError() {
		diags.Append(state.Set(ctx, obj)...)
	}
}

// stateFrom maps the GET answer to the state. Coolify does not return the create fields, the cloud
// token, the private key uuid or instant_validate: they come from prior (the plan or the state).
func (r *cloudServerResource) stateFrom(s *client.CloudServer, prior common.Values) common.Values {
	out := common.Values{}
	for name, v := range prior {
		out[name] = v
	}
	if r.kind.cloudInit {
		out["cloud_init_script_wo"] = types.StringNull()
	}
	description := types.StringNull()
	if s.Description != nil && *s.Description != "" {
		description = types.StringValue(*s.Description)
	}
	out["uuid"] = types.StringValue(s.UUID)
	out["name"] = types.StringValue(s.Name)
	out["description"] = description
	out["ip"] = ipValue(s.IP)
	out["server_role"] = common.EmptyIsNull(s.Settings.ServerRole)
	out["proxy_type"] = common.EmptyIsNull(s.Proxy.Type)
	out["is_reachable"] = types.BoolValue(s.Settings.IsReachable)
	out["is_usable"] = types.BoolValue(s.Settings.IsUsable)
	out[r.kind.machineID] = r.machineIDValue(s.HetznerServerID, s.DigitalOceanDropletID, s.VultrInstanceID, s.HostingerVirtualMachineID, prior[r.kind.machineID])
	return out
}

// machineIDValue returns the id of the machine at this kind's cloud, or fallback when Coolify did
// not send it.
func (r *cloudServerResource) machineIDValue(hetzner, digitalOcean *int64, vultr *string, hostinger *int64, fallback attr.Value) attr.Value {
	id := map[string]*int64{"hetzner": hetzner, "digitalocean": digitalOcean, "hostinger": hostinger}[r.kind.name]
	switch {
	case r.kind.stringID && vultr != nil && *vultr != "":
		return types.StringValue(*vultr)
	case !r.kind.stringID && id != nil:
		return types.Int64Value(*id)
	}
	return fallback
}

// ipValue maps Coolify's placeholder address to null.
func ipValue(ip string) types.String {
	if slices.Contains(placeholderIPs, ip) {
		return types.StringNull()
	}
	return common.EmptyIsNull(ip)
}
