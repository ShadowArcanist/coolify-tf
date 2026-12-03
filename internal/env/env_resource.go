package env

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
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

// One implementation serves every environment variable resource: variables of an application, a
// database or a service, and shared variables of the team, a project, an environment or a server.

// envKind describes a kind of environment variable.
type envKind struct {
	name    string      // "application_env": resource coolify_application_env
	title   string      // "application"
	parents []envParent // attributes that select the list, in the order of the path
	list    string      // path of the list, with one %s per parent
	shared  bool        // integer id, key can change; else uuid, found by key on update
	app     bool        // is_preview, is_runtime, is_buildtime
	usage   string      // how resources use it, for the docs
}

type envParent struct{ name, description string }

var envKinds = map[string]envKind{
	"application_env": {name: "application_env", title: "application", list: "/applications/%s/envs", app: true,
		parents: []envParent{{"application_uuid", "UUID of the application."}}},
	"database_env": {name: "database_env", title: "database", list: "/databases/%s/envs",
		parents: []envParent{{"database_uuid", "UUID of the database (any type)."}}},
	"service_env": {name: "service_env", title: "service", list: "/services/%s/envs",
		parents: []envParent{{"service_uuid", "UUID of the service."}}},
	"team_env": {name: "team_env", title: "team (shared)", list: "/team/envs", shared: true, usage: "{{team.KEY}}"},
	"project_env": {name: "project_env", title: "project (shared)", list: "/projects/%s/envs", shared: true, usage: "{{project.KEY}}",
		parents: []envParent{{"project_uuid", "UUID of the project."}}},
	"project_environment_env": {name: "project_environment_env", title: "environment (shared)", list: "/projects/%s/environments/%s/envs",
		shared: true, usage: "{{environment.KEY}}",
		parents: []envParent{{"project_uuid", "UUID of the project."}, {"environment_uuid", "UUID of the environment in the project."}}},
	"server_env": {name: "server_env", title: "server (shared)", list: "/servers/%s/envs", shared: true, usage: "{{server.KEY}}",
		parents: []envParent{{"server_uuid", "UUID of the server."}}},
}

func newEnvResource(name string) func() resource.Resource {
	return func() resource.Resource { return &envResource{kind: envKinds[name]} }
}

// NewApplicationEnvResource and the others return the environment variable resources.
var (
	NewApplicationEnvResource        = newEnvResource("application_env")
	NewDatabaseEnvResource           = newEnvResource("database_env")
	NewServiceEnvResource            = newEnvResource("service_env")
	NewTeamEnvResource               = newEnvResource("team_env")
	NewProjectEnvResource            = newEnvResource("project_env")
	NewProjectEnvironmentEnvResource = newEnvResource("project_environment_env")
	NewServerEnvResource             = newEnvResource("server_env")
)

// ValidationPatterns::ENVIRONMENT_VARIABLE_KEY_PATTERN.
var envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)

var (
	_ resource.Resource                     = &envResource{}
	_ resource.ResourceWithConfigure        = &envResource{}
	_ resource.ResourceWithImportState      = &envResource{}
	_ resource.ResourceWithConfigValidators = &envResource{}
)

type envResource struct {
	kind   envKind
	client *client.Client
}

func (r *envResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind.name
}

// idAttribute is "uuid" for resource variables and "id" for shared ones.
func (r *envResource) idAttribute() string {
	if r.kind.shared {
		return "id"
	}
	return "uuid"
}

func boolSetting(description string, replace bool) schema.BoolAttribute {
	modifiers := []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}
	if replace {
		modifiers = append(modifiers, boolplanmodifier.RequiresReplace())
	}
	return schema.BoolAttribute{MarkdownDescription: description, Optional: true, Computed: true, PlanModifiers: modifiers}
}

