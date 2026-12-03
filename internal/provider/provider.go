// Package provider implements the Coolify Terraform provider.
package provider

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"

	"github.com/coollabsio/terraform-provider-coolify/internal/actions"
	"github.com/coollabsio/terraform-provider-coolify/internal/application"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/cloud"
	"github.com/coollabsio/terraform-provider-coolify/internal/cloudserver"
	"github.com/coollabsio/terraform-provider-coolify/internal/database"
	"github.com/coollabsio/terraform-provider-coolify/internal/databasebackup"
	"github.com/coollabsio/terraform-provider-coolify/internal/dns"
	"github.com/coollabsio/terraform-provider-coolify/internal/env"
	"github.com/coollabsio/terraform-provider-coolify/internal/gitapp"
	"github.com/coollabsio/terraform-provider-coolify/internal/integration"
	"github.com/coollabsio/terraform-provider-coolify/internal/notification"
	"github.com/coollabsio/terraform-provider-coolify/internal/privatekey"
	"github.com/coollabsio/terraform-provider-coolify/internal/project"
	"github.com/coollabsio/terraform-provider-coolify/internal/s3storage"
	"github.com/coollabsio/terraform-provider-coolify/internal/scheduledtask"
	"github.com/coollabsio/terraform-provider-coolify/internal/secretmanager"
	"github.com/coollabsio/terraform-provider-coolify/internal/server"
	"github.com/coollabsio/terraform-provider-coolify/internal/serversetting"
	"github.com/coollabsio/terraform-provider-coolify/internal/service"
	"github.com/coollabsio/terraform-provider-coolify/internal/setting"
	"github.com/coollabsio/terraform-provider-coolify/internal/storage"
	"github.com/coollabsio/terraform-provider-coolify/internal/tag"
	"github.com/coollabsio/terraform-provider-coolify/internal/team"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Environment variables read by the provider.
const (
	EnvEndpoint      = "COOLIFY_ENDPOINT"
	EnvToken         = "COOLIFY_TOKEN"
	EnvAllowInsecure = "COOLIFY_ALLOW_INSECURE"
	EnvDevkitRun     = "DEVKIT_RUN"
	EnvDevkitTest    = "DEVKIT_TEST"
)

var (
	_ provider.Provider            = &CoolifyProvider{}
	_ provider.ProviderWithActions = &CoolifyProvider{}
)

// CoolifyProvider defines the provider implementation.
type CoolifyProvider struct {
	// version is set to the provider version on release, "dev" when the
	// provider is built and ran locally, and "test" when running tests.
	version string
}

type coolifyProviderModel struct {
	Endpoint      types.String `tfsdk:"endpoint"`
	Token         types.String `tfsdk:"token"`
	AllowInsecure types.Bool   `tfsdk:"allow_insecure"`
}

// New returns a function that creates the provider, as providerserver expects.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &CoolifyProvider{version: version}
	}
}

func (p *CoolifyProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "coolify"
	resp.Version = p.version
}

