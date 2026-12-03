package databasebackup

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                   = &databaseBackupResource{}
	_ resource.ResourceWithConfigure      = &databaseBackupResource{}
	_ resource.ResourceWithImportState    = &databaseBackupResource{}
	_ resource.ResourceWithValidateConfig = &databaseBackupResource{}
	_ resource.ResourceWithModifyPlan     = &databaseBackupResource{}
)

// NewDatabaseBackupResource returns the coolify_database_backup resource.
func NewDatabaseBackupResource() resource.Resource { return &databaseBackupResource{} }

type databaseBackupResource struct {
	client *client.Client
}

type databaseBackupModel struct {
	UUID                          types.String  `tfsdk:"uuid"`
	DatabaseUUID                  types.String  `tfsdk:"database_uuid"`
	Frequency                     types.String  `tfsdk:"frequency"`
	Enabled                       types.Bool    `tfsdk:"enabled"`
	SaveS3                        types.Bool    `tfsdk:"save_s3"`
	S3StorageUUID                 types.String  `tfsdk:"s3_storage_uuid"`
	S3StorageUUIDs                types.Set     `tfsdk:"s3_storage_uuids"`
	DisableLocalBackup            types.Bool    `tfsdk:"disable_local_backup"`
	DatabasesToBackup             types.String  `tfsdk:"databases_to_backup"`
	DumpAll                       types.Bool    `tfsdk:"dump_all"`
	RetentionAmountLocally        types.Int64   `tfsdk:"database_backup_retention_amount_locally"`
	RetentionDaysLocally          types.Int64   `tfsdk:"database_backup_retention_days_locally"`
	RetentionMaxStorageLocally    types.Float64 `tfsdk:"database_backup_retention_max_storage_locally"`
	RetentionAmountS3             types.Int64   `tfsdk:"database_backup_retention_amount_s3"`
	RetentionDaysS3               types.Int64   `tfsdk:"database_backup_retention_days_s3"`
	RetentionMaxStorageS3         types.Float64 `tfsdk:"database_backup_retention_max_storage_s3"`
	Timeout                       types.Int64   `tfsdk:"timeout"`
	MissingBackupNotificationDays types.Int64   `tfsdk:"missing_backup_notification_days"`
	DeleteS3                      types.Bool    `tfsdk:"delete_s3"`
}

func (r *databaseBackupResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_database_backup"
}

// optionalInt64 is an Optional number with Coolify's default and a lower and upper bound.
func optionalInt64(description string, def, minimum, maximum int64) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: fmt.Sprintf("%s Default: `%d`.", description, def),
		Optional:            true,
		Computed:            true,
		Default:             int64default.StaticInt64(def),
		Validators:          []validator.Int64{int64validator.Between(minimum, maximum)},
	}
}

func optionalBool(description string, def bool) schema.BoolAttribute {
	return schema.BoolAttribute{
		MarkdownDescription: fmt.Sprintf("%s Default: `%t`.", description, def),
		Optional:            true,
		Computed:            true,
		Default:             booldefault.StaticBool(def),
	}
}

func maxStorage(where string) schema.Float64Attribute {
	return schema.Float64Attribute{
		MarkdownDescription: "Coolify deletes the oldest backups " + where + " when they need more than this many GB. `0` keeps them all. Default: `0`.",
		Optional:            true,
		Computed:            true,
		Default:             float64default.StaticFloat64(0),
		Validators:          []validator.Float64{float64validator.AtLeast(0)},
	}
}

// maxInt is PostgreSQL's integer, the column type of the retention settings.
const maxInt = 2147483647

