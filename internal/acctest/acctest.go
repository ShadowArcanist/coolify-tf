// Package acctest holds what the resource tests of all domains share: the provider under test,
// the API client, schema checks, the Coolify emulator setups and configurations that several
// domains build on (a project, an application, a service).
//
// Every resource test case is a function that returns a TestCase. It runs twice:
//   - TestAcc<Name>_<case>: against a real Coolify (TF_ACC=1, COOLIFY_ENDPOINT, COOLIFY_TOKEN).
//   - Test<Name>_<case>: against the Coolify emulator (internal/emulator), in memory, always.
package acctest

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// ProviderFactories starts the provider in-process for every
// Terraform command a test runs.
var ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"coolify": provider.NewServer("test"),
}

// PreCheck fails early when no Coolify API is configured.
func PreCheck(t *testing.T) {
	t.Helper()
	for _, env := range []string{provider.EnvEndpoint, provider.EnvToken} {
		if strings.TrimSpace(os.Getenv(env)) == "" {
			t.Fatalf("%s must be set for acceptance tests", env)
		}
	}
	skipUnprivileged(t)
	t.Setenv(provider.EnvDevkitTest, devkitTest(t))
}

// devkitTest is the test name that the provider and the test clients send to the devkit
// (X-Devkit-Test), only in a devkit run: the top-level test, as go test -json reports it.
func devkitTest(t *testing.T) string {
	if os.Getenv(provider.EnvDevkitRun) == "" {
		return ""
	}
	name, _, _ := strings.Cut(t.Name(), "/")
	return name
}

// SkipBelow skips the test when the Coolify under test runs a version older than minimum, the first
// version that has what the test needs. Without TF_ACC it does nothing. The emulator answers
// client.TestedVersion.
func SkipBelow(t *testing.T, minimum string) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		return // no Coolify: tfresource.Test skips the test
	}
	v, err := Client(t).Version(t.Context())
	if err != nil {
		t.Fatalf("reading the Coolify version: %v", err)
	}
	if client.VersionOlder(v, minimum) {
		t.Skipf("needs Coolify v%s or newer; the instance runs v%s", minimum, v)
	}
}

// Below returns the SkipFunc of a test step that needs Coolify minimum or newer: the step is
// skipped on an older Coolify. Without TF_ACC (the emulator) it never skips.
func Below(t *testing.T, minimum string) func() (bool, error) {
	return func() (bool, error) {
		if os.Getenv("TF_ACC") == "" {
			return false, nil
		}
		v, err := Client(t).Version(t.Context())
		if err != nil {
			return false, err
		}
		return client.VersionOlder(v, minimum), nil
	}
}

// Client talks to the same API as the provider under test.
func Client(t *testing.T) *client.Client {
	t.Helper()
	c, err := client.New(client.Config{
		Endpoint:   os.Getenv(provider.EnvEndpoint),
		Token:      os.Getenv(provider.EnvToken),
		UserAgent:  "terraform-provider-coolify/test",
		DevkitRun:  os.Getenv(provider.EnvDevkitRun),
		DevkitTest: devkitTest(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// ResourceSchema returns the schema of r and fails when it is not a valid schema.
func ResourceSchema(t *testing.T, r resource.Resource) schema.Schema {
	t.Helper()
	resp := &resource.SchemaResponse{}
	r.Schema(t.Context(), resource.SchemaRequest{}, resp)
	if diags := resp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
		t.Fatal(diags)
	}
	return resp.Schema
}

// CheckRequiresReplace fails unless exactly the attributes in want make Terraform destroy and
// recreate the resource when they change (a RequiresReplace plan modifier). It is the
// "replace" contract check of a resource: with no attributes in want, it proves that every
// change is an update in place. A RequiresReplaceIf modifier with its own description is not
// detected.
func CheckRequiresReplace(t *testing.T, s schema.Schema, want ...string) {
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

// ErrorText matches an error message in Terraform's output, which wraps long lines at any space.
func ErrorText(message string) *regexp.Regexp {
	return regexp.MustCompile(strings.Join(strings.Fields(regexp.QuoteMeta(message)), `\s+`))
}

// DataSourceSchema returns the schema of d and fails when it is not a valid schema.
func DataSourceSchema(t *testing.T, d datasource.DataSource) dsschema.Schema {
	t.Helper()
	resp := &datasource.SchemaResponse{}
	d.Schema(t.Context(), datasource.SchemaRequest{}, resp)
	if diags := resp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
		t.Fatal(diags)
	}
	return resp.Schema
}

// StateUUID returns the uuid of the resource at addr, for ImportStateIdFunc and checks.
func StateUUID(addr string) func(*terraform.State) (string, error) {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[addr]
		if !ok {
			return "", fmt.Errorf("%s not in state", addr)
		}
		return rs.Primary.Attributes["uuid"], nil
	}
}

// ExactlyOneOf matches the error of a data source configured with none or both of uuid and name.
var ExactlyOneOf = regexp.MustCompile(`Exactly one of these attributes must be configured`)

// SameAs expects that the data source has the resource's value for each attribute.
func SameAs(dataAddr, resourceAddr string, attrs ...string) []statecheck.StateCheck {
	checks := make([]statecheck.StateCheck, 0, len(attrs))
	for _, attr := range attrs {
		checks = append(checks, statecheck.CompareValuePairs(dataAddr, tfjsonpath.New(attr), resourceAddr, tfjsonpath.New(attr), compare.ValuesSame()))
	}
	return checks
}

// DataSourceCase is a data source test case: the provider under test and the given steps.
func DataSourceCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProviderFactories,
		Steps:                    steps,
	}
}

// CheckMoveState runs the resource's MoveState for a source state, as Terraform does for a
// `moved {}` block, and checks the attributes of the result (strings, and Int64 values in decimal;
// "" expects null). want nil expects no move.
func CheckMoveState(t *testing.T, r resource.Resource, provider, typ, state string, want map[string]string) {
	t.Helper()
	mover, ok := r.(resource.ResourceWithMoveState)
	if !ok {
		t.Fatalf("%T does not implement MoveState", r)
	}
	s := ResourceSchema(t, r)
	resp := resource.MoveStateResponse{TargetState: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(t.Context()), nil)}}
	req := resource.MoveStateRequest{SourceProviderAddress: provider, SourceTypeName: typ, SourceRawState: &tfprotov6.RawState{JSON: []byte(state)}}
	for _, m := range mover.MoveState(t.Context()) {
		m.StateMover(t.Context(), req, &resp)
	}
	if resp.Diagnostics.HasError() {
		t.Fatalf("move from %s: %v", typ, resp.Diagnostics)
	}
	if want == nil {
		if !resp.TargetState.Raw.IsNull() {
			t.Errorf("move from %s %s set a state, want none", provider, typ)
		}
		return
	}
	for name, value := range want {
		var got attr.Value
		if diags := resp.TargetState.GetAttribute(t.Context(), path.Root(name), &got); diags.HasError() {
			t.Fatalf("move from %s: %s: %v", typ, name, diags)
		}
		var text string
		switch v := got.(type) {
		case types.String:
			text = v.ValueString()
		case types.Int64:
			text = strconv.FormatInt(v.ValueInt64(), 10)
		}
		if got.IsNull() != (value == "") || text != value {
			t.Errorf("move from %s: %s = %s, want %q", typ, name, got, value)
		}
	}
}
