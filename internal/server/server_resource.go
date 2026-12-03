package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
	"strings"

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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &serverResource{}
	_ resource.ResourceWithConfigure   = &serverResource{}
	_ resource.ResourceWithImportState = &serverResource{}
	_ resource.ResourceWithModifyPlan  = &serverResource{}
)

// NewServerResource returns the coolify_server resource.
func NewServerResource() resource.Resource {
	return &serverResource{}
}

type serverResource struct {
	client *client.Client
}

type serverResourceModel struct {
	UUID            types.String `tfsdk:"uuid"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	IP              types.String `tfsdk:"ip"`
	Port            types.Int64  `tfsdk:"port"`
	User            types.String `tfsdk:"user"`
	PrivateKeyUUID  types.String `tfsdk:"private_key_uuid"`
	ProxyType       types.String `tfsdk:"proxy_type"`
	ServerRole      types.String `tfsdk:"server_role"`
	InstantValidate types.Bool   `tfsdk:"instant_validate"`
	IsReachable     types.Bool   `tfsdk:"is_reachable"`
	IsUsable        types.Bool   `tfsdk:"is_usable"`

	ConcurrentBuilds                         types.Int64  `tfsdk:"concurrent_builds"`
	DynamicTimeout                           types.Int64  `tfsdk:"dynamic_timeout"`
	DeploymentQueueLimit                     types.Int64  `tfsdk:"deployment_queue_limit"`
	ServerDiskUsageNotificationThreshold     types.Int64  `tfsdk:"server_disk_usage_notification_threshold"`
	ServerDiskUsageCheckFrequency            types.String `tfsdk:"server_disk_usage_check_frequency"`
	ServerDiskUsageNotificationIntervalHours types.Int64  `tfsdk:"server_disk_usage_notification_interval_hours"`
	ConnectionTimeout                        types.Int64  `tfsdk:"connection_timeout"`
	ServerTimezone                           types.String `tfsdk:"server_timezone"`
	BackupCompressionCPUPercentage           types.Int64  `tfsdk:"backup_compression_cpu_percentage"`
	WildcardDomain                           types.String `tfsdk:"wildcard_domain"`
	PublicIPv4                               types.String `tfsdk:"public_ipv4"`
	PublicIPv6                               types.String `tfsdk:"public_ipv6"`
	IsTerminalEnabled                        types.Bool   `tfsdk:"is_terminal_enabled"`

	SSHHostKey   types.String `tfsdk:"ssh_host_key"`
	RemoveSSHKey types.Bool   `tfsdk:"remove_ssh_key"`
}

// ValidationPatterns::SERVER_USERNAME_PATTERN. Coolify removes other characters from the user.
var serverUserPattern = regexp.MustCompile(`^[a-zA-Z0-9_.][a-zA-Z0-9._-]*$`)

func (r *serverResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server"
}

func (r *serverResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A server that Coolify manages over SSH with a `coolify_private_key`. " +
			"Coolify checks the SSH connection only when the server is validated (`instant_validate` or the Coolify UI). " +
			"Coolify refuses to delete a server that still has resources (applications, databases, services), and the server it runs on (`localhost`) " +
			"can be imported and changed but not deleted.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the server, set by Coolify.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the server. Coolify requires 3 to 255 characters: letters, numbers, spaces and `- _ . / @ & ( ) # , : +`.",
				Required:            true,
				Validators: common.NameRules(stringvalidator.RegexMatches(regexp.MustCompile(`^[^\x00-\x1F\x7F]*$`),
					"must not contain control characters such as tabs or line breaks")),
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description of the server, up to 255 characters: letters, numbers, spaces and `- _ . , ! ? ( ) ' \" + = * / @ &`. " +
					"Omit it for no description (`\"\"` is not allowed).",
				Optional:   true,
				Validators: common.DescriptionRules(),
			},
			"ip": schema.StringAttribute{
				MarkdownDescription: "IP address or host name that Coolify connects to over SSH. An IPv6 address must be in its short lower-case form without brackets " +
					"(e.g. `2a01:4f8::1`), as Coolify stores it. No other server may use the same address and port.",
				Required:   true,
				Validators: []validator.String{common.Trimmed(), common.CanonicalIPv6{}},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.StringRequest,
					resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
					resp.RequiresReplace = hasHostKey(ctx, req.Plan, &resp.Diagnostics)
				}, hostKeyAddressDescription, hostKeyAddressDescription)},
			},
			"port": schema.Int64Attribute{
				MarkdownDescription: "SSH port. Default: `22`.",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(22),
				Validators:          []validator.Int64{int64validator.Between(1, 65535)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.Int64Request,
					resp *int64planmodifier.RequiresReplaceIfFuncResponse) {
					resp.RequiresReplace = hasHostKey(ctx, req.Plan, &resp.Diagnostics)
				}, hostKeyAddressDescription, hostKeyAddressDescription)},
			},
			"user": schema.StringAttribute{
				MarkdownDescription: "SSH user: letters, numbers and `. _ -`. Default: `root`. Another user needs passwordless sudo on the server.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("root"),
				Validators: []validator.String{
					common.NotZero(),
					stringvalidator.RegexMatches(serverUserPattern, "must contain only letters, numbers and . _ - (and not start with -)"),
				},
			},
			"private_key_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the `coolify_private_key` that Coolify uses for SSH. Coolify does not return it, " +
					"so a change made outside Terraform does not show in the plan.",
				Required: true,
			},
			"proxy_type": schema.StringAttribute{
				MarkdownDescription: "Proxy that Coolify runs on the server: `TRAEFIK` (Coolify's default), `CADDY`, `NGINX` or `NONE`. " +
					"Changing it later starts the new proxy, so the API token then needs the `deploy` permission.",
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.OneOf("TRAEFIK", "CADDY", "NGINX", "NONE"),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"server_role": schema.StringAttribute{
				MarkdownDescription: "What the server is for: `both` (Coolify's default: build and run), `build` (builds only; a server with resources cannot become one) " +
					"or `deployment` (runs only; needs a build server in the team that Coolify has validated: reachable and usable).",
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.OneOf("both", "build", "deployment"),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"instant_validate": schema.BoolAttribute{
				MarkdownDescription: "Validate the server after create, and after every update while it is `true`: Coolify connects over SSH and checks Docker. " +
					"The validation runs in the background; `is_reachable` and `is_usable` show the result on a later refresh.",
				Optional: true,
			},
			"is_reachable": schema.BoolAttribute{
				MarkdownDescription: "Whether Coolify reached the server over SSH at its last check.",
				Computed:            true,
			},
			"is_usable": schema.BoolAttribute{
				MarkdownDescription: "Whether the server passed Coolify's validation and can run resources.",
				Computed:            true,
			},
			"concurrent_builds": settingInt64("How many deployments Coolify builds on the server at the same time. Coolify's default: `2`.",
				int64validator.AtLeast(1)),
			"dynamic_timeout": settingInt64("Deployment timeout in seconds. Coolify's default: `3600`.", int64validator.AtLeast(1)),
			"deployment_queue_limit": settingInt64("How many deployments can wait in the queue of the server. Coolify's default: `25`.",
				int64validator.AtLeast(1)),
			"server_disk_usage_notification_threshold": settingInt64("Disk usage in percent from which Coolify sends a notification. "+
				"Coolify's default: `80`.", int64validator.Between(1, 100)),
			"server_disk_usage_check_frequency": schema.StringAttribute{
				MarkdownDescription: "When Coolify checks the disk usage: a cron expression (e.g. `0 23 * * *`, Coolify's default) or " +
					"`every_minute`, `hourly`, `daily`, `weekly`, `monthly`, `yearly`. Coolify stores it as written.",
				Optional:      true,
				Computed:      true,
				Validators:    []validator.String{common.Trimmed(), common.Frequency()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"server_disk_usage_notification_interval_hours": settingInt64("Minimum hours between two notifications about high disk usage. "+
				"Coolify's default: `24`.", int64validator.Between(1, 720)),
			"connection_timeout": settingInt64("SSH connection timeout in seconds. Coolify's default: `10`.", int64validator.Between(1, 300)),
			"server_timezone": schema.StringAttribute{
				MarkdownDescription: "Timezone of the server, e.g. `Europe/Berlin`. Scheduled tasks and backups on the server use it. " +
					"Coolify's default: `UTC`.",
				Optional:      true,
				Computed:      true,
				Validators:    []validator.String{common.Timezone()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"backup_compression_cpu_percentage": settingInt64("Maximum CPU in percent that the compression of backups uses: `25`, `50`, `75` "+
				"or `100`. Coolify's default: `25`.", int64validator.OneOf(25, 50, 75, 100)),
			"wildcard_domain": schema.StringAttribute{
				MarkdownDescription: "URL from which Coolify makes the domains of new applications on the server, e.g. `https://example.com` " +
					"gives `https://<random>.example.com`. Omit it for none.",
				Optional:   true,
				Validators: []validator.String{common.URL()},
			},
			"public_ipv4": schema.StringAttribute{
				MarkdownDescription: "Public IPv4 address that DNS checks and DNS records use instead of `ip`, for a server that Coolify reaches " +
					"over a private network. Omit it to use `ip`. Coolify ignores it for the server it runs on (`localhost`). Needs Coolify v4.7 or newer.",
				Optional:   true,
				Validators: []validator.String{publicIP{v6: false}},
			},
			"public_ipv6": schema.StringAttribute{
				MarkdownDescription: "Public IPv6 address, like `public_ipv4`, in its short lower-case form (e.g. `2a01:4f8::1`). " +
					"Needs Coolify v4.7 or newer.",
				Optional:   true,
				Validators: []validator.String{publicIP{v6: true}},
			},
			"is_terminal_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the Coolify UI may open a terminal on the server and in its containers. Coolify's default: `true`.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"ssh_host_key": schema.StringAttribute{
				MarkdownDescription: "SSH host key(s) of the server that Coolify trusts: public key lines (e.g. the content of " +
					"`/etc/ssh/ssh_host_ed25519_key.pub`) or `known_hosts` lines. Coolify keeps only the `type base64` part of each key. " +
					"Omit it to let Coolify trust the key that the server sends on the first connection. Coolify takes the key only when it " +
					"creates the server: a change of the keys (not of the comments or the form) makes Terraform destroy and recreate the server, " +
					"and so does a change of `ip` or `port` while it is set, because Coolify then forgets the key. When you remove it from the " +
					"configuration, Coolify keeps the key. Needs Coolify v4.7 or newer.",
				Optional:   true,
				Validators: []validator.String{common.SSHHostKeys()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.StringRequest,
					resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
					resp.RequiresReplace = req.PlanValue.IsUnknown() || (!req.PlanValue.IsNull() &&
						common.NormalizeSSHHostKeys(req.PlanValue.ValueString()) != common.NormalizeSSHHostKeys(req.StateValue.ValueString()))
				}, "A change of the keys makes Terraform destroy and recreate the server.",
					"A change of the keys makes Terraform destroy and recreate the server.")},
			},
			"remove_ssh_key": schema.BoolAttribute{
				MarkdownDescription: "Whether a destroy (also a replace) first removes the public key of `private_key_uuid` from " +
					"`~/.ssh/authorized_keys` of the SSH user on the server. Coolify keeps the key when another server of the same user uses it " +
					"on the same host. When Coolify cannot remove the key, it does not delete the server. Default: `false`. " +
					"Changing it changes only the state; the value in the state at the destroy counts. `true` needs Coolify v4.7 or newer.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
			},
		},
	}
}