func (p *CoolifyProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage [Coolify](https://coolify.io) resources through the Coolify API.\n\n" +
			"The provider supports Coolify v" + client.MinimumVersion + " and newer and is tested with every minor version from there. Items that need a newer Coolify than the instance runs fail at plan time with the version they need. " +
			"It needs Terraform 1.14 or newer, or OpenTofu 1.13 or newer (OpenTofu has no `action` blocks, so it cannot use the actions).\n\n" +
			"**HTTPS and proxies.** The provider checks the certificate of the endpoint with the trust store of the system and never " +
			"skips that check. For a Coolify with a certificate from a private CA, add the CA to the system's trust store (on Linux " +
			"`SSL_CERT_FILE` also works). An HTTP proxy is used from `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY`. Redirects are not " +
			"followed: set the endpoint to the API URL itself.\n\n" +
			"**Debugging.** With `TF_LOG=DEBUG` Terraform shows each request of the provider to Coolify: method, path, status and " +
			"time (never the token or a request or answer body, which can hold secrets).\n\n" +
			"**Token permissions.** `read`, `write` and `delete` cover most resources. Coolify v4.5 has no `delete` permission: " +
			"there `write` allows destroying, and destroying an application, database or service also needs `deploy`. Some need more:\n\n" +
			"- `deploy`: the actions that deploy, start, stop or restart, enabled scheduled tasks, file content of storages, " +
			"log drains, Sentinel, public databases, registry logins, the proxy configuration, deleting cloud server machines and " +
			"`instant_validate`.\n" +
			"- `read:sensitive`: reading secrets Coolify generated (database passwords and connection URLs), registry logins and " +
			"`wait` of the `coolify_validate_server` action (the validation logs). " +
			"Without it the provider keeps secrets from the configuration and shows generated ones as null.\n" +
			"- `write:sensitive` and a root-team token: the instance email settings (`coolify_setting_email`).\n" +
			"- A team admin or owner: S3 storages, cloud tokens, integration tokens, notification settings and some application, " +
			"database and service flags.\n\n" +
			"Coolify allows 200 API requests per minute per token by default. When Coolify answers 429, the provider waits and tries again " +
			"(up to 5 times), so a large configuration gets slower instead of failing. To raise the limit, set `API_RATE_LIMIT` in Coolify's `.env` " +
			"(`/data/coolify/source/.env`) and restart Coolify.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "Base URL of the Coolify API, including `/api/v1`, e.g. `https://coolify.example.com/api/v1`. " +
					"Can also be set with the `" + EnvEndpoint + "` environment variable.",
				Optional: true,
			},
			"token": schema.StringAttribute{
				MarkdownDescription: "Coolify API token. Create one in the Coolify UI under **Keys & Tokens > API tokens** " +
					"with the `root` permission, or with only what your configuration needs (see **Token permissions** above; " +
					"Coolify v4.5 has no `delete`, there `write` allows destroying). " +
					"Can also be set with the `" + EnvToken + "` environment variable (recommended, so the token is not in your configuration).",
				Optional:  true,
				Sensitive: true,
			},
			"allow_insecure": schema.BoolAttribute{
				MarkdownDescription: "Allow an `http` endpoint on another machine. Without it, the provider refuses such an endpoint, " +
					"because the token and secrets such as private keys would go over the network unencrypted. " +
					"`http` to this machine (`localhost`, `127.0.0.1`, `::1`) is always allowed. " +
					"Can also be set with the `" + EnvAllowInsecure + "` environment variable (`true` or `false`).",
				Optional: true,
			},
		},
	}
}

