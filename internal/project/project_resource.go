package project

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
	_ resource.Resource                = &projectResource{}
	_ resource.ResourceWithConfigure   = &projectResource{}
	_ resource.ResourceWithImportState = &projectResource{}
	_ resource.ResourceWithMoveState   = &projectResource{}
)

// NewProjectResource returns the coolify_project resource.
func NewProjectResource() resource.Resource {
	return &projectResource{}
}

type projectResource struct {
	client *client.Client
}

type projectResourceModel struct {
	UUID        types.String `tfsdk:"uuid"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
}

func (r *projectResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (r *projectResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A Coolify project. Projects group environments and the resources in them. " +
			"Coolify creates a `production` environment in every new project. " +
			"A project can only be deleted when it has no resources (applications, databases, services) left.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the project, set by Coolify.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the project. Coolify requires 3 to 255 characters: letters, numbers, spaces and `- _ . / @ & ( ) # , : +`.",
				Required:            true,
				Validators:          common.NameRules(),
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description of the project, up to 255 characters: letters, numbers, spaces and `- _ . , ! ? ( ) ' \" + = * / @ &`. " +
					"Omit it for no description (Coolify stores an empty description and a missing one the same way, so `\"\"` is not allowed).",
				Optional:   true,
				Validators: common.DescriptionRules(),
			},
		},
	}
}

func (r *projectResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *projectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	uuid, err := r.client.CreateProject(ctx, client.CreateProjectRequest{
		Name:        plan.Name.ValueString(),
		Description: plan.Description.ValueStringPointer(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating project", err.Error())
		return
	}
	if uuid == "" {
		resp.Diagnostics.AddError("Error creating project", "Coolify answered without the uuid of the new project.")
		return
	}

	// The project exists now. Save it before the read-back: if that fails, Terraform
	// keeps the project (tainted, replaced on the next apply) instead of losing track of it.
	plan.UUID = types.StringValue(uuid)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create only returns the uuid; read the project back for the state.
	project, err := r.client.GetProject(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading project after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, projectToModel(project))...)
}

func (r *projectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state projectResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project, err := r.client.GetProject(ctx, state.UUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading project", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, projectToModel(project))...)
}

func (r *projectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state projectResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	uuid := state.UUID.ValueString()
	err := r.client.UpdateProject(ctx, uuid, client.UpdateProjectRequest{
		Name:        plan.Name.ValueString(),
		Description: plan.Description.ValueStringPointer(), // null clears the description
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating project", err.Error())
		return
	}

	project, err := r.client.GetProject(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading project after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, projectToModel(project))...)
}

func (r *projectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteProject(ctx, state.UUID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting project", err.Error())
	}
}

func (r *projectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
}

// projectToModel maps the API answer to the Terraform model. Coolify turns ""
// into null on input and returns a missing description as null (v4.7) or ""
// (v4.4), so an empty description is null in Terraform.
func projectToModel(p *client.Project) projectResourceModel {
	description := types.StringNull()
	if p.Description != nil && *p.Description != "" {
		description = types.StringValue(*p.Description)
	}
	return projectResourceModel{
		UUID:        types.StringValue(p.UUID),
		Name:        types.StringValue(p.Name),
		Description: description,
	}
}

// MoveState takes the project from the community providers (`moved {}` blocks).
func (r *projectResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(
		common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_project", Copy: map[string]string{"uuid": "uuid"}},
		common.MoveSource{Provider: common.SierraJCProvider, Type: "coolify_project", Copy: map[string]string{"uuid": "uuid"}},
	)
}
