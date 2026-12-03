package common

import (
	"context"
	"fmt"
	"slices"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// A settings resource manages an object that Coolify always has and cannot create or delete: the
// team of the token, its notification channels, the instance email settings. One implementation
// serves them all; a SettingsSpec describes the fields and the endpoints.
//
//   - Create sends the configured values (a PATCH; nothing when nothing is configured), Update the
//     changed ones. Both use the PATCH answer: it is the whole object, so there is no read-back.
//   - Every field that the update accepts is Optional + Computed: only configured fields are
//     managed, the others show what Coolify has.
//   - Delete only removes the resource from the state; Coolify keeps the values.
//   - The id is fixed (SettingsSpec.ID) and is the import ID.

// SettingsKind is the type of a settings field.
type SettingsKind int

const (
	SettingsBool SettingsKind = iota
	SettingsString
	SettingsInt64
	// SettingsSecret is a string that the provider never reads back (Coolify returns it only to
	// tokens with read:sensitive). It gets a write-only pair <name>_wo + <name>_wo_version.
	SettingsSecret
)

// SettingsField is an attribute of a settings resource, named like the API field.
type SettingsField struct {
	Name        string
	APIName     string // the field in the answer when it is not Name
	Kind        SettingsKind
	Description string
	// ReadOnly fields are Computed only: the update does not accept them.
	ReadOnly bool
	// Hidden fields are missing from the answer for tokens without read:sensitive: the provider
	// then keeps the value of the plan or the state.
	Hidden bool
	// Validators of a string, secret or number. Strings and secrets also get Trimmed() and a
	// minimum length of 1 (Coolify stores "" as null).
	String []validator.String
	Int64  []validator.Int64
	// Minimum is the first Coolify version that has the field, when it is newer than
	// client.MinimumVersion: a configured value fails at plan time on an older instance.
	Minimum string
}

func (f SettingsField) apiName() string {
	if f.APIName != "" {
		return f.APIName
	}
	return f.Name
}

// SettingsSpec describes a settings resource.
type SettingsSpec struct {
	TypeName    string // "notification_discord" for coolify_notification_discord
	ID          string // the value of id and the import ID
	Title       string // "Discord notification settings", in messages
	Description string // what the object is; the provider adds how the resource behaves
	Fields      []SettingsField
	// MoveFrom is the coolify-terraform type that moves into this resource with a `moved {}` block
	// (empty: none). Only the fixed id moves; the refresh reads the rest.
	MoveFrom string
	// Get and Update are client methods, e.g. (*client.Client).GetTeam.
	Get    func(*client.Client, context.Context) (client.Settings, error)
	Update func(*client.Client, context.Context, map[string]any) (client.Settings, error)
}

// NewSettingsResource returns a resource for spec.
func NewSettingsResource(spec SettingsSpec) func() resource.Resource {
	return func() resource.Resource { return &settingsResource{spec: spec} }
}

var (
	_ resource.Resource                = &settingsResource{}
	_ resource.ResourceWithConfigure   = &settingsResource{}
	_ resource.ResourceWithImportState = &settingsResource{}
	_ resource.ResourceWithMoveState   = &settingsResource{}
	_ resource.ResourceWithModifyPlan  = &settingsResource{}
)

type settingsResource struct {
	spec   SettingsSpec
	client *client.Client
}

func (r *settingsResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.spec.TypeName
}

const hiddenNote = " Coolify returns it only to tokens with `read:sensitive`: for other tokens the provider keeps the " +
	"configured value, and a change made outside Terraform does not show in the plan."

func (r *settingsResource) schema() schema.Schema {
	s := r.spec
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			MarkdownDescription: "Always `" + s.ID + "`.",
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
	}
	for _, f := range s.Fields {
		description := f.Description
		if f.Hidden && f.Kind != SettingsSecret {
			description += hiddenNote
		}
		if f.Minimum != "" {
			description += " Needs Coolify v" + f.Minimum + " or newer."
		}
		// A new slice for each attribute: they append their own validators.
		stringRules := func(extra ...validator.String) []validator.String {
			return slices.Concat([]validator.String{Trimmed(), stringvalidator.LengthAtLeast(1)}, f.String, extra)
		}
		switch {
		case f.ReadOnly && f.Kind == SettingsBool:
			attrs[f.Name] = schema.BoolAttribute{MarkdownDescription: description, Computed: true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}}
		case f.ReadOnly && f.Kind == SettingsInt64:
			attrs[f.Name] = schema.Int64Attribute{MarkdownDescription: description, Computed: true,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}}
		case f.ReadOnly:
			attrs[f.Name] = schema.StringAttribute{MarkdownDescription: description, Computed: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
		case f.Kind == SettingsBool:
			attrs[f.Name] = schema.BoolAttribute{MarkdownDescription: description, Optional: true, Computed: true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}}
		case f.Kind == SettingsInt64:
			attrs[f.Name] = schema.Int64Attribute{MarkdownDescription: description, Optional: true, Computed: true,
				Validators: f.Int64, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}}
		case f.Kind == SettingsString:
			attrs[f.Name] = ComputedString(description, stringRules()...)
		case f.Kind == SettingsSecret:
			attrs[f.Name] = schema.StringAttribute{
				MarkdownDescription: description + " Terraform stores it in the state; use `" + f.Name + "_wo` to keep it out. " +
					"The provider never reads it back (Coolify returns it only to tokens with `read:sensitive`), so a change " +
					"made outside Terraform does not show in the plan. Removing it from the configuration keeps the value in Coolify.",
				Optional:   true,
				Sensitive:  true,
				Validators: stringRules(stringvalidator.ConflictsWith(path.MatchRoot(f.Name + "_wo"))),
			}
			attrs[f.Name+"_wo"] = schema.StringAttribute{
				MarkdownDescription: "Like `" + f.Name + "`, but write-only: Terraform never stores it. Needs `" + f.Name +
					"_wo_version`; change the version to send a new value.",
				Optional:   true,
				Sensitive:  true,
				WriteOnly:  true,
				Validators: stringRules(stringvalidator.AlsoRequires(path.MatchRoot(f.Name + "_wo_version"))),
			}
			attrs[f.Name+"_wo_version"] = schema.Int64Attribute{
				MarkdownDescription: "Any number that you change together with `" + f.Name + "_wo`: a new version sends the value.",
				Optional:            true,
				Validators:          []validator.Int64{int64validator.AlsoRequires(path.MatchRoot(f.Name + "_wo"))},
			}
		}
	}
	return schema.Schema{
		MarkdownDescription: s.Description + "\n\nCoolify always has these settings: creating the resource changes only the " +
			"configured attributes, and the others show the values in Coolify. Destroying the resource only removes it " +
			"from the Terraform state: Coolify keeps the values as they are. Import it with the ID `" + s.ID + "`.",
		Attributes: attrs,
	}
}

