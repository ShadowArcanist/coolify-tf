package integration

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"time"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/coollabsio/coolify-terraform/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                     = &integrationTokenResource{}
	_ resource.ResourceWithConfigure        = &integrationTokenResource{}
	_ resource.ResourceWithImportState      = &integrationTokenResource{}
	_ resource.ResourceWithModifyPlan       = &integrationTokenResource{}
	_ resource.ResourceWithValidateConfig   = &integrationTokenResource{}
	_ resource.ResourceWithConfigValidators = &integrationTokenResource{}
)

// NewIntegrationTokenResource returns the coolify_integration_token resource.
func NewIntegrationTokenResource() resource.Resource {
	return &integrationTokenResource{}
}

type integrationTokenResource struct {
	client *client.Client
	// deleteWait is how long Delete tries again while Coolify answers 409 (a token that still manages
	// DNS records of a resource that Coolify deletes in the background).
	deleteWait time.Duration
}

type integrationTokenModel struct {
	UUID  types.String `tfsdk:"uuid"`
	Type  types.String `tfsdk:"type"`
	Name  types.String `tfsdk:"name"`
	Token types.String `tfsdk:"token"`
	// TokenWO is write-only: always null in the plan and the state.
	TokenWO        types.String `tfsdk:"token_wo"`
	TokenWOVersion types.Int64  `tfsdk:"token_wo_version"`
	Capabilities   types.Set    `tfsdk:"capabilities"`
	AutomaticDNS   types.Bool   `tfsdk:"automatic_dns"`
	ProxiedDNS     types.Bool   `tfsdk:"proxied_dns"`
	BaseURL        types.String `tfsdk:"base_url"`
	ClientID       types.String `tfsdk:"client_id"`
	Namespace      types.String `tfsdk:"namespace"`
	Timeout        types.Int64  `tfsdk:"timeout"`
}

// allowedCapabilities copies IntegrationToken::allowedCapabilities().
func allowedCapabilities(provider string) []string {
	if provider == "cloudflare" {
		return []string{"dns", "tunnel"}
	}
	return []string{"secrets"}
}

// defaultCapabilities copies the default of the controller's store(): dns for Cloudflare, secrets
// for the secret managers.
func defaultCapabilities(provider string) []string {
	if provider == "cloudflare" {
		return []string{"dns"}
	}
	return []string{"secrets"}
}

// connectionFields copies UpdateIntegrationToken::connectionFields(): settings that need the
// secret again when they change.
var connectionFields = map[string][]string{"infisical": {"base_url", "client_id"}, "vault": {"base_url", "namespace"}}

// dopplerToken copies the token rule of Doppler tokens (CreateIntegrationToken::rules()).
var dopplerToken = regexp.MustCompile(`^dp\.(st|sa)\.`)

func (r *integrationTokenResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_integration_token"
}

