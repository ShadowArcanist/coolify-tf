// Package provider implements the Coolify Terraform provider.
package provider

import (
	"context"
	"os"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Environment variables read by the provider.
const (
	EnvEndpoint  = "COOLIFY_ENDPOINT"
	EnvToken     = "COOLIFY_TOKEN"
	EnvDevkitRun = "DEVKIT_RUN"
)

var _ provider.Provider = &CoolifyProvider{}

// CoolifyProvider defines the provider implementation.
type CoolifyProvider struct {
	// version is set to the provider version on release, "dev" when the
	// provider is built and ran locally, and "test" when running tests.
	version string
}

type coolifyProviderModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	Token    types.String `tfsdk:"token"`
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
		MarkdownDescription: "Manage [Coolify](https://coolify.io) resources through the Coolify API.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "Base URL of the Coolify API, including `/api/v1`, e.g. `https://coolify.example.com/api/v1`. " +
					"Can also be set with the `" + EnvEndpoint + "` environment variable.",
				Optional: true,
			},
			"token": schema.StringAttribute{
				MarkdownDescription: "Coolify API token. Create one in the Coolify UI under **Keys & Tokens > API tokens** " +
					"with the `read`, `write` and `delete` permissions (`delete` is needed to destroy resources). " +
					"Can also be set with the `" + EnvToken + "` environment variable (recommended, so the token is not in your configuration).",
				Optional:  true,
				Sensitive: true,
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
		Endpoint:  endpoint,
		Token:     token,
		UserAgent: "terraform-provider-coolify/" + p.version,
		DevkitRun: os.Getenv(EnvDevkitRun),
	})
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Invalid Coolify API configuration", err.Error())
		return
	}

	resp.DataSourceData = c
	resp.ResourceData = c
}

func (p *CoolifyProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewProjectResource,
		NewPrivateKeyResource,
	}
}

func (p *CoolifyProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{}
}