func (r *settingsResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema()
}

func (r *settingsResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return // The provider is not configured yet (e.g. during validation).
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. Please report this issue.", req.ProviderData))
		return
	}
	r.client = c
}

// ModifyPlan refuses configured fields that need a newer Coolify than the instance runs
// (SettingsField.Minimum). Some old versions ignore unknown fields without an error.
func (r *settingsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	var attrs []VersionedAttribute
	for _, f := range r.spec.Fields {
		if f.Minimum != "" {
			attrs = append(attrs, VersionedAttribute{Name: f.Name, Minimum: f.Minimum})
		}
	}
	if len(attrs) > 0 {
		RequireAttributeVersions(ctx, r.client, "coolify_"+r.spec.TypeName, req.Config, attrs, &resp.Diagnostics)
	}
}

// fieldsToSend returns the configured values (creating) or the changed ones (state is the prior
// state). Unknown and null values are not sent: Coolify keeps its value.
func (r *settingsResource) fieldsToSend(ctx context.Context, config tfsdk.Config, plan, state Values, creating bool, diags *diag.Diagnostics) map[string]any {
	out := map[string]any{}
	for _, f := range r.spec.Fields {
		if f.ReadOnly {
			continue
		}
		if f.Kind == SettingsSecret {
			v, d := SecretToSend(ctx, config, f.Name, plan.Str(f.Name), state.Str(f.Name),
				plan.Int64(f.Name+"_wo_version"), state.Int64(f.Name+"_wo_version"), creating)
			diags.Append(d...)
			if v != nil {
				out[f.Name] = *v
			}
			continue
		}
		v, ok := plan[f.Name]
		if !ok || v.IsNull() || v.IsUnknown() || (!creating && v.Equal(state[f.Name])) {
			continue
		}
		switch v := v.(type) {
		case types.Bool:
			out[f.Name] = v.ValueBool()
		case types.String:
			out[f.Name] = v.ValueString()
		case types.Int64:
			out[f.Name] = v.ValueInt64()
		}
	}
	return out
}