func (r *databaseBackupResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A scheduled backup of a database in Coolify. Coolify supports backups of PostgreSQL, MySQL, MariaDB, " +
			"MongoDB, ClickHouse and SQLite databases; Redis, KeyDB and Dragonfly databases answer \"Scheduled backups are not " +
			"supported for this database type.\". Destroying the resource deletes the schedule, its executions and their " +
			"backup files on the server; the copies in S3 stay unless `delete_s3` is `true`.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the backup, set by Coolify.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"database_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the database (e.g. `coolify_postgresql.example.uuid`). Changing it creates a new backup.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"frequency": schema.StringAttribute{
				MarkdownDescription: "When the backup runs: a cron expression with 5 fields (e.g. `0 3 * * *`) or one of `every_minute`, " +
					"`hourly`, `daily`, `weekly`, `monthly`, `yearly`, `@hourly`, `@daily`, `@weekly`, `@monthly`, `@yearly`.",
				Required:   true,
				Validators: []validator.String{common.Trimmed(), common.Frequency()},
			},
			"enabled": optionalBool("Coolify runs the backup at the frequency.", true),
			"save_s3": optionalBool("Upload each backup to the S3 storages in `s3_storage_uuid` / `s3_storage_uuids`. Needs one of them.", false),
			"s3_storage_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the primary S3 storage (e.g. `coolify_s3_storage.example.uuid`). Alone, it is the only " +
					"S3 storage of the backup; with `s3_storage_uuids`, it must be one of them. Without it, the primary storage stays " +
					"when it is still in `s3_storage_uuids`, else it is the first of them in sort order.",
				Optional:   true,
				Computed:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1), common.Trimmed()},
			},
			"s3_storage_uuids": schema.SetAttribute{
				MarkdownDescription: "UUIDs of every S3 storage that Coolify uploads the backup to. Without it, the backup uses only " +
					"`s3_storage_uuid`, or no S3 storage.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Validators: []validator.Set{setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1), common.Trimmed())},
			},
			"disable_local_backup": optionalBool("Delete the backup file on the server after the upload to S3. Needs `save_s3`.", false),
			"databases_to_backup": schema.StringAttribute{
				MarkdownDescription: "Databases to back up, separated by `,` (e.g. `app,users`). For MongoDB, `|` separates " +
					"databases, and `db:col1,col2` limits a database to collections. Without it, Coolify takes the database of " +
					"PostgreSQL, MySQL, MariaDB and ClickHouse (`postgres_db`, ...) and all databases of the other types.",
				Optional:      true,
				Computed:      true,
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1), common.Trimmed(), common.DatabasesToBackup()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"dump_all": optionalBool("Back up all databases with one dump (`pg_dumpall`, `mysqldump --all-databases`, ...) "+
				"instead of `databases_to_backup`. For PostgreSQL, MySQL and MariaDB.", false),
			"database_backup_retention_amount_locally": optionalInt64("Number of backups to keep on the server; `0` keeps them all.", 0, 0, maxInt),
			"database_backup_retention_days_locally": optionalInt64("Days to keep backups on the server; `0` keeps them "+
				"without a time limit.", 0, 0, maxInt),
			"database_backup_retention_max_storage_locally": maxStorage("on the server"),
			"database_backup_retention_amount_s3":           optionalInt64("Number of backups to keep in S3; `0` keeps them all.", 0, 0, maxInt),
			"database_backup_retention_days_s3": optionalInt64("Days to keep backups in S3; `0` keeps them "+
				"without a time limit.", 0, 0, maxInt),
			"database_backup_retention_max_storage_s3": maxStorage("in S3"),
			"timeout": optionalInt64("Seconds after which Coolify stops the backup, 60 to 36000.", 3600, 60, 36000),
			"missing_backup_notification_days": optionalInt64("Send a notification when no backup ran for this many days, "+
				"0 to 365; `0` sends none.", 0, 0, 365),
			"delete_s3": optionalBool("Whether a destroy (also a replace) deletes the backup files of this schedule from its S3 storages "+
				"too. With `false`, the S3 copies stay. Changing it changes only the state; the value in the state at the destroy counts.", false),
		},
	}
}

