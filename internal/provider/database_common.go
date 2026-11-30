package provider

import (
	"context"
	"encoding/base64"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Every database type (coolify_postgresql, coolify_redis, ...) has these attributes. The type
// resources embed databaseModel and add their own fields.

type databaseModel struct {
	UUID            types.String `tfsdk:"uuid"`
	ProjectUUID     types.String `tfsdk:"project_uuid"`
	EnvironmentUUID types.String `tfsdk:"environment_uuid"`
	ServerUUID      types.String `tfsdk:"server_uuid"`
	DestinationUUID types.String `tfsdk:"destination_uuid"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	Image           types.String `tfsdk:"image"`
	IsPublic        types.Bool   `tfsdk:"is_public"`
	PublicPort      types.Int64  `tfsdk:"public_port"`
	Limits          types.Object `tfsdk:"limits"`
}

// databaseAttributes are the shared attributes; kind is e.g. "PostgreSQL database".
func databaseAttributes(kind string) map[string]schema.Attribute {
	attrs := map[string]schema.Attribute{
		"uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the " + kind + ", set by Coolify.",
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"name": computedString("Name. Coolify requires 3 to 255 characters: letters, numbers, spaces and `- _ . / @ & ( ) # , : +`. "+
			"Default: a name that Coolify makes from the type and the uuid.", trimmed()),
		"description": schema.StringAttribute{
			MarkdownDescription: "Description. Omit it for no description (`\"\"` is not allowed).",
			Optional:            true,
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1), trimmed()},
		},
		"image": computedString("Docker image with tag. Default: Coolify's image for the type.", trimmed()),
		"is_public": schema.BoolAttribute{
			MarkdownDescription: "Whether Coolify makes the database reachable from outside the server on `public_port`. " +
				"Changing it later starts or stops a proxy on the server, so the API token then needs the `deploy` permission.",
			Optional:      true,
			Computed:      true,
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
		"public_port": schema.Int64Attribute{
			MarkdownDescription: "Port on the server for public access, 1024 to 65535, not used by another database. Needed with `is_public = true`.",
			Optional:            true,
			Validators:          []validator.Int64{int64validator.Between(1024, 65535)},
		},
		"limits": limitsAttribute(),
	}
	for name, attribute := range placementAttributes("database") {
		attrs[name] = attribute
	}
	return attrs
}

// validatePublic refuses is_public without public_port: Coolify would set is_public to false.
func validatePublic(isPublic types.Bool, publicPort types.Int64, diags *diag.Diagnostics) {
	if isPublic.ValueBool() && publicPort.IsNull() {
		diags.AddAttributeError(path.Root("public_port"), "Missing public port",
			"is_public = true needs public_port; without it Coolify keeps the database private.")
	}
}

// databaseFields returns the shared fields of the plan for a request. Unknown and null values
// are not sent; is_public is sent only when it changes, because a change needs the deploy
// permission (state is nil on create).
func databaseFields(ctx context.Context, plan databaseModel, state *databaseModel, diags *diag.Diagnostics) client.DatabaseFields {
	fields := client.DatabaseFields{
		Name:         knownStringPointer(plan.Name),
		Description:  knownStringPointer(plan.Description),
		Image:        knownStringPointer(plan.Image),
		PublicPort:   knownInt64Pointer(plan.PublicPort),
		LimitsFields: limitsRequest(ctx, plan.Limits, diags),
	}
	if state == nil || !plan.IsPublic.Equal(state.IsPublic) {
		fields.IsPublic = knownBoolPointer(plan.IsPublic)
	}
	if state != nil && fields.Description == nil && !state.Description.IsNull() {
		empty := "" // Coolify turns "" into null: this clears the description.
		fields.Description = &empty
	}
	return fields
}

// databaseState maps the shared fields of a GET answer to the state; the placement comes from
// prior because Coolify returns it only as numeric ids.
func databaseState(ctx context.Context, d *client.Database, prior databaseModel, diags *diag.Diagnostics) databaseModel {
	m := databaseModel{
		UUID:            types.StringValue(d.UUID),
		ProjectUUID:     prior.ProjectUUID,
		EnvironmentUUID: prior.EnvironmentUUID,
		ServerUUID:      prior.ServerUUID,
		DestinationUUID: prior.DestinationUUID,
		Name:            types.StringValue(d.Name),
		Description:     types.StringNull(),
		Image:           types.StringValue(d.Image),
		IsPublic:        types.BoolValue(d.IsPublic),
		PublicPort:      types.Int64PointerValue(d.PublicPort),
		Limits:          limitsState(ctx, d.Limits, diags),
	}
	if d.Description != nil && *d.Description != "" {
		m.Description = types.StringValue(*d.Description)
	}
	return m
}

// nullUnknownDatabase sets the values that only the read-back knows to null, for the state that
// Create saves before the read-back.
func nullUnknownDatabase(m *databaseModel) {
	for _, v := range []*types.String{&m.Name, &m.Image} {
		if v.IsUnknown() {
			*v = types.StringNull()
		}
	}
	if m.IsPublic.IsUnknown() {
		m.IsPublic = types.BoolNull()
	}
	if !fullyKnown(m.Limits) {
		m.Limits = types.ObjectNull(limitsAttrTypes)
	}
}

// secretAttributes are a secret that Coolify never returns: <name> (in the state), <name>_wo
// (write-only, never in the state) and <name>_wo_version. Without either, Coolify makes one.
func secretAttributes(name, description string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		name: schema.StringAttribute{
			MarkdownDescription: description + " Terraform stores it in the state; use `" + name + "_wo` to keep it out. " +
				"Without either, Coolify sets a random one, which only a token with `read:sensitive` can read. " +
				"Coolify does not return it, so a change made outside Terraform does not show in the plan.",
			Optional:   true,
			Sensitive:  true,
			Validators: []validator.String{stringvalidator.LengthBetween(1, 128), stringvalidator.ConflictsWith(path.MatchRoot(name + "_wo"))},
		},
		name + "_wo": schema.StringAttribute{
			MarkdownDescription: "Like `" + name + "`, but write-only: Terraform never stores it. Needs `" + name + "_wo_version`; change the version to send a new value.",
			Optional:            true,
			Sensitive:           true,
			WriteOnly:           true,
			Validators:          []validator.String{stringvalidator.LengthBetween(1, 128), stringvalidator.AlsoRequires(path.MatchRoot(name + "_wo_version"))},
		},
		name + "_wo_version": schema.Int64Attribute{
			MarkdownDescription: "Any number that you change together with `" + name + "_wo`: a new version sends the value.",
			Optional:            true,
			Validators:          []validator.Int64{int64validator.AlsoRequires(path.MatchRoot(name + "_wo"))},
		},
	}
}

// secretToSend returns the secret to send: on create (creating) the configured one, on update only
// when it changed (another value, or another write-only version).
func secretToSend(ctx context.Context, config tfsdk.Config, name string, plan, state types.String, planVersion, stateVersion types.Int64, creating bool) (*string, diag.Diagnostics) {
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

// configToSend returns a configuration file (base64 encoded, as Coolify wants it): on create when
// it is set, on update only when it changed. Coolify does not return it.
func configToSend(plan, state types.String, creating bool) *string {
	if plan.IsNull() || plan.IsUnknown() || (!creating && plan.Equal(state)) {
		return nil
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(plan.ValueString()))
	return &encoded
}
