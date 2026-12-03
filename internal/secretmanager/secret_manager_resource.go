package secretmanager

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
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

// kind describes the parent of a secret manager source. The routes take the parent type
// (applications, services, databases) in the path.
type kind struct {
	name   string // "application": resource coolify_application_secret_manager
	parent string // attribute with the parent's uuid
	path   string // path of the parent, with %s for its uuid
}

var kinds = map[string]kind{
	"application": {name: "application", parent: "application_uuid", path: "/applications/%s"},
	"service":     {name: "service", parent: "service_uuid", path: "/services/%s"},
	"database":    {name: "database", parent: "database_uuid", path: "/databases/%s"},
}

func (k kind) parentPath(uuid string) string {
	return fmt.Sprintf(k.path, url.PathEscape(uuid))
}

func newResource(name string) func() resource.Resource {
	return func() resource.Resource { return &sourceResource{kind: kinds[name]} }
}

// NewApplicationSecretManagerResource and the others return the secret manager source resources.
var (
	NewApplicationSecretManagerResource = newResource("application")
	NewServiceSecretManagerResource     = newResource("service")
	NewDatabaseSecretManagerResource    = newResource("database")
)

var (
	_ resource.Resource                     = &sourceResource{}
	_ resource.ResourceWithConfigure        = &sourceResource{}
	_ resource.ResourceWithImportState      = &sourceResource{}
	_ resource.ResourceWithConfigValidators = &sourceResource{}
)

type sourceResource struct {
	kind   kind
	client *client.Client
}

// setting is one setting of a link (ResourceSecretManager::settingsRules()).
type setting struct {
	name, description string
	required          bool
}

// providers are the secret manager providers (IntegrationToken::SECRET_MANAGER_PROVIDERS); each has
// an attribute of the same name with its settings.
var providers = []string{"doppler", "infisical", "vault"}

var providerSettings = map[string][]setting{
	"doppler": {
		{name: "project", required: true, description: "Doppler project, e.g. `website`."},
		{name: "config", required: true, description: "Config of the project, e.g. `prd`."},
	},
	"infisical": {
		{name: "project_id", required: true, description: "ID of the Infisical project."},
		{name: "environment", required: true, description: "Slug of the environment, e.g. `prod`."},
		{name: "secret_path", description: "Folder of the secrets, e.g. `/web`. Coolify reads `/` when it is not set."},
	},
	"vault": {
		{name: "mount", required: true, description: "Mount path of the KV version 2 secrets engine, e.g. `secret`."},
		{name: "path", required: true, description: "Path of the secret in the mount, e.g. `apps/web`: its keys are the secrets."},
	},
}

var providerDescriptions = map[string]string{
	"doppler": "Settings of a Doppler **service account** token (`dp.sa.`): the config to read. Leave it out for a Doppler service " +
		"token (`dp.st.`), which reads the config it was made for (Coolify ignores settings for it).",
	"infisical": "Settings of an Infisical token (required for one).",
	"vault":     "Settings of a HashiCorp Vault token (required for one).",
}

func (r *sourceResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind.name + "_secret_manager"
}

func (r *sourceResource) schema() schema.Schema {
	k := r.kind
	article := map[string]string{"application": "an", "service": "a", "database": "a"}[k.name]
	attributes := map[string]schema.Attribute{
		k.parent: schema.StringAttribute{
			MarkdownDescription: "UUID of the " + k.name + ". Changing it creates a new source.",
			Required:            true,
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"integration_token_uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the Doppler, Infisical or Vault `coolify_integration_token` (with the `secrets` capability) " +
				"that Coolify reads the secrets with. The settings attribute of its type must match: `doppler` (or none), `infisical` or `vault`.",
			Required:   true,
			Validators: []validator.String{stringvalidator.LengthAtLeast(1), common.Trimmed()},
		},
	}
	for _, p := range providers {
		nested := map[string]schema.Attribute{}
		for _, s := range providerSettings[p] {
			nested[s.name] = schema.StringAttribute{
				MarkdownDescription: s.description,
				Required:            s.required,
				Optional:            !s.required,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1), common.Trimmed()},
			}
		}
		attributes[p] = schema.SingleNestedAttribute{
			MarkdownDescription: providerDescriptions[p],
			Optional:            true,
			Attributes:          nested,
		}
	}
	return schema.Schema{
		MarkdownDescription: "The secret manager source of " + article + " " + k.name + ": a Doppler, Infisical or HashiCorp Vault " +
			"`coolify_integration_token` and the place of the secrets in it. At each deployment Coolify replaces `{{vault.KEY}}` in the " +
			"values of the " + k.name + "'s environment variables (`coolify_" + k.name + "_env`) with the secret `KEY` of the source; it never " +
			"stores the secret values. Coolify does not contact the secret manager when the source is set: a wrong config, path or key " +
			"fails the next deployment (the `coolify_" + k.name + "_secret_manager_keys` data source lists the keys).\n\n" +
			"The " + k.name + " has at most one source: Terraform refuses to create one when the " + k.name + " already has a source " +
			"(import it instead). Destroying the resource removes the source; `{{vault.*}}` variables stay and fail the next deployment " +
			"until they are removed. Needs a token of a team admin or owner.",
		Attributes: attributes,
	}
}

