package application

import (
	"context"
	"fmt"
	"strings"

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
	_ resource.Resource                = &applicationDestinationResource{}
	_ resource.ResourceWithConfigure   = &applicationDestinationResource{}
	_ resource.ResourceWithImportState = &applicationDestinationResource{}
)

// NewApplicationDestinationResource returns the coolify_application_destination resource.
func NewApplicationDestinationResource() resource.Resource {
	return &applicationDestinationResource{}
}

type applicationDestinationResource struct {
	client *client.Client
}

type applicationDestinationModel struct {
	ApplicationUUID types.String `tfsdk:"application_uuid"`
	DestinationUUID types.String `tfsdk:"destination_uuid"`
}

func (r *applicationDestinationResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_application_destination"
}

func (r *applicationDestinationResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An additional destination of an application: Coolify then deploys the application to the server of this " +
			"destination too (multi-server). The destination must be on another server than the primary destination (`destination_uuid` " +
			"of the `coolify_application`) and than the other additional destinations, on a server that can host resources and uses the " +
			"same proxy (Traefik or Caddy) as the primary server. Docker Compose applications and applications with a persistent volume " +
			"cannot use more servers. Attaching changes nothing on the server until the next deployment; detaching does not stop the " +
			"containers that already run there.",
		Attributes: map[string]schema.Attribute{
			"application_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the application. Changing it attaches the destination to the other application.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"destination_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the destination (`coolify_server_destination`) on the other server. Changing it attaches the other destination.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *applicationDestinationResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create attaches the destination. Coolify answers only {message, uuid}, and the plan holds every
// attribute, so there is no read-back.
func (r *applicationDestinationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan applicationDestinationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.AddApplicationDestination(ctx, plan.ApplicationUUID.ValueString(),
		client.AddApplicationDestinationRequest{DestinationUUID: plan.DestinationUUID.ValueString()})
	if err != nil {
		resp.Diagnostics.AddError("Error attaching destination to application", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *applicationDestinationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state applicationDestinationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	destinations, err := r.client.ListApplicationDestinations(ctx, state.ApplicationUUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // The application is gone, and its destinations with it.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading application destinations", err.Error())
		return
	}
	for _, d := range destinations {
		if d.UUID == state.DestinationUUID.ValueString() && !d.IsPrimary {
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx) // Detached outside Terraform; the plan attaches it again.
}

// Update is never called: every attribute requires a replace.
func (r *applicationDestinationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan applicationDestinationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *applicationDestinationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state applicationDestinationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.RemoveApplicationDestination(ctx, state.ApplicationUUID.ValueString(), state.DestinationUUID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error detaching destination from application", err.Error())
	}
}

// ImportState takes <application_uuid>/<destination_uuid>.
func (r *applicationDestinationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	applicationUUID, destinationUUID, ok := strings.Cut(req.ID, "/")
	if !ok || applicationUUID == "" || destinationUUID == "" || strings.Contains(destinationUUID, "/") {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected <application_uuid>/<destination_uuid>, got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("application_uuid"), applicationUUID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("destination_uuid"), destinationUUID)...)
}

var _ resource.ResourceWithMoveState = &applicationDestinationResource{}

// MoveState takes the additional destination from the community providers (`moved {}` blocks).
func (r *applicationDestinationResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(common.MoveSource{
		Provider: common.CoolifyTerraformProvider, Type: "coolify_application_destination",
		Copy: map[string]string{"application_uuid": "application_uuid", "destination_uuid": "destination_uuid"},
	})
}