func (p *CoolifyProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config coolifyProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if config.Endpoint.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Unknown Coolify API endpoint",
			"The endpoint depends on a value that is only known after apply. Set it to a static value or use the "+EnvEndpoint+" environment variable.")
	}
	if config.AllowInsecure.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("allow_insecure"), "Unknown allow_insecure",
			"allow_insecure depends on a value that is only known after apply. Set it to a static value or use the "+EnvAllowInsecure+" environment variable.")
	}
	if config.Token.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Unknown Coolify API token",
			"The token depends on a value that is only known after apply. Set it to a static value or use the "+EnvToken+" environment variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := os.Getenv(EnvEndpoint)
	if !config.Endpoint.IsNull() {
		endpoint = config.Endpoint.ValueString()
	}
	token := os.Getenv(EnvToken)
	if !config.Token.IsNull() {
		token = config.Token.ValueString()
	}

	allowInsecure := config.AllowInsecure.ValueBool()
	if config.AllowInsecure.IsNull() {
		if env := os.Getenv(EnvAllowInsecure); env != "" {
			var err error
			if allowInsecure, err = strconv.ParseBool(env); err != nil {
				resp.Diagnostics.AddAttributeError(path.Root("allow_insecure"), "Invalid "+EnvAllowInsecure,
					EnvAllowInsecure+" must be true or false, not "+strconv.Quote(env)+".")
			}
		}
	}

	if endpoint == "" {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Missing Coolify API endpoint",
			"Set the endpoint argument in the provider \"coolify\" block or the "+EnvEndpoint+" environment variable, "+
				"e.g. https://coolify.example.com/api/v1.")
	}
	if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing Coolify API token",
			"Set the "+EnvToken+" environment variable (recommended) or the token argument in the provider \"coolify\" block. "+
				"Create a token in the Coolify UI under Keys & Tokens > API tokens.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	c, err := client.New(client.Config{
		Endpoint:   endpoint,
		Token:      token,
		UserAgent:  "terraform-provider-coolify/" + p.version,
		DevkitRun:  os.Getenv(EnvDevkitRun),
		DevkitTest: os.Getenv(EnvDevkitTest),
	})
	if err != nil {
		attribute := "endpoint"
		if errors.Is(err, client.ErrInvalidToken) {
			attribute = "token"
		}
		resp.Diagnostics.AddAttributeError(path.Root(attribute), "Invalid Coolify API configuration", err.Error())
		return
	}
	if u, err := url.Parse(endpoint); err == nil && u.Scheme == "http" && !isLoopback(u.Hostname()) && !allowInsecure {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Unencrypted Coolify API endpoint",
			"The endpoint uses http, so the API token and secrets such as private keys would go over the network unencrypted. "+
				"Use https, or set allow_insecure = true in the provider \"coolify\" block (or "+EnvAllowInsecure+"=true) to accept the risk.")
		return
	}

	// Coolify versions before the minimum lack most routes and fields that the provider uses. A
	// failed request is not an error here: the resources report it with more context.
	if v, err := c.Version(ctx); err == nil && client.VersionOlder(v, client.MinimumVersion) {
		resp.Diagnostics.AddError("Coolify version not supported",
			fmt.Sprintf("Coolify at %s runs v%s; this provider supports Coolify v%s and newer. Update Coolify.",
				endpoint, v, client.MinimumVersion))
		return
	}

	resp.DataSourceData = c
	resp.ResourceData = c
	resp.ActionData = c
}

// isLoopback reports whether host is this machine, where http does not leave the host.
func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (p *CoolifyProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		project.NewProjectResource,
		privatekey.NewPrivateKeyResource,
		project.NewProjectEnvironmentResource,
		server.NewServerResource,
		server.NewServerDestinationResource,
		application.NewApplicationResource,
		database.NewPostgresqlResource,
		database.NewRedisResource,
		database.NewKeydbResource,
		database.NewDragonflyResource,
		database.NewMysqlResource,
		database.NewMariadbResource,
		database.NewMongodbResource,
		database.NewClickhouseResource,
		database.NewSqliteResource,
		service.NewServiceResource,
		env.NewApplicationEnvResource,
		env.NewDatabaseEnvResource,
		env.NewServiceEnvResource,
		env.NewTeamEnvResource,
		env.NewProjectEnvResource,
		env.NewProjectEnvironmentEnvResource,
		env.NewServerEnvResource,
		tag.NewTagResource,
		scheduledtask.NewApplicationScheduledTaskResource,
		scheduledtask.NewServiceScheduledTaskResource,
		s3storage.NewS3StorageResource,
		gitapp.NewGithubAppResource,
		gitapp.NewGitlabAppResource,
		storage.NewApplicationStorageResource,
		storage.NewDatabaseStorageResource,
		storage.NewServiceStorageResource,
		storage.NewApplicationStorageBackupResource,
		storage.NewDatabaseStorageBackupResource,
		storage.NewServiceStorageBackupResource,
		cloud.NewCloudTokenResource,
		cloud.NewCloudInitScriptResource,
		databasebackup.NewDatabaseBackupResource,
		integration.NewIntegrationTokenResource,
		dns.NewApplicationDNSResource,
		dns.NewServiceDNSResource,
		notification.NewEmailResource,
		notification.NewDiscordResource,
		notification.NewSlackResource,
		notification.NewTelegramResource,
		notification.NewPushoverResource,
		notification.NewWebhookResource,
		team.NewTeamResource,
		setting.NewEmailResource,
		serversetting.NewDockerCleanupResource,
		serversetting.NewLogDrainResource,
		serversetting.NewSentinelResource,
		serversetting.NewImageScanningResource,
		serversetting.NewCloudflareTunnelResource,
		serversetting.NewProxyResource,
		server.NewServerRegistryResource,
		application.NewApplicationDestinationResource,
		service.NewServiceApplicationResource,
		service.NewServiceDatabaseResource,
		secretmanager.NewApplicationSecretManagerResource,
		secretmanager.NewServiceSecretManagerResource,
		secretmanager.NewDatabaseSecretManagerResource,
		cloudserver.NewHetznerServerResource,
		cloudserver.NewDigitalOceanServerResource,
		cloudserver.NewVultrServerResource,
		cloudserver.NewHostingerServerResource,
	}
}

