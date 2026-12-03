package gitapp

import (
	"context"
	"fmt"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The data sources coolify_github_app, coolify_gitlab_app and coolify_gitea_app find an app in
// the list by id, uuid or name. The list also has Coolify's public sources ("Public GitHub" and
// "Public GitLab", id 0) and the system-wide apps of other teams.

var (
	_ datasource.DataSourceWithConfigure        = &githubAppDataSource{}
	_ datasource.DataSourceWithConfigValidators = &githubAppDataSource{}
	_ datasource.DataSourceWithConfigure        = &gitlabAppDataSource{}
	_ datasource.DataSourceWithConfigValidators = &gitlabAppDataSource{}
	_ datasource.DataSourceWithConfigure        = &giteaAppDataSource{}
	_ datasource.DataSourceWithConfigValidators = &giteaAppDataSource{}
)

// NewGithubAppDataSource returns the coolify_github_app data source.
func NewGithubAppDataSource() datasource.DataSource { return &githubAppDataSource{} }

// NewGitlabAppDataSource returns the coolify_gitlab_app data source.
func NewGitlabAppDataSource() datasource.DataSource { return &gitlabAppDataSource{} }

// NewGiteaAppDataSource returns the coolify_gitea_app data source.
func NewGiteaAppDataSource() datasource.DataSource { return &giteaAppDataSource{} }

type githubAppDataSource struct{ client *client.Client }
type gitlabAppDataSource struct{ client *client.Client }
type giteaAppDataSource struct{ client *client.Client }

// lookup is what a data source is configured with: one of id, uuid and name.
type lookup struct {
	ID   types.Int64  `tfsdk:"id"`
	UUID types.String `tfsdk:"uuid"`
	Name types.String `tfsdk:"name"`
}

// readLookup reads id, uuid and name from the configuration.
func readLookup(ctx context.Context, config tfsdk.Config, diags *diag.Diagnostics) lookup {
	var l lookup
	diags.Append(config.GetAttribute(ctx, path.Root("id"), &l.ID)...)
	diags.Append(config.GetAttribute(ctx, path.Root("uuid"), &l.UUID)...)
	diags.Append(config.GetAttribute(ctx, path.Root("name"), &l.Name)...)
	return l
}

// lookupConfigValidators: exactly one of id, uuid and name.
func lookupConfigValidators() []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("uuid"), path.MatchRoot("name")),
	}
}

// dataSourceSchema has the lookup attributes, is_public, is_system_wide and the given attributes.
func dataSourceSchema(kind, description string, attrs map[string]schema.Attribute) schema.Schema {
	attrs["id"] = schema.Int64Attribute{
		MarkdownDescription: "Numeric ID of the " + kind + ". Set `id`, `uuid` or `name`.",
		Optional:            true, Computed: true,
	}
	attrs["uuid"] = schema.StringAttribute{
		MarkdownDescription: "UUID of the " + kind + ". Set `id`, `uuid` or `name`.",
		Optional:            true, Computed: true,
	}
	attrs["name"] = schema.StringAttribute{
		MarkdownDescription: "Name of the " + kind + ". Set `id`, `uuid` or `name`. Names are not unique: when more apps have the name, use `uuid`.",
		Optional:            true, Computed: true,
	}
	attrs["is_public"] = schema.BoolAttribute{MarkdownDescription: "The app is Coolify's public source (public repositories only).", Computed: true}
	attrs["is_system_wide"] = schema.BoolAttribute{MarkdownDescription: "The app is available to every team of the instance.", Computed: true}
	return schema.Schema{
		MarkdownDescription: description + " The list holds the apps of the token's team and the system-wide apps of every team.",
		Attributes:          attrs,
	}
}

func computedString(description string) schema.StringAttribute {
	return schema.StringAttribute{MarkdownDescription: description, Computed: true}
}

func computedInt64(description string) schema.Int64Attribute {
	return schema.Int64Attribute{MarkdownDescription: description, Computed: true}
}

// findApp returns the app of the list that the lookup selects, or adds an error.
func findApp[T any](items []T, cfg lookup, idOf func(T) int64, uuidOf, nameOf func(T) string, kind string, diags *diag.Diagnostics) (T, bool) {
	var none T
	if !cfg.Name.IsNull() {
		found, problem := common.FindByName(items, nameOf, uuidOf, cfg.Name.ValueString(), kind)
		if problem != "" {
			diags.AddAttributeError(path.Root("name"), "Not found", problem)
			return none, false
		}
		return found, true
	}
	for _, item := range items {
		if (!cfg.ID.IsNull() && idOf(item) == cfg.ID.ValueInt64()) || (!cfg.UUID.IsNull() && uuidOf(item) == cfg.UUID.ValueString()) {
			return item, true
		}
	}
	if !cfg.ID.IsNull() {
		diags.AddAttributeError(path.Root("id"), "Not found", fmt.Sprintf("Coolify has no %s with id %d.", kind, cfg.ID.ValueInt64()))
	} else {
		diags.AddAttributeError(path.Root("uuid"), "Not found", fmt.Sprintf("Coolify has no %s with uuid %q.", kind, cfg.UUID.ValueString()))
	}
	return none, false
}