func (r *envResource) schema() schema.Schema {
	k := r.kind
	key := schema.StringAttribute{
		MarkdownDescription: "Name of the variable: letters, numbers, `_` and `.`, not starting with a number, up to 255 characters.",
		Required:            true,
		Validators: []validator.String{common.Trimmed(), stringvalidator.LengthAtMost(255),
			stringvalidator.RegexMatches(envKeyPattern, "must contain only letters, numbers, _ and ., and not start with a number")},
	}
	if !k.shared {
		key.MarkdownDescription += " Coolify finds the variable by its key, so changing it creates a new variable."
		key.PlanModifiers = []planmodifier.String{stringplanmodifier.RequiresReplace()}
	}
	attrs := map[string]schema.Attribute{
		"key": key,
		"value": schema.StringAttribute{
			MarkdownDescription: "Value. Terraform stores it in the state; use `value_wo` to keep it out. Without either a resource variable is empty; " +
				"a shared variable needs one of them. " +
				"The provider never reads the value back (Coolify returns it only to tokens with `read:sensitive`), so a change made " +
				"outside Terraform does not show in the plan, also with such a token: the value in Coolify changes only when the " +
				"configuration changes.",
			Optional:   true,
			Sensitive:  true,
			Validators: []validator.String{stringvalidator.ConflictsWith(path.MatchRoot("value_wo"))},
		},
		"value_wo": schema.StringAttribute{
			MarkdownDescription: "Like `value`, but write-only: Terraform never stores it. Needs `value_wo_version`; change the version to send a new value.",
			Optional:            true,
			Sensitive:           true,
			WriteOnly:           true,
			Validators:          []validator.String{stringvalidator.AlsoRequires(path.MatchRoot("value_wo_version"))},
		},
		"value_wo_version": schema.Int64Attribute{
			MarkdownDescription: "Any number that you change together with `value_wo`: a new version sends the value.",
			Optional:            true,
			Validators:          []validator.Int64{int64validator.AlsoRequires(path.MatchRoot("value_wo"))},
		},
		"is_literal":   boolSetting("Use the value as it is: Coolify does not replace `$VARIABLE` references in it. Default: `false`.", false),
		"is_multiline": boolSetting("The value has more than one line. Default: `false`.", false),
		"is_shown_once": boolSetting("Lock the value: Coolify never shows it again (also not to `read:sensitive` tokens). "+
			"Coolify v4.7 cannot unlock it, so changing it creates a new variable (on every version). Default: `false`.", true),
		"comment": schema.StringAttribute{
			MarkdownDescription: "Note about the variable, up to 256 characters.",
			Optional:            true,
			Validators:          []validator.String{common.Characters(1, 256), common.Trimmed()},
		},
	}
	if k.shared {
		attrs["id"] = schema.Int64Attribute{
			MarkdownDescription: "ID of the variable, set by Coolify.",
			Computed:            true,
			PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
		}
	} else {
		attrs["uuid"] = schema.StringAttribute{
			MarkdownDescription: "UUID of the variable, set by Coolify.",
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		}
	}
	if k.app {
		attrs["is_preview"] = boolSetting("The variable is for preview deployments (pull requests) instead of the normal ones. "+
			"Changing it creates a new variable. Default: `false`.", true)
		attrs["is_runtime"] = boolSetting("Available in the running container. Default: `true`.", false)
		attrs["is_buildtime"] = boolSetting("Available during the build. Default: `true`.", false)
	}
	for _, p := range k.parents {
		attrs[p.name] = schema.StringAttribute{
			MarkdownDescription: p.description + " Changing it creates a new variable.",
			Required:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		}
	}
	// "an application", "an environment", "a database".
	owner := strings.TrimSuffix(k.title, " (shared)")
	if strings.ContainsAny(owner[:1], "aeiou") {
		owner = "an " + owner
	} else {
		owner = "a " + owner
	}
	description := "An environment variable of " + owner + " in Coolify. Changing it does not restart anything: redeploy in Coolify to use it."
	if k.shared {
		description = "A shared environment variable of " + owner + " in Coolify. Resources use it as `" +
			k.usage + "` in their variables. Changing it does not restart anything: redeploy in Coolify to use it."
	}
	return schema.Schema{MarkdownDescription: description, Attributes: attrs}
}

func (r *envResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema()
}

func (r *envResource) attrTypes() map[string]attr.Type {
	out := map[string]attr.Type{}
	for name, attribute := range r.schema().Attributes {
		out[name] = attribute.GetType()
	}
	return out
}

// ConfigValidators: a shared variable needs a value (Coolify answers 500 to one without).
func (r *envResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	if !r.kind.shared {
		return nil
	}
	return []resource.ConfigValidator{resourcevalidator.ExactlyOneOf(path.MatchRoot("value"), path.MatchRoot("value_wo"))}
}