// send sends the fields, or reads the object when there is nothing to send (Coolify refuses an
// empty body).
func (r *settingsResource) send(ctx context.Context, fields map[string]any) (client.Settings, error) {
	if len(fields) == 0 {
		return r.spec.Get(r.client, ctx)
	}
	return r.spec.Update(r.client, ctx, fields)
}

// stateFrom maps the answer to the state. Secrets, write-only versions and the fields that the
// answer hides come from prior (the plan or the state).
func (r *settingsResource) stateFrom(ctx context.Context, got client.Settings, prior Values, diags *diag.Diagnostics) types.Object {
	attrTypes := map[string]attr.Type{}
	for name, attribute := range r.schema().Attributes {
		attrTypes[name] = attribute.GetType()
	}
	m := map[string]attr.Value{"id": types.StringValue(r.spec.ID)}
	for _, f := range r.spec.Fields {
		if f.Kind == SettingsSecret {
			m[f.Name], m[f.Name+"_wo"], m[f.Name+"_wo_version"] = prior.Str(f.Name), types.StringNull(), prior.Int64(f.Name+"_wo_version")
			continue
		}
		var value attr.Value
		var present bool
		var err error
		switch f.Kind {
		case SettingsBool:
			var v *bool
			v, present, err = got.Bool(f.apiName())
			value = types.BoolPointerValue(v)
		case SettingsInt64:
			var v *int64
			v, present, err = got.Int64(f.apiName())
			value = types.Int64PointerValue(v)
		default:
			var v *string
			v, present, err = got.String(f.apiName())
			value = types.StringNull()
			if v != nil && *v != "" {
				value = types.StringValue(*v)
			}
		}
		if err != nil {
			diags.AddError("Unexpected answer from Coolify", fmt.Sprintf("%s: %v", r.spec.Title, err))
		}
		if !present {
			value = NullValue(ctx, attrTypes[f.Name])
			if p, ok := prior[f.Name]; ok && !p.IsUnknown() {
				value = p
			}
		}
		m[f.Name] = value
	}
	obj, d := types.ObjectValue(attrTypes, m)
	diags.Append(d...)
	return obj
}

func (r *settingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan := ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	fields := r.fieldsToSend(ctx, req.Config, plan, Values{}, true, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.send(ctx, fields)
	if err != nil {
		resp.Diagnostics.AddError("Error changing "+r.spec.Title, err.Error())
		return
	}
	obj := r.stateFrom(ctx, got, plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	}
}

func (r *settingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state := ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.spec.Get(r.client, ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.spec.Title, err.Error())
		return
	}
	obj := r.stateFrom(ctx, got, state, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	}
}

func (r *settingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan := ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	state := ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	fields := r.fieldsToSend(ctx, req.Config, plan, state, false, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.send(ctx, fields)
	if err != nil {
		resp.Diagnostics.AddError("Error changing "+r.spec.Title, err.Error())
		return
	}
	obj := r.stateFrom(ctx, got, plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	}
}

// Delete only forgets the settings: Coolify cannot delete them, and resetting them could turn
// off notifications or mail that others rely on.
func (r *settingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
}

// ImportState takes the fixed id (SettingsSpec.ID).
func (r *settingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID != r.spec.ID {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Import the %s with the ID %q: Coolify has exactly one, so the ID is fixed.", r.spec.Title, r.spec.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), r.spec.ID)...)
}

// MoveState takes the settings from coolify-terraform (`moved {}` blocks, docs-src/internal/migration.md).
// Coolify has exactly one of them, so the state needs only the fixed id.
func (r *settingsResource) MoveState(ctx context.Context) []resource.StateMover {
	if r.spec.MoveFrom == "" {
		return nil
	}
	return MoveFrom(MoveSource{Provider: CoolifyTerraformProvider, Type: r.spec.MoveFrom, Fixed: map[string]string{"id": r.spec.ID}})
}
