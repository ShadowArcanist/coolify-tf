package database

import (
	"context"
	"encoding/base64"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/coollabsio/coolify-terraform/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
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
	PortTimeout     types.Int64  `tfsdk:"public_port_timeout"`
	Limits          types.Object `tfsdk:"limits"`
	Tags            types.Set    `tfsdk:"tags"`
}

// databaseAttributes are the shared attributes; kind is e.g. "PostgreSQL database".
func databaseAttributes(kind string) map[string]schema.Attribute {
	attrs := map[string]schema.Attribute{
		"uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the " + kind + ", set by Coolify.",
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"name": common.ComputedString("Name. Coolify requires 3 to 255 characters: letters, numbers, spaces and `- _ . / @ & ( ) # , : +`. "+
			"Default: a name that Coolify makes from the type and the uuid.", common.NameRules()...),
		"description": schema.StringAttribute{
			MarkdownDescription: "Description, up to 255 characters: letters, numbers, spaces and `- _ . , ! ? ( ) ' \" + = * / @ &`. " +
				"Omit it for no description (`\"\"` is not allowed).",
			Optional:   true,
			Validators: common.DescriptionRules(),
		},
		"image": common.ComputedString("Docker image with tag. Default: Coolify's image for the type.", common.Trimmed()),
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
		"public_port_timeout": schema.Int64Attribute{
			MarkdownDescription: "Timeout of the proxy of the public port in seconds, at least 1. Default: Coolify's (3600).",
			Optional:            true,
			Computed:            true,
			Validators:          []validator.Int64{int64validator.AtLeast(1)},
			PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
		},
		"limits": common.LimitsAttribute(),
		"tags":   common.TagsAttribute("database"),
		"health_check_enabled": computedBool("Whether Docker checks the health of the database with the probe of its type (e.g. `pg_isready`). " +
			"Default: Coolify's (`true`). Like the other `health_check_*` values, it applies at the next start."),
		"health_check_interval":     computedInt64("Seconds between two health checks, at least 1. Default: Coolify's (15).", 1),
		"health_check_timeout":      computedInt64("Seconds a health check may take, at least 1. Default: Coolify's (5).", 1),
		"health_check_retries":      computedInt64("Failed health checks in a row before the database is unhealthy, at least 1. Default: Coolify's (5).", 1),
		"health_check_start_period": computedInt64("Seconds after the start in which failed health checks do not count, 0 or more. Default: Coolify's (5).", 0),
		"redact_all_env_values_in_logs": computedBool("Whether Coolify hides every environment variable value in logs; when `false`, only locked values " +
			"and passwords. Changing it needs a team admin or owner."),
		"include_coolify_default_variables": computedBool("Whether Coolify adds its predefined `COOLIFY_*` variables to the environment " +
			"(at the next start). Changing it needs a team admin or owner."),
		"is_log_drain_enabled": computedBool("Whether Coolify sends the logs of the database to the log drain of the server (at the next start). " +
			"`true` needs a log drain on the server (`coolify_server_log_drain`); otherwise Coolify refuses it."),
		"internal_db_url": schema.StringAttribute{
			MarkdownDescription: "URL to connect from the same Docker network, with the password in it. Coolify returns it only to " +
				"tokens with `read:sensitive`; for other tokens it is null.",
			Computed:  true,
			Sensitive: true,
		},
		"external_db_url": schema.StringAttribute{
			MarkdownDescription: "URL to connect from outside the server while `is_public = true`, with the password in it. Coolify returns it " +
				"only to tokens with `read:sensitive`; for other tokens, and for a private database, it is null.",
			Computed:  true,
			Sensitive: true,
		},
	}
	for name, attribute := range common.MovablePlacementAttributes("database") {
		attrs[name] = attribute
	}
	for name, attribute := range deleteOptionAttributes() {
		attrs[name] = attribute
	}
	return attrs
}

func computedBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		MarkdownDescription: description, Optional: true, Computed: true,
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
	}
}

func computedInt64(description string, minimum int64) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: description, Optional: true, Computed: true,
		Validators:    []validator.Int64{int64validator.AtLeast(minimum)},
		PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
	}
}