func (r *envResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// listPath returns the path of the list from the parents in v.
func (r *envResource) listPath(v common.Values) string {
	args := make([]any, len(r.kind.parents))
	for i, p := range r.kind.parents {
		args[i] = url.PathEscape(v.Str(p.name).ValueString())
	}
	return fmt.Sprintf(r.kind.list, args...)
}

// itemPath returns the path of the variable in the list.
func (r *envResource) itemPath(v common.Values) string {
	if r.kind.shared {
		return r.listPath(v) + "/" + strconv.FormatInt(v.Int64("id").ValueInt64(), 10)
	}
	return r.listPath(v) + "/" + url.PathEscape(v.Str("uuid").ValueString())
}

// request returns the body of create (state empty) or update.
func (r *envResource) request(ctx context.Context, config tfsdk.Config, plan, state common.Values, creating bool, diags *diag.Diagnostics) any {
	value, d := common.SecretToSend(ctx, config, "value", plan.Str("value"), state.Str("value"), plan.Int64("value_wo_version"), state.Int64("value_wo_version"), creating)
	diags.Append(d...)
	req := client.EnvRequest{
		Key:         plan.Str("key").ValueStringPointer(),
		Value:       value,
		IsLiteral:   common.KnownBoolPointer(plan.Bool("is_literal")),
		IsMultiline: common.KnownBoolPointer(plan.Bool("is_multiline")),
		IsShownOnce: common.KnownBoolPointer(plan.Bool("is_shown_once")),
		Comment:     common.KnownStringPointer(plan.Str("comment")),
	}
	if !creating && req.Comment == nil && !state.Str("comment").IsNull() {
		empty := "" // Coolify turns "" into null: this clears the comment.
		req.Comment = &empty
	}
	if !r.kind.app {
		return req
	}
	return client.ApplicationEnvRequest{
		EnvRequest:  req,
		IsPreview:   common.KnownBoolPointer(plan.Bool("is_preview")),
		IsRuntime:   common.KnownBoolPointer(plan.Bool("is_runtime")),
		IsBuildtime: common.KnownBoolPointer(plan.Bool("is_buildtime")),
	}
}

// find returns the variable of prior in the list, or nil when it is gone.
func (r *envResource) find(ctx context.Context, prior common.Values) (*client.EnvVar, error) {
	envs, err := r.client.ListEnvs(ctx, r.listPath(prior))
	if err != nil {
		return nil, err
	}
	for _, env := range envs {
		if (r.kind.shared && env.ID == prior.Int64("id").ValueInt64()) || (!r.kind.shared && env.UUID == prior.Str("uuid").ValueString()) {
			return &env, nil
		}
	}
	return nil, nil
}

// importHint tells how to import the variable with the planned key that Coolify already has (409):
// someone made it in the Coolify UI, through the API or with another Terraform configuration.
func (r *envResource) importHint(ctx context.Context, plan common.Values) string {
	key := plan.Str("key").ValueString()
	envs, err := r.client.ListEnvs(ctx, r.listPath(plan))
	if err != nil {
		return ""
	}
	for _, env := range envs {
		if env.Key != key || (r.kind.app && env.IsPreview != plan.Bool("is_preview").ValueBool()) {
			continue
		}
		parts := make([]string, 0, len(r.kind.parents)+1)
		for _, p := range r.kind.parents {
			parts = append(parts, plan.Str(p.name).ValueString())
		}
		if r.kind.shared {
			parts = append(parts, strconv.FormatInt(env.ID, 10))
		} else {
			parts = append(parts, env.UUID)
		}
		hint := common.AlreadyExists("The variable "+key, strings.Join(parts, "/"))
		if env.IsPreview {
			hint += " Coolify copies every new normal variable of an application to a preview variable with the same key, " +
				"so a preview variable whose normal variable exists must be imported."
		}
		return hint
	}
	return ""
}

// stateFrom maps the variable in the list to the state. The parents and the value are not in the
// answer, so they come from prior.
func (r *envResource) stateFrom(env *client.EnvVar, prior common.Values, diags *diag.Diagnostics) types.Object {
	m := map[string]attr.Value{
		"key":              types.StringValue(env.Key),
		"value":            prior.Str("value"),
		"value_wo":         types.StringNull(),
		"value_wo_version": prior.Int64("value_wo_version"),
		"is_literal":       types.BoolValue(env.IsLiteral),
		"is_multiline":     types.BoolValue(env.IsMultiline),
		"is_shown_once":    types.BoolValue(env.IsShownOnce),
		"comment":          types.StringNull(),
	}
	if env.Comment != nil && *env.Comment != "" {
		m["comment"] = types.StringValue(*env.Comment)
	}
	if r.kind.shared {
		m["id"] = types.Int64Value(env.ID)
	} else {
		m["uuid"] = types.StringValue(env.UUID)
	}
	if r.kind.app {
		m["is_preview"], m["is_runtime"], m["is_buildtime"] = types.BoolValue(env.IsPreview), types.BoolValue(env.IsRuntime), types.BoolValue(env.IsBuildtime)
	}
	for _, p := range r.kind.parents {
		m[p.name] = prior.Str(p.name)
	}
	obj, d := types.ObjectValue(r.attrTypes(), m)
	diags.Append(d...)
	return obj
}

func (r *envResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	body := r.request(ctx, req.Config, plan, common.Values{}, true, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	uuid, id, err := r.client.CreateEnv(ctx, r.listPath(plan), body)
	if err != nil {
		detail := err.Error()
		if client.IsConflict(err) {
			detail += r.importHint(ctx, plan)
		}
		resp.Diagnostics.AddError("Error creating environment variable", detail)
		return
	}

	// The variable exists now. Save it before the read-back: if that fails, Terraform keeps it
	// (tainted, replaced on the next apply) instead of losing track of it.
	attrTypes := r.attrTypes()
	saved := map[string]attr.Value{}
	for name, v := range plan {
		saved[name] = v
		if !common.FullyKnown(v) {
			saved[name] = common.NullValue(ctx, attrTypes[name])
		}
	}
	if r.kind.shared {
		saved["id"] = types.Int64Value(id)
	} else {
		saved["uuid"] = types.StringValue(uuid)
	}
	obj, d := types.ObjectValue(attrTypes, saved)
	resp.Diagnostics.Append(d...)
	resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	if resp.Diagnostics.HasError() {
		return
	}

	env, err := r.find(ctx, saved)
	if err == nil && env == nil {
		err = fmt.Errorf("the new variable %s is not in the list of Coolify", plan.Str("key").ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading environment variable after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, r.stateFrom(env, saved, &resp.Diagnostics))...)
}

func (r *envResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	env, err := r.find(ctx, state)
	if client.IsNotFound(err) || (err == nil && env == nil) {
		resp.State.RemoveResource(ctx) // The variable or its parent was deleted outside Terraform.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading environment variable", err.Error())
		return
	}
	obj := r.stateFrom(env, state, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	}
}

func (r *envResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	body := r.request(ctx, req.Config, plan, state, false, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// Resource variables are found by key in the list; shared ones have their own path.
	target := r.listPath(state)
	if r.kind.shared {
		target = r.itemPath(state)
	}
	if err := r.client.UpdateEnv(ctx, target, body); err != nil {
		resp.Diagnostics.AddError("Error updating environment variable", err.Error())
		return
	}
	plan[r.idAttribute()] = state[r.idAttribute()]
	env, err := r.find(ctx, plan)
	if err == nil && env == nil {
		err = fmt.Errorf("the variable %s is not in the list of Coolify", plan.Str("key").ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading environment variable after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, r.stateFrom(env, plan, &resp.Diagnostics))...)
}

func (r *envResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteEnv(ctx, r.itemPath(state)); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting environment variable", err.Error())
	}
}

// ImportState takes the parents and the variable, separated by "/": e.g.
// "<application_uuid>/<variable_uuid>", "<project_uuid>/<environment_uuid>/<id>" or "<id>".
func (r *envResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	want := make([]string, 0, len(r.kind.parents)+1)
	for _, p := range r.kind.parents {
		want = append(want, "<"+p.name+">")
	}
	want = append(want, "<"+r.idAttribute()+">")
	parts := strings.Split(req.ID, "/")
	if len(parts) != len(want) || common.ContainsEmpty(parts) {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected %s, got %q.", strings.Join(want, "/"), req.ID))
		return
	}
	for i, p := range r.kind.parents {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(p.name), parts[i])...)
	}
	last := parts[len(parts)-1]
	if !r.kind.shared {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("uuid"), last)...)
		return
	}
	id, err := strconv.ParseInt(last, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("The id of a shared variable is a number, got %q.", last))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

var _ resource.ResourceWithMoveState = &envResource{}

// MoveState takes a variable from the community providers (`moved {}` blocks, docs-src/internal/migration.md):
// an environment_variable by the parent it has, a shared_environment_variable by its scope.
func (r *envResource) MoveState(ctx context.Context) []resource.StateMover {
	if r.kind.shared {
		// Their environment scope names the environment by name or uuid (as configured), and a name
		// cannot be told from a uuid: such variables are imported instead.
		scope := map[string]string{"team_env": "team", "project_env": "project", "server_env": "server"}[r.kind.name]
		if scope == "" {
			return nil
		}
		copied := map[string]string{"id": "env_id"}
		for _, p := range r.kind.parents {
			copied[p.name] = p.name
		}
		return common.MoveFrom(common.MoveSource{
			Provider: common.CoolifyTerraformProvider, Type: "coolify_shared_environment_variable",
			When: "scope", WhenValue: scope, Copy: copied,
		})
	}
	parent := r.kind.parents[0].name
	return common.MoveFrom(common.MoveSource{
		Provider: common.CoolifyTerraformProvider, Type: "coolify_environment_variable", When: parent,
		Copy: map[string]string{"uuid": "uuid", parent: parent},
	})
}
