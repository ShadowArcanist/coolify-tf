package provider

import (
	"context"
	"fmt"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                   = &postgresqlResource{}
	_ resource.ResourceWithConfigure      = &postgresqlResource{}
	_ resource.ResourceWithImportState    = &postgresqlResource{}
	_ resource.ResourceWithValidateConfig = &postgresqlResource{}
)

// NewPostgresqlResource returns the coolify_postgresql resource.
func NewPostgresqlResource() resource.Resource {
	return &postgresqlResource{}
}

type postgresqlResource struct {
	client *client.Client
}

type postgresqlModel struct {
	databaseModel
	PostgresUser              types.String `tfsdk:"postgres_user"`
	PostgresDB                types.String `tfsdk:"postgres_db"`
	PostgresInitdbArgs        types.String `tfsdk:"postgres_initdb_args"`
	PostgresHostAuthMethod    types.String `tfsdk:"postgres_host_auth_method"`
	PostgresConf              types.String `tfsdk:"postgres_conf"`
	PostgresPassword          types.String `tfsdk:"postgres_password"`
	PostgresPasswordWO        types.String `tfsdk:"postgres_password_wo"`
	PostgresPasswordWOVersion types.Int64  `tfsdk:"postgres_password_wo_version"`
}

func (r *postgresqlResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_postgresql"
}

func (r *postgresqlResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := databaseAttributes("PostgreSQL database")
	attrs["postgres_user"] = computedString("Superuser name. Default: `postgres`. Changing it later does not change the user of an existing database.",
		trimmed(), stringvalidator.LengthBetween(1, 63))
	attrs["postgres_db"] = computedString("Name of the database that PostgreSQL creates at the first start. Default: `postgres`.",
		trimmed(), stringvalidator.LengthBetween(1, 63))
	attrs["postgres_initdb_args"] = computedString("Extra arguments for `initdb` at the first start, e.g. `--data-checksums`.")
	attrs["postgres_host_auth_method"] = computedString("`POSTGRES_HOST_AUTH_METHOD`, e.g. `scram-sha-256`.")
	attrs["postgres_conf"] = schema.StringAttribute{
		MarkdownDescription: "Content of `postgresql.conf` that Coolify mounts. Coolify returns it only to tokens with `read:sensitive`, " +
			"so a change made outside Terraform does not show in the plan.",
		Optional: true,
	}
	for name, attribute := range secretAttributes("postgres_password", "Password of the superuser, 1 to 128 characters.") {
		attrs[name] = attribute
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A PostgreSQL database in Coolify. Creating or changing it does not start or restart it: do that in the Coolify UI or with the API. " +
			"Deleting it removes its container, volumes and configuration from the server in the background.",
		Attributes: attrs,
	}
}

func (r *postgresqlResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config postgresqlModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if !resp.Diagnostics.HasError() {
		validatePublic(config.IsPublic, config.PublicPort, &resp.Diagnostics)
	}
}