// hostKeyAddressDescription explains the replace of ip and port: Coolify forgets the pinned host key
// when the address or the port changes (Server.php#L200-L203), and only the create takes a key.
const hostKeyAddressDescription = "With an ssh_host_key, a change replaces the server: Coolify forgets the host key of the old address."

// hasHostKey reports whether the plan has an ssh_host_key (unknown counts).
func hasHostKey(ctx context.Context, plan tfsdk.Plan, diags *diag.Diagnostics) bool {
	var key types.String
	diags.Append(plan.GetAttribute(ctx, path.Root("ssh_host_key"), &key)...)
	return !key.IsNull()
}

// settingInt64 is a setting that Coolify gives a default: Optional + Computed, and it keeps its
// last value when it is removed from the configuration.
func settingInt64(description string, validators ...validator.Int64) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: description,
		Optional:            true,
		Computed:            true,
		Validators:          validators,
		PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
	}
}

// publicIP copies Laravel's ipv4 or ipv6 rule and refuses a form that Coolify changes:
// normalizeIpAddress() stores the short lower-case form of an IPv6 address.
type publicIP struct{ v6 bool }

func (v publicIP) Description(context.Context) string {
	if v.v6 {
		return "must be an IPv6 address in its short lower-case form"
	}
	return "must be an IPv4 address"
}

