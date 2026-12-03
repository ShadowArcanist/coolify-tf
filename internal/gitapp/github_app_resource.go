package gitapp

import (
	"context"
	"fmt"
	"regexp"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                     = &githubAppResource{}
	_ resource.ResourceWithConfigure        = &githubAppResource{}
	_ resource.ResourceWithImportState      = &githubAppResource{}
	_ resource.ResourceWithConfigValidators = &githubAppResource{}
)

// NewGithubAppResource returns the coolify_github_app resource.
func NewGithubAppResource() resource.Resource {
	return &githubAppResource{}
}

type githubAppResource struct {
	client *client.Client
}

type githubAppModel struct {
	ID                     types.Int64  `tfsdk:"id"`
	UUID                   types.String `tfsdk:"uuid"`
	Name                   types.String `tfsdk:"name"`
	Organization           types.String `tfsdk:"organization"`
	APIURL                 types.String `tfsdk:"api_url"`
	HTMLURL                types.String `tfsdk:"html_url"`
	CustomUser             types.String `tfsdk:"custom_user"`
	CustomPort             types.Int64  `tfsdk:"custom_port"`
	AppID                  types.Int64  `tfsdk:"app_id"`
	InstallationID         types.Int64  `tfsdk:"installation_id"`
	ClientID               types.String `tfsdk:"client_id"`
	ClientSecret           types.String `tfsdk:"client_secret"`
	ClientSecretWO         types.String `tfsdk:"client_secret_wo"`
	ClientSecretWOVersion  types.Int64  `tfsdk:"client_secret_wo_version"`
	WebhookSecret          types.String `tfsdk:"webhook_secret"`
	WebhookSecretWO        types.String `tfsdk:"webhook_secret_wo"`
	WebhookSecretWOVersion types.Int64  `tfsdk:"webhook_secret_wo_version"`
	PrivateKeyUUID         types.String `tfsdk:"private_key_uuid"`
	IsSystemWide           types.Bool   `tfsdk:"is_system_wide"`
}

func (r *githubAppResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_github_app"
}

func (r *githubAppResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A GitHub app in Coolify (a git source): Coolify uses it to clone private repositories and to receive " +
			"webhooks. Register the app at GitHub first and copy its values here; Coolify does not contact GitHub when it " +
			"stores them. Applications use it by `uuid`. Every change is an update in place. " +
			"Coolify refuses to delete an app that applications use (409). **Deleting the app in Coolify also deletes its " +
			"private key** when no server, application or other git app uses the key: the `coolify_private_key` then shows as " +
			"deleted, and the next apply creates it again.",
		Attributes: merge(map[string]schema.Attribute{
			"id":   idAttribute("GitHub app"),
			"uuid": uuidAttribute("GitHub app"),
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the GitHub app at GitHub, up to 255 characters. Coolify uses it in links to the app's settings.",
				Required:            true,
				Validators:          text(),
			},
			"organization": schema.StringAttribute{
				MarkdownDescription: "GitHub organization that owns the app; omit it for an app of a user account. Up to 255 characters, " +
					"without whitespace, `/`, `?` and `#`.",
				Optional: true,
				Validators: append(text(), stringvalidator.RegexMatches(regexp.MustCompile(`^[^\s/?#]*$`),
					"must not contain whitespace, /, ? or #")),
			},
			"html_url": schema.StringAttribute{
				MarkdownDescription: "URL of GitHub, e.g. `https://github.com` or the URL of GitHub Enterprise Server. " +
					"Coolify refuses a host that does not resolve or resolves to a loopback or link-local address.",
				Required:   true,
				Validators: urlRules(),
			},
			"api_url": apiURLAttribute("URL of the GitHub API. Without it, Coolify sets it from `html_url`: `https://api.github.com` for " +
				"github.com, `https://api.<host>` for `*.ghe.com`, else `<html_url origin>/api/v3`."),
			"custom_user": customUserAttribute(),
			"custom_port": customPortAttribute(),
			"app_id": schema.Int64Attribute{
				MarkdownDescription: "App ID of the GitHub app.",
				Required:            true,
			},
			"installation_id": schema.Int64Attribute{
				MarkdownDescription: "ID of the installation of the app on the account or organization.",
				Required:            true,
			},
			"client_id": schema.StringAttribute{
				MarkdownDescription: "Client ID of the GitHub app, up to 255 characters.",
				Required:            true,
				Validators:          text(),
			},
			"private_key_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the `coolify_private_key` with the private key of the GitHub app (GitHub makes it as a " +
					"PEM file). Coolify returns only a numeric key id, so the provider keeps this value from the configuration.",
				Required: true,
			},
			"is_system_wide": systemWideAttribute("GitHub app"),
		},
			secretAttributes("client_secret", "Client secret of the GitHub app. Set it or `client_secret_wo`."),
			secretAttributes("webhook_secret", "Webhook secret of the GitHub app. Set it or `webhook_secret_wo`."),
		),
	}
}

