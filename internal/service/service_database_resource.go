package service

import (
	"context"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &serviceDatabaseResource{}
	_ resource.ResourceWithConfigure   = &serviceDatabaseResource{}
	_ resource.ResourceWithImportState = &serviceDatabaseResource{}
)

// NewServiceDatabaseResource returns the coolify_service_database resource.
func NewServiceDatabaseResource() resource.Resource {
	return &serviceDatabaseResource{}
}

type serviceDatabaseResource struct {
	client *client.Client
}

type serviceDatabaseModel struct {
	ServiceUUID       types.String `tfsdk:"service_uuid"`
	Name              types.String `tfsdk:"name"`
	UUID              types.String `tfsdk:"uuid"`
	HumanName         types.String `tfsdk:"human_name"`
	Description       types.String `tfsdk:"description"`
	Image             types.String `tfsdk:"image"`
	ExcludeFromStatus types.Bool   `tfsdk:"exclude_from_status"`
	IsLogDrainEnabled types.Bool   `tfsdk:"is_log_drain_enabled"`
	IsPublic          types.Bool   `tfsdk:"is_public"`
	PublicPort        types.Int64  `tfsdk:"public_port"`
	PublicPortTimeout types.Int64  `tfsdk:"public_port_timeout"`
}

func (r *serviceDatabaseResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_database"
}

// computedInt64 is an Optional + Computed number with validators that keeps its state value when
// it is not configured.
func computedInt64(description string, validators ...validator.Int64) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: description, Optional: true, Computed: true, Validators: validators,
		PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
	}
}

func (r *serviceDatabaseResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := containerAttributes("database")
	attrs["image"] = imageAttribute()
	attrs["is_public"] = computedBool("Whether Coolify makes the database reachable from outside at `public_port` (it starts a proxy " +
		"container on the server). Changing it needs a token with the `deploy` permission (403 otherwise).")
	attrs["public_port"] = computedInt64("Port on the server for the public database, 1 to 65535. Needed when `is_public` is `true`; "+
		"Coolify refuses a port that another public database of the server uses (400).", int64validator.Between(1, 65535))
	attrs["public_port_timeout"] = computedInt64("Seconds that the public proxy keeps an idle connection open (at least 1).", int64validator.AtLeast(1))
	resp.Schema = schema.Schema{
		MarkdownDescription: "The settings of a database container of a `coolify_service` (Coolify takes a container for a database by its image, " +
			"e.g. `postgres` or `mysql`). " + containerDescription,
		Attributes: attrs,
	}
}

func (r *serviceDatabaseResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := configureContainer(req, resp); c != nil {
		r.client = c
	}
}

func serviceDatabaseToModel(d *client.ServiceDatabaseSettings, prior serviceDatabaseModel) serviceDatabaseModel {
	return serviceDatabaseModel{
		ServiceUUID:       prior.ServiceUUID,
		Name:              types.StringValue(d.Name),
		UUID:              types.StringValue(d.UUID),
		HumanName:         stringValue(d.HumanName),
		Description:       stringValue(d.Description),
		Image:             stringValue(d.Image),
		ExcludeFromStatus: types.BoolPointerValue(d.ExcludeFromStatus),
		IsLogDrainEnabled: types.BoolPointerValue(d.IsLogDrainEnabled),
		IsPublic:          types.BoolPointerValue(d.IsPublic),
		PublicPort:        types.Int64PointerValue(d.PublicPort),
		PublicPortTimeout: types.Int64PointerValue(d.PublicPortTimeout),
	}
}

// find returns the container of the state: by uuid, or by name (or uuid) after an import.
func (r *serviceDatabaseResource) find(ctx context.Context, m serviceDatabaseModel) (*client.ServiceDatabaseSettings, []string, error) {
	if !m.UUID.IsNull() && !m.UUID.IsUnknown() {
		d, err := r.client.GetServiceDatabase(ctx, m.ServiceUUID.ValueString(), m.UUID.ValueString())
		return d, nil, err
	}
	list, err := r.client.ListServiceDatabases(ctx, m.ServiceUUID.ValueString())
	if err != nil {
		return nil, nil, err
	}
	d, names := findContainer(list, func(d client.ServiceDatabaseSettings) string { return d.Name },
		func(d client.ServiceDatabaseSettings) string { return d.UUID }, m.Name.ValueString())
	return d, names, nil
}

// apply sends the settings of plan that differ from prior and returns the container.
func (r *serviceDatabaseResource) apply(ctx context.Context, plan, prior serviceDatabaseModel) (*client.ServiceDatabaseSettings, error) {
	req := client.UpdateServiceDatabaseRequest{
		HumanName:         sendString(plan.HumanName, prior.HumanName),
		Description:       sendString(plan.Description, prior.Description),
		Image:             sendString(plan.Image, prior.Image),
		ExcludeFromStatus: sendBool(plan.ExcludeFromStatus, prior.ExcludeFromStatus),
		IsLogDrainEnabled: sendBool(plan.IsLogDrainEnabled, prior.IsLogDrainEnabled),
		IsPublic:          sendBool(plan.IsPublic, prior.IsPublic),
		PublicPort:        sendInt64(plan.PublicPort, prior.PublicPort),
		PublicPortTimeout: sendInt64(plan.PublicPortTimeout, prior.PublicPortTimeout),
	}
	serviceUUID, uuid := plan.ServiceUUID.ValueString(), prior.UUID.ValueString()
	if req == (client.UpdateServiceDatabaseRequest{}) {
		return r.client.GetServiceDatabase(ctx, serviceUUID, uuid) // nothing to change (Coolify refuses an empty body)
	}
	return r.client.UpdateServiceDatabase(ctx, serviceUUID, uuid, req)
}

func (r *serviceDatabaseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan serviceDatabaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.UUID = types.StringNull()
	current, names, err := r.find(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service database", err.Error())
		return
	}
	if current == nil {
		resp.Diagnostics.AddError("Service database not found", notFoundError("database", plan.ServiceUUID.ValueString(), plan.Name.ValueString(), names))
		return
	}
	// Compare with Coolify's values: a configured value that Coolify has already is not sent.
	d, err := r.apply(ctx, plan, serviceDatabaseToModel(current, plan))
	if err != nil {
		resp.Diagnostics.AddError("Error updating service database", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, serviceDatabaseToModel(d, plan))...)
}

func (r *serviceDatabaseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state serviceDatabaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, _, err := r.find(ctx, state)
	if client.IsNotFound(err) || (err == nil && d == nil) {
		resp.State.RemoveResource(ctx) // The service or the container is gone.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading service database", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, serviceDatabaseToModel(d, state))...)
}

func (r *serviceDatabaseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state serviceDatabaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, err := r.apply(ctx, plan, state)
	if err != nil {
		resp.Diagnostics.AddError("Error updating service database", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, serviceDatabaseToModel(d, plan))...)
}

// Delete only forgets the settings: the container belongs to the Compose file of the service.
func (r *serviceDatabaseResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
}

func (r *serviceDatabaseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importContainer(ctx, req, resp)
}