func (r *databaseBackupResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig copies the checks of create_backup and update_backup that do not need the API.
func (r *databaseBackupResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config databaseBackupModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if common.FullyKnown(config.S3StorageUUIDs) && !config.S3StorageUUIDs.IsNull() && common.FullyKnown(config.S3StorageUUID) &&
		!config.S3StorageUUID.IsNull() && !slices.Contains(setStrings(config.S3StorageUUIDs), config.S3StorageUUID.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("s3_storage_uuid"), "Primary S3 storage not in the list",
			"Coolify needs s3_storage_uuid to be one of s3_storage_uuids.")
	}
	if config.SaveS3.ValueBool() && config.S3StorageUUID.IsNull() && config.S3StorageUUIDs.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("save_s3"), "Missing S3 storage",
			"Coolify needs s3_storage_uuid or s3_storage_uuids when save_s3 is true.")
	}
	if config.DisableLocalBackup.ValueBool() && !config.SaveS3.IsUnknown() && !config.SaveS3.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("disable_local_backup"), "Local backup needs S3",
			"Coolify can delete the local backup files only when save_s3 is true.")
	}
}

// ModifyPlan plans the S3 storages: without s3_storage_uuids the backup uses only s3_storage_uuid
// (or none), and without s3_storage_uuid the primary storage stays when it is still in the list,
// else it is the first in sort order. The provider sends both, so the result is known at plan time.
func (r *databaseBackupResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // Destroy.
	}
	var plan, config databaseBackupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	state := databaseBackupModel{S3StorageUUID: types.StringNull()}
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if config.S3StorageUUIDs.IsNull() {
		switch {
		case config.S3StorageUUID.IsNull():
			plan.S3StorageUUIDs = types.SetNull(types.StringType)
		case config.S3StorageUUID.IsUnknown():
			plan.S3StorageUUIDs = types.SetUnknown(types.StringType)
		default:
			plan.S3StorageUUIDs = types.SetValueMust(types.StringType, []attr.Value{config.S3StorageUUID})
		}
	}
	if config.S3StorageUUID.IsNull() {
		switch storages := setStrings(plan.S3StorageUUIDs); {
		case plan.S3StorageUUIDs.IsNull():
			plan.S3StorageUUID = types.StringNull()
		case !common.FullyKnown(plan.S3StorageUUIDs):
			plan.S3StorageUUID = types.StringUnknown()
		case !state.S3StorageUUID.IsNull() && slices.Contains(storages, state.S3StorageUUID.ValueString()):
			plan.S3StorageUUID = state.S3StorageUUID
		default:
			plan.S3StorageUUID = types.StringValue(storages[0])
		}
	}
	resp.Diagnostics.Append(resp.Plan.Set(ctx, plan)...)
}

// setStrings returns the strings of a known set, sorted.
func setStrings(set types.Set) []string {
	var out []string
	for _, v := range set.Elements() {
		if s, ok := v.(types.String); ok {
			out = append(out, s.ValueString())
		}
	}
	slices.Sort(out)
	return out
}

