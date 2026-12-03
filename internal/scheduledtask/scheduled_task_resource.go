package scheduledtask

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// kind describes the parent of a scheduled task.
type kind struct {
	name      string // "application_scheduled_task": resource coolify_application_scheduled_task
	title     string // "application"
	parent    string // attribute with the parent's uuid
	path      string // path of the parent, with %s for its uuid
	container string // description of the container attribute
}

var kinds = map[string]kind{
	"application_scheduled_task": {name: "application_scheduled_task", title: "application", parent: "application_uuid", path: "/applications/%s",
		container: "Container that runs the command: the service name in the Compose file of a Docker Compose application with more than " +
			"one container. Other applications run it in their container."},
	"service_scheduled_task": {name: "service_scheduled_task", title: "service", parent: "service_uuid", path: "/services/%s",
		container: "Container that runs the command: the name of the service in the Compose file (e.g. `it-tools`). " +
			"Needed when the service has more than one container."},
}

func newResource(name string) func() resource.Resource {
	return func() resource.Resource { return &scheduledTaskResource{kind: kinds[name]} }
}

// NewApplicationScheduledTaskResource and NewServiceScheduledTaskResource return the scheduled task resources.
var (
	NewApplicationScheduledTaskResource = newResource("application_scheduled_task")
	NewServiceScheduledTaskResource     = newResource("service_scheduled_task")
)

var (
	_ resource.Resource                = &scheduledTaskResource{}
	_ resource.ResourceWithConfigure   = &scheduledTaskResource{}
	_ resource.ResourceWithImportState = &scheduledTaskResource{}
	_ resource.ResourceWithModifyPlan  = &scheduledTaskResource{}
)

// useShellVersion is the first Coolify version with use_shell (ScheduledTasksController at
// v4.7.0). Older versions refuse the field (422 "This field is not allowed.") and always run the
// command with sh -c (ScheduledTaskJob at v4.6.0), which is use_shell = true.
const useShellVersion = "4.7.0"

type scheduledTaskResource struct {
	kind   kind
	client *client.Client
}

func (r *scheduledTaskResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind.name
}

func (r *scheduledTaskResource) schema() schema.Schema {
	k := r.kind
	return schema.Schema{
		MarkdownDescription: "A scheduled task of " + map[string]string{"application": "an", "service": "a"}[k.title] + " " + k.title +
			" in Coolify: Coolify runs the command in the container at the given frequency. " +
			"An enabled task (the default) needs a token with the `deploy` permission, to create it and to change it.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the task, set by Coolify.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			k.parent: schema.StringAttribute{
				MarkdownDescription: "UUID of the " + k.title + ". Changing it creates a new task.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the task, up to 255 characters, without `<`.",
				Required:            true,
				Validators: []validator.String{common.Characters(1, 255), common.Trimmed(),
					// The model removes HTML tags (strip_tags), which also removes NUL bytes.
					stringvalidator.RegexMatches(regexp.MustCompile(`^[^<\x00]*$`), "must not contain <, because Coolify removes HTML tags from the name")},
			},
			"command": schema.StringAttribute{
				MarkdownDescription: "Command to run in the container. Coolify returns it only to tokens with `read:sensitive`, " +
					"so a change made outside Terraform shows in the plan only with such a token.",
				Required: true,
				// varchar(255) column: Coolify checks only "string" and answers 500 to a longer one.
				Validators: []validator.String{common.Characters(1, 255), common.Trimmed()},
			},
			"frequency": schema.StringAttribute{
				MarkdownDescription: "When the task runs: a cron expression with 5 fields (e.g. `0 3 * * *`) or one of `every_minute`, " +
					"`hourly`, `daily`, `weekly`, `monthly`, `yearly`, `@hourly`, `@daily`, `@weekly`, `@monthly`, `@yearly`.",
				Required:   true,
				Validators: []validator.String{common.Trimmed(), common.Frequency()},
			},
			"container": schema.StringAttribute{
				MarkdownDescription: k.container,
				Optional:            true,
				Validators:          []validator.String{common.Characters(1, 255), common.Trimmed()},
			},
			"timeout": schema.Int64Attribute{
				MarkdownDescription: "Seconds after which Coolify stops the command, 1 to 36000. Default: `300`.",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(300),
				Validators:          []validator.Int64{int64validator.Between(1, 36000)},
			},
			"use_shell": schema.BoolAttribute{
				MarkdownDescription: "Run the command with `sh -c`. Set it to `false` for containers without a shell: Coolify then splits " +
					"the command into arguments and runs it without variables, pipes or redirects. `false` needs Coolify v4.7; before, " +
					"Coolify always uses a shell. Default: `true`.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Coolify runs the task. An enabled task needs a token with the `deploy` permission. " +
					"Coolify disables a task after 10 failed runs in a row over at least 24 hours; the next apply enables it again. Default: `true`.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
		},
	}
}

func (r *scheduledTaskResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema()
}