// ConfigValidators: Coolify requires both secrets on create.
func (r *githubAppResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("client_secret"), path.MatchRoot("client_secret_wo")),
		resourcevalidator.ExactlyOneOf(path.MatchRoot("webhook_secret"), path.MatchRoot("webhook_secret_wo")),
	}
}

func (r *githubAppResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *githubAppResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan githubAppModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	clientSecret, d := common.SecretToSend(ctx, req.Config, "client_secret", plan.ClientSecret, types.StringNull(), plan.ClientSecretWOVersion, types.Int64Null(), true)
	resp.Diagnostics.Append(d...)
	webhookSecret, d := common.SecretToSend(ctx, req.Config, "webhook_secret", plan.WebhookSecret, types.StringNull(), plan.WebhookSecretWOVersion, types.Int64Null(), true)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, uuid, err := r.client.CreateGithubApp(ctx, client.CreateGithubAppRequest{
		Name:           plan.Name.ValueString(),
		Organization:   plan.Organization.ValueStringPointer(),
		APIURL:         common.KnownStringPointer(plan.APIURL),
		HTMLURL:        plan.HTMLURL.ValueString(),
		CustomUser:     common.KnownStringPointer(plan.CustomUser),
		CustomPort:     common.KnownInt64Pointer(plan.CustomPort),
		AppID:          plan.AppID.ValueInt64(),
		InstallationID: plan.InstallationID.ValueInt64(),
		ClientID:       plan.ClientID.ValueString(),
		ClientSecret:   clientSecret,
		WebhookSecret:  webhookSecret,
		PrivateKeyUUID: plan.PrivateKeyUUID.ValueString(),
		IsSystemWide:   common.KnownBoolPointer(plan.IsSystemWide),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating GitHub app", err.Error())
		return
	}
	if uuid == "" {
		resp.Diagnostics.AddError("Error creating GitHub app", "Coolify answered without the id and uuid of the new GitHub app.")
		return
	}

	// The app exists now. Save it before the read-back: if that fails, Terraform keeps the app
	// (tainted, replaced on the next apply) instead of losing track of it.
	plan.ID, plan.UUID = types.Int64Value(id), types.StringValue(uuid)
	nullUnknown(&plan.APIURL, &plan.CustomUser, &plan.CustomPort, &plan.IsSystemWide)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	app, err := r.find(ctx, id)
	if err == nil && app == nil {
		err = fmt.Errorf("the new GitHub app %d is not in the list of Coolify", id)
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading GitHub app after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, githubAppState(app, plan))...)
}

// find returns the GitHub app with the id from the list, or nil when it is not there.
func (r *githubAppResource) find(ctx context.Context, id int64) (*client.GithubApp, error) {
	apps, err := r.client.ListGithubApps(ctx)
	if err != nil {
		return nil, err
	}
	for i := range apps {
		if apps[i].ID == id {
			return &apps[i], nil
		}
	}
	return nil, nil
}