// GitHub apps.

type githubAppDataModel struct {
	lookup
	Organization   types.String `tfsdk:"organization"`
	APIURL         types.String `tfsdk:"api_url"`
	HTMLURL        types.String `tfsdk:"html_url"`
	CustomUser     types.String `tfsdk:"custom_user"`
	CustomPort     types.Int64  `tfsdk:"custom_port"`
	AppID          types.Int64  `tfsdk:"app_id"`
	InstallationID types.Int64  `tfsdk:"installation_id"`
	ClientID       types.String `tfsdk:"client_id"`
	IsPublic       types.Bool   `tfsdk:"is_public"`
	IsSystemWide   types.Bool   `tfsdk:"is_system_wide"`
}

func (d *githubAppDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_github_app"
}

func (d *githubAppDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dataSourceSchema("GitHub app", "A GitHub app that exists in Coolify, found by `id`, `uuid` or `name`, e.g. "+
		"for an application. It never gives the secrets. Coolify's public GitHub source is `name = \"Public GitHub\"` (id 0).",
		map[string]schema.Attribute{
			"organization":    computedString("GitHub organization that owns the app."),
			"api_url":         computedString("URL of the GitHub API."),
			"html_url":        computedString("URL of GitHub."),
			"custom_user":     computedString("SSH user for git over SSH."),
			"custom_port":     computedInt64("SSH port for git over SSH."),
			"app_id":          computedInt64("App ID of the GitHub app; null for the public source."),
			"installation_id": computedInt64("Installation ID of the GitHub app; null for the public source."),
			"client_id":       computedString("Client ID of the GitHub app."),
		})
}

func (d *githubAppDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return lookupConfigValidators()
}

func (d *githubAppDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *githubAppDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	cfg := readLookup(ctx, req.Config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	apps, err := d.client.ListGithubApps(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error listing GitHub apps", err.Error())
		return
	}
	a, ok := findApp(apps, cfg, func(a client.GithubApp) int64 { return a.ID },
		func(a client.GithubApp) string { return a.UUID }, func(a client.GithubApp) string { return a.Name }, "GitHub app", &resp.Diagnostics)
	if !ok {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, githubAppDataModel{
		lookup:       lookup{ID: types.Int64Value(a.ID), UUID: types.StringValue(a.UUID), Name: types.StringValue(a.Name)},
		Organization: emptyIsNull(a.Organization), APIURL: types.StringValue(a.APIURL), HTMLURL: types.StringValue(a.HTMLURL),
		CustomUser: types.StringValue(a.CustomUser), CustomPort: types.Int64Value(a.CustomPort),
		AppID: types.Int64PointerValue(a.AppID), InstallationID: types.Int64PointerValue(a.InstallationID),
		ClientID: emptyIsNull(a.ClientID), IsPublic: types.BoolValue(a.IsPublic), IsSystemWide: types.BoolValue(a.IsSystemWide),
	})...)
}

// GitLab apps.

type gitlabAppDataModel struct {
	lookup
	APIURL       types.String `tfsdk:"api_url"`
	HTMLURL      types.String `tfsdk:"html_url"`
	CustomUser   types.String `tfsdk:"custom_user"`
	CustomPort   types.Int64  `tfsdk:"custom_port"`
	GroupName    types.String `tfsdk:"group_name"`
	ClientID     types.String `tfsdk:"client_id"`
	RedirectURI  types.String `tfsdk:"redirect_uri"`
	IsPublic     types.Bool   `tfsdk:"is_public"`
	IsSystemWide types.Bool   `tfsdk:"is_system_wide"`
}

func (d *gitlabAppDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_gitlab_app"
}

func (d *gitlabAppDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dataSourceSchema("GitLab app", "A GitLab app that exists in Coolify, found by `id`, `uuid` or `name`. "+
		"It never gives the secrets. Coolify's public GitLab source is `name = \"Public GitLab\"`.",
		map[string]schema.Attribute{
			"api_url":      computedString("URL of the GitLab API."),
			"html_url":     computedString("URL of the GitLab instance."),
			"custom_user":  computedString("SSH user for git over SSH."),
			"custom_port":  computedInt64("SSH port for git over SSH."),
			"group_name":   computedString("GitLab group of the app."),
			"client_id":    computedString("Application ID of the GitLab OAuth application."),
			"redirect_uri": computedString("Redirect URI of the OAuth application."),
		})
}

