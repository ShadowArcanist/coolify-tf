package storage

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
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

// The backup schedule of a storage (a persistent volume or a directory) is its own resource: PUT
// creates or replaces it, DELETE removes it with its archives, and Coolify cannot delete a storage
// that has one, so Terraform must destroy the schedule first. Coolify has no API to read a
// schedule: Read only checks that the storage still exists.

func newStorageBackupResource(name string) func() resource.Resource {
	return func() resource.Resource { return &storageBackupResource{kind: storageKinds[name]} }
}

// NewApplicationStorageBackupResource and the others return the storage backup schedule resources.
var (
	NewApplicationStorageBackupResource = newStorageBackupResource("application_storage")
	NewDatabaseStorageBackupResource    = newStorageBackupResource("database_storage")
	NewServiceStorageBackupResource     = newStorageBackupResource("service_storage")
)

var (
	_ resource.Resource                   = &storageBackupResource{}
	_ resource.ResourceWithConfigure      = &storageBackupResource{}
	_ resource.ResourceWithValidateConfig = &storageBackupResource{}
)

type storageBackupResource struct {
	kind   storageKind
	client *client.Client
}

func (r *storageBackupResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind.name + "_backup"
}

// boolWithDefault and the others are an Optional + Computed attribute with Coolify's default: PUT replaces the whole
// schedule, so a value removed from the configuration goes back to the default.
func boolWithDefault(description string, def bool) schema.BoolAttribute {
	return schema.BoolAttribute{MarkdownDescription: fmt.Sprintf("%s Default: `%t`.", description, def),
		Optional: true, Computed: true, Default: booldefault.StaticBool(def)}
}

func int64WithDefault(description string, def, minimum, maximum int64) schema.Int64Attribute {
	return schema.Int64Attribute{MarkdownDescription: fmt.Sprintf("%s %d to %d. Default: `%d`.", description, minimum, maximum, def),
		Optional: true, Computed: true, Default: int64default.StaticInt64(def),
		Validators: []validator.Int64{int64validator.Between(minimum, maximum)}}
}

func float64WithDefault(description string) schema.Float64Attribute {
	return schema.Float64Attribute{MarkdownDescription: description + " 0 to 9999999999; `0` means no limit. Default: `0`.",
		Optional: true, Computed: true, Default: float64default.StaticFloat64(0),
		Validators: []validator.Float64{float64validator.Between(0, 9999999999)}}
}

func (r *storageBackupResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema()
}

func (r *storageBackupResource) schema() schema.Schema {
	k := r.kind
	return schema.Schema{
		MarkdownDescription: "The backup schedule of a storage of " + map[bool]string{true: "an ", false: "a "}[k.app] + k.title +
			" (`coolify_" + k.name + "`): a persistent volume or a directory. A storage has at most one schedule; creating this " +
			"resource replaces a schedule that the storage already has. Coolify has no API to read a schedule, so a change made " +
			"in Coolify does not show in the plan, and the resource cannot be imported. Destroying it also deletes the backups " +
			"(local and on S3).",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the schedule, set by Coolify.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			k.parent: schema.StringAttribute{
				MarkdownDescription: "UUID of the " + k.title + ". Changing it creates a new schedule.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"storage_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the storage: a persistent volume or a directory (`is_directory`), not a file. " +
					"Changing it creates a new schedule.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"frequency": schema.StringAttribute{
				MarkdownDescription: "When the backup runs: a cron expression (`0 2 * * *`) or `every_minute`, `hourly`, `daily`, " +
					"`weekly`, `monthly`, `yearly`.",
				Required:   true,
				Validators: []validator.String{common.Trimmed(), common.Characters(1, 255)},
			},
			"enabled": boolWithDefault("Run the backups.", true),
			"stop_during_backup": boolWithDefault("Stop the containers during the backup, so the files do not change. "+
				"Needs a token with the `deploy` permission.", false),
			"save_s3": boolWithDefault("Upload the backups to S3 (needs `s3_storage_uuids`).", false),
			"s3_storage_uuids": schema.ListAttribute{
				MarkdownDescription: "UUIDs of the S3 storages that get the backups (with `save_s3`); the first is the primary one.",
				ElementType:         types.StringType,
				Optional:            true,
				Validators:          []validator.List{listvalidator.SizeAtLeast(1), listvalidator.UniqueValues()},
			},
			"disable_local_backup":          boolWithDefault("Keep the backups only on S3 (needs `save_s3`).", false),
			"retention_amount_locally":      int64WithDefault("Number of local backups to keep (`0`: all).", 7, 0, 10000),
			"retention_days_locally":        int64WithDefault("Days to keep local backups (`0`: no limit).", 0, 0, 2147483647),
			"retention_max_storage_locally": float64WithDefault("Maximum size of the local backups in GB."),
			"retention_amount_s3":           int64WithDefault("Number of backups to keep on S3 (`0`: all).", 7, 0, 10000),
			"retention_days_s3":             int64WithDefault("Days to keep backups on S3 (`0`: no limit).", 0, 0, 2147483647),
			"retention_max_storage_s3":      float64WithDefault("Maximum size of the backups on S3 in GB."),
			"timeout":                       int64WithDefault("Seconds after which a backup fails.", 36000, 60, 36000),
			"missing_backup_notification_days": int64WithDefault("Notify after this many days without a backup (`0`: never).",
				0, 0, 365),
		},
	}
}