func (v publicIP) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v publicIP) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	addr, err := netip.ParseAddr(value)
	if err != nil || addr.Zone() != "" || addr.Is4() == v.v6 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid IP address", fmt.Sprintf("Coolify refuses %q: the value %s.", value, v.Description(ctx)))
	} else if addr.String() != value {
		resp.Diagnostics.AddAttributeError(req.Path, "IPv6 address not in short form",
			fmt.Sprintf("Coolify stores %q as %q. Use %q in the configuration.", value, addr, addr))
	}
}

// ModifyPlan refuses the public IPs, the host key and remove_ssh_key = true before Coolify v4.7,
// which does not know them (it ignores remove_ssh_key).
func (r *serverResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	common.RequireAttributeVersions(ctx, r.client, "coolify_server", req.Config, []common.VersionedAttribute{
		{Name: "public_ipv4", Minimum: "4.7.0"}, {Name: "public_ipv6", Minimum: "4.7.0"}, {Name: "ssh_host_key", Minimum: "4.7.0"},
		{Name: "remove_ssh_key", Minimum: "4.7.0", Needs: func(v attr.Value) bool {
			b, ok := v.(types.Bool)
			return ok && b.ValueBool()
		}},
	}, &resp.Diagnostics)
}

// settings are the fields of the plan that only the update endpoint takes. Unknown and null
// values of the settings with a default are left out (Coolify keeps its value). The wildcard
// domain is always sent (null removes it); the public IPs only when they are set or prior has them,
// because Coolify before v4.7 refuses them. prior is nil on create.
func (m serverResourceModel) settings(prior *serverResourceModel) map[string]any {
	out := map[string]any{}
	for name, v := range map[string]types.Int64{
		"concurrent_builds": m.ConcurrentBuilds, "dynamic_timeout": m.DynamicTimeout, "deployment_queue_limit": m.DeploymentQueueLimit,
		"server_disk_usage_notification_threshold":      m.ServerDiskUsageNotificationThreshold,
		"server_disk_usage_notification_interval_hours": m.ServerDiskUsageNotificationIntervalHours,
		"connection_timeout":                            m.ConnectionTimeout, "backup_compression_cpu_percentage": m.BackupCompressionCPUPercentage,
	} {
		if p := common.KnownInt64Pointer(v); p != nil {
			out[name] = *p
		}
	}
	if !m.IsTerminalEnabled.IsNull() && !m.IsTerminalEnabled.IsUnknown() {
		out["is_terminal_enabled"] = m.IsTerminalEnabled.ValueBool()
	}
	for name, v := range map[string]types.String{
		"server_disk_usage_check_frequency": m.ServerDiskUsageCheckFrequency, "server_timezone": m.ServerTimezone,
	} {
		if p := common.KnownStringPointer(v); p != nil {
			out[name] = *p
		}
	}
	if prior != nil || !m.WildcardDomain.IsNull() {
		out["wildcard_domain"] = m.WildcardDomain.ValueStringPointer()
	}
	var was serverResourceModel // null public IPs on create
	if prior != nil {
		was = *prior
	}
	for name, v := range map[string][2]types.String{"public_ipv4": {m.PublicIPv4, was.PublicIPv4}, "public_ipv6": {m.PublicIPv6, was.PublicIPv6}} {
		if !v[0].IsNull() || !v[1].IsNull() {
			out[name] = v[0].ValueStringPointer()
		}
	}
	return out
}

