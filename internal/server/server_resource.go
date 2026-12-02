package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/coollabsio/coolify-terraform/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &serverResource{}
	_ resource.ResourceWithConfigure   = &serverResource{}
	_ resource.ResourceWithImportState = &serverResource{}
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
			},
			"port": schema.Int64Attribute{
				MarkdownDescription: "SSH port. Default: `22`.",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(22),
				Validators:          []validator.Int64{int64validator.Between(1, 65535)},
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
		},
	}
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
	for _, v := range []*types.String{&plan.ProxyType, &plan.ServerRole} {
		if v.IsUnknown() {
			*v = types.StringNull()
		}
	}
	plan.IsReachable, plan.IsUsable = types.BoolNull(), types.BoolNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	server, err := r.client.GetServer(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading server after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, serverToModel(server, plan))...)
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
	resp.Diagnostics.Append(resp.State.Set(ctx, serverToModel(server, state))...)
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
	resp.Diagnostics.Append(resp.State.Set(ctx, serverToModel(server, plan))...)
}

func (r *serverResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state serverResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteServer(ctx, state.UUID.ValueString())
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
	return ""
}

func (r *serverResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
}

var _ resource.ResourceWithMoveState = &serverResource{}

// MoveState takes the server from the community providers (`moved {}` blocks, docs-src/internal/plan/13-migration.md).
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
// description is null, as for projects.
func serverToModel(s *client.Server, prior serverResourceModel) serverResourceModel {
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
	}
}