func (r *integrationTokenResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	trimmed := []validator.String{stringvalidator.LengthAtLeast(1), common.Trimmed()}
	notStored := " Coolify never returns it, so a change made outside Terraform does not show in the plan."
	resp.Schema = schema.Schema{
		MarkdownDescription: "A token of the team for a DNS provider (Cloudflare) or a secret manager (Doppler, Infisical, HashiCorp Vault). " +
			"Coolify checks the token with the provider before it stores it, and again when the token, the capabilities or the settings change: " +
			"the apply fails when the provider refuses it. A Cloudflare token gives Coolify the DNS zones it can access " +
			"(see the `coolify_dns_zone` data source). Needs a token of a team admin or owner. " +
			"Coolify refuses to delete a token that manages DNS records or that a resource uses as secret manager.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the token, set by Coolify.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Provider of the token (`provider` in the Coolify API): `cloudflare`, `doppler`, `infisical` or `vault`. " +
					"Changing it creates a new token.",
				Required:      true,
				Validators:    []validator.String{stringvalidator.OneOf("cloudflare", "doppler", "infisical", "vault")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the token, up to 255 characters.",
				Required:            true,
				Validators:          []validator.String{common.Characters(1, 255), common.Trimmed()},
			},
			"token": schema.StringAttribute{
				MarkdownDescription: "The secret: a Cloudflare API token, a Doppler service token or service account token (`dp.st.` or `dp.sa.`), " +
					"the client secret of an Infisical machine identity, or a Vault token. Set `token` or `token_wo`. " +
					"Terraform stores it in the state; use `token_wo` to keep it out." + notStored +
					" After an import the next apply sends it again.",
				Optional:   true,
				Sensitive:  true,
				Validators: append(slices.Clone(trimmed), stringvalidator.ConflictsWith(path.MatchRoot("token_wo"))),
			},
			"token_wo": schema.StringAttribute{
				MarkdownDescription: "Like `token`, but write-only: Terraform never stores it, so it can come from an ephemeral value. " +
					"Needs `token_wo_version`; change the version to send a new value.",
				Optional:   true,
				Sensitive:  true,
				WriteOnly:  true,
				Validators: append(slices.Clone(trimmed), stringvalidator.AlsoRequires(path.MatchRoot("token_wo_version"))),
			},
			"token_wo_version": schema.Int64Attribute{
				MarkdownDescription: "Any number that you change together with `token_wo`: a new version sends the value.",
				Optional:            true,
				Validators:          []validator.Int64{int64validator.AlsoRequires(path.MatchRoot("token_wo"))},
			},
			"capabilities": schema.SetAttribute{
				MarkdownDescription: "What Coolify may do with the token. Cloudflare: `dns` (manage DNS records) and `tunnel` (Cloudflare Tunnel, " +
					"needs `dns` too); default `[\"dns\"]`. Secret managers: `secrets`, the default.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Validators: []validator.Set{setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.OneOf("dns", "tunnel", "secrets"))},
			},
			"automatic_dns": schema.BoolAttribute{
				MarkdownDescription: "Cloudflare only: Coolify creates a DNS record when a domain in one of the token's zones is added " +
					"to a resource. Default: `true`.",
				Optional: true,
				Computed: true,
			},
			"proxied_dns": schema.BoolAttribute{
				MarkdownDescription: "Cloudflare only: Coolify creates new records proxied by Cloudflare (orange cloud), so the server's IP " +
					"address is not public. Default: `false`.",
				Optional: true,
				Computed: true,
			},
			"base_url": schema.StringAttribute{
				MarkdownDescription: "Infisical and Vault (required): the `http` or `https` URL of the server, e.g. `https://app.infisical.com`. " +
					"Coolify refuses local and private addresses. Changing it sends the token again." + notStored,
				Optional:   true,
				Validators: trimmed,
			},
			"client_id": schema.StringAttribute{
				MarkdownDescription: "Infisical only (required): the client ID of the machine identity. Changing it sends the token again." + notStored,
				Optional:            true,
				Validators:          trimmed,
			},
			"namespace": schema.StringAttribute{
				MarkdownDescription: "Vault only: the namespace (Vault Enterprise). Changing it sends the token again." + notStored,
				Optional:            true,
				Validators:          trimmed,
			},
			"timeout": schema.Int64Attribute{
				MarkdownDescription: "Infisical and Vault: seconds that Coolify waits for the server, 1 to 300." + notStored,
				Optional:            true,
				Validators:          []validator.Int64{int64validator.Between(1, 300)},
			},
		},
	}
}

func (r *integrationTokenResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("token"), path.MatchRoot("token_wo")),
	}
}

// ValidateConfig copies the rules that depend on the provider (CreateIntegrationToken::rules() and
// the controller's rules of metadata, automatic_dns and proxied_dns).
func (r *integrationTokenResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config integrationTokenModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.Type.IsNull() || config.Type.IsUnknown() {
		return
	}
	provider := config.Type.ValueString()
	notAllowed := func(name string, v attr.Value, allowedFor string) {
		if !v.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Attribute not allowed for this type",
				fmt.Sprintf("Coolify accepts %s only for a token of type %s, not %s.", name, allowedFor, provider))
		}
	}
	required := func(name string, v attr.Value) {
		if v.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Missing attribute", fmt.Sprintf("A token of type %s needs %s.", provider, name))
		}
	}

	if provider != "cloudflare" {
		notAllowed("automatic_dns", config.AutomaticDNS, "cloudflare")
		notAllowed("proxied_dns", config.ProxiedDNS, "cloudflare")
	}
	switch provider {
	case "infisical":
		required("base_url", config.BaseURL)
		required("client_id", config.ClientID)
		notAllowed("namespace", config.Namespace, "vault")
	case "vault":
		required("base_url", config.BaseURL)
		notAllowed("client_id", config.ClientID, "infisical")
	default:
		notAllowed("base_url", config.BaseURL, "infisical or vault")
		notAllowed("client_id", config.ClientID, "infisical")
		notAllowed("namespace", config.Namespace, "vault")
		notAllowed("timeout", config.Timeout, "infisical or vault")
	}

	if !config.Capabilities.IsNull() && common.FullyKnown(config.Capabilities) {
		var capabilities []string
		resp.Diagnostics.Append(config.Capabilities.ElementsAs(ctx, &capabilities, false)...)
		for _, c := range capabilities {
			if !slices.Contains(allowedCapabilities(provider), c) {
				resp.Diagnostics.AddAttributeError(path.Root("capabilities"), "Invalid capability",
					fmt.Sprintf("A token of type %s can have the capabilities %v, not %q.", provider, allowedCapabilities(provider), c))
			}
		}
		if slices.Contains(capabilities, "tunnel") && !slices.Contains(capabilities, "dns") {
			resp.Diagnostics.AddAttributeError(path.Root("capabilities"), "Invalid capabilities", "Cloudflare Tunnel also needs the DNS capability.")
		}
	}
	if provider == "doppler" {
		for name, token := range map[string]types.String{"token": config.Token, "token_wo": config.TokenWO} {
			if !token.IsNull() && !token.IsUnknown() && !dopplerToken.MatchString(token.ValueString()) {
				resp.Diagnostics.AddAttributeError(path.Root(name), "Invalid Doppler token",
					"A Doppler token is a service token (dp.st.…) or a service account token (dp.sa.…).")
			}
		}
	}
	if !config.BaseURL.IsNull() && !config.BaseURL.IsUnknown() {
		if u, err := url.Parse(config.BaseURL.ValueString()); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			resp.Diagnostics.AddAttributeError(path.Root("base_url"), "Invalid base URL", "The base URL must be an http or https URL with a host.")
		}
	}
}