// request returns the body of create and update: every field of the plan. The S3 storages are
// always sent on update (an empty list removes them), on create only when there are any.
func request(plan databaseBackupModel, update bool) client.DatabaseBackupRequest {
	req := client.DatabaseBackupRequest{
		Frequency:                     plan.Frequency.ValueStringPointer(),
		Enabled:                       common.KnownBoolPointer(plan.Enabled),
		SaveS3:                        common.KnownBoolPointer(plan.SaveS3),
		DisableLocalBackup:            common.KnownBoolPointer(plan.DisableLocalBackup),
		DatabasesToBackup:             common.KnownStringPointer(plan.DatabasesToBackup),
		DumpAll:                       common.KnownBoolPointer(plan.DumpAll),
		RetentionAmountLocally:        common.KnownInt64Pointer(plan.RetentionAmountLocally),
		RetentionDaysLocally:          common.KnownInt64Pointer(plan.RetentionDaysLocally),
		RetentionMaxStorageLocally:    knownFloat64Pointer(plan.RetentionMaxStorageLocally),
		RetentionAmountS3:             common.KnownInt64Pointer(plan.RetentionAmountS3),
		RetentionDaysS3:               common.KnownInt64Pointer(plan.RetentionDaysS3),
		RetentionMaxStorageS3:         knownFloat64Pointer(plan.RetentionMaxStorageS3),
		Timeout:                       common.KnownInt64Pointer(plan.Timeout),
		MissingBackupNotificationDays: common.KnownInt64Pointer(plan.MissingBackupNotificationDays),
	}
	if storages := setStrings(plan.S3StorageUUIDs); len(storages) > 0 || update {
		if storages == nil {
			storages = []string{}
		}
		req.S3StorageUUIDs = &storages
		req.S3StorageUUID = common.KnownStringPointer(plan.S3StorageUUID)
	}
	return req
}

func knownFloat64Pointer(v types.Float64) *float64 {
	if v.IsUnknown() {
		return nil
	}
	return v.ValueFloat64Pointer()
}

// toModel maps the backup to the state. The database is not in the answer: it comes from prior.
func toModel(b *client.DatabaseBackup, prior databaseBackupModel, diags *diag.Diagnostics) databaseBackupModel {
	databases := types.StringNull()
	if b.DatabasesToBackup != nil {
		databases = common.EmptyIsNull(*b.DatabasesToBackup)
	}
	primary := types.StringNull()
	if b.S3StorageUUID != nil {
		primary = types.StringValue(*b.S3StorageUUID)
	}
	storages := types.SetNull(types.StringType)
	if len(b.S3StorageUUIDs) > 0 {
		var d diag.Diagnostics
		storages, d = types.SetValueFrom(context.Background(), types.StringType, b.S3StorageUUIDs)
		diags.Append(d...)
	}
	return databaseBackupModel{
		UUID:                          types.StringValue(b.UUID),
		DatabaseUUID:                  prior.DatabaseUUID,
		Frequency:                     types.StringValue(b.Frequency),
		Enabled:                       types.BoolValue(b.Enabled),
		SaveS3:                        types.BoolValue(b.SaveS3),
		S3StorageUUID:                 primary,
		S3StorageUUIDs:                storages,
		DisableLocalBackup:            types.BoolValue(b.DisableLocalBackup),
		DatabasesToBackup:             databases,
		DumpAll:                       types.BoolValue(b.DumpAll),
		RetentionAmountLocally:        types.Int64Value(b.RetentionAmountLocally),
		RetentionDaysLocally:          types.Int64Value(b.RetentionDaysLocally),
		RetentionMaxStorageLocally:    types.Float64Value(b.RetentionMaxStorageLocally),
		RetentionAmountS3:             types.Int64Value(b.RetentionAmountS3),
		RetentionDaysS3:               types.Int64Value(b.RetentionDaysS3),
		RetentionMaxStorageS3:         types.Float64Value(b.RetentionMaxStorageS3),
		Timeout:                       types.Int64Value(b.Timeout),
		MissingBackupNotificationDays: types.Int64Value(b.MissingBackupNotificationDays),
		DeleteS3:                      deleteS3(prior.DeleteS3),
	}
}

// deleteS3 is delete_s3 of the plan or state: Coolify does not store it. A null or unknown value,
// e.g. after an import or in a state of an older provider version, is the default false.
func deleteS3(v types.Bool) types.Bool {
	return types.BoolValue(v.ValueBool())
}

// find returns the backup in the list of its database, or nil when it is gone. There is no GET
// of one backup.
func (r *databaseBackupResource) find(ctx context.Context, databaseUUID, uuid string) (*client.DatabaseBackup, error) {
	backups, err := r.client.ListDatabaseBackups(ctx, databaseUUID)
	if err != nil {
		return nil, err
	}
	for i := range backups {
		if backups[i].UUID == uuid {
			return &backups[i], nil
		}
	}
	return nil, nil
}

