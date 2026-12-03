package server

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                     = &serverRegistryResource{}
	_ resource.ResourceWithConfigure        = &serverRegistryResource{}
	_ resource.ResourceWithImportState      = &serverRegistryResource{}
	_ resource.ResourceWithConfigValidators = &serverRegistryResource{}
)

// NewServerRegistryResource returns the coolify_server_registry resource.
func NewServerRegistryResource() resource.Resource {
	return &serverRegistryResource{}
}

type serverRegistryResource struct {
	client *client.Client
}

type serverRegistryResourceModel struct {
	ServerUUID types.String `tfsdk:"server_uuid"`
	Registry   types.String `tfsdk:"registry"`
	Username   types.String `tfsdk:"username"`
	Password   types.String `tfsdk:"password"`
	// PasswordWO is write-only: always null in the plan and the state, set only in the config.
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
}

var (
	// DockerRegistryLogins::REGISTRY_PATTERN: a host in lower case or a bracketed IPv6 address,
	// with an optional port.
	registryPattern = regexp.MustCompile(`^(?:[a-z0-9]([a-z0-9.-]*[a-z0-9])?|\[[0-9a-f:.]+\])(:[0-9]{1,5})?$`)
	// The username rule of ServerDockerRegistriesController::login.
	registryUsernamePattern = regexp.MustCompile(`^\S+$`)
)

func (r *serverRegistryResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_registry"
}

func (r *serverRegistryResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A Docker registry login of a server. Coolify runs `docker login` on the server over SSH and Docker saves the " +
			"credentials in the Docker config of the SSH user (`~/.docker/config.json`), which deployments use to pull private images and " +
			"to push built images. Creating and changing it needs a token with the `write` and `deploy` permissions, reading it a token " +
			"with `read:sensitive` (Coolify reads the Docker config of the server), destroying it the `delete` permission (`write` on Coolify v4.5); " +
			"the server must be validated and reachable. Destroying it runs `docker logout` on the server.",
		Attributes: map[string]schema.Attribute{
			"server_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the server. Changing it logs in on the other server.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"registry": schema.StringAttribute{
				MarkdownDescription: "Host of the registry in lower case, with an optional port and without scheme or path, e.g. `ghcr.io` or " +
					"`registry.example.com:5000`. Use `docker.io` for Docker Hub. Changing it creates a new login.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(255),
					stringvalidator.RegexMatches(registryPattern,
						"must be a registry host in lower case with an optional port, without scheme or path, e.g. ghcr.io or registry.example.com:5000"),
					stringvalidator.NoneOf("index.docker.io", "registry-1.docker.io", "registry.hub.docker.com"),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"username": schema.StringAttribute{
				MarkdownDescription: "User name at the registry, without spaces, up to 255 characters. Changing it logs in again.",
				Required:            true,
				Validators: []validator.String{common.Characters(1, 255),
					stringvalidator.RegexMatches(registryUsernamePattern, "must not contain spaces")},
			},
			"password": schema.StringAttribute{
				MarkdownDescription: "Password or access token, up to 20000 characters. Terraform stores it in the state; use `password_wo` to keep " +
					"it out. Set exactly one of the two. Changing it logs in again. Coolify never returns it, so a change outside Terraform does not show; " +
					"after an import the next apply logs in again.",
				Optional:   true,
				Sensitive:  true,
				Validators: []validator.String{stringvalidator.UTF8LengthBetween(1, 20000), common.Trimmed()},
			},
			"password_wo": schema.StringAttribute{
				MarkdownDescription: "The password like `password`, but write-only: Terraform never stores it in the plan or the state, so it can come " +
					"from an ephemeral value. Needs `password_wo_version`: change the version to log in with a new password.",
				Optional:  true,
				Sensitive: true,
				WriteOnly: true,
				Validators: []validator.String{stringvalidator.UTF8LengthBetween(1, 20000), common.Trimmed(),
					stringvalidator.AlsoRequires(path.MatchRoot("password_wo_version"))},
			},
			"password_wo_version": schema.Int64Attribute{
				MarkdownDescription: "Any number that you change together with `password_wo`: a new version logs in again. " +
					"After an import the next apply logs in again.",
				Optional:   true,
				Validators: []validator.Int64{int64validator.AlsoRequires(path.MatchRoot("password_wo"))},
			},
		},
	}
}

func (r *serverRegistryResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("password"), path.MatchRoot("password_wo")),
	}
}

func (r *serverRegistryResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// login runs docker login on the server with the username and the password of the plan (or
// password_wo of the configuration). The answer is only a message, so the plan is the new state.
func (r *serverRegistryResource) login(ctx context.Context, config tfsdk.Config, plan serverRegistryResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	password := plan.Password
	if password.IsNull() {
		diags.Append(config.GetAttribute(ctx, path.Root("password_wo"), &password)...)
		if diags.HasError() {
			return diags
		}
		if password.IsNull() {
			diags.AddAttributeError(path.Root("password"), "Missing password", "Set password or password_wo.")
			return diags
		}
	}
	err := r.client.LoginServerRegistry(ctx, plan.ServerUUID.ValueString(), client.LoginServerRegistryRequest{
		Registry: plan.Registry.ValueString(),
		Username: plan.Username.ValueString(),
		Password: password.ValueString(),
	})
	if err != nil {
		diags.AddError("Error logging in to the registry", err.Error())
	}
	return diags
}

func (r *serverRegistryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan serverRegistryResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.login(ctx, req.Config, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *serverRegistryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state serverRegistryResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	list, err := r.client.ListServerRegistries(ctx, state.ServerUUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // The server is gone, and its login with it.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading registry logins", err.Error())
		return
	}
	if list.Error != nil {
		// The server is not reachable: Coolify cannot tell whether the login is there.
		resp.Diagnostics.AddWarning("Registry login not checked",
			fmt.Sprintf("Coolify could not read the registry logins of server %s: %s The state keeps the login.", state.ServerUUID.ValueString(), *list.Error))
		return
	}
	for _, row := range list.Registries {
		if row.Registry != state.Registry.ValueString() || !row.LoggedIn {
			continue
		}
		if row.Username != nil { // a credential helper does not show the username
			state.Username = types.StringValue(*row.Username)
		}
		resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
		return
	}
	resp.State.RemoveResource(ctx) // Logged out outside Terraform; the plan logs in again.
}

func (r *serverRegistryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan serverRegistryResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Only username and the password can change in place: a new login replaces the saved one.
	resp.Diagnostics.Append(r.login(ctx, req.Config, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *serverRegistryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state serverRegistryResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.LogoutServerRegistry(ctx, state.ServerUUID.ValueString(), state.Registry.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error logging out from the registry", err.Error())
	}
}

// ImportState takes <server_uuid>/<registry>. The password is not known: the next apply logs in again.
func (r *serverRegistryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	serverUUID, registry, ok := strings.Cut(req.ID, "/")
	if !ok || serverUUID == "" || registry == "" || strings.Contains(registry, "/") {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected <server_uuid>/<registry>, got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("server_uuid"), serverUUID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("registry"), registry)...)
}

var _ resource.ResourceWithMoveState = &serverRegistryResource{}

// MoveState takes the login from coolify-terraform's coolify_server_docker_registry (`moved {}`
// blocks, docs-src/internal/migration.md). The password does not move: like after an import, the next apply
// logs in again.
func (r *serverRegistryResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_server_docker_registry",
		Copy: map[string]string{"server_uuid": "server_uuid", "registry": "registry"}})
}
