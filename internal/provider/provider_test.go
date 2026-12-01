package provider

import (
	"context"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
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
		{name: "invalid env", envEndpoint: "https://env.example.com/api/v1", envToken: "t", envAllowInsecure: "yes please", wantErrors: []string{"Invalid " + EnvAllowInsecure}},
		{name: "http on this machine", envEndpoint: "http://localhost:8000/api/v1", envToken: "t"},
		{name: "http on loopback ip", envEndpoint: "http://[::1]:8000/api/v1", envToken: "t"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(EnvEndpoint, tt.envEndpoint)
			t.Setenv(EnvToken, tt.envToken)
			t.Setenv(EnvAllowInsecure, tt.envAllowInsecure)

			resp := configureProvider(t, tt.cfgEndpoint, tt.cfgToken, tt.cfgAllowInsecure)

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

func configureProvider(t *testing.T, endpoint, token *string, allowInsecure *bool) *provider.ConfigureResponse {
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
	boolValue := tftypes.NewValue(tftypes.Bool, nil)
	if allowInsecure != nil {
		boolValue = tftypes.NewValue(tftypes.Bool, *allowInsecure)
	}
	raw := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(t.Context()), map[string]tftypes.Value{
		"endpoint":       strValue(endpoint),
		"token":          strValue(token),
		"allow_insecure": boolValue,
	})

	resp := &provider.ConfigureResponse{}
	p.Configure(t.Context(), provider.ConfigureRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw}}, resp)
	return resp
}

// resourceSchema returns the schema of r and fails when it is not a valid schema.
func resourceSchema(t *testing.T, r resource.Resource) schema.Schema {
	t.Helper()
	resp := &resource.SchemaResponse{}
	r.Schema(t.Context(), resource.SchemaRequest{}, resp)
	if diags := resp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
		t.Fatal(diags)
	}
	return resp.Schema
}

// checkRequiresReplace fails unless exactly the attributes in want make Terraform destroy and
// recreate the resource when they change (a RequiresReplace plan modifier). It is the
// "replace" contract check of a resource: with no attributes in want, it proves that every
// change is an update in place. A RequiresReplaceIf modifier with its own description is not
// detected.
func checkRequiresReplace(t *testing.T, s schema.Schema, want ...string) {
	t.Helper()
	for _, name := range want {
		if _, ok := s.Attributes[name]; !ok {
			t.Errorf("attribute %s is not in the schema", name)
		}
	}
	for name, attr := range s.Attributes {
		// Every attribute type has a PlanModifiers slice of its own modifier type; each has Description.
		var descriptions []string
		modifiers := reflect.ValueOf(attr).FieldByName("PlanModifiers")
		if !modifiers.IsValid() {
			t.Fatalf("attribute %s: %T has no PlanModifiers field", name, attr)
		}
		for i := range modifiers.Len() {
			m, ok := modifiers.Index(i).Interface().(interface{ Description(context.Context) string })
			if !ok {
				t.Fatalf("attribute %s: plan modifier %T has no Description", name, modifiers.Index(i).Interface())
			}
			descriptions = append(descriptions, m.Description(t.Context()))
		}
		replaces := slices.ContainsFunc(descriptions, func(d string) bool { return strings.Contains(d, "destroy and recreate") })
		if replaces != slices.Contains(want, name) {
			t.Errorf("attribute %s: requires replace = %t, want %t", name, replaces, !replaces)
		}
	}
}

// errorText matches an error message in Terraform's output, which wraps long lines at any space.
func errorText(message string) *regexp.Regexp {
	return regexp.MustCompile(strings.Join(strings.Fields(regexp.QuoteMeta(message)), `\s+`))
}

// dataSourceSchema returns the schema of d and fails when it is not a valid schema.
func dataSourceSchema(t *testing.T, d datasource.DataSource) dsschema.Schema {
	t.Helper()
	resp := &datasource.SchemaResponse{}
	d.Schema(t.Context(), datasource.SchemaRequest{}, resp)
	if diags := resp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
		t.Fatal(diags)
	}
	return resp.Schema
}

func TestProvider_versionOlder(t *testing.T) {
	for _, c := range []struct {
		v     string
		older bool
	}{
		{"4.7.9", true}, {"4.6.12", true}, {"3.12.36", true}, {"4.0.0-beta.420", true}, {"4.7.10-beta.1", true},
		{"4.7.10", false}, {"v4.7.10", false}, {"4.7.11", false}, {"4.8.0-beta.1", false}, {"5.0.0", false},
		{"", false}, {"unknown", false}, {"4.7", false},
	} {
		if got := versionOlder(c.v, "4.7.10"); got != c.older {
			t.Errorf("versionOlder(%q, 4.7.10) = %v, want %v", c.v, got, c.older)
		}
	}
}
