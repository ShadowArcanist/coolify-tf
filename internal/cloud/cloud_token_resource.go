package cloud

import (
	"context"
	"fmt"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                     = &cloudTokenResource{}
	_ resource.ResourceWithConfigure        = &cloudTokenResource{}
	_ resource.ResourceWithImportState      = &cloudTokenResource{}
	_ resource.ResourceWithConfigValidators = &cloudTokenResource{}
)

// NewCloudTokenResource returns the coolify_cloud_token resource.
func NewCloudTokenResource() resource.Resource {
	return &cloudTokenResource{}
}

type cloudTokenResource struct {
	client *client.Client
}

type cloudTokenResourceModel struct {
	UUID          types.String `tfsdk:"uuid"`
	Name          types.String `tfsdk:"name"`
	CloudProvider types.String `tfsdk:"cloud_provider"`
	Token         types.String `tfsdk:"token"`
	// TokenWO is write-only: always null in the plan and the state, set only in the config.
	TokenWO        types.String `tfsdk:"token_wo"`
	TokenWOVersion types.Int64  `tfsdk:"token_wo_version"`
}

// replaceDescription is in the description of the replace modifiers of the token, so
// acctest.CheckRequiresReplace finds them.
const replaceDescription = "A new token makes Terraform destroy and recreate the cloud token (Coolify cannot change it). " +
	"After an import the state has no token: the configured one is taken without a change."

// tokenChanged replaces the cloud token when its token changes. After an import the state has
// no token (Coolify does not return it): then the configured token is not a change.
func tokenChanged() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(
		func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = !req.StateValue.IsNull()
		}, replaceDescription, replaceDescription)
}

// tokenVersionChanged is tokenChanged for token_wo_version.
func tokenVersionChanged() planmodifier.Int64 {
	return int64planmodifier.RequiresReplaceIf(
		func(ctx context.Context, req planmodifier.Int64Request, resp *int64planmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = !req.StateValue.IsNull()
		}, replaceDescription, replaceDescription)
}

func (r *cloudTokenResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloud_token"
}

func (r *cloudTokenResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An API token of a cloud (Hetzner, DigitalOcean, Vultr or Hostinger) stored in Coolify, so Coolify can " +
			"create servers there. Coolify checks the token with the cloud's API before it stores it, and refuses a token " +
			"that the cloud does not accept. Only the name can change: a new token or cloud replaces the cloud token, and " +
			"Coolify refuses to delete a cloud token while a server uses it.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the cloud token, set by Coolify.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the cloud token, up to 255 characters.",
				Required:            true,
				Validators:          []validator.String{common.Characters(1, 255), common.Trimmed()},
			},
			"cloud_provider": schema.StringAttribute{
				MarkdownDescription: "The cloud of the token: `" + strings.Join(client.CloudProviders, "`, `") + "`. " +
					"Changing it replaces the cloud token.",
				Required:   true,
				Validators: []validator.String{stringvalidator.OneOf(client.CloudProviders...)},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"token": schema.StringAttribute{
				MarkdownDescription: "The API token of the cloud. Terraform stores it in the state; use `token_wo` to keep it out. " +
					"Set exactly one of the two. Coolify cannot change a stored token, so a new token replaces the cloud token. " +
					"The provider never reads the token back from Coolify (Coolify returns it only to tokens with `read:sensitive`); " +
					"after an import the configured token is taken as it is.",
				Optional:   true,
				Sensitive:  true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{
					tokenChanged(),
				},
			},
			"token_wo": schema.StringAttribute{
				MarkdownDescription: "The API token like `token`, but write-only: Terraform never stores it in the plan or the state, " +
					"so it can come from an ephemeral value. Needs `token_wo_version`. Terraform cannot see a change of this value: " +
					"to send a new token, change `token_wo_version`.",
				Optional:  true,
				Sensitive: true,
				WriteOnly: true,
				Validators: []validator.String{
					stringvalidator.AlsoRequires(path.MatchRoot("token_wo_version")),
				},
			},
			"token_wo_version": schema.Int64Attribute{
				MarkdownDescription: "Any number that you change together with `token_wo`: a new version replaces the cloud token " +
					"with one that has the new token. After an import the configured version is taken as it is.",
				Optional: true,
				Validators: []validator.Int64{
					int64validator.AlsoRequires(path.MatchRoot("token_wo")),
				},
				PlanModifiers: []planmodifier.Int64{
					tokenVersionChanged(),
				},
			},
		},
	}
}

