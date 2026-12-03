package cloud

import (
	"context"
	"fmt"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                     = &cloudInitScriptResource{}
	_ resource.ResourceWithConfigure        = &cloudInitScriptResource{}
	_ resource.ResourceWithImportState      = &cloudInitScriptResource{}
	_ resource.ResourceWithConfigValidators = &cloudInitScriptResource{}
)

// NewCloudInitScriptResource returns the coolify_cloud_init_script resource.
func NewCloudInitScriptResource() resource.Resource {
	return &cloudInitScriptResource{}
}

type cloudInitScriptResource struct {
	client *client.Client
}

type cloudInitScriptResourceModel struct {
	UUID   types.String `tfsdk:"uuid"`
	Name   types.String `tfsdk:"name"`
	Script types.String `tfsdk:"script"`
	// ScriptWO is write-only: always null in the plan and the state, set only in the config.
	ScriptWO        types.String `tfsdk:"script_wo"`
	ScriptWOVersion types.Int64  `tfsdk:"script_wo_version"`
}

func (r *cloudInitScriptResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloud_init_script"
}

func (r *cloudInitScriptResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A cloud-init script stored in Coolify, to run on a new cloud server when Coolify creates it.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the cloud-init script, set by Coolify.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the cloud-init script, up to 255 characters.",
				Required:            true,
				Validators:          []validator.String{common.Characters(1, 255), common.Trimmed()},
			},
			"script": schema.StringAttribute{
				MarkdownDescription: "The script: a shell script that starts with `#!`, or cloud-config YAML (with or without a " +
					"`#cloud-config` first line). Coolify refuses YAML that it cannot parse. It stores the script encrypted and " +
					"without the whitespace around it (so a heredoc's final newline is not stored). " +
					"Terraform stores it in the state; use `script_wo` to keep it out. Set exactly one of the two. " +
					"The provider never reads the script back from Coolify (Coolify returns it only to tokens with `read:sensitive`), " +
					"so a change made outside Terraform does not show in the plan; after an import the next apply sends the script again.",
				Optional:   true,
				Sensitive:  true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"script_wo": schema.StringAttribute{
				MarkdownDescription: "The script like `script`, but write-only: Terraform never stores it in the plan or the state, " +
					"so it can come from an ephemeral value. Needs `script_wo_version`. Terraform cannot see a change of this value: " +
					"to send a new script, change `script_wo_version`.",
				Optional:  true,
				Sensitive: true,
				WriteOnly: true,
				Validators: []validator.String{
					stringvalidator.AlsoRequires(path.MatchRoot("script_wo_version")),
				},
			},
			"script_wo_version": schema.Int64Attribute{
				MarkdownDescription: "Any number that you change together with `script_wo`: a new version sends the script to Coolify. " +
					"After an import the next apply sends the script again.",
				Optional: true,
				Validators: []validator.Int64{
					int64validator.AlsoRequires(path.MatchRoot("script_wo")),
				},
			},
		},
	}
}

func (r *cloudInitScriptResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("script"), path.MatchRoot("script_wo")),
	}
}

func (r *cloudInitScriptResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create needs no read-back: Coolify answers with the new script (201).
func (r *cloudInitScriptResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan cloudInitScriptResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	script, diags := common.SecretToSend(ctx, req.Config, "script", plan.Script, types.StringNull(), plan.ScriptWOVersion, types.Int64Null(), true)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if script == nil {
		resp.Diagnostics.AddAttributeError(path.Root("script"), "Missing script", "Set script or script_wo.")
		return
	}
	got, err := r.client.CreateCloudInitScript(ctx, client.CreateCloudInitScriptRequest{
		Name:   plan.Name.ValueString(),
		Script: *script,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating cloud-init script", err.Error())
		return
	}
	if got.UUID == "" {
		resp.Diagnostics.AddError("Error creating cloud-init script", "Coolify answered without the uuid of the new cloud-init script.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, cloudInitScriptToModel(got, plan))...)
}

func (r *cloudInitScriptResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state cloudInitScriptResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	got, err := r.client.GetCloudInitScript(ctx, state.UUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading cloud-init script", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, cloudInitScriptToModel(got, state))...)
}

// Update sends the name and, when it changed, the script; Coolify answers with the script.
func (r *cloudInitScriptResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state cloudInitScriptResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	script, diags := common.SecretToSend(ctx, req.Config, "script", plan.Script, state.Script, plan.ScriptWOVersion, state.ScriptWOVersion, false)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.UpdateCloudInitScript(ctx, state.UUID.ValueString(), client.UpdateCloudInitScriptRequest{
		Name:   plan.Name.ValueString(),
		Script: script,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating cloud-init script", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, cloudInitScriptToModel(got, plan))...)
}

func (r *cloudInitScriptResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state cloudInitScriptResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteCloudInitScript(ctx, state.UUID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting cloud-init script", err.Error())
	}
}

func (r *cloudInitScriptResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
}

// cloudInitScriptToModel maps the API answer to the Terraform model. The script is not in the
// answer, so it comes from prior, the plan or the state.
func cloudInitScriptToModel(s *client.CloudInitScript, prior cloudInitScriptResourceModel) cloudInitScriptResourceModel {
	return cloudInitScriptResourceModel{
		UUID:            types.StringValue(s.UUID),
		Name:            types.StringValue(s.Name),
		Script:          prior.Script,
		ScriptWO:        types.StringNull(),
		ScriptWOVersion: prior.ScriptWOVersion,
	}
}

var _ resource.ResourceWithMoveState = &cloudInitScriptResource{}

// MoveState takes the cloud-init script from the community providers (`moved {}` blocks, docs-src/internal/migration.md).
func (r *cloudInitScriptResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(
		common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_cloud_init_script", Copy: map[string]string{"uuid": "uuid"}},
	)
}