// ValidateConfig copies the S3 rules of upsert: save_s3 needs a destination, disable_local_backup
// needs save_s3.
func (r *storageBackupResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	config := common.ValuesFrom(ctx, req.Config.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	saveS3 := config.Bool("save_s3")
	if saveS3.IsUnknown() {
		return
	}
	uuids, configured := config["s3_storage_uuids"]
	hasUUIDs := configured && !uuids.IsNull()
	if saveS3.ValueBool() && !hasUUIDs {
		resp.Diagnostics.AddAttributeError(path.Root("s3_storage_uuids"), "Missing S3 storage", "save_s3 needs s3_storage_uuids.")
	}
	if !saveS3.ValueBool() && hasUUIDs {
		resp.Diagnostics.AddAttributeError(path.Root("save_s3"), "S3 storage without save_s3", "s3_storage_uuids needs save_s3 = true.")
	}
	if disable := config.Bool("disable_local_backup"); disable.ValueBool() && !saveS3.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("disable_local_backup"), "Local backups needed",
			"Local backups can only be disabled when S3 backups are enabled (save_s3).")
	}
}

func (r *storageBackupResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// path is the schedule's path: .../storages/{storage_uuid}/backups.
func (r *storageBackupResource) path(v common.Values) string {
	return fmt.Sprintf(r.kind.list, url.PathEscape(v.Str(r.kind.parent).ValueString())) + "/" +
		url.PathEscape(v.Str("storage_uuid").ValueString()) + "/backups"
}

func float64Of(v common.Values, name string) float64 {
	f, _ := v[name].(types.Float64)
	return f.ValueFloat64()
}

// put creates or replaces the schedule with the plan and returns the new state.
func (r *storageBackupResource) put(ctx context.Context, plan common.Values, diags *diag.Diagnostics) (types.Object, bool) {
	body := client.StorageBackupRequest{
		Frequency:                     plan.Str("frequency").ValueString(),
		Enabled:                       plan.Bool("enabled").ValueBool(),
		SaveS3:                        plan.Bool("save_s3").ValueBool(),
		DisableLocalBackup:            plan.Bool("disable_local_backup").ValueBool(),
		StopDuringBackup:              plan.Bool("stop_during_backup").ValueBool(),
		RetentionAmountLocally:        plan.Int64("retention_amount_locally").ValueInt64(),
		RetentionDaysLocally:          plan.Int64("retention_days_locally").ValueInt64(),
		RetentionMaxStorageLocally:    float64Of(plan, "retention_max_storage_locally"),
		RetentionAmountS3:             plan.Int64("retention_amount_s3").ValueInt64(),
		RetentionDaysS3:               plan.Int64("retention_days_s3").ValueInt64(),
		RetentionMaxStorageS3:         float64Of(plan, "retention_max_storage_s3"),
		Timeout:                       plan.Int64("timeout").ValueInt64(),
		MissingBackupNotificationDays: plan.Int64("missing_backup_notification_days").ValueInt64(),
	}
	if list, ok := plan["s3_storage_uuids"].(types.List); ok && !list.IsNull() {
		diags.Append(list.ElementsAs(ctx, &body.S3StorageUUIDs, false)...)
	}
	if diags.HasError() {
		return types.Object{}, false
	}
	uuid, err := r.client.SetStorageBackup(ctx, r.path(plan), body)
	if err != nil {
		diags.AddError("Error setting storage backup schedule", err.Error())
		return types.Object{}, false
	}
	// The answer repeats what was sent (the S3 storages in another order): the state is the plan.
	attrs := map[string]attr.Value{}
	for name, v := range plan {
		attrs[name] = v
	}
	attrs["uuid"] = types.StringValue(uuid)
	obj, d := types.ObjectValue(r.attrTypes(), attrs)
	diags.Append(d...)
	return obj, !diags.HasError()
}

func (r *storageBackupResource) attrTypes() map[string]attr.Type {
	out := map[string]attr.Type{}
	for name, attribute := range r.schema().Attributes {
		out[name] = attribute.GetType()
	}
	return out
}

func (r *storageBackupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if obj, ok := r.put(ctx, plan, &resp.Diagnostics); ok {
		resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	}
}

// Read can only check that the storage still exists: Coolify has no API to read a schedule.
func (r *storageBackupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	list, err := r.client.ListStorages(ctx, fmt.Sprintf(r.kind.list, url.PathEscape(state.Str(r.kind.parent).ValueString())))
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // The parent was deleted outside Terraform.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading storages", err.Error())
		return
	}
	uuid := state.Str("storage_uuid").ValueString()
	for _, s := range append(list.Persistent, list.File...) {
		if s.UUID == uuid {
			return
		}
	}
	resp.State.RemoveResource(ctx) // The storage, and with it the schedule, was deleted outside Terraform.
}

func (r *storageBackupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if obj, ok := r.put(ctx, plan, &resp.Diagnostics); ok {
		resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	}
}

func (r *storageBackupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// Coolify answers 409 while a backup of the schedule is queued or running
	// (https://github.com/coollabsio/coolify/blob/v4.7.10/app/Actions/Shared/DeleteScheduledVolumeBackup.php#L25),
	// e.g. right after the coolify_run_storage_backup action: wait for it.
	err := common.RetryOnConflict(ctx, 10*time.Minute, func() error {
		return r.client.DeleteStorageBackup(ctx, r.path(state))
	})
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting storage backup schedule", err.Error())
	}
}
