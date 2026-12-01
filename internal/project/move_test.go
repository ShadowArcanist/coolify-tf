package project_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/common"
	"github.com/coollabsio/coolify-terraform/internal/project"
)

// TestProject_moveState: a `moved {}` block from the community providers takes the uuid; any
// other source is not moved.
func TestProject_moveState(t *testing.T) {
	r, ok := project.NewProjectResource().(resource.ResourceWithMoveState)
	if !ok {
		t.Fatal("coolify_project does not implement MoveState")
	}
	s := acctest.ResourceSchema(t, project.NewProjectResource())
	move := func(provider, typ, state string) (resource.MoveStateResponse, string) {
		resp := resource.MoveStateResponse{TargetState: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(t.Context()), nil)}}
		req := resource.MoveStateRequest{SourceProviderAddress: provider, SourceTypeName: typ, SourceRawState: &tfprotov6.RawState{JSON: []byte(state)}}
		for _, m := range r.MoveState(t.Context()) {
			m.StateMover(t.Context(), req, &resp)
		}
		var uuid types.String
		if !resp.TargetState.Raw.IsNull() {
			resp.Diagnostics.Append(resp.TargetState.GetAttribute(t.Context(), path.Root("uuid"), &uuid)...)
		}
		return resp, uuid.ValueString()
	}
	for _, provider := range []string{common.CoolifyTerraformProvider, common.SierraJCProvider} {
		resp, uuid := move(provider, "coolify_project", `{"uuid":"p1","name":"web","id":4}`)
		if resp.Diagnostics.HasError() || uuid != "p1" {
			t.Errorf("%s: uuid = %q, diagnostics %v", provider, uuid, resp.Diagnostics)
		}
	}
	if resp, _ := move("registry.terraform.io/someone/other", "coolify_project", `{"uuid":"p1"}`); !resp.TargetState.Raw.IsNull() {
		t.Error("a move from another provider set the state")
	}
	if resp, _ := move(common.CoolifyTerraformProvider, "coolify_project", `{"name":"web"}`); !resp.Diagnostics.HasError() {
		t.Error("a state without uuid moved without an error")
	}
}
