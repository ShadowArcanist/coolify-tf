package serversetting

import (
	"context"
	"fmt"
	"slices"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// One implementation serves every server setting: a settingKind lists the fields of the setting.
// A setting always exists while its server exists, so create changes the configured fields, delete
// only forgets it, and only configured fields are managed (the others are Optional + Computed).

// settingKind describes a setting of a server: GET and PATCH /servers/{uuid}/<path>.
type settingKind struct {
	name        string // "docker_cleanup": resource coolify_server_docker_cleanup
	path        string // "docker-cleanup": the route and the key of client.ServerSettingFields
	title       string // "Docker cleanup settings"
	description string // what the resource does on the server and which permission it needs
	fields      []settingField
	// validate checks the configuration beyond the attributes' own validators (may be nil).
	validate func(ctx context.Context, config tfsdk.Config, diags *diag.Diagnostics)
	// minimum is the first Coolify version with the route, when it is newer than
	// client.MinimumVersion ("" for none).
	minimum string
}

type fieldType int

const (
	boolField fieldType = iota
	intField
	floatField
	stringField
)

// settingField is a field of a setting, with the attribute of the same name.
type settingField struct {
	name, description string
	typ               fieldType
	required          bool
	strings           []validator.String
	ints              []validator.Int64
	floats            []validator.Float64
	// hidden: GET leaves the field out without read:sensitive, so the attribute is Optional (not
	// Computed) and comes from the plan or state. secret: hidden and Sensitive, with a write-only pair.
	hidden, secret bool
	// nullAs are configured values that GET answers as null (e.g. "" for a cleared URL): the state
	// keeps them.
	nullAs []string
	// cron: Coolify stores a named frequency (daily) as its cron expression (translate_cron_expression).
	cron bool
	// minimum is the first Coolify version with the field, when it is newer than the setting's
	// ("" for none): a configured value fails at plan time on an older instance.
	minimum string
	// configuration: the raw proxy configuration. It is saved alone with PUT
	// /servers/{uuid}/proxy/configuration (deploy ability), not with the PATCH. GET returns it only
	// to tokens with read:sensitive, so the attribute is Sensitive, Optional and Computed, and the
	// state keeps its value when GET leaves it out.
	configuration bool
}

var (
	_ resource.Resource                   = &settingResource{}
	_ resource.ResourceWithConfigure      = &settingResource{}
	_ resource.ResourceWithImportState    = &settingResource{}
	_ resource.ResourceWithValidateConfig = &settingResource{}
	_ resource.ResourceWithModifyPlan     = &settingResource{}
)

type settingResource struct {
	kind   settingKind
	client *client.Client
}

func newSettingResource(kind settingKind) func() resource.Resource {
	return func() resource.Resource { return &settingResource{kind: kind} }
}

func (r *settingResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_" + r.kind.name
}

func (r *settingResource) schema() schema.Schema {
	attrs := map[string]schema.Attribute{
		"server_uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the server. Changing it manages the settings of the other server.",
			Required:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
	}
	for _, f := range r.kind.fields {
		if f.minimum != "" {
			f.description += " Needs Coolify v" + f.minimum + " or newer."
		}
		switch {
		case f.configuration:
			attrs[f.name] = schema.StringAttribute{
				MarkdownDescription: f.description, Optional: true, Computed: true, Sensitive: true, Validators: f.strings,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			}
		case f.secret:
			for name, a := range secretAttributes(f.name, f.description, f.strings) {
				attrs[name] = a
			}
		case f.hidden:
			attrs[f.name] = schema.StringAttribute{
				MarkdownDescription: f.description + " Coolify returns it only to tokens with `read:sensitive`, so a change made outside Terraform does not show in the plan.",
				Optional:            true, Validators: f.strings,
			}
		case f.typ == boolField && f.required:
			attrs[f.name] = schema.BoolAttribute{MarkdownDescription: f.description, Required: true}
		case f.typ == boolField:
			attrs[f.name] = schema.BoolAttribute{
				MarkdownDescription: f.description, Optional: true, Computed: true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			}
		case f.typ == intField:
			attrs[f.name] = schema.Int64Attribute{
				MarkdownDescription: f.description, Optional: true, Computed: true, Validators: f.ints,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			}
		case f.typ == floatField:
			attrs[f.name] = schema.Float64Attribute{
				MarkdownDescription: f.description, Optional: true, Computed: true, Validators: f.floats,
				PlanModifiers: []planmodifier.Float64{float64planmodifier.UseStateForUnknown()},
			}
		default:
			attrs[f.name] = common.ComputedString(f.description, f.strings...)
		}
	}
	description := r.kind.description
	if r.kind.minimum != "" {
		description += " Needs Coolify v" + r.kind.minimum + " or newer."
	}
	return schema.Schema{
		MarkdownDescription: "The " + r.kind.title + " of a server. " + description + " Every server has these settings: creating the resource " +
			"changes the configured attributes; the others are read, not managed. Destroying it only removes it from the Terraform state: " +
			"Coolify keeps the settings. Import it with the server uuid.",
		Attributes: attrs,
	}
}

// secretAttributes are a secret, its write-only form and the version that sends the write-only form.
func secretAttributes(name, description string, validators []validator.String) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		name: schema.StringAttribute{
			MarkdownDescription: description + " Terraform stores it in the state; use `" + name + "_wo` to keep it out. " +
				"Coolify returns it only to tokens with `read:sensitive`, so a change made outside Terraform does not show in the plan.",
			Optional:   true,
			Sensitive:  true,
			Validators: append(slices.Clone(validators), stringvalidator.ConflictsWith(path.MatchRoot(name+"_wo"))),
		},
		name + "_wo": schema.StringAttribute{
			MarkdownDescription: "Like `" + name + "`, but write-only: Terraform never stores it. Needs `" + name + "_wo_version`; change the version to send a new value.",
			Optional:            true,
			Sensitive:           true,
			WriteOnly:           true,
			Validators:          append(slices.Clone(validators), stringvalidator.AlsoRequires(path.MatchRoot(name+"_wo_version"))),
		},
		name + "_wo_version": schema.Int64Attribute{
			MarkdownDescription: "Any number that you change together with `" + name + "_wo`: a new version sends the value.",
			Optional:            true,
			Validators:          []validator.Int64{int64validator.AlsoRequires(path.MatchRoot(name + "_wo"))},
		},
	}
}