func (r *serverResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *serverResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan serverResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	uuid, err := r.client.CreateServer(ctx, client.CreateServerRequest{
		Name:            plan.Name.ValueString(),
		Description:     plan.Description.ValueStringPointer(),
		IP:              plan.IP.ValueString(),
		Port:            plan.Port.ValueInt64(),
		User:            plan.User.ValueString(),
		PrivateKeyUUID:  plan.PrivateKeyUUID.ValueString(),
		ServerRole:      common.KnownStringPointer(plan.ServerRole),
		InstantValidate: plan.InstantValidate.ValueBool(),
		ProxyType:       common.KnownStringPointer(plan.ProxyType),
		SSHHostKey:      plan.SSHHostKey.ValueStringPointer(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating server", err.Error())
		return
	}
	if uuid == "" {
		resp.Diagnostics.AddError("Error creating server", "Coolify answered without the uuid of the new server.")
		return
	}

	// The server exists now. Save it before the read-back: if that fails, Terraform keeps the
	// server (tainted, replaced on the next apply) instead of losing track of it. A state holds
	// no unknown values, so the values that only the read-back knows are null until then.
	plan.UUID = types.StringValue(uuid)
	saved := plan
	for _, v := range []*types.String{&saved.ProxyType, &saved.ServerRole, &saved.ServerDiskUsageCheckFrequency, &saved.ServerTimezone} {
		if v.IsUnknown() {
			*v = types.StringNull()
		}
	}
	for _, v := range []*types.Int64{&saved.ConcurrentBuilds, &saved.DynamicTimeout, &saved.DeploymentQueueLimit,
		&saved.ServerDiskUsageNotificationThreshold, &saved.ServerDiskUsageNotificationIntervalHours, &saved.ConnectionTimeout,
		&saved.BackupCompressionCPUPercentage} {
		if v.IsUnknown() {
			*v = types.Int64Null()
		}
	}
	saved.IsReachable, saved.IsUsable = types.BoolNull(), types.BoolNull()
	if saved.IsTerminalEnabled.IsUnknown() {
		saved.IsTerminalEnabled = types.BoolNull()
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, saved)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create does not take the settings: they follow in a PATCH.
	if settings := plan.settings(nil); len(settings) > 0 {
		if err := r.client.UpdateServerSettings(ctx, uuid, settings); err != nil {
			resp.Diagnostics.AddError("Error setting the server settings after create", err.Error())
			return
		}
	}

	server, err := r.client.GetServer(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading server after create", err.Error())
		return
	}
	checkPublicIPs(server, plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, serverToModel(server, plan, false))...)
}

func (r *serverResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state serverResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	server, err := r.client.GetServer(ctx, state.UUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading server", err.Error())
		return
	}
	// After an import, the state takes the host key that Coolify got with the create.
	imported, diags := req.Private.GetKey(ctx, importedKey)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, importedKey, nil)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, serverToModel(server, state, imported != nil))...)
}

