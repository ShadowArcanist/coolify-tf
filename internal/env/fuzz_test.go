package env_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/env"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// FuzzImportID: an import ID is the parents and the variable, separated by "/". ImportState never
// panics; it takes an ID exactly when it has one non-empty part per attribute (a number for the
// id of a shared variable), and the state then has those parts.
func FuzzImportID(f *testing.F) {
	for _, s := range []string{"app/var", "app/", "/var", "app/var/x", "", "p/e/12", "p/e/x", "p/e/-1", "p/e/007", "p/e/99999999999999999999", "p//1", "a b/c\x00"} {
		f.Add(s)
	}
	kinds := []string{"application_env", "project_environment_env", "team_env"}
	f.Fuzz(func(t *testing.T, id string) {
		for _, name := range kinds {
			kind := env.KindOf(name)
			r, ok := env.NewResource(name)().(resource.ResourceWithImportState)
			if !ok {
				t.Fatalf("%s cannot be imported", name)
			}
			s := acctest.ResourceSchema(t, r)
			resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(t.Context()), nil)}}
			r.ImportState(t.Context(), resource.ImportStateRequest{ID: id}, resp)

			parts := strings.Split(id, "/")
			valid := len(parts) == len(kind.Parents)+1 && !strings.Contains("/"+id+"/", "//")
			if valid && kind.Shared {
				_, err := strconv.ParseInt(parts[len(parts)-1], 10, 64)
				valid = err == nil
			}
			if valid == resp.Diagnostics.HasError() {
				t.Fatalf("%s: import of %q: error = %t, want %t (%v)", name, id, resp.Diagnostics.HasError(), !valid, resp.Diagnostics)
			}
			if !valid {
				continue
			}
			for i, p := range kind.Parents {
				var got types.String
				resp.State.GetAttribute(t.Context(), path.Root(p.Name), &got)
				if got.ValueString() != parts[i] {
					t.Fatalf("%s: import of %q: %s = %s", name, id, p.Name, got)
				}
			}
			last := parts[len(parts)-1]
			if kind.Shared {
				var got types.Int64
				resp.State.GetAttribute(t.Context(), path.Root("id"), &got)
				if want, _ := strconv.ParseInt(last, 10, 64); got.ValueInt64() != want {
					t.Fatalf("%s: import of %q: id = %s", name, id, got)
				}
			} else {
				var got types.String
				resp.State.GetAttribute(t.Context(), path.Root("uuid"), &got)
				if got.ValueString() != last {
					t.Fatalf("%s: import of %q: uuid = %s", name, id, got)
				}
			}
		}
	})
}