func (r *scheduledTaskResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// parentPath returns the path of the application or service in v.
func (r *scheduledTaskResource) parentPath(v common.Values) string {
	return fmt.Sprintf(r.kind.path, url.PathEscape(v.Str(r.kind.parent).ValueString()))
}

// ModifyPlan refuses use_shell = false when the instance is older than v4.7: it always uses a shell.
func (r *scheduledTaskResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	common.RequireAttributeVersions(ctx, r.client, "coolify_"+r.kind.name, req.Config, []common.VersionedAttribute{{
		Name: "use_shell", Minimum: useShellVersion,
		Needs: func(v attr.Value) bool {
			b, ok := v.(types.Bool)
			return ok && !b.ValueBool()
		},
	}}, &resp.Diagnostics)
}

// request returns the body of create and update: every field, so that a removed container is
// cleared and the defaults are sent again. use_shell is left out when the instance is older than
// v4.7 (ModifyPlan allows only true there, which is what such an instance does).
func (r *scheduledTaskResource) request(ctx context.Context, plan common.Values) client.ScheduledTaskRequest {
	req := client.ScheduledTaskRequest{
		Name:      plan.Str("name").ValueStringPointer(),
		Command:   plan.Str("command").ValueStringPointer(),
		Frequency: plan.Str("frequency").ValueStringPointer(),
		Container: plan.Str("container").ValueStringPointer(),
		Timeout:   common.KnownInt64Pointer(plan.Int64("timeout")),
		UseShell:  common.KnownBoolPointer(plan.Bool("use_shell")),
		Enabled:   common.KnownBoolPointer(plan.Bool("enabled")),
	}
	if v, err := r.client.Version(ctx); err == nil && client.VersionOlder(v, useShellVersion) {
		req.UseShell = nil
	}
	return req
}

// stateFrom maps the task to the state. The parent is not in the answer, and the command only
// for tokens with read:sensitive: they come from prior.
func (r *scheduledTaskResource) stateFrom(task *client.ScheduledTask, prior common.Values, diags *diag.Diagnostics) types.Object {
	command := prior.Str("command")
	if task.Command != nil {
		command = types.StringValue(*task.Command)
	}
	container := types.StringNull()
	if task.Container != nil {
		container = common.EmptyIsNull(*task.Container)
	}
	useShell := true // Coolify before v4.7 has no use_shell and always uses a shell.
	if task.UseShell != nil {
		useShell = *task.UseShell
	}
	m := map[string]attr.Value{
		"uuid":        types.StringValue(task.UUID),
		r.kind.parent: prior.Str(r.kind.parent),
		"name":        types.StringValue(task.Name),
		"command":     command,
		"frequency":   types.StringValue(task.Frequency),
		"container":   container,
		"timeout":     types.Int64Value(task.Timeout),
		"use_shell":   types.BoolValue(useShell),
		"enabled":     types.BoolValue(task.Enabled),
	}
	attrTypes := map[string]attr.Type{}
	for name, attribute := range r.schema().Attributes {
		attrTypes[name] = attribute.GetType()
	}
	obj, d := types.ObjectValue(attrTypes, m)
	diags.Append(d...)
	return obj
}

func (r *scheduledTaskResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// Create answers with the task, so no read-back is needed.
	task, err := r.client.CreateScheduledTask(ctx, r.parentPath(plan), r.request(ctx, plan))
	if err == nil && task.UUID == "" {
		err = fmt.Errorf("coolify answered without the uuid of the new task")
	}
	if err != nil {
		resp.Diagnostics.AddError("Error creating scheduled task", err.Error())
		return
	}
	obj := r.stateFrom(task, plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	}
}

// find returns the task of prior in the list of its parent, or nil when it is gone.
func (r *scheduledTaskResource) find(ctx context.Context, prior common.Values) (*client.ScheduledTask, error) {
	tasks, err := r.client.ListScheduledTasks(ctx, r.parentPath(prior))
	if err != nil {
		return nil, err
	}
	for i := range tasks {
		if tasks[i].UUID == prior.Str("uuid").ValueString() {
			return &tasks[i], nil
		}
	}
	return nil, nil
}

func (r *scheduledTaskResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// There is no GET of one task: find it in the list.
	task, err := r.find(ctx, state)
	if client.IsNotFound(err) || (err == nil && task == nil) {
		resp.State.RemoveResource(ctx) // The task or its parent was deleted outside Terraform.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading scheduled task", err.Error())
		return
	}
	obj := r.stateFrom(task, state, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	}
}

func (r *scheduledTaskResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// Update answers with the task, so no read-back is needed.
	task, err := r.client.UpdateScheduledTask(ctx, r.parentPath(state), state.Str("uuid").ValueString(), r.request(ctx, plan))
	if err != nil {
		resp.Diagnostics.AddError("Error updating scheduled task", err.Error())
		return
	}
	obj := r.stateFrom(task, plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	}
}

func (r *scheduledTaskResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteScheduledTask(ctx, r.parentPath(state), state.Str("uuid").ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting scheduled task", err.Error())
	}
}

// ImportState takes "<parent_uuid>/<task_uuid>".
func (r *scheduledTaskResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 2 || common.ContainsEmpty(parts) {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected <%s>/<uuid>, got %q.", r.kind.parent, req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(r.kind.parent), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("uuid"), parts[1])...)
}

var _ resource.ResourceWithMoveState = &scheduledTaskResource{}

// MoveState takes the scheduled task from the community providers (`moved {}` blocks, docs-src/internal/migration.md).
func (r *scheduledTaskResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(common.MoveSource{
		Provider: common.CoolifyTerraformProvider, Type: "coolify_scheduled_task", When: r.kind.parent,
		Copy: map[string]string{"uuid": "uuid", r.kind.parent: r.kind.parent},
	})
}
