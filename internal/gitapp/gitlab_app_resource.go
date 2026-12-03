package gitapp

import (
	"context"
	"fmt"
	"regexp"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &gitlabAppResource{}
	_ resource.ResourceWithConfigure   = &gitlabAppResource{}
	_ resource.ResourceWithImportState = &gitlabAppResource{}
)

// NewGitlabAppResource returns the coolify_gitlab_app resource.
func NewGitlabAppResource() resource.Resource {
	return &gitlabAppResource{}
}

type gitlabAppResource struct {
	client *client.Client
}

type gitlabAppModel struct {
	ID                    types.Int64  `tfsdk:"id"`
	UUID                  types.String `tfsdk:"uuid"`
	Name                  types.String `tfsdk:"name"`
	HTMLURL               types.String `tfsdk:"html_url"`
	APIURL                types.String `tfsdk:"api_url"`
	CustomUser            types.String `tfsdk:"custom_user"`
	CustomPort            types.Int64  `tfsdk:"custom_port"`
	GroupName             types.String `tfsdk:"group_name"`
	ClientID              types.String `tfsdk:"client_id"`
	ClientSecret          types.String `tfsdk:"client_secret"`
	ClientSecretWO        types.String `tfsdk:"client_secret_wo"`
	ClientSecretWOVersion types.Int64  `tfsdk:"client_secret_wo_version"`
	WebhookToken          types.String `tfsdk:"webhook_token"`
	WebhookTokenWO        types.String `tfsdk:"webhook_token_wo"`
	WebhookTokenWOVersion types.Int64  `tfsdk:"webhook_token_wo_version"`
	RedirectURI           types.String `tfsdk:"redirect_uri"`
	IsSystemWide          types.Bool   `tfsdk:"is_system_wide"`
}

func (r *gitlabAppResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_gitlab_app"
}

func (r *gitlabAppResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A GitLab app in Coolify (a git source): the OAuth application of a GitLab instance. Coolify does not " +
			"contact GitLab when it stores it. Every change is an update in place. Coolify refuses to delete an app that " +
			"applications use (409).",
		Attributes: merge(map[string]schema.Attribute{
			"id":   idAttribute("GitLab app"),
			"uuid": uuidAttribute("GitLab app"),
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the GitLab app, up to 255 characters.",
				Required:            true,
				Validators:          text(),
			},
			"html_url": schema.StringAttribute{
				MarkdownDescription: "URL of the GitLab instance, e.g. `https://gitlab.com`, without a final `/`. Coolify refuses a host " +
					"that does not resolve or resolves to a private, loopback or link-local address.",
				Required:   true,
				Validators: urlRules(noTrailingSlash()),
			},
			"api_url": apiURLAttribute("URL of the GitLab API, without a final `/`. Without it, Coolify sets `<html_url>/api/v4`.",
				noTrailingSlash()),
			"custom_user": customUserAttribute(),
			"custom_port": customPortAttribute(),
			"group_name": schema.StringAttribute{
				MarkdownDescription: "GitLab group of the app, up to 255 characters.",
				Optional:            true,
				Validators:          text(),
			},
			"client_id": schema.StringAttribute{
				MarkdownDescription: "Application ID of the GitLab OAuth application, up to 255 characters.",
				Optional:            true,
				Validators:          text(),
			},
			"redirect_uri": schema.StringAttribute{
				MarkdownDescription: "Redirect URI of the OAuth application (a URL of this Coolify).",
				Optional:            true,
				Validators:          urlRules(),
			},
			"is_system_wide": systemWideAttribute("GitLab app"),
		},
			secretAttributes("client_secret", "Secret of the GitLab OAuth application."),
			secretAttributes("webhook_token", "Secret token that GitLab sends with webhooks. Without it (and without `webhook_token_wo`), "+
				"Coolify makes a random token, which the provider cannot read."),
		),
	}
}

func (r *gitlabAppResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *gitlabAppResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan gitlabAppModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	clientSecret, d := common.SecretToSend(ctx, req.Config, "client_secret", plan.ClientSecret, types.StringNull(), plan.ClientSecretWOVersion, types.Int64Null(), true)
	resp.Diagnostics.Append(d...)
	webhookToken, d := common.SecretToSend(ctx, req.Config, "webhook_token", plan.WebhookToken, types.StringNull(), plan.WebhookTokenWOVersion, types.Int64Null(), true)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, uuid, err := r.client.CreateGitlabApp(ctx, client.CreateGitlabAppRequest{
		Name:         plan.Name.ValueString(),
		HTMLURL:      plan.HTMLURL.ValueString(),
		APIURL:       common.KnownStringPointer(plan.APIURL),
		CustomUser:   common.KnownStringPointer(plan.CustomUser),
		CustomPort:   common.KnownInt64Pointer(plan.CustomPort),
		GroupName:    plan.GroupName.ValueStringPointer(),
		ClientID:     plan.ClientID.ValueStringPointer(),
		ClientSecret: clientSecret,
		WebhookToken: webhookToken,
		RedirectURI:  plan.RedirectURI.ValueStringPointer(),
		IsSystemWide: common.KnownBoolPointer(plan.IsSystemWide),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating GitLab app", err.Error())
		return
	}
	if uuid == "" {
		resp.Diagnostics.AddError("Error creating GitLab app", "Coolify answered without the id and uuid of the new GitLab app.")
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
		err = fmt.Errorf("the new GitLab app %d is not in the list of Coolify", id)
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading GitLab app after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, gitlabAppState(app, plan))...)
}

