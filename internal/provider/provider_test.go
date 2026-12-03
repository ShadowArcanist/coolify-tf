package provider_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestProvider_schema(t *testing.T) {
	resp := &fwprovider.SchemaResponse{}
	provider.New("test")().Schema(t.Context(), fwprovider.SchemaRequest{}, resp)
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
	yes, no := true, false
	tests := []struct {
		name                  string
		envEndpoint, envToken string
		envAllowInsecure      string
		cfgEndpoint, cfgToken *string
		cfgAllowInsecure      *bool
		wantErrors            []string
	}{
		{name: "from env", envEndpoint: "https://env.example.com/api/v1", envToken: "env-token"},
		{name: "from config", cfgEndpoint: str("https://cfg.example.com/api/v1"), cfgToken: str("cfg-token")},
		{name: "config overrides env", envEndpoint: "not a url", envToken: "env-token", cfgEndpoint: str("https://cfg.example.com/api/v1")},
		{name: "missing both", wantErrors: []string{"Missing Coolify API endpoint", "Missing Coolify API token"}},
		{name: "missing token", envEndpoint: "https://env.example.com/api/v1", wantErrors: []string{"Missing Coolify API token"}},
		{name: "invalid endpoint", envEndpoint: "coolify.example.com", envToken: "t", wantErrors: []string{"Invalid Coolify API configuration"}},
		{name: "http on the network", envEndpoint: "http://10.0.0.5:8000/api/v1", envToken: "t", wantErrors: []string{"Unencrypted Coolify API endpoint"}},
		{name: "http allowed in config", envEndpoint: "http://10.0.0.5:8000/api/v1", envToken: "t", cfgAllowInsecure: &yes},
		{name: "http allowed in env", envEndpoint: "http://10.0.0.5:8000/api/v1", envToken: "t", envAllowInsecure: "true"},
		{name: "config false wins over env", envEndpoint: "http://10.0.0.5:8000/api/v1", envToken: "t", envAllowInsecure: "true", cfgAllowInsecure: &no, wantErrors: []string{"Unencrypted Coolify API endpoint"}},
		{name: "invalid env", envEndpoint: "https://env.example.com/api/v1", envToken: "t", envAllowInsecure: "yes please", wantErrors: []string{"Invalid " + provider.EnvAllowInsecure}},
		{name: "http on this machine", envEndpoint: "http://localhost:8000/api/v1", envToken: "t"},
		{name: "http on loopback ip", envEndpoint: "http://[::1]:8000/api/v1", envToken: "t"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(provider.EnvEndpoint, tt.envEndpoint)
			t.Setenv(provider.EnvToken, tt.envToken)
			t.Setenv(provider.EnvAllowInsecure, tt.envAllowInsecure)

			resp := configureProvider(t, true, tt.cfgEndpoint, tt.cfgToken, tt.cfgAllowInsecure)

			var got []string
			for _, d := range resp.Diagnostics.Errors() {
				got = append(got, d.Summary())
			}
			if strings.Join(got, "|") != strings.Join(tt.wantErrors, "|") {
				t.Fatalf("errors = %q, want %q", got, tt.wantErrors)
			}
			if w := resp.Diagnostics.Warnings(); len(w) > 0 {
				t.Errorf("warnings = %v, want none", w)
			}
			if len(tt.wantErrors) == 0 {
				if _, ok := resp.ResourceData.(*client.Client); !ok {
					t.Errorf("ResourceData = %T, want *client.Client", resp.ResourceData)
				}
			}
		})
	}
}

// configureProvider runs Configure with the given settings. Configure also reads GET /version;
// with offline set the context is canceled, so that request fails at once without leaving the
// machine (Configure ignores the error).
func configureProvider(t *testing.T, offline bool, endpoint, token *string, allowInsecure *bool) *fwprovider.ConfigureResponse {
	t.Helper()
	ctx := t.Context()
	if offline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		cancel()
	}
	p := provider.New("test")()
	schemaResp := &fwprovider.SchemaResponse{}
	p.Schema(t.Context(), fwprovider.SchemaRequest{}, schemaResp)

	strValue := func(s *string) tftypes.Value {
		if s == nil {
			return tftypes.NewValue(tftypes.String, nil)
		}
		return tftypes.NewValue(tftypes.String, *s)
	}
	boolValue := tftypes.NewValue(tftypes.Bool, nil)
	if allowInsecure != nil {
		boolValue = tftypes.NewValue(tftypes.Bool, *allowInsecure)
	}
	raw := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(t.Context()), map[string]tftypes.Value{
		"endpoint":       strValue(endpoint),
		"token":          strValue(token),
		"allow_insecure": boolValue,
	})

	resp := &fwprovider.ConfigureResponse{}
	p.Configure(ctx, fwprovider.ConfigureRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw}}, resp)
	return resp
}

// TestProvider_versionCheck: Configure refuses a Coolify older than the minimum version, and says
// nothing for a supported version or a failed version request.
func TestProvider_versionCheck(t *testing.T) {
	for version, refuse := range map[string]bool{"4.4.6": true, "4.5.0": true, "4.0.0-beta.420": true, client.MinimumVersion: false,
		"4.6.0": false, client.TestedVersion: false, "4.8.0": false, "": false} {
		t.Run(version, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if version == "" {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				_, _ = w.Write([]byte(version))
			}))
			t.Cleanup(srv.Close)
			t.Setenv(provider.EnvEndpoint, srv.URL+"/api/v1") // loopback: http is allowed
			t.Setenv(provider.EnvToken, "t")
			t.Setenv(provider.EnvAllowInsecure, "")
			resp := configureProvider(t, false, nil, nil, nil)
			if got := resp.Diagnostics.HasError(); got != refuse {
				t.Errorf("error = %v, want %v (%v)", got, refuse, resp.Diagnostics)
			}
			if len(resp.Diagnostics.Warnings()) != 0 {
				t.Errorf("warnings: %v", resp.Diagnostics.Warnings())
			}
		})
	}
}

// TestProvider_tokenWithLineBreak: a token that no header can carry is an error on the token
// attribute, not on the endpoint.
func TestProvider_tokenWithLineBreak(t *testing.T) {
	endpoint, token := "https://coolify.example.com/api/v1", "1|abc\n"
	resp := configureProvider(t, true, &endpoint, &token, nil)
	errs := resp.Diagnostics.Errors()
	if len(errs) != 1 {
		t.Fatalf("errors: %v", errs)
	}
	withPath, ok := errs[0].(diag.DiagnosticWithPath)
	if !ok || !withPath.Path().Equal(path.Root("token")) {
		t.Errorf("error %v is not on the token attribute", errs[0])
	}
}