func (r *settingResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema()
}

// attrTypes are the types of the attributes, for building a state value.
func (r *settingResource) attrTypes() map[string]attr.Type {
	out := map[string]attr.Type{}
	for name, attribute := range r.schema().Attributes {
		out[name] = attribute.GetType()
	}
	return out
}

func (r *settingResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	if r.kind.validate != nil {
		r.kind.validate(ctx, req.Config, &resp.Diagnostics)
	}
}

func (r *settingResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return // The provider is not configured yet (e.g. during validation).
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. Please report this issue.", req.ProviderData))
		return
	}
	r.client = c
	if r.kind.minimum != "" {
		common.RequireVersion(ctx, c, "coolify_server_"+r.kind.name, r.kind.minimum, &resp.Diagnostics)
	}
}

// ModifyPlan refuses configured fields that need a newer Coolify than the instance runs.
func (r *settingResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	var attrs []common.VersionedAttribute
	for _, f := range r.kind.fields {
		if f.minimum != "" {
			attrs = append(attrs, common.VersionedAttribute{Name: f.name, Minimum: f.minimum})
		}
	}
	if len(attrs) > 0 {
		common.RequireAttributeVersions(ctx, r.client, "coolify_server_"+r.kind.name, req.Config, attrs, &resp.Diagnostics)
	}
}

// cronStrings is VALID_CRON_STRINGS of Coolify (bootstrap/helpers/constants.php#L49-L61).
var cronStrings = map[string]string{
	"every_minute": "* * * * *", "hourly": "0 * * * *", "daily": "0 0 * * *", "weekly": "0 0 * * 0", "monthly": "0 0 1 * *",
	"yearly": "0 0 1 1 *", "@hourly": "0 * * * *", "@daily": "0 0 * * *", "@weekly": "0 0 * * 0", "@monthly": "0 0 1 * *",
	"@yearly": "0 0 1 1 *",
}

