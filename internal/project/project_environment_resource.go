package project

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &projectEnvironmentResource{}
	_ resource.ResourceWithConfigure   = &projectEnvironmentResource{}
	_ resource.ResourceWithImportState = &projectEnvironmentResource{}
)

// NewProjectEnvironmentResource returns the coolify_project_environment resource.
func NewProjectEnvironmentResource() resource.Resource {
	return &projectEnvironmentResource{}
}

type projectEnvironmentResource struct {
	client *client.Client
}

type projectEnvironmentResourceModel struct {
	UUID        types.String `tfsdk:"uuid"`
	ProjectUUID types.String `tfsdk:"project_uuid"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
}

// Coolify stores environment names in lower case with "-" for "/" (Environment::customizeName),
// so the configuration must use that form already. mb_strtolower also changes the Roman numerals
// U+2160-U+216F, which are numbers (Nl) that NAME_PATTERN allows, not upper-case letters.
var environmentNamePattern = regexp.MustCompile(`^[^\p{Lu}\p{Lt}\x{2160}-\x{216F}/]*$`)

func (r *projectEnvironmentResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project_environment"
}

func (r *projectEnvironmentResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An environment in a Coolify project, e.g. `staging`. Applications, databases and services are created in an environment. " +
			"Coolify creates a `production` environment in every new project: import it to manage it. " +
			"An environment can only be deleted when it has no resources (applications, databases, services) left; " +
			"deleting it also deletes its shared environment variables.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the environment, set by Coolify.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the project. Changing it creates a new environment in the other project.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the environment, unique in the project. Coolify requires 3 to 255 characters: letters, numbers, spaces and `- _ . @ & ( ) # , : +`. " +
					"It must be lower case and must not contain `/`, because Coolify stores names in lower case with `-` for `/`.",
				Required: true,
				Validators: common.NameRules(
					stringvalidator.RegexMatches(environmentNamePattern, "must be lower case and must not contain /, because Coolify changes it"),
				),
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description of the environment, up to 255 characters: letters, numbers, spaces and `- _ . , ! ? ( ) ' \" + = * / @ &`. " +
					"Omit it for no description (`\"\"` is not allowed).",
				Optional:   true,
				Validators: common.DescriptionRules(),
			},
		},
	}
}

func (r *projectEnvironmentResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *projectEnvironmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectEnvironmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectUUID := plan.ProjectUUID.ValueString()
	uuid, err := r.client.CreateEnvironment(ctx, projectUUID, client.CreateEnvironmentRequest{Name: plan.Name.ValueString()})
	if err != nil {
		detail := err.Error()
		if client.IsConflict(err) {
			// GET /projects/{uuid}/{env} takes the name too.
			if existing, err := r.client.GetEnvironment(ctx, projectUUID, plan.Name.ValueString()); err == nil {
				detail += common.AlreadyExists("The environment "+existing.Name, projectUUID+"/"+existing.UUID)
			}
		}
		resp.Diagnostics.AddError("Error creating environment", detail)
		return
	}
	if uuid == "" {
		resp.Diagnostics.AddError("Error creating environment", "Coolify answered without the uuid of the new environment.")
		return
	}

	// The environment exists now. Save it before the next calls: if one fails, Terraform keeps
	// the environment (tainted, replaced on the next apply) instead of losing track of it.
	// Create takes only the name, so the description is not set yet.
	description := plan.Description
	plan.UUID = types.StringValue(uuid)
	plan.Description = types.StringNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !description.IsNull() {
		err := r.client.UpdateEnvironment(ctx, projectUUID, uuid, client.UpdateEnvironmentRequest{
			Name:        plan.Name.ValueString(),
			Description: description.ValueStringPointer(),
		})
		if err != nil {
			resp.Diagnostics.AddError("Error setting the description of the new environment", err.Error())
			return
		}
	}

	environment, err := r.client.GetEnvironment(ctx, projectUUID, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading environment after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, environmentToModel(environment, projectUUID))...)
}

func (r *projectEnvironmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state projectEnvironmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	environment, err := r.client.GetEnvironment(ctx, state.ProjectUUID.ValueString(), state.UUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // The environment or its project was deleted outside Terraform.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading environment", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, environmentToModel(environment, state.ProjectUUID.ValueString()))...)
}

func (r *projectEnvironmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state projectEnvironmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectUUID, uuid := state.ProjectUUID.ValueString(), state.UUID.ValueString()
	err := r.client.UpdateEnvironment(ctx, projectUUID, uuid, client.UpdateEnvironmentRequest{
		Name:        plan.Name.ValueString(),
		Description: plan.Description.ValueStringPointer(), // null clears the description
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating environment", err.Error())
		return
	}

	environment, err := r.client.GetEnvironment(ctx, projectUUID, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading environment after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, environmentToModel(environment, projectUUID))...)
}

func (r *projectEnvironmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectEnvironmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteEnvironment(ctx, state.ProjectUUID.ValueString(), state.UUID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting environment", err.Error())
	}
}

// ImportState takes "<project_uuid>/<environment_uuid>": the API needs both.
func (r *projectEnvironmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectUUID, uuid, ok := strings.Cut(req.ID, "/")
	if !ok || projectUUID == "" || uuid == "" || strings.Contains(uuid, "/") {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected <project_uuid>/<environment_uuid>, got %q. Both uuids are in the URL of the environment in the Coolify UI.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_uuid"), projectUUID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("uuid"), uuid)...)
}

// environmentToModel maps the API answer to the Terraform model. The answer has the project
// only as a numeric id, so the project uuid comes from the plan or the state. An empty
// description is null, as for projects.
func environmentToModel(e *client.Environment, projectUUID string) projectEnvironmentResourceModel {
	description := types.StringNull()
	if e.Description != nil && *e.Description != "" {
		description = types.StringValue(*e.Description)
	}
	return projectEnvironmentResourceModel{
		UUID:        types.StringValue(e.UUID),
		ProjectUUID: types.StringValue(projectUUID),
		Name:        types.StringValue(e.Name),
		Description: description,
	}
}

var _ resource.ResourceWithMoveState = &projectEnvironmentResource{}

// MoveState takes the environment from the community providers (`moved {}` blocks, docs-src/internal/migration.md).
func (r *projectEnvironmentResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(
		common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_environment", Copy: map[string]string{"uuid": "uuid", "project_uuid": "project_uuid"}},
	)
}