func (d *gitlabAppDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return lookupConfigValidators()
}

func (d *gitlabAppDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *gitlabAppDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	cfg := readLookup(ctx, req.Config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	apps, err := d.client.ListGitlabApps(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error listing GitLab apps", err.Error())
		return
	}
	a, ok := findApp(apps, cfg, func(a client.GitlabApp) int64 { return a.ID },
		func(a client.GitlabApp) string { return a.UUID }, func(a client.GitlabApp) string { return a.Name }, "GitLab app", &resp.Diagnostics)
	if !ok {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, gitlabAppDataModel{
		lookup: lookup{ID: types.Int64Value(a.ID), UUID: types.StringValue(a.UUID), Name: types.StringValue(a.Name)},
		APIURL: types.StringValue(a.APIURL), HTMLURL: types.StringValue(a.HTMLURL),
		CustomUser: types.StringValue(a.CustomUser), CustomPort: types.Int64Value(a.CustomPort),
		GroupName: emptyIsNull(a.GroupName), ClientID: emptyIsNull(a.ClientID), RedirectURI: emptyIsNull(a.RedirectURI),
		IsPublic: types.BoolValue(a.IsPublic), IsSystemWide: types.BoolValue(a.IsSystemWide),
	})...)
}

// Gitea apps: the API only lists them (no create, update or delete).

type giteaAppDataModel struct {
	lookup
	Organization types.String `tfsdk:"organization"`
	APIURL       types.String `tfsdk:"api_url"`
	HTMLURL      types.String `tfsdk:"html_url"`
	CustomUser   types.String `tfsdk:"custom_user"`
	CustomPort   types.Int64  `tfsdk:"custom_port"`
	ClientID     types.String `tfsdk:"client_id"`
	IsConnected  types.Bool   `tfsdk:"is_connected"`
	IsPublic     types.Bool   `tfsdk:"is_public"`
	IsSystemWide types.Bool   `tfsdk:"is_system_wide"`
}

func (d *giteaAppDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_gitea_app"
}

func (d *giteaAppDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dataSourceSchema("Gitea app", "A Gitea app that exists in Coolify, found by `id`, `uuid` or `name`. "+
		"The Coolify API cannot create Gitea apps: add them in the Coolify UI. It never gives the secrets.",
		map[string]schema.Attribute{
			"organization": computedString("Owners (comma-separated) whose repositories the app may use; empty allows all."),
			"api_url":      computedString("URL of the Gitea API."),
			"html_url":     computedString("URL of the Gitea instance."),
			"custom_user":  computedString("SSH user for git over SSH."),
			"custom_port":  computedInt64("SSH port for git over SSH."),
			"client_id":    computedString("Client ID of the Gitea OAuth application."),
			"is_connected": schema.BoolAttribute{MarkdownDescription: "Coolify has an access token for Gitea.", Computed: true},
		})
}

func (d *giteaAppDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return lookupConfigValidators()
}

func (d *giteaAppDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
	common.RequireVersion(ctx, d.client, "coolify_gitea_app", "4.7.0", &resp.Diagnostics)
}

func (d *giteaAppDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	cfg := readLookup(ctx, req.Config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	apps, err := d.client.ListGiteaApps(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error listing Gitea apps", err.Error())
		return
	}
	a, ok := findApp(apps, cfg, func(a client.GiteaApp) int64 { return a.ID },
		func(a client.GiteaApp) string { return a.UUID }, func(a client.GiteaApp) string { return a.Name }, "Gitea app", &resp.Diagnostics)
	if !ok {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, giteaAppDataModel{
		lookup:       lookup{ID: types.Int64Value(a.ID), UUID: types.StringValue(a.UUID), Name: types.StringValue(a.Name)},
		Organization: emptyIsNull(a.Organization), APIURL: types.StringValue(a.APIURL), HTMLURL: types.StringValue(a.HTMLURL),
		CustomUser: types.StringValue(a.CustomUser), CustomPort: types.Int64Value(a.CustomPort), ClientID: emptyIsNull(a.ClientID),
		IsConnected: types.BoolValue(a.IsConnected), IsPublic: types.BoolValue(a.IsPublic), IsSystemWide: types.BoolValue(a.IsSystemWide),
	})...)
}