// find returns the GitLab app with the id from the list, or nil when it is not there.
func (r *gitlabAppResource) find(ctx context.Context, id int64) (*client.GitlabApp, error) {
	apps, err := r.client.ListGitlabApps(ctx)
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

func (r *gitlabAppResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state gitlabAppModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	app, err := r.find(ctx, state.ID.ValueInt64())
	if err != nil {
		resp.Diagnostics.AddError("Error reading GitLab app", err.Error())
		return
	}
	if app == nil {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if app.IsPublic {
		resp.Diagnostics.AddError(publicSource("GitLab app", "coolify_gitlab_app", app.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, gitlabAppState(app, state))...)
}

func (r *gitlabAppResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state gitlabAppModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	clientSecret, d := common.SecretToSend(ctx, req.Config, "client_secret", plan.ClientSecret, state.ClientSecret, plan.ClientSecretWOVersion, state.ClientSecretWOVersion, false)
	resp.Diagnostics.Append(d...)
	webhookToken, d := common.SecretToSend(ctx, req.Config, "webhook_token", plan.WebhookToken, state.WebhookToken, plan.WebhookTokenWOVersion, state.WebhookTokenWOVersion, false)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueInt64()
	err := r.client.UpdateGitlabApp(ctx, id, client.UpdateGitlabAppRequest{
		Name:         plan.Name.ValueString(),
		HTMLURL:      plan.HTMLURL.ValueString(),
		APIURL:       common.KnownStringPointer(plan.APIURL), // unknown: Coolify sets it from html_url
		CustomUser:   common.KnownStringPointer(plan.CustomUser),
		CustomPort:   common.KnownInt64Pointer(plan.CustomPort),
		GroupName:    plan.GroupName.ValueStringPointer(), // null clears it, like client_id and redirect_uri
		ClientID:     plan.ClientID.ValueStringPointer(),
		ClientSecret: clientSecret,
		WebhookToken: webhookToken,
		RedirectURI:  plan.RedirectURI.ValueStringPointer(),
		IsSystemWide: common.KnownBoolPointer(plan.IsSystemWide),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating GitLab app", err.Error())
		return
	}
	plan.ID = state.ID
	app, err := r.find(ctx, id)
	if err == nil && app == nil {
		err = fmt.Errorf("the GitLab app %d is not in the list of Coolify", id)
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading GitLab app after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, gitlabAppState(app, plan))...)
}

func (r *gitlabAppResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state gitlabAppModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteGitlabApp(ctx, state.ID.ValueInt64()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting GitLab app", err.Error())
	}
}

// ImportState takes the numeric id of the app.
func (r *gitlabAppResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importByID(ctx, req, resp, "GitLab app")
}

var _ resource.ResourceWithMoveState = &gitlabAppResource{}

// MoveState takes the app from coolify-terraform's coolify_gitlab_app (`moved {}` blocks,
// docs-src/internal/migration.md): the numeric id.
func (r *gitlabAppResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_gitlab_app",
		Copy: map[string]string{"id": "id"}})
}

// noTrailingSlash refuses a URL that ends with /: Coolify removes it (GitLab apps).
func noTrailingSlash() validator.String {
	return stringvalidator.RegexMatches(regexp.MustCompile(`[^/]$`), "must not end with /, because Coolify removes it")
}

// gitlabAppState maps the app in the list to the state. The secrets are not in the answer, so
// they come from prior (the plan or the state).
func gitlabAppState(a *client.GitlabApp, prior gitlabAppModel) gitlabAppModel {
	return gitlabAppModel{
		ID:                    types.Int64Value(a.ID),
		UUID:                  types.StringValue(a.UUID),
		Name:                  types.StringValue(a.Name),
		HTMLURL:               types.StringValue(a.HTMLURL),
		APIURL:                types.StringValue(a.APIURL),
		CustomUser:            types.StringValue(a.CustomUser),
		CustomPort:            types.Int64Value(a.CustomPort),
		GroupName:             emptyIsNull(a.GroupName),
		ClientID:              emptyIsNull(a.ClientID),
		ClientSecret:          prior.ClientSecret,
		ClientSecretWO:        types.StringNull(),
		ClientSecretWOVersion: prior.ClientSecretWOVersion,
		WebhookToken:          prior.WebhookToken,
		WebhookTokenWO:        types.StringNull(),
		WebhookTokenWOVersion: prior.WebhookTokenWOVersion,
		RedirectURI:           emptyIsNull(a.RedirectURI),
		IsSystemWide:          types.BoolValue(a.IsSystemWide),
	}
}