func (r *cloudTokenResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("token"), path.MatchRoot("token_wo")),
	}
}

func (r *cloudTokenResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *cloudTokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan cloudTokenResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	token, diags := common.SecretToSend(ctx, req.Config, "token", plan.Token, types.StringNull(), plan.TokenWOVersion, types.Int64Null(), true)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if token == nil {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing token", "Set token or token_wo.")
		return
	}
	uuid, err := r.client.CreateCloudToken(ctx, client.CreateCloudTokenRequest{
		Provider: plan.CloudProvider.ValueString(),
		Token:    *token,
		Name:     plan.Name.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating cloud token", err.Error())
		return
	}
	if uuid == "" {
		resp.Diagnostics.AddError("Error creating cloud token", "Coolify answered without the uuid of the new cloud token.")
		return
	}

	// The token exists now. Save it before the read-back: if that fails, Terraform keeps it
	// (tainted, replaced on the next apply) instead of losing track of it.
	plan.UUID = types.StringValue(uuid)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	got, err := r.client.GetCloudToken(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading cloud token after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, cloudTokenToModel(got, plan))...)
}

func (r *cloudTokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state cloudTokenResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	got, err := r.client.GetCloudToken(ctx, state.UUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading cloud token", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, cloudTokenToModel(got, state))...)
}

// Update renames the cloud token. Every other change replaces it, except a token that an import
// left out of the state: that one is only taken into the state.
func (r *cloudTokenResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state cloudTokenResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	uuid := state.UUID.ValueString()
	if err := r.client.UpdateCloudToken(ctx, uuid, client.UpdateCloudTokenRequest{Name: plan.Name.ValueString()}); err != nil {
		resp.Diagnostics.AddError("Error updating cloud token", err.Error())
		return
	}
	got, err := r.client.GetCloudToken(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading cloud token after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, cloudTokenToModel(got, plan))...)
}

func (r *cloudTokenResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state cloudTokenResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Coolify deletes the machines of servers that this run deleted in a background job that
	// needs this token (client.CloudDeleteWait): wait for it, or the machines stay at the cloud.
	if err := r.client.WaitForCloudServerDeletes(ctx, state.UUID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting cloud token", "Waiting for Coolify to delete the machines of the deleted servers: "+err.Error())
		return
	}
	err := r.client.DeleteCloudToken(ctx, state.UUID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting cloud token", err.Error())
	}
}

func (r *cloudTokenResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
}

// cloudTokenToModel maps the API answer to the Terraform model. The token is not in the answer,
// so it comes from prior, the plan or the state.
func cloudTokenToModel(k *client.CloudToken, prior cloudTokenResourceModel) cloudTokenResourceModel {
	return cloudTokenResourceModel{
		UUID:           types.StringValue(k.UUID),
		Name:           types.StringValue(k.Name),
		CloudProvider:  types.StringValue(k.Provider),
		Token:          prior.Token,
		TokenWO:        types.StringNull(),
		TokenWOVersion: prior.TokenWOVersion,
	}
}

var _ resource.ResourceWithMoveState = &cloudTokenResource{}

// MoveState takes the cloud token from the community providers (`moved {}` blocks, docs-src/internal/migration.md).
func (r *cloudTokenResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(
		common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_cloud_token", Copy: map[string]string{"uuid": "uuid"}},
	)
}
