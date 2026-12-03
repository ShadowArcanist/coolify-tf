package common

import (
	"context"
	"fmt"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// PlacementAttributes are project_uuid, environment_uuid, server_uuid and destination_uuid. Coolify
// returns the placement only as numeric ids, so these come from the state. kind is "application",
// "database", ...
func PlacementAttributes(kind string) map[string]schema.Attribute {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	destination := "Changing the destination will destroy and recreate the resource (not after an import, where it is unknown)."
	return map[string]schema.Attribute{
		"project_uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the project. Changing it creates a new " + kind + ".",
			Required:            true, PlanModifiers: replace,
		},
		"environment_uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the environment in the project. Changing it creates a new " + kind + ".",
			Required:            true, PlanModifiers: replace,
		},
		"server_uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the server that runs the " + kind + ". Changing it creates a new " + kind + ".",
			Required:            true, PlanModifiers: replace,
		},
		"destination_uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the destination (Docker network) on the server. Needed when the server has more than one; " +
				"Coolify ignores it when the server has only one. Changing it creates a new " + kind + ". Coolify does not return it, " +
				"so after an import the first apply only stores it.",
			Optional: true,
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIf(
				func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
					resp.RequiresReplace = !req.StateValue.IsNull() // null after an import: nothing to compare
				},
				destination, destination,
			)},
		},
	}
}

// MovablePlacementAttributes are PlacementAttributes for a resource that Coolify moves to another
// environment with POST /<kind>s/{uuid}/move, which keeps the uuid: project_uuid and
// environment_uuid change in place (Update calls Move). An environment belongs to one project, so a
// new project_uuid needs a new environment_uuid too.
func MovablePlacementAttributes(kind string) map[string]schema.Attribute {
	attrs := PlacementAttributes(kind)
	attrs["project_uuid"] = schema.StringAttribute{
		MarkdownDescription: "UUID of the project. To move the " + kind + " to another project, change it together with `environment_uuid` " +
			"(an environment of that project): Coolify moves it, the uuid stays.",
		Required: true, PlanModifiers: []planmodifier.String{projectNeedsEnvironment{}},
	}
	attrs["environment_uuid"] = schema.StringAttribute{
		MarkdownDescription: "UUID of the environment in the project. Changing it moves the " + kind + " to that environment " +
			"(nothing is restarted): the uuid stays.",
		Required: true,
	}
	return attrs
}

// projectNeedsEnvironment refuses a new project_uuid with the same environment_uuid: Coolify takes
// the project from the environment, so the move would do nothing.
type projectNeedsEnvironment struct{}

func (projectNeedsEnvironment) Description(context.Context) string {
	return "A new project needs an environment of that project."
}

func (m projectNeedsEnvironment) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (projectNeedsEnvironment) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.PlanValue.IsUnknown() || req.PlanValue.Equal(req.StateValue) {
		return
	}
	var planEnv, stateEnv types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("environment_uuid"), &planEnv)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("environment_uuid"), &stateEnv)...)
	if !planEnv.IsUnknown() && planEnv.Equal(stateEnv) {
		resp.Diagnostics.AddAttributeError(req.Path, "Project changed without the environment",
			"An environment belongs to one project, and Coolify takes the project from the environment. "+
				"To move to another project, set environment_uuid to an environment of that project too.")
	}
}

// Move moves the resource to the planned environment when it changed (move is e.g.
// client.MoveDatabase for this uuid) and checks that the environment is in the planned project. It
// returns the project and environment of the resource after the call, also on an error.
func Move(ctx context.Context, move func(ctx context.Context, environmentUUID string) (*client.Moved, error),
	planProject, planEnv, stateProject, stateEnv types.String, diags *diag.Diagnostics,
) (project, environment types.String) {
	if planEnv.Equal(stateEnv) {
		return planProject, planEnv
	}
	moved, err := move(ctx, planEnv.ValueString())
	if err != nil {
		diags.AddError("Error moving to environment "+planEnv.ValueString(), err.Error())
		return stateProject, stateEnv
	}
	if moved.ProjectUUID != planProject.ValueString() {
		diags.AddAttributeError(path.Root("project_uuid"), "Environment of another project",
			fmt.Sprintf("Coolify moved it to environment %s, which is in project %s, not in project %s. Set project_uuid to %s.",
				planEnv.ValueString(), moved.ProjectUUID, planProject.ValueString(), moved.ProjectUUID))
	}
	return types.StringValue(moved.ProjectUUID), planEnv
}