func (r *integrationTokenResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return // The provider is not configured yet (e.g. during validation).
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. Please report this issue.", req.ProviderData))
		return
	}
	r.client = c
	r.deleteWait = 2 * time.Minute
	common.RequireVersion(ctx, c, "coolify_integration_token", "4.6.0", &resp.Diagnostics)
}

// ModifyPlan fills the defaults that depend on the type: the capabilities, and automatic_dns and
// proxied_dns of a Cloudflare token (null for the other types). A removed value goes back to the
// default.
func (r *integrationTokenResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // Destroy.
	}
	var plan, config integrationTokenModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || plan.Type.IsUnknown() {
		return
	}
	provider := plan.Type.ValueString()
	if config.Capabilities.IsNull() {
		var d diag.Diagnostics
		plan.Capabilities, d = types.SetValueFrom(ctx, types.StringType, defaultCapabilities(provider))
		resp.Diagnostics.Append(d...)
	}
	switch {
	case provider != "cloudflare":
		plan.AutomaticDNS, plan.ProxiedDNS = types.BoolNull(), types.BoolNull()
	default:
		if config.AutomaticDNS.IsNull() {
			plan.AutomaticDNS = types.BoolValue(true)
		}
		if config.ProxiedDNS.IsNull() {
			plan.ProxiedDNS = types.BoolValue(false)
		}
	}
	resp.Diagnostics.Append(resp.Plan.Set(ctx, plan)...)
}

// metadata returns the provider settings of a secret manager, with null for a missing setting (an
// update then removes it). Cloudflare and Doppler have none.
func metadata(m integrationTokenModel) map[string]any {
	out := map[string]any{}
	switch m.Type.ValueString() {
	case "infisical":
		out["client_id"] = m.ClientID.ValueStringPointer()
	case "vault":
		out["namespace"] = m.Namespace.ValueStringPointer()
	default:
		return nil
	}
	out["base_url"] = m.BaseURL.ValueStringPointer()
	out["timeout"] = m.Timeout.ValueInt64Pointer()
	return out
}

func capabilities(ctx context.Context, set types.Set, diags *diag.Diagnostics) []string {
	var out []string
	diags.Append(set.ElementsAs(ctx, &out, false)...)
	slices.Sort(out)
	return out
}