// readBack sets the state from the list after create or update.
func (r *databaseBackupResource) readBack(ctx context.Context, plan databaseBackupModel, state interface {
	Set(context.Context, any) diag.Diagnostics
}, diags *diag.Diagnostics, title string) {
	backup, err := r.find(ctx, plan.DatabaseUUID.ValueString(), plan.UUID.ValueString())
	if err == nil && backup == nil {
		err = fmt.Errorf("backup %s is not in the list of database %s", plan.UUID.ValueString(), plan.DatabaseUUID.ValueString())
	}
	if err != nil {
		diags.AddError(title, err.Error())
		return
	}
	model := toModel(backup, plan, diags)
	if !diags.HasError() {
		diags.Append(state.Set(ctx, model)...)
	}
}

func (r *databaseBackupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan databaseBackupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	uuid, err := r.client.CreateDatabaseBackup(ctx, plan.DatabaseUUID.ValueString(), request(plan, false))
	if err == nil && uuid == "" {
		err = fmt.Errorf("coolify answered without the uuid of the new backup")
	}
	if err != nil {
		resp.Diagnostics.AddError("Error creating database backup", err.Error())
		return
	}

	// The backup exists now. Save it before the read-back: if that fails, Terraform keeps it
	// (tainted, replaced on the next apply). A state holds no unknown values.
	plan.UUID = types.StringValue(uuid)
	if plan.DatabasesToBackup.IsUnknown() {
		plan.DatabasesToBackup = types.StringNull()
	}
	if plan.S3StorageUUID.IsUnknown() {
		plan.S3StorageUUID = types.StringNull()
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.readBack(ctx, plan, &resp.State, &resp.Diagnostics, "Error reading database backup after create")
}

func (r *databaseBackupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state databaseBackupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	backup, err := r.find(ctx, state.DatabaseUUID.ValueString(), state.UUID.ValueString())
	if client.IsNotFound(err) || (err == nil && backup == nil) {
		resp.State.RemoveResource(ctx) // The backup or its database was deleted outside Terraform.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading database backup", err.Error())
		return
	}
	model := toModel(backup, state, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
	}
}

func (r *databaseBackupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan databaseBackupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// A change of only delete_s3 changes only the state: Coolify does not store it.
	onlyDeleteS3 := req.State
	resp.Diagnostics.Append(onlyDeleteS3.SetAttribute(ctx, path.Root("delete_s3"), plan.DeleteS3)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if onlyDeleteS3.Raw.Equal(req.Plan.Raw) {
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
		return
	}
	// Update answers only a message: read the backup again.
	err := r.client.UpdateDatabaseBackup(ctx, plan.DatabaseUUID.ValueString(), plan.UUID.ValueString(), request(plan, true))
	if err != nil {
		resp.Diagnostics.AddError("Error updating database backup", err.Error())
		return
	}
	r.readBack(ctx, plan, &resp.State, &resp.Diagnostics, "Error reading database backup after update")
}

func (r *databaseBackupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state databaseBackupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteDatabaseBackup(ctx, state.DatabaseUUID.ValueString(), state.UUID.ValueString(), state.DeleteS3.ValueBool())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting database backup", err.Error())
	}
}

// ImportState takes "<database_uuid>/<backup_uuid>".
func (r *databaseBackupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 2 || common.ContainsEmpty(parts) {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected <database_uuid>/<uuid>, got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("database_uuid"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("uuid"), parts[1])...)
}

var _ resource.ResourceWithMoveState = &databaseBackupResource{}

// MoveState takes the backup from the community providers (`moved {}` blocks, docs-src/internal/migration.md).
func (r *databaseBackupResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(
		common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_database_backup", Copy: map[string]string{"uuid": "uuid", "database_uuid": "database_uuid"}},
	)
}