// PlacementFrom returns the placement and the tags of the plan for a create request.
func PlacementFrom(ctx context.Context, projectUUID, environmentUUID, serverUUID, destinationUUID types.String, tags types.Set, diags *diag.Diagnostics) client.Placement {
	return client.Placement{
		ProjectUUID:     projectUUID.ValueString(),
		EnvironmentUUID: environmentUUID.ValueString(),
		ServerUUID:      serverUUID.ValueString(),
		DestinationUUID: destinationUUID.ValueStringPointer(),
		Tags:            TagNames(ctx, tags, diags),
	}
}

// ImportPlacement reads "<project_uuid>/<environment_uuid>/<server_uuid>/<uuid>" into the state.
func ImportPlacement(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse, kind string) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 4 || ContainsEmpty(parts) {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected <project_uuid>/<environment_uuid>/<server_uuid>/<%s_uuid>, got %q.", kind, req.ID))
		return
	}
	for i, name := range []string{"project_uuid", "environment_uuid", "server_uuid", "uuid"} {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), parts[i])...)
	}
}

func ContainsEmpty(parts []string) bool {
	for _, p := range parts {
		if p == "" {
			return true
		}
	}
	return false
}

// LimitsAttribute is the limits object: Optional + Computed, values that are not set keep Coolify's.
func LimitsAttribute() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "Resource limits of the container, as Docker takes them. `0` means no limit. Values that are not set keep Coolify's values.",
		Optional:            true,
		Computed:            true,
		Attributes: map[string]schema.Attribute{
			"memory":             ComputedString("Memory limit, e.g. `512m`."),
			"memory_swap":        ComputedString("Memory plus swap limit."),
			"memory_swappiness":  ComputedInt64("Swappiness, 0 to 100."),
			"memory_reservation": ComputedString("Soft memory limit."),
			"cpus":               ComputedString("Number of CPUs, e.g. `1.5`."),
			"cpuset":             ComputedString("CPUs that the container may use, e.g. `0-1`."),
			"cpu_shares":         ComputedInt64("Relative CPU weight, e.g. `1024`."),
		},
		PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
	}
}

// LimitsRequest returns the configured limits for a request; unknown and null values are not sent.
func LimitsRequest(ctx context.Context, v types.Object, diags *diag.Diagnostics) client.LimitsFields {
	if v.IsNull() || v.IsUnknown() {
		return client.LimitsFields{}
	}
	var l LimitsModel
	diags.Append(v.As(ctx, &l, basetypes.ObjectAsOptions{UnhandledUnknownAsEmpty: true})...)
	return limitsFields(l)
}

func limitsFields(l LimitsModel) client.LimitsFields {
	return client.LimitsFields{
		LimitsMemory: KnownStringPointer(l.Memory), LimitsMemorySwap: KnownStringPointer(l.MemorySwap),
		LimitsMemorySwappiness: KnownInt64Pointer(l.MemorySwappiness), LimitsMemoryReservation: KnownStringPointer(l.MemoryReservation),
		LimitsCPUs: KnownStringPointer(l.CPUs), LimitsCPUSet: KnownStringPointer(l.CPUSet), LimitsCPUShares: KnownInt64Pointer(l.CPUShares),
	}
}

// LimitsState maps the limits of a GET answer to the state.
func LimitsState(ctx context.Context, l client.Limits, diags *diag.Diagnostics) types.Object {
	v, d := types.ObjectValueFrom(ctx, LimitsAttrTypes, LimitsModel{
		Memory: types.StringValue(l.LimitsMemory), MemorySwap: types.StringValue(l.LimitsMemorySwap),
		MemorySwappiness: types.Int64Value(l.LimitsMemorySwappiness), MemoryReservation: types.StringValue(l.LimitsMemoryReservation),
		CPUs: types.StringValue(l.LimitsCPUs), CPUSet: types.StringPointerValue(l.LimitsCPUSet), CPUShares: types.Int64Value(l.LimitsCPUShares),
	})
	diags.Append(d...)
	return v
}

// LimitsModel is the limits object of applications and databases.
type LimitsModel struct {
	Memory            types.String `tfsdk:"memory"`
	MemorySwap        types.String `tfsdk:"memory_swap"`
	MemorySwappiness  types.Int64  `tfsdk:"memory_swappiness"`
	MemoryReservation types.String `tfsdk:"memory_reservation"`
	CPUs              types.String `tfsdk:"cpus"`
	CPUSet            types.String `tfsdk:"cpuset"`
	CPUShares         types.Int64  `tfsdk:"cpu_shares"`
}

// LimitsAttrTypes are the attribute types of the limits object.
var LimitsAttrTypes = map[string]attr.Type{
	"memory": types.StringType, "memory_swap": types.StringType, "memory_swappiness": types.Int64Type,
	"memory_reservation": types.StringType, "cpus": types.StringType, "cpuset": types.StringType, "cpu_shares": types.Int64Type,
}