func (r *integrationTokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan integrationTokenModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	secret, diags := common.SecretToSend(ctx, req.Config, "token", plan.Token, types.StringNull(), plan.TokenWOVersion, types.Int64Null(), true)
	resp.Diagnostics.Append(diags...)
	create := client.CreateIntegrationTokenRequest{
		Provider:     plan.Type.ValueString(),
		Name:         plan.Name.ValueString(),
		Capabilities: capabilities(ctx, plan.Capabilities, &resp.Diagnostics),
		AutomaticDNS: common.KnownBoolPointer(plan.AutomaticDNS),
		ProxiedDNS:   common.KnownBoolPointer(plan.ProxiedDNS),
	}
	if m := metadata(plan); m != nil {
		create.Metadata = map[string]any{}
		for k, v := range m {
			// Create stores only filled values: leave the missing ones out.
			if deref(v) != nil {
				create.Metadata[k] = v
			}
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if secret == nil {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing token", "Set token or token_wo.")
		return
	}
	create.Token = *secret
	uuid, err := r.client.CreateIntegrationToken(ctx, create)
	if err == nil && uuid == "" {
		err = errors.New("coolify answered without the uuid of the new token")
	}
	if err != nil {
		resp.Diagnostics.AddError("Error creating integration token", err.Error())
		return
	}

	// The token exists now. Save it before the read-back: if that fails, Terraform keeps it
	// (tainted, replaced on the next apply) instead of losing track of it.
	plan.UUID = types.StringValue(uuid)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	token, err := r.client.GetIntegrationToken(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading integration token after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, tokenToModel(ctx, token, plan, &resp.Diagnostics))...)
}

func (r *integrationTokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state integrationTokenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	token, err := r.client.GetIntegrationToken(ctx, state.UUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading integration token", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, tokenToModel(ctx, token, state, &resp.Diagnostics))...)
}

func (r *integrationTokenResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state integrationTokenModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	secret, diags := common.SecretToSend(ctx, req.Config, "token", plan.Token, state.Token, plan.TokenWOVersion, state.TokenWOVersion, false)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Coolify needs the secret again when a connection setting changes (422 otherwise).
	newSettings, oldSettings := metadata(plan), metadata(state)
	for _, field := range connectionFields[plan.Type.ValueString()] {
		if secret == nil && fmt.Sprint(deref(newSettings[field])) != fmt.Sprint(deref(oldSettings[field])) {
			secret = plan.Token.ValueStringPointer()
			if secret == nil {
				var writeOnly types.String
				resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("token_wo"), &writeOnly)...)
				secret = writeOnly.ValueStringPointer()
			}
		}
	}
	update := client.UpdateIntegrationTokenRequest{
		Name:         plan.Name.ValueStringPointer(),
		Token:        secret,
		Capabilities: capabilities(ctx, plan.Capabilities, &resp.Diagnostics),
		AutomaticDNS: common.KnownBoolPointer(plan.AutomaticDNS),
		ProxiedDNS:   common.KnownBoolPointer(plan.ProxiedDNS),
		Metadata:     newSettings,
	}
	if resp.Diagnostics.HasError() {
		return
	}
	token, err := r.client.UpdateIntegrationToken(ctx, state.UUID.ValueString(), update)
	if err != nil {
		resp.Diagnostics.AddError("Error updating integration token", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, tokenToModel(ctx, token, plan, &resp.Diagnostics))...)
}

// deref returns the value of a *string or *int64 setting, or nil.
func deref(v any) any {
	switch v := v.(type) {
	case *string:
		if v != nil {
			return *v
		}
	case *int64:
		if v != nil {
			return *v
		}
	}
	return nil
}

func (r *integrationTokenResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state integrationTokenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Coolify answers 409 while the token manages DNS records. It releases the records of a deleted
	// application or service in the background, so a destroy that deletes them together waits.
	deadline := time.Now().Add(r.deleteWait)
	for {
		err := r.client.DeleteIntegrationToken(ctx, state.UUID.ValueString())
		var apiErr *client.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict && time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				resp.Diagnostics.AddError("Error deleting integration token", err.Error())
				return
			case <-time.After(5 * time.Second):
				continue
			}
		}
		if err != nil && !client.IsNotFound(err) {
			resp.Diagnostics.AddError("Error deleting integration token", err.Error())
		}
		return
	}
}

func (r *integrationTokenResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
}

// tokenToModel maps the API answer to the Terraform model. The secret and the provider settings are
// not in the answer, so they come from prior (the plan or the state).
func tokenToModel(ctx context.Context, t *client.IntegrationToken, prior integrationTokenModel, diags *diag.Diagnostics) integrationTokenModel {
	caps, d := types.SetValueFrom(ctx, types.StringType, t.Capabilities)
	diags.Append(d...)
	return integrationTokenModel{
		UUID:           types.StringValue(t.UUID),
		Type:           types.StringValue(t.Provider),
		Name:           types.StringValue(t.Name),
		Token:          prior.Token,
		TokenWO:        types.StringNull(),
		TokenWOVersion: prior.TokenWOVersion,
		Capabilities:   caps,
		AutomaticDNS:   types.BoolPointerValue(t.AutomaticDNS),
		ProxiedDNS:     types.BoolPointerValue(t.ProxiedDNS),
		BaseURL:        prior.BaseURL,
		ClientID:       prior.ClientID,
		Namespace:      prior.Namespace,
		Timeout:        prior.Timeout,
	}
}

var _ resource.ResourceWithMoveState = &integrationTokenResource{}

// MoveState takes the integration token from the community providers (`moved {}` blocks, todo/13-migration.md).
func (r *integrationTokenResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(
		common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_integration_token", Copy: map[string]string{"uuid": "uuid"}},
	)
}