// sameString reports whether Coolify answers s for the configured value v.
func (f settingField) sameString(v string, s *string) bool {
	if s == nil || *s == "" {
		return slices.Contains(f.nullAs, v)
	}
	if f.cron && cronStrings[v] == *s {
		return true
	}
	return v == *s
}

// goValue returns the value to send for a known attribute value.
func goValue(v attr.Value) any {
	switch v := v.(type) {
	case types.Bool:
		return v.ValueBool()
	case types.Int64:
		return v.ValueInt64()
	case types.Float64:
		return v.ValueFloat64()
	case types.String:
		return v.ValueString()
	}
	return nil
}

// same reports whether the API value equals the configured value.
func (f settingField) same(v any, api any) bool {
	switch v := v.(type) {
	case string:
		s, _ := api.(string)
		if api == nil {
			return f.sameString(v, nil)
		}
		return f.sameString(v, &s)
	case int64:
		n, ok := api.(float64)
		return ok && n == float64(v)
	case float64:
		n, ok := api.(float64)
		return ok && n == v
	default:
		return v == api
	}
}

// fieldsToSend returns the fields to send. On create (current is the GET answer) the configured
// values that differ from Coolify's, on update the values that changed. Hidden fields and secrets
// are sent on create when they are configured. Unchanged values are not sent again: a PATCH of the
// log drains restarts the drain, and turning image scanning on again pulls the scanner again.
func (r *settingResource) fieldsToSend(ctx context.Context, config tfsdk.Config, plan, state common.Values, current client.ServerSetting, diags *diag.Diagnostics) map[string]any {
	creating := current != nil
	out := map[string]any{}
	for _, f := range r.kind.fields {
		if f.configuration {
			continue // configurationToSend
		}
		if f.secret {
			v, d := common.SecretToSend(ctx, config, f.name, plan.Str(f.name), state.Str(f.name), plan.Int64(f.name+"_wo_version"), state.Int64(f.name+"_wo_version"), creating)
			diags.Append(d...)
			if v != nil {
				out[f.name] = *v
			}
			continue
		}
		pv, ok := plan[f.name]
		if !ok || pv.IsNull() || pv.IsUnknown() {
			continue
		}
		switch {
		case creating && f.hidden:
		case creating && f.same(goValue(pv), current[f.name]):
			continue
		case !creating && state[f.name] != nil && pv.Equal(state[f.name]):
			continue
		}
		out[f.name] = goValue(pv)
	}
	return out
}

// configurationToSend returns the proxy configuration to save, or nil: on create (current is the
// GET answer) when it is configured and Coolify does not return the same, on update when it changed.
func (r *settingResource) configurationToSend(plan, state common.Values, current client.ServerSetting) *string {
	for _, f := range r.kind.fields {
		if !f.configuration {
			continue
		}
		pv := plan.Str(f.name)
		if pv.IsNull() || pv.IsUnknown() {
			return nil
		}
		v := pv.ValueString()
		if current != nil {
			if api, ok := current[f.name].(string); ok && api == v {
				return nil
			}
		} else if state.Str(f.name).Equal(pv) {
			return nil
		}
		return &v
	}
	return nil
}

// saveConfiguration saves the configuration when there is one to send; otherwise it returns setting.
func (r *settingResource) saveConfiguration(ctx context.Context, serverUUID string, configuration *string, setting client.ServerSetting) (client.ServerSetting, error) {
	if configuration == nil {
		return setting, nil
	}
	return r.client.SaveServerProxyConfiguration(ctx, serverUUID, *configuration)
}

