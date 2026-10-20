package provider

import (
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestProvider_schema(t *testing.T) {
	resp := &provider.SchemaResponse{}
	New("test")().Schema(t.Context(), provider.SchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	if diags := resp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
		t.Fatal(diags)
	}
	token, ok := resp.Schema.Attributes["token"]
	if !ok || !token.IsSensitive() {
		t.Error("provider attribute token must be Sensitive")
	}
	if resp.Schema.Attributes["endpoint"].IsSensitive() {
		t.Error("provider attribute endpoint should not be Sensitive")
	}
}

func TestProvider_configure(t *testing.T) {
	str := func(s string) *string { return &s }
	tests := []struct {
		name                  string
		envEndpoint, envToken string
		cfgEndpoint, cfgToken *string
		wantErrors            []string
	}{
		{name: "from env", envEndpoint: "https://env.example.com/api/v1", envToken: "env-token"},
		{name: "from config", cfgEndpoint: str("https://cfg.example.com/api/v1"), cfgToken: str("cfg-token")},
		{name: "config overrides env", envEndpoint: "not a url", envToken: "env-token", cfgEndpoint: str("https://cfg.example.com/api/v1")},
		{name: "missing both", wantErrors: []string{"Missing Coolify API endpoint", "Missing Coolify API token"}},
		{name: "missing token", envEndpoint: "https://env.example.com/api/v1", wantErrors: []string{"Missing Coolify API token"}},
		{name: "invalid endpoint", envEndpoint: "coolify.example.com", envToken: "t", wantErrors: []string{"Invalid Coolify API configuration"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(EnvEndpoint, tt.envEndpoint)
			t.Setenv(EnvToken, tt.envToken)

			resp := configureProvider(t, tt.cfgEndpoint, tt.cfgToken)

			var got []string
			for _, d := range resp.Diagnostics.Errors() {
				got = append(got, d.Summary())
			}
			if strings.Join(got, "|") != strings.Join(tt.wantErrors, "|") {
				t.Fatalf("errors = %q, want %q", got, tt.wantErrors)
			}
			if len(tt.wantErrors) == 0 {
				if _, ok := resp.ResourceData.(*client.Client); !ok {
					t.Errorf("ResourceData = %T, want *client.Client", resp.ResourceData)
				}
			}
		})
	}
}

func configureProvider(t *testing.T, endpoint, token *string) *provider.ConfigureResponse {
	t.Helper()
	p := New("test")()
	schemaResp := &provider.SchemaResponse{}
	p.Schema(t.Context(), provider.SchemaRequest{}, schemaResp)

	strValue := func(s *string) tftypes.Value {
		if s == nil {
			return tftypes.NewValue(tftypes.String, nil)
		}
		return tftypes.NewValue(tftypes.String, *s)
	}
	raw := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(t.Context()), map[string]tftypes.Value{
		"endpoint": strValue(endpoint),
		"token":    strValue(token),
	})

	resp := &provider.ConfigureResponse{}
	p.Configure(t.Context(), provider.ConfigureRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw}}, resp)
	return resp
}