func (r *serverResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state serverResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	uuid := state.UUID.ValueString()
	err := r.client.UpdateServer(ctx, uuid, client.UpdateServerRequest{
		Name:            plan.Name.ValueString(),
		Description:     plan.Description.ValueStringPointer(), // null clears the description
		IP:              plan.IP.ValueString(),
		Port:            plan.Port.ValueInt64(),
		User:            plan.User.ValueString(),
		PrivateKeyUUID:  plan.PrivateKeyUUID.ValueString(),
		ServerRole:      common.KnownStringPointer(plan.ServerRole),
		InstantValidate: plan.InstantValidate.ValueBool(),
		ProxyType:       common.KnownStringPointer(plan.ProxyType),
		Settings:        plan.settings(&state),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating server", err.Error())
		return
	}

	server, err := r.client.GetServer(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading server after update", err.Error())
		return
	}
	checkPublicIPs(server, plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, serverToModel(server, plan, false))...)
}

// checkPublicIPs explains a public IP that Coolify did not save: it ignores them for the server it
// runs on (ServersController.php#L937-L940).
func checkPublicIPs(s *client.Server, plan serverResourceModel, diags *diag.Diagnostics) {
	for name, v := range map[string][2]*string{
		"public_ipv4": {plan.PublicIPv4.ValueStringPointer(), s.Settings.PublicIPv4},
		"public_ipv6": {plan.PublicIPv6.ValueStringPointer(), s.Settings.PublicIPv6},
	} {
		if v[0] != nil && v[1] == nil {
			diags.AddAttributeError(path.Root(name), "Public IP not saved",
				"Coolify ignores public_ipv4 and public_ipv6 for the server it runs on (localhost), which uses the public IPs of "+
					"the instance settings. Remove "+name+" from the configuration.")
		}
	}
}

func (r *serverResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state serverResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteServer(ctx, state.UUID.ValueString(), state.RemoveSSHKey.ValueBool())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting server", err.Error()+deleteHint(err))
	}
}

// deleteHint explains Coolify's refusal to delete a server with resources: its message names the
// API's force option, which the provider never uses (ServersController.php#L1086-L1089).
func deleteHint(err error) string {
	var apiErr *client.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusBadRequest && strings.HasPrefix(apiErr.Message, "Server has resources.") {
		return "\n\nThe provider never deletes the applications, databases and services of a server together with it. Delete them " +
			"first (in Terraform or in Coolify); the coolify_server_resources data source lists them."
	}
	if errors.As(err, &apiErr) && strings.HasPrefix(apiErr.Message, "The SSH key was not removed from the server") {
		return "\n\nTo delete the server and keep the key on it, set remove_ssh_key = false and apply before the destroy."
	}
	return ""
}

// importedKey marks a state that an import made, in the private state, until the first Read.
const importedKey = "imported"