func (r *sourceResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema()
}

func (r *sourceResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.Conflicting(path.MatchRoot("doppler"), path.MatchRoot("infisical"), path.MatchRoot("vault")),
	}
}

func (r *sourceResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return // The provider is not configured yet (e.g. during validation).
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. Please report this issue.", req.ProviderData))
		return
	}
	r.client = c
	common.RequireVersion(ctx, c, "coolify_"+r.kind.name+"_secret_manager", "4.6.0", &resp.Diagnostics)
}

// configured returns the settings attribute that is set ("" for none) and its values.
func configured(v common.Values) (provider string, settings map[string]string) {
	for _, p := range providers {
		obj, ok := v[p].(types.Object)
		if !ok || obj.IsNull() || obj.IsUnknown() {
			continue
		}
		provider, settings = p, map[string]string{}
		for name, value := range obj.Attributes() {
			if s, ok := value.(types.String); ok && !s.IsNull() && !s.IsUnknown() {
				settings[name] = s.ValueString()
			}
		}
	}
	return provider, settings
}

// returned returns the provider and the settings of Coolify's answer as strings.
func returned(src *client.SecretManagerSource) (provider string, settings map[string]string) {
	if src.Provider != nil {
		provider = *src.Provider
	}
	settings = map[string]string{}
	for name, value := range src.Settings {
		if value != nil {
			settings[name] = fmt.Sprint(value)
		}
	}
	return provider, settings
}

// providerProblem compares the type of the token with the configured settings attribute, when
// Coolify lists the token: Coolify would ignore settings of another provider. It returns "" when they match.
func providerProblem(src *client.SecretManagerSource, tokenUUID, configuredProvider string) string {
	for _, t := range src.AvailableTokens {
		switch {
		case t.UUID != tokenUUID:
		case configuredProvider == "" && t.Provider != "doppler":
			return fmt.Sprintf("The integration token %s has the type %s: set %s to the place of the secrets.", tokenUUID, t.Provider, t.Provider)
		case configuredProvider != "" && t.Provider != configuredProvider:
			instead := t.Provider
			if instead == "doppler" {
				instead = "doppler (a service account token) or nothing (a service token)"
			}
			return fmt.Sprintf("The integration token %s has the type %s, not %s: set %s instead of %s.",
				tokenUUID, t.Provider, configuredProvider, instead, configuredProvider)
		}
	}
	return ""
}

// settingsProblem compares Coolify's answer with the configuration. Coolify ignores the doppler
// settings of a Doppler service token (dp.st.). It returns "" when they match.
func settingsProblem(got *client.SecretManagerSource, configuredProvider string, want map[string]string) string {
	provider, settings := returned(got)
	if configuredProvider == "" {
		configuredProvider = "doppler"
	}
	switch {
	case provider == configuredProvider && maps.Equal(settings, want):
		return ""
	case provider == "doppler" && configuredProvider == "doppler" && len(settings) == 0:
		return "The integration token is a Doppler service token (dp.st.): it reads the config it was made for, and Coolify ignores " +
			"the doppler settings. Remove doppler, or use a service account token (dp.sa.)."
	}
	return fmt.Sprintf("Coolify stored the type %s with the settings %v, not the configured ones.", provider, settings)
}

// write sets the state from Coolify's answer (set is the Set method of the state).
func (r *sourceResource) write(ctx context.Context, parent types.String, src *client.SecretManagerSource,
	set func(context.Context, any) diag.Diagnostics, diags *diag.Diagnostics) {
	s := r.schema()
	attrTypes := map[string]attr.Type{}
	for name, attribute := range s.Attributes {
		attrTypes[name] = attribute.GetType()
	}
	provider, settings := returned(src)
	values := map[string]attr.Value{r.kind.parent: parent, "integration_token_uuid": types.StringPointerValue(src.IntegrationTokenUUID)}
	for _, p := range providers {
		objType, _ := attrTypes[p].(types.ObjectType)
		// A Doppler service token has no settings: no doppler attribute.
		if p != provider || (p == "doppler" && len(settings) == 0) {
			values[p] = types.ObjectNull(objType.AttrTypes)
			continue
		}
		nested := map[string]attr.Value{}
		for _, st := range providerSettings[p] {
			if v, ok := settings[st.name]; ok {
				nested[st.name] = types.StringValue(v)
			} else {
				nested[st.name] = types.StringNull()
			}
		}
		obj, d := types.ObjectValue(objType.AttrTypes, nested)
		diags.Append(d...)
		values[p] = obj
	}
	obj, d := types.ObjectValue(attrTypes, values)
	diags.Append(d...)
	if !diags.HasError() {
		diags.Append(set(ctx, obj)...)
	}
}