func (r *githubAppResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state githubAppModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	app, err := r.find(ctx, state.ID.ValueInt64())
	if err != nil {
		resp.Diagnostics.AddError("Error reading GitHub app", err.Error())
		return
	}
	if app == nil {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if app.IsPublic {
		resp.Diagnostics.AddError(publicSource("GitHub app", "coolify_github_app", app.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, githubAppState(app, state))...)
}

func (r *githubAppResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state githubAppModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	clientSecret, d := common.SecretToSend(ctx, req.Config, "client_secret", plan.ClientSecret, state.ClientSecret, plan.ClientSecretWOVersion, state.ClientSecretWOVersion, false)
	resp.Diagnostics.Append(d...)
	webhookSecret, d := common.SecretToSend(ctx, req.Config, "webhook_secret", plan.WebhookSecret, state.WebhookSecret, plan.WebhookSecretWOVersion, state.WebhookSecretWOVersion, false)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueInt64()
	err := r.client.UpdateGithubApp(ctx, id, client.UpdateGithubAppRequest{
		Name:           plan.Name.ValueString(),
		Organization:   plan.Organization.ValueStringPointer(), // null clears it
		APIURL:         common.KnownStringPointer(plan.APIURL), // unknown: Coolify sets it from html_url
		HTMLURL:        plan.HTMLURL.ValueString(),
		CustomUser:     common.KnownStringPointer(plan.CustomUser),
		CustomPort:     common.KnownInt64Pointer(plan.CustomPort),
		AppID:          plan.AppID.ValueInt64(),
		InstallationID: plan.InstallationID.ValueInt64(),
		ClientID:       plan.ClientID.ValueString(),
		ClientSecret:   clientSecret,
		WebhookSecret:  webhookSecret,
		PrivateKeyUUID: plan.PrivateKeyUUID.ValueString(),
		IsSystemWide:   common.KnownBoolPointer(plan.IsSystemWide),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating GitHub app", err.Error())
		return
	}
	plan.ID = state.ID
	app, err := r.find(ctx, id)
	if err == nil && app == nil {
		err = fmt.Errorf("the GitHub app %d is not in the list of Coolify", id)
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading GitHub app after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, githubAppState(app, plan))...)
}

func (r *githubAppResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state githubAppModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteGithubApp(ctx, state.ID.ValueInt64()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting GitHub app", err.Error())
	}
}

// ImportState takes the numeric id of the app.
func (r *githubAppResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importByID(ctx, req, resp, "GitHub app")
}

var _ resource.ResourceWithMoveState = &githubAppResource{}

// MoveState takes the app from coolify-terraform's coolify_github_app (`moved {}` blocks,
// docs-src/internal/migration.md): the numeric id, and the private key uuid that Coolify does not return.
func (r *githubAppResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_github_app",
		Copy: map[string]string{"id": "id"}, Optional: map[string]string{"private_key_uuid": "private_key_uuid"}})
}

// githubAppState maps the app in the list to the state. The secrets and the private key are not
// in the answer, so they come from prior (the plan or the state).
func githubAppState(a *client.GithubApp, prior githubAppModel) githubAppModel {
	return githubAppModel{
		ID:                     types.Int64Value(a.ID),
		UUID:                   types.StringValue(a.UUID),
		Name:                   types.StringValue(a.Name),
		Organization:           emptyIsNull(a.Organization),
		APIURL:                 types.StringValue(a.APIURL),
		HTMLURL:                types.StringValue(a.HTMLURL),
		CustomUser:             types.StringValue(a.CustomUser),
		CustomPort:             types.Int64Value(a.CustomPort),
		AppID:                  types.Int64PointerValue(a.AppID),
		InstallationID:         types.Int64PointerValue(a.InstallationID),
		ClientID:               emptyIsNull(a.ClientID),
		ClientSecret:           prior.ClientSecret,
		ClientSecretWO:         types.StringNull(),
		ClientSecretWOVersion:  prior.ClientSecretWOVersion,
		WebhookSecret:          prior.WebhookSecret,
		WebhookSecretWO:        types.StringNull(),
		WebhookSecretWOVersion: prior.WebhookSecretWOVersion,
		PrivateKeyUUID:         prior.PrivateKeyUUID,
		IsSystemWide:           types.BoolValue(a.IsSystemWide),
	}
}