// stateFrom maps the GET or PATCH answer to the state. Hidden fields, secrets and the server come
// from prior (the plan or the state).
func (r *settingResource) stateFrom(api client.ServerSetting, prior common.Values, diags *diag.Diagnostics) types.Object {
	m := map[string]attr.Value{"server_uuid": prior.Str("server_uuid")}
	for _, f := range r.kind.fields {
		if f.secret {
			m[f.name], m[f.name+"_wo"], m[f.name+"_wo_version"] = prior.Str(f.name), types.StringNull(), prior.Int64(f.name+"_wo_version")
			continue
		}
		if f.hidden {
			m[f.name] = prior.Str(f.name)
			continue
		}
		v, returned := api[f.name]
		if f.configuration {
			s, _ := v.(string)
			p := prior.Str(f.name)
			switch {
			case returned && s != "":
				m[f.name] = types.StringValue(s)
			case returned || p.IsUnknown():
				m[f.name] = types.StringNull()
			default:
				m[f.name] = p // not returned without read:sensitive
			}
			continue
		}
		switch f.typ {
		case boolField:
			b, ok := v.(bool)
			m[f.name] = types.BoolNull()
			if ok {
				m[f.name] = types.BoolValue(b)
			}
		case intField:
			n, ok := v.(float64)
			m[f.name] = types.Int64Null()
			if ok {
				m[f.name] = types.Int64Value(int64(n))
			}
		case floatField:
			n, ok := v.(float64)
			m[f.name] = types.Float64Null()
			if ok {
				m[f.name] = types.Float64Value(n)
			}
		default:
			s, _ := v.(string)
			p := prior.Str(f.name)
			switch {
			case !p.IsNull() && !p.IsUnknown() && f.same(p.ValueString(), v):
				m[f.name] = p // the configured form of the same value
			case s == "":
				m[f.name] = types.StringNull()
			default:
				m[f.name] = types.StringValue(s)
			}
		}
	}
	obj, d := types.ObjectValue(r.attrTypes(), m)
	diags.Append(d...)
	return obj
}

func (r *settingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	serverUUID := plan.Str("server_uuid").ValueString()
	current, err := r.client.GetServerSetting(ctx, serverUUID, r.kind.path)
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.kind.title, err.Error())
		return
	}
	fields := r.fieldsToSend(ctx, req.Config, plan, common.Values{}, current, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	configuration := r.configurationToSend(plan, common.Values{}, current)
	if len(fields) > 0 {
		// The setting existed before, so a failed PATCH leaves nothing that Terraform must track.
		if current, err = r.client.UpdateServerSetting(ctx, serverUUID, r.kind.path, fields); err != nil {
			resp.Diagnostics.AddError("Error changing "+r.kind.title, err.Error())
			return
		}
	}
	if current, err = r.saveConfiguration(ctx, serverUUID, configuration, current); err != nil {
		resp.Diagnostics.AddError("Error saving the proxy configuration", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, r.stateFrom(current, plan, &resp.Diagnostics))...)
}

func (r *settingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	setting, err := r.client.GetServerSetting(ctx, state.Str("server_uuid").ValueString(), r.kind.path)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // The server was deleted; plan will create the setting again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.kind.title, err.Error())
		return
	}
	obj := r.stateFrom(setting, state, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	}
}

func (r *settingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	fields := r.fieldsToSend(ctx, req.Config, plan, state, nil, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	serverUUID := plan.Str("server_uuid").ValueString()
	configuration := r.configurationToSend(plan, state, nil)
	var setting client.ServerSetting
	var err error
	switch {
	case len(fields) > 0:
		setting, err = r.client.UpdateServerSetting(ctx, serverUUID, r.kind.path, fields)
	case configuration == nil:
		setting, err = r.client.GetServerSetting(ctx, serverUUID, r.kind.path) // e.g. only a write-only version went back
	}
	if err != nil {
		resp.Diagnostics.AddError("Error changing "+r.kind.title, err.Error())
		return
	}
	if setting, err = r.saveConfiguration(ctx, serverUUID, configuration, setting); err != nil {
		resp.Diagnostics.AddError("Error saving the proxy configuration", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, r.stateFrom(setting, plan, &resp.Diagnostics))...)
}

// Delete only forgets the setting: Coolify cannot delete it, and the provider does not reset it.
func (r *settingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
}

// ImportState takes the server uuid.
func (r *settingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("server_uuid"), req, resp)
}

var _ resource.ResourceWithMoveState = &settingResource{}

// MoveState takes the setting from coolify-terraform's resource of the same name (`moved {}` blocks,
// docs-src/internal/migration.md): the server uuid is the identity.
func (r *settingResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_server_" + r.kind.name,
		Copy: map[string]string{"server_uuid": "server_uuid"}})
}
