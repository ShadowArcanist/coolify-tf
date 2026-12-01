package common

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// SecretToSend returns the secret to send: on create (creating) the configured one, on update only
// when it changed (another value, or another write-only version).
func SecretToSend(ctx context.Context, config tfsdk.Config, name string, plan, state types.String, planVersion, stateVersion types.Int64, creating bool) (*string, diag.Diagnostics) {
	if !plan.IsNull() {
		if creating || !plan.Equal(state) {
			return plan.ValueStringPointer(), nil
		}
		return nil, nil
	}
	if planVersion.IsNull() || (!creating && planVersion.Equal(stateVersion)) {
		return nil, nil
	}
	var writeOnly types.String
	diags := config.GetAttribute(ctx, path.Root(name+"_wo"), &writeOnly)
	return writeOnly.ValueStringPointer(), diags
}