// deleteOptions are the attributes that only change what a destroy removes, with their defaults:
// the volumes and backups stay, because they hold the data. They are sent as the query options of
// DELETE /databases/{uuid}.
var deleteOptions = []struct {
	name, description string
	value             bool
}{
	{"delete_volumes", "Whether a destroy (also a replace) deletes the Docker volumes of the database, with its data. Default: `false`: the " +
		"volumes stay on the server, so a destroy by mistake loses no data, and Coolify forgets them (remove them on the server, or set " +
		"this to `true` and apply before the destroy). A server whose docker cleanup deletes unused volumes deletes them too.", false},
	{"delete_backups", "Whether a destroy deletes the backup files of the database, on the server and on S3. Default: `false`.", false},
	{"delete_configurations", "Whether a destroy deletes the configuration files of the database on the server. Default: `true`.", true},
	{"docker_cleanup", "Whether a destroy runs a docker cleanup on the server when its disk usage is at or above its cleanup threshold. Default: `true`.", true},
}

func deleteOptionAttributes() map[string]schema.Attribute {
	attrs := map[string]schema.Attribute{}
	for _, o := range deleteOptions {
		attrs[o.name] = schema.BoolAttribute{
			MarkdownDescription: o.description + " Only the state changes when you change it; the value in the state at the destroy counts.",
			Optional:            true,
			Computed:            true,
			Default:             booldefault.StaticBool(o.value),
		}
	}
	return attrs
}

// deleteOptionsFrom returns the delete options of the state; a missing value (a state of an older
// provider version) is the default.
func deleteOptionsFrom(v common.Values) client.DeleteOptions {
	value := func(name string) bool {
		for _, o := range deleteOptions {
			if o.name == name && (v.Bool(name).IsNull() || v.Bool(name).IsUnknown()) {
				return o.value
			}
		}
		return v.Bool(name).ValueBool()
	}
	return client.DeleteOptions{
		DeleteVolumes: value("delete_volumes"), DeleteBackups: value("delete_backups"),
		DeleteConfigurations: value("delete_configurations"), DockerCleanup: value("docker_cleanup"),
	}
}

// settingsToSend returns the update-only settings of the plan that differ from the state (state is
// empty on create) and whether there are any.
func settingsToSend(plan, state common.Values) (client.DatabaseSettings, bool) {
	changedBool := func(name string) *bool {
		if v := plan.Bool(name); !v.IsNull() && !v.IsUnknown() && !v.Equal(state.Bool(name)) {
			return v.ValueBoolPointer()
		}
		return nil
	}
	changedInt64 := func(name string) *int64 {
		if v := plan.Int64(name); !v.IsNull() && !v.IsUnknown() && !v.Equal(state.Int64(name)) {
			return v.ValueInt64Pointer()
		}
		return nil
	}
	s := client.DatabaseSettings{
		HealthCheckEnabled:             changedBool("health_check_enabled"),
		HealthCheckInterval:            changedInt64("health_check_interval"),
		HealthCheckTimeout:             changedInt64("health_check_timeout"),
		HealthCheckRetries:             changedInt64("health_check_retries"),
		HealthCheckStartPeriod:         changedInt64("health_check_start_period"),
		RedactAllEnvValuesInLogs:       changedBool("redact_all_env_values_in_logs"),
		IncludeCoolifyDefaultVariables: changedBool("include_coolify_default_variables"),
		IsLogDrainEnabled:              changedBool("is_log_drain_enabled"),
	}
	return s, s != client.DatabaseSettings{}
}

