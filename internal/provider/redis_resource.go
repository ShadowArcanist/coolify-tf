package provider

import (
	"context"
	"fmt"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                   = &redisResource{}
	_ resource.ResourceWithConfigure      = &redisResource{}
	_ resource.ResourceWithImportState    = &redisResource{}
	_ resource.ResourceWithValidateConfig = &redisResource{}
)

// NewRedisResource returns the coolify_redis resource.
func NewRedisResource() resource.Resource {
	return &redisResource{}
}

type redisResource struct {
	client *client.Client
}

type redisModel struct {
	databaseModel
	RedisConf              types.String `tfsdk:"redis_conf"`
	RedisPassword          types.String `tfsdk:"redis_password"`
	RedisPasswordWO        types.String `tfsdk:"redis_password_wo"`
	RedisPasswordWOVersion types.Int64  `tfsdk:"redis_password_wo_version"`
}

func (r *redisResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_redis"
}

func (r *redisResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := databaseAttributes("Redis database")
	attrs["redis_conf"] = schema.StringAttribute{
		MarkdownDescription: "Content of `redis.conf` that Coolify mounts. Coolify returns it only to tokens with `read:sensitive`, " +
			"so a change made outside Terraform does not show in the plan.",
		Optional: true,
	}
	for name, attribute := range secretAttributes("redis_password", "Password of the `default` user, 1 to 128 characters. Coolify keeps it in the env var `REDIS_PASSWORD`.") {
		attrs[name] = attribute
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A Redis database in Coolify. Creating or changing it does not start or restart it: do that in the Coolify UI or with the API. " +
			"Deleting it removes its container, volumes and configuration from the server in the background.",
		Attributes: attrs,
	}
}

func (r *redisResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config redisModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if !resp.Diagnostics.HasError() {
		validatePublic(config.IsPublic, config.PublicPort, &resp.Diagnostics)
	}
}

func (r *redisResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// redisFields returns the Redis fields of the plan; state is nil on create.
func redisFields(ctx context.Context, config tfsdk.Config, plan redisModel, state *redisModel) (client.RedisFields, error) {
	prior := redisModel{}
	if state != nil {
		prior = *state
	}
	password, diags := secretToSend(ctx, config, "redis_password", plan.RedisPassword, prior.RedisPassword,
		plan.RedisPasswordWOVersion, prior.RedisPasswordWOVersion, state == nil)
	if diags.HasError() {
		return client.RedisFields{}, fmt.Errorf("reading redis_password_wo: %v", diags)
	}
	return client.RedisFields{
		RedisPassword: password,
		RedisConf:     configToSend(plan.RedisConf, prior.RedisConf, state == nil),
	}, nil
}

func (r *redisResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan redisModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	fields := databaseFields(ctx, plan.databaseModel, nil, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	typed, err := redisFields(ctx, req.Config, plan, nil)
	if err != nil {
		resp.Diagnostics.AddError("Error creating Redis database", err.Error())
		return
	}
	uuid, err := r.client.CreateRedis(ctx, client.CreateRedisRequest{
		Placement:      placementFrom(plan.ProjectUUID, plan.EnvironmentUUID, plan.ServerUUID, plan.DestinationUUID),
		DatabaseFields: fields,
		RedisFields:    typed,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating Redis database", err.Error())
		return
	}
	if uuid == "" {
		resp.Diagnostics.AddError("Error creating Redis database", "Coolify answered without the uuid of the new database.")
		return
	}

	// The database exists now. Save it before the read-back: if that fails, Terraform keeps it
	// (tainted, replaced on the next apply) instead of losing track of it.
	saved := plan
	saved.UUID = types.StringValue(uuid)
	nullUnknownDatabase(&saved.databaseModel)
	resp.Diagnostics.Append(resp.State.Set(ctx, saved)...)
	if resp.Diagnostics.HasError() {
		return
	}

	db, err := r.client.GetDatabase(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Redis database after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, redisState(ctx, db, plan, &resp.Diagnostics))...)
}

func (r *redisResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state redisModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	db, err := r.client.GetDatabase(ctx, state.UUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading Redis database", err.Error())
		return
	}
	model := redisState(ctx, db, state, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
	}
}

func (r *redisResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state redisModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	fields := databaseFields(ctx, plan.databaseModel, &state.databaseModel, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	typed, err := redisFields(ctx, req.Config, plan, &state)
	if err == nil {
		err = r.client.UpdateDatabase(ctx, state.UUID.ValueString(), client.UpdateRedisRequest{DatabaseFields: fields, RedisFields: typed})
	}
	if err != nil {
		resp.Diagnostics.AddError("Error updating Redis database", err.Error())
		return
	}
	db, err := r.client.GetDatabase(ctx, state.UUID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading Redis database after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, redisState(ctx, db, plan, &resp.Diagnostics))...)
}

func (r *redisResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state redisModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteDatabase(ctx, state.UUID.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting Redis database", err.Error())
	}
}

// ImportState takes "<project_uuid>/<environment_uuid>/<server_uuid>/<database_uuid>".
func (r *redisResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importPlacement(ctx, req, resp, "database")
}

// redisState maps the GET answer to the state. The password and redis_conf are not in the
// answer, so they come from prior.
func redisState(ctx context.Context, db *client.Database, prior redisModel, diags *diag.Diagnostics) redisModel {
	return redisModel{
		databaseModel:          databaseState(ctx, db, prior.databaseModel, diags),
		RedisConf:              prior.RedisConf,
		RedisPassword:          prior.RedisPassword,
		RedisPasswordWO:        types.StringNull(),
		RedisPasswordWOVersion: prior.RedisPasswordWOVersion,
	}
}