func (r *serverResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, importedKey, []byte("true"))...)
}

var _ resource.ResourceWithMoveState = &serverResource{}

// MoveState takes the server from the community providers (`moved {}` blocks, docs-src/internal/migration.md).
// Coolify does not return the private key uuid, so it comes from their state too.
func (r *serverResource) MoveState(ctx context.Context) []resource.StateMover {
	key := map[string]string{"private_key_uuid": "private_key_uuid"}
	return common.MoveFrom(
		common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_server", Copy: map[string]string{"uuid": "uuid"}, Optional: key},
		common.MoveSource{Provider: common.SierraJCProvider, Type: "coolify_server", Copy: map[string]string{"uuid": "uuid"}, Optional: key},
	)
}

// serverToModel maps the API answer to the Terraform model. Coolify does not return the private
// key uuid or instant_validate, so they come from prior (the plan or the state). An empty
// description is null, as for projects. imported: prior is the state of an import.
func serverToModel(s *client.Server, prior serverResourceModel, imported bool) serverResourceModel {
	description := types.StringNull()
	if s.Description != nil && *s.Description != "" {
		description = types.StringValue(*s.Description)
	}
	return serverResourceModel{
		UUID:            types.StringValue(s.UUID),
		Name:            types.StringValue(s.Name),
		Description:     description,
		IP:              types.StringValue(s.IP),
		Port:            types.Int64Value(s.Port),
		User:            types.StringValue(s.User),
		PrivateKeyUUID:  prior.PrivateKeyUUID,
		ProxyType:       common.EmptyIsNull(s.Proxy.Type),
		ServerRole:      common.EmptyIsNull(s.Settings.ServerRole),
		InstantValidate: prior.InstantValidate,
		IsReachable:     types.BoolValue(s.Settings.IsReachable),
		IsUsable:        types.BoolValue(s.Settings.IsUsable),

		ConcurrentBuilds:                         types.Int64Value(s.Settings.ConcurrentBuilds),
		DynamicTimeout:                           types.Int64Value(s.Settings.DynamicTimeout),
		DeploymentQueueLimit:                     types.Int64Value(s.Settings.DeploymentQueueLimit),
		ServerDiskUsageNotificationThreshold:     types.Int64Value(s.Settings.ServerDiskUsageNotificationThreshold),
		ServerDiskUsageCheckFrequency:            types.StringValue(s.Settings.ServerDiskUsageCheckFrequency),
		ServerDiskUsageNotificationIntervalHours: types.Int64Value(s.Settings.ServerDiskUsageNotificationIntervalHours),
		ConnectionTimeout:                        types.Int64Value(s.Settings.ConnectionTimeout),
		ServerTimezone:                           types.StringValue(s.Settings.ServerTimezone),
		BackupCompressionCPUPercentage:           types.Int64Value(s.Settings.BackupCompressionCPUPercentage),
		WildcardDomain:                           types.StringPointerValue(s.Settings.WildcardDomain),
		PublicIPv4:                               types.StringPointerValue(s.Settings.PublicIPv4),
		PublicIPv6:                               types.StringPointerValue(s.Settings.PublicIPv6),
		IsTerminalEnabled:                        types.BoolValue(s.Settings.IsTerminalEnabled),

		SSHHostKey:   sshHostKeyState(s, prior.SSHHostKey, imported),
		RemoveSSHKey: types.BoolValue(prior.RemoveSSHKey.ValueBool()), // null after an import: the default
	}
}

// sshHostKeyState returns the host key of the state. prior (the configured form) stays while it has
// the keys that Coolify pinned. Otherwise the state shows the key that Coolify got with the create
// or the host key reset (source "manual"), or null: a key that Coolify trusted at the first
// connection (source "tofu" or "upgrade") is not one that Terraform set. Without prior, the state
// shows a key only after an import.
func sshHostKeyState(s *client.Server, prior types.String, imported bool) types.String {
	pinned := ""
	if s.Settings.SSHHostKey != nil {
		pinned = *s.Settings.SSHHostKey
	}
	if !prior.IsNull() && !prior.IsUnknown() && common.NormalizeSSHHostKeys(prior.ValueString()) == pinned {
		return prior
	}
	if pinned != "" && (!prior.IsNull() || imported) && s.Settings.SSHHostKeySource != nil && *s.Settings.SSHHostKeySource == "manual" {
		return types.StringValue(pinned)
	}
	return types.StringNull()
}