// settingsState maps the settings and the connection URLs of a GET answer to the state.
func settingsState(db *client.Database, m map[string]attr.Value) {
	s := db.DatabaseSettings
	m["health_check_enabled"] = types.BoolPointerValue(s.HealthCheckEnabled)
	m["health_check_interval"] = types.Int64PointerValue(s.HealthCheckInterval)
	m["health_check_timeout"] = types.Int64PointerValue(s.HealthCheckTimeout)
	m["health_check_retries"] = types.Int64PointerValue(s.HealthCheckRetries)
	m["health_check_start_period"] = types.Int64PointerValue(s.HealthCheckStartPeriod)
	m["redact_all_env_values_in_logs"] = types.BoolPointerValue(s.RedactAllEnvValuesInLogs)
	m["include_coolify_default_variables"] = types.BoolPointerValue(s.IncludeCoolifyDefaultVariables)
	m["is_log_drain_enabled"] = types.BoolPointerValue(s.IsLogDrainEnabled)
	m["internal_db_url"], m["external_db_url"] = types.StringNull(), types.StringNull()
	if db.InternalDBURL != nil {
		m["internal_db_url"] = common.EmptyIsNull(*db.InternalDBURL)
	}
	if db.ExternalDBURL != nil {
		m["external_db_url"] = common.EmptyIsNull(*db.ExternalDBURL)
	}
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
		Name:              common.KnownStringPointer(plan.Name),
		Description:       common.KnownStringPointer(plan.Description),
		Image:             common.KnownStringPointer(plan.Image),
		PublicPort:        common.KnownInt64Pointer(plan.PublicPort),
		PublicPortTimeout: common.KnownInt64Pointer(plan.PortTimeout),
		LimitsFields:      common.LimitsRequest(ctx, plan.Limits, diags),
	}
	if state == nil || !plan.IsPublic.Equal(state.IsPublic) {
		fields.IsPublic = common.KnownBoolPointer(plan.IsPublic)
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
		Tags:            prior.Tags,
		Name:            types.StringValue(d.Name),
		Description:     types.StringNull(),
		Image:           types.StringValue(d.Image),
		IsPublic:        types.BoolValue(d.IsPublic),
		PublicPort:      types.Int64PointerValue(d.PublicPort),
		PortTimeout:     types.Int64PointerValue(d.PublicPortTimeout),
		Limits:          common.LimitsState(ctx, d.Limits, diags),
	}
	if d.Description != nil && *d.Description != "" {
		m.Description = types.StringValue(*d.Description)
	}
	return m
}

// secretAttributes are a secret that Coolify returns only to tokens with read:sensitive: <name>
// (in the state), <name>_wo (write-only, never in the state) and <name>_wo_version. Without either,
// Coolify makes one.
func secretAttributes(name, description string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		name: schema.StringAttribute{
			MarkdownDescription: description + " Terraform stores it in the state; use `" + name + "_wo` to keep it out. " +
				"Without either, Coolify sets a random one: with a token that has `read:sensitive`, Terraform reads it into this " +
				"attribute; with other tokens it stays null. Coolify returns the password only to such tokens, so only then does a change made outside " +
				"Terraform show in the plan.",
			Optional:      true,
			Computed:      true,
			Sensitive:     true,
			Validators:    []validator.String{stringvalidator.LengthBetween(1, 128), stringvalidator.ConflictsWith(path.MatchRoot(name + "_wo"))},
			PlanModifiers: []planmodifier.String{generatedSecret{name}},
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

// configToSend returns a configuration file (base64 encoded, as Coolify wants it): on create when
// it is set, on update only when it changed. Coolify does not return it.
func configToSend(plan, state types.String, creating bool) *string {
	if plan.IsNull() || plan.IsUnknown() || (!creating && plan.Equal(state)) {
		return nil
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(plan.ValueString()))
	return &encoded
}

// generatedSecret plans a secret that is not configured: null with <name>_wo (the value never goes
// into the state), else the state value, so the password that Coolify generated stays known. On
// create, or while the state has none, it is unknown: the read-back fills it or leaves it null.
type generatedSecret struct{ name string }

func (m generatedSecret) Description(context.Context) string {
	return "Keeps the password that Coolify generated; null with " + m.name + "_wo."
}

func (m generatedSecret) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m generatedSecret) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	var version types.Int64
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(m.name+"_wo_version"), &version)...)
	if !version.IsNull() {
		resp.PlanValue = types.StringNull()
		return
	}
	if !req.StateValue.IsNull() {
		resp.PlanValue = req.StateValue
	}
}

// secretState is the state value of a secret: the one that Coolify returns (only to tokens with
// read:sensitive, never the Redis password), else the one of prior (the plan or the state). With
// <name>_wo it stays null.
func secretState(db *client.Database, name string, prior common.Values) types.String {
	if !prior.Int64(name + "_wo_version").IsNull() {
		return types.StringNull()
	}
	if v, ok := db.Extra[name].(string); ok && v != "" {
		return types.StringValue(v)
	}
	if v := prior.Str(name); !v.IsUnknown() {
		return v
	}
	return types.StringNull()
}
