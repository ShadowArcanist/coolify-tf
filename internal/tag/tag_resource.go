package tag

import (
	"context"
	"fmt"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &tagResource{}
	_ resource.ResourceWithConfigure   = &tagResource{}
	_ resource.ResourceWithImportState = &tagResource{}
)

// NewTagResource returns the coolify_tag resource.
func NewTagResource() resource.Resource {
	return &tagResource{}
}

type tagResource struct {
	client *client.Client
}

type tagResourceModel struct {
	UUID types.String `tfsdk:"uuid"`
	Name types.String `tfsdk:"name"`
}

func (r *tagResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tag"
}

func (r *tagResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A tag of the team. Applications, databases and services get tags with their `tags` attribute, " +
			"which also creates missing tags: use this resource to own a tag (and rename it) in Terraform. " +
			"Deleting a tag removes it from all resources.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the tag, set by Coolify.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the tag, unique in the team: 2 to 255 characters, lower case, without `<`. " +
					"A rename changes the tag on every resource that has it.",
				Required:   true,
				Validators: common.TagName(),
			},
		},
	}
}

func (r *tagResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. Please report this issue.", req.ProviderData))
		return
	}
	r.client = c
}

func (r *tagResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan tagResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Create answers with the tag, so no read-back is needed.
	tag, err := r.client.CreateTag(ctx, client.TagRequest{Name: plan.Name.ValueString()})
	if err != nil {
		resp.Diagnostics.AddError("Error creating tag", err.Error()+r.importHint(ctx, plan.Name.ValueString(), err))
		return
	}
	if tag.UUID == "" {
		resp.Diagnostics.AddError("Error creating tag", "Coolify answered without the uuid of the new tag.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, tagToModel(tag))...)
}

func (r *tagResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state tagResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// There is no GET of one tag: find it in the list.
	tags, err := r.client.ListTags(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading tag", err.Error())
		return
	}
	for i := range tags {
		if tags[i].UUID == state.UUID.ValueString() {
			resp.Diagnostics.Append(resp.State.Set(ctx, tagToModel(&tags[i]))...)
			return
		}
	}
	resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
}

func (r *tagResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state tagResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tag, err := r.client.UpdateTag(ctx, state.UUID.ValueString(), client.TagRequest{Name: plan.Name.ValueString()})
	if err != nil {
		resp.Diagnostics.AddError("Error updating tag", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, tagToModel(tag))...)
}

func (r *tagResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state tagResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteTag(ctx, state.UUID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting tag", err.Error())
	}
}

func (r *tagResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
}

// importHint tells how to import the tag that Coolify already has with the name (409).
func (r *tagResource) importHint(ctx context.Context, name string, err error) string {
	if !client.IsConflict(err) {
		return ""
	}
	tags, err := r.client.ListTags(ctx)
	if err != nil {
		return ""
	}
	for _, tag := range tags {
		if tag.Name == name {
			return common.AlreadyExists("The tag "+name, tag.UUID)
		}
	}
	return ""
}

func tagToModel(t *client.Tag) tagResourceModel {
	return tagResourceModel{UUID: types.StringValue(t.UUID), Name: types.StringValue(t.Name)}
}

var _ resource.ResourceWithMoveState = &tagResource{}

// MoveState takes the tag from the community providers (`moved {}` blocks, docs-src/internal/migration.md).
func (r *tagResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(
		common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_tag", Copy: map[string]string{"uuid": "uuid"}},
	)
}