func (p *CoolifyProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		project.NewProjectDataSource,
		project.NewProjectEnvironmentDataSource,
		privatekey.NewPrivateKeyDataSource,
		server.NewServerDataSource,
		server.NewServerDestinationDataSource,
		server.NewDestinationsDataSource,
		server.NewServerDomainsDataSource,
		server.NewServerResourcesDataSource,
		project.NewResourcesDataSource,
		team.NewTeamDataSource,
		team.NewTeamMembersDataSource,
		application.NewApplicationDataSource,
		database.NewDatabaseDataSource,
		service.NewServiceDataSource,
		s3storage.NewS3StorageDataSource,
		gitapp.NewGithubAppDataSource,
		gitapp.NewGitlabAppDataSource,
		gitapp.NewGiteaAppDataSource,
		gitapp.NewGithubAppRepositoriesDataSource,
		gitapp.NewGithubAppBranchesDataSource,
		cloud.NewCloudTokenDataSource,
		cloud.NewCloudInitScriptDataSource,
		dns.NewDNSZoneDataSource,
		secretmanager.NewApplicationSecretManagerKeysDataSource,
		secretmanager.NewServiceSecretManagerKeysDataSource,
		secretmanager.NewDatabaseSecretManagerKeysDataSource,
		cloudserver.NewHetznerLocationsDataSource,
		cloudserver.NewHetznerServerTypesDataSource,
		cloudserver.NewHetznerImagesDataSource,
		cloudserver.NewHetznerSSHKeysDataSource,
		cloudserver.NewHetznerFirewallsDataSource,
		cloudserver.NewHetznerNetworksDataSource,
		cloudserver.NewDigitalOceanRegionsDataSource,
		cloudserver.NewDigitalOceanSizesDataSource,
		cloudserver.NewDigitalOceanImagesDataSource,
		cloudserver.NewDigitalOceanSSHKeysDataSource,
		cloudserver.NewVultrRegionsDataSource,
		cloudserver.NewVultrPlansDataSource,
		cloudserver.NewVultrOperatingSystemsDataSource,
		cloudserver.NewVultrSSHKeysDataSource,
		cloudserver.NewHostingerDataCentersDataSource,
		cloudserver.NewHostingerCatalogDataSource,
		cloudserver.NewHostingerTemplatesDataSource,
		cloudserver.NewHostingerSSHKeysDataSource,
		cloudserver.NewHostingerPostInstallScriptsDataSource,
	}
}

// Actions are operations that Terraform runs only when the user asks (Terraform >= 1.14).
func (p *CoolifyProvider) Actions(ctx context.Context) []func() action.Action {
	return []func() action.Action{
		actions.NewDeployAction,
		actions.NewStartAction,
		actions.NewStopAction,
		actions.NewRestartAction,
		actions.NewValidateServerAction,
		actions.NewValidateS3StorageAction,
		actions.NewValidateCloudTokenAction,
		actions.NewRunDatabaseBackupAction,
		actions.NewRunScheduledTaskAction,
		actions.NewRunDockerCleanupAction,
		actions.NewRunStorageBackupAction,
		actions.NewRestartProxyAction,
		actions.NewSyncDNSZonesAction,
		actions.NewImportSecretManagerKeysAction,
	}
}
