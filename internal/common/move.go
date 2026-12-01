package common

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// The community providers that users move from with `moved {}` blocks (todo/13-migration.md).
const (
	CoolifyTerraformProvider = "registry.terraform.io/coolify-terraform/coolify"
	SierraJCProvider         = "registry.terraform.io/sierrajc/coolify"
)

// MoveSource is a resource type of another provider whose state can move into one of ours.
type MoveSource struct {
	// Provider is the full source provider address, e.g. CoolifyTerraformProvider.
	Provider string
	// Type is the source resource type, e.g. coolify_environment.
	Type string
	// Copy maps our attribute to theirs. Only the identity is copied (uuids of the object and its
	// parents, as strings): the refresh after the move reads everything else from Coolify.
	Copy map[string]string
	// Optional maps attributes that are copied when the source has them.
	Optional map[string]string
	// When names a source attribute that must be set for this source to apply: one of their
	// types can match several of ours (an environment_variable of an application or a service).
	When string
}

// MoveFrom returns the state mover for `moved {}` blocks from the sources. A move from any
// other provider or type leaves the target state unset, so Terraform reports that the move is
// not supported.
func MoveFrom(sources ...MoveSource) []resource.StateMover {
	return []resource.StateMover{{
		StateMover: func(ctx context.Context, req resource.MoveStateRequest, resp *resource.MoveStateResponse) {
			for _, src := range sources {
				if !strings.EqualFold(req.SourceProviderAddress, src.Provider) || req.SourceTypeName != src.Type {
					continue
				}
				if req.SourceRawState == nil || req.SourceRawState.JSON == nil {
					resp.Diagnostics.AddError("Cannot move the resource", "The state of "+src.Type+" is empty.")
					return
				}
				var raw map[string]any
				if err := json.Unmarshal(req.SourceRawState.JSON, &raw); err != nil {
					resp.Diagnostics.AddError("Cannot move the resource", "Reading the state of "+src.Type+": "+err.Error())
					return
				}
				if v, _ := raw[src.When].(string); src.When != "" && v == "" {
					continue
				}
				for ours, theirs := range src.Optional {
					if v, ok := raw[theirs].(string); ok && v != "" {
						resp.Diagnostics.Append(resp.TargetState.SetAttribute(ctx, path.Root(ours), v)...)
					}
				}
				for ours, theirs := range src.Copy {
					v, ok := raw[theirs].(string)
					if !ok || v == "" {
						resp.Diagnostics.AddError("Cannot move the resource",
							fmt.Sprintf("The state of %s has no %s. Import the object instead.", src.Type, theirs))
						return
					}
					resp.Diagnostics.Append(resp.TargetState.SetAttribute(ctx, path.Root(ours), v)...)
				}
				return
			}
		},
	}}
}