// set checks the token type against the configuration and sends the link. It returns Coolify's
// answer, or nil after an error.
func (r *sourceResource) set(ctx context.Context, plan common.Values, src *client.SecretManagerSource, diags *diag.Diagnostics) *client.SecretManagerSource {
	provider, settings := configured(plan)
	tokenUUID := plan.Str("integration_token_uuid").ValueString()
	if problem := providerProblem(src, tokenUUID, provider); problem != "" {
		diags.AddAttributeError(path.Root("integration_token_uuid"), "Settings do not match the integration token", problem)
		return nil
	}
	req := client.SetSecretManagerSourceRequest{IntegrationTokenUUID: tokenUUID}
	if len(settings) > 0 {
		req.Settings = settings
	}
	got, err := r.client.SetSecretManagerSource(ctx, r.kind.parentPath(plan.Str(r.kind.parent).ValueString()), req)
	if err != nil {
		diags.AddError("Error setting secret manager source", err.Error())
		return nil
	}
	return got
}

func (r *sourceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	parentUUID := plan.Str(r.kind.parent).ValueString()
	parent := r.kind.parentPath(parentUUID)
	src, err := r.client.GetSecretManagerSource(ctx, parent)
	if err != nil {
		resp.Diagnostics.AddError("Error reading secret manager source", err.Error())
		return
	}
	if src.Linked {
		provider, _ := returned(src)
		resp.Diagnostics.AddError("Secret manager source exists", fmt.Sprintf(
			"The %s %s already has a secret manager source (a %s token). Import it with the ID %q to manage it with Terraform, "+
				"or remove it in Coolify.", r.kind.name, parentUUID, provider, parentUUID))
		return
	}
	got := r.set(ctx, plan, src, &resp.Diagnostics)
	if got == nil {
		return
	}
	provider, settings := configured(plan)
	if problem := settingsProblem(got, provider, settings); problem != "" {
		// Remove the link again, so that the failed create leaves nothing behind.
		if err := r.client.RemoveSecretManagerSource(ctx, parent); err != nil && !client.IsNotFound(err) {
			problem += "\n\nRemoving the source again failed: " + err.Error()
		}
		resp.Diagnostics.AddError("Coolify did not store the settings", problem)
		return
	}
	// The answer has the whole link: no read-back is needed.
	r.write(ctx, plan.Str(r.kind.parent), got, resp.State.Set, &resp.Diagnostics)
}

func (r *sourceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	src, err := r.client.GetSecretManagerSource(ctx, r.kind.parentPath(state.Str(r.kind.parent).ValueString()))
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // The parent was deleted, and its link with it.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading secret manager source", err.Error())
		return
	}
	if !src.Linked {
		resp.State.RemoveResource(ctx)
		return
	}
	r.write(ctx, state.Str(r.kind.parent), src, resp.State.Set, &resp.Diagnostics)
}

// Update sends the token and all settings: Coolify replaces the whole link.
func (r *sourceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// The source lists the team's tokens with their type.
	src, err := r.client.GetSecretManagerSource(ctx, r.kind.parentPath(plan.Str(r.kind.parent).ValueString()))
	if err != nil {
		resp.Diagnostics.AddError("Error reading secret manager source", err.Error())
		return
	}
	got := r.set(ctx, plan, src, &resp.Diagnostics)
	if got == nil {
		return
	}
	// Store what Coolify has, so that the next plan shows the difference.
	r.write(ctx, plan.Str(r.kind.parent), got, resp.State.Set, &resp.Diagnostics)
	provider, settings := configured(plan)
	if problem := settingsProblem(got, provider, settings); problem != "" {
		resp.Diagnostics.AddError("Coolify did not store the settings", problem)
	}
}

func (r *sourceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.RemoveSecretManagerSource(ctx, r.kind.parentPath(state.Str(r.kind.parent).ValueString()))
	if err != nil && !client.IsNotFound(err) { // 404: the parent or the source is gone
		resp.Diagnostics.AddError("Error removing secret manager source", err.Error())
	}
}

// ImportState takes the uuid of the parent.
func (r *sourceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if strings.TrimSpace(req.ID) == "" || strings.Contains(req.ID, "/") {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected the uuid of the %s, got %q.", r.kind.name, req.ID))
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root(r.kind.parent), req, resp)
}

var _ resource.ResourceWithMoveState = &sourceResource{}

// MoveState takes the secret manager source from the community providers (`moved {}` blocks, docs-src/internal/migration.md).
func (r *sourceResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(common.MoveSource{
		Provider: common.CoolifyTerraformProvider, Type: "coolify_secret_manager_source", When: r.kind.parent,
		Copy: map[string]string{r.kind.parent: r.kind.parent},
	})
}