func (r *postgresqlResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// postgresqlFields returns the PostgreSQL fields of the plan; state is nil on create.
func postgresqlFields(ctx context.Context, config tfsdk.Config, plan postgresqlModel, state *postgresqlModel) (client.PostgresqlFields, error) {
	prior := postgresqlModel{}
	if state != nil {
		prior = *state
	}
	password, diags := secretToSend(ctx, config, "postgres_password", plan.PostgresPassword, prior.PostgresPassword,
		plan.PostgresPasswordWOVersion, prior.PostgresPasswordWOVersion, state == nil)
	if diags.HasError() {
		return client.PostgresqlFields{}, fmt.Errorf("reading postgres_password_wo: %v", diags)
	}
	return client.PostgresqlFields{
		PostgresUser:           knownStringPointer(plan.PostgresUser),
		PostgresPassword:       password,
		PostgresDB:             knownStringPointer(plan.PostgresDB),
		PostgresInitdbArgs:     knownStringPointer(plan.PostgresInitdbArgs),
		PostgresHostAuthMethod: knownStringPointer(plan.PostgresHostAuthMethod),
		PostgresConf:           configToSend(plan.PostgresConf, prior.PostgresConf, state == nil),
	}, nil
}

func (r *postgresqlResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan postgresqlModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	fields := databaseFields(ctx, plan.databaseModel, nil, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	pg, err := postgresqlFields(ctx, req.Config, plan, nil)
	if err != nil {
		resp.Diagnostics.AddError("Error creating PostgreSQL database", err.Error())
		return
	}
	uuid, err := r.client.CreatePostgresql(ctx, client.CreatePostgresqlRequest{
		Placement:        placementFrom(plan.ProjectUUID, plan.EnvironmentUUID, plan.ServerUUID, plan.DestinationUUID),
		DatabaseFields:   fields,
		PostgresqlFields: pg,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating PostgreSQL database", err.Error())
		return
	}
	if uuid == "" {
		resp.Diagnostics.AddError("Error creating PostgreSQL database", "Coolify answered without the uuid of the new database.")
		return
	}

	// The database exists now. Save it before the read-back: if that fails, Terraform keeps it
	// (tainted, replaced on the next apply) instead of losing track of it.
	saved := plan
	saved.UUID = types.StringValue(uuid)
	nullUnknownDatabase(&saved.databaseModel)
	for _, v := range []*types.String{&saved.PostgresUser, &saved.PostgresDB, &saved.PostgresInitdbArgs, &saved.PostgresHostAuthMethod} {
		if v.IsUnknown() {
			*v = types.StringNull()
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, saved)...)
	if resp.Diagnostics.HasError() {
		return
	}

	db, err := r.client.GetDatabase(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading PostgreSQL database after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, postgresqlState(ctx, db, plan, &resp.Diagnostics))...)
}

func (r *postgresqlResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state postgresqlModel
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
		resp.Diagnostics.AddError("Error reading PostgreSQL database", err.Error())
		return
	}
	model := postgresqlState(ctx, db, state, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
	}
}

func (r *postgresqlResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state postgresqlModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	fields := databaseFields(ctx, plan.databaseModel, &state.databaseModel, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	pg, err := postgresqlFields(ctx, req.Config, plan, &state)
	if err == nil {
		err = r.client.UpdateDatabase(ctx, state.UUID.ValueString(), client.UpdatePostgresqlRequest{DatabaseFields: fields, PostgresqlFields: pg})
	}
	if err != nil {
		resp.Diagnostics.AddError("Error updating PostgreSQL database", err.Error())
		return
	}
	db, err := r.client.GetDatabase(ctx, state.UUID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading PostgreSQL database after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, postgresqlState(ctx, db, plan, &resp.Diagnostics))...)
}

func (r *postgresqlResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state postgresqlModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteDatabase(ctx, state.UUID.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting PostgreSQL database", err.Error())
	}
}

// ImportState takes "<project_uuid>/<environment_uuid>/<server_uuid>/<database_uuid>".
func (r *postgresqlResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importPlacement(ctx, req, resp, "database")
}

// postgresqlState maps the GET answer to the state. The password and postgres_conf are not in
// the answer, so they come from prior.
func postgresqlState(ctx context.Context, db *client.Database, prior postgresqlModel, diags *diag.Diagnostics) postgresqlModel {
	return postgresqlModel{
		databaseModel:             databaseState(ctx, db, prior.databaseModel, diags),
		PostgresUser:              types.StringPointerValue(db.PostgresUser),
		PostgresDB:                types.StringPointerValue(db.PostgresDB),
		PostgresInitdbArgs:        types.StringPointerValue(db.PostgresInitdbArgs),
		PostgresHostAuthMethod:    types.StringPointerValue(db.PostgresHostAuthMethod),
		PostgresConf:              prior.PostgresConf,
		PostgresPassword:          prior.PostgresPassword,
		PostgresPasswordWO:        types.StringNull(),
		PostgresPasswordWOVersion: prior.PostgresPasswordWOVersion,
	}
}
