package server

import (
	"context"
	"fmt"
	"regexp"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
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
	_ resource.Resource                = &serverDestinationResource{}
	_ resource.ResourceWithConfigure   = &serverDestinationResource{}
	_ resource.ResourceWithImportState = &serverDestinationResource{}
)

// NewServerDestinationResource returns the coolify_server_destination resource.
func NewServerDestinationResource() resource.Resource {
	return &serverDestinationResource{}
}

type serverDestinationResource struct {
	client *client.Client
}

type serverDestinationResourceModel struct {
	UUID       types.String `tfsdk:"uuid"`
	ServerUUID types.String `tfsdk:"server_uuid"`
	Network    types.String `tfsdk:"network"`
	Name       types.String `tfsdk:"name"`
	Type       types.String `tfsdk:"type"`
}

// The network rule of DestinationsController::create.
var destinationNetworkPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

func (r *serverDestinationResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_destination"
}

func (r *serverDestinationResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A destination: a Docker network on a server that applications, databases and services are deployed to. " +
			"Every validated server has a destination with the network `coolify` already. " +
			"Coolify creates the Docker network at the first deployment, but checks over SSH that it does not exist yet, " +
			"so the server must be validated and reachable when the destination is created. " +
			"Deleting the destination removes the network from the server; Coolify refuses it while resources use the destination.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the destination, set by Coolify.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"server_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the server. Changing it creates a new destination on the other server.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"network": schema.StringAttribute{
				MarkdownDescription: "Name of a new Docker network: letters, numbers and `. _ -`, starting with a letter or number, up to 255 characters. " +
					"Docker's own networks (`bridge`, `host`, `none`) and networks that already exist on the server are refused. " +
					"Changing it creates a new destination.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(255),
					stringvalidator.RegexMatches(destinationNetworkPattern, "must start with a letter or number and contain only letters, numbers and . _ -"),
					stringvalidator.NoneOfCaseInsensitive("bridge", "host", "none"),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the destination, up to 255 characters. Default: `<server name>-<network>`.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					common.Characters(1, 255),
					common.Trimmed(),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "`standalone` (a Docker server) or `swarm` (a Docker Swarm server), from the server.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *serverDestinationResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *serverDestinationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan serverDestinationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create answers with the new destination, so there is no read-back.
	destination, err := r.client.CreateDestination(ctx, plan.ServerUUID.ValueString(), client.CreateDestinationRequest{
		Name:    common.KnownStringPointer(plan.Name),
		Network: plan.Network.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating destination", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, destinationToModel(destination))...)
}

func (r *serverDestinationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state serverDestinationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	destination, err := r.client.GetDestination(ctx, state.UUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading destination", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, destinationToModel(destination))...)
}

func (r *serverDestinationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state serverDestinationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Only the name can change; the other attributes replace the destination.
	destination, err := r.client.UpdateDestination(ctx, state.UUID.ValueString(), client.UpdateDestinationRequest{
		Name: plan.Name.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating destination", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, destinationToModel(destination))...)
}

func (r *serverDestinationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state serverDestinationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteDestination(ctx, state.UUID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting destination", err.Error())
	}
}

func (r *serverDestinationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
}

var _ resource.ResourceWithMoveState = &serverDestinationResource{}

// MoveState takes the destination from coolify-terraform's coolify_destination (`moved {}` blocks,
// docs-src/internal/migration.md).
func (r *serverDestinationResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_destination",
		Copy: map[string]string{"uuid": "uuid", "server_uuid": "server_uuid"}})
}

func destinationToModel(d *client.Destination) serverDestinationResourceModel {
	return serverDestinationResourceModel{
		UUID:       types.StringValue(d.UUID),
		ServerUUID: types.StringValue(d.ServerUUID),
		Network:    types.StringValue(d.Network),
		Name:       types.StringValue(d.Name),
		Type:       types.StringValue(d.Type),
	}
}
