package actions

import (
	"context"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
)

// The run-now actions: what Coolify otherwise runs on a schedule, and other one-time operations.

// NewRunDatabaseBackupAction returns the coolify_run_database_backup action.
func NewRunDatabaseBackupAction() action.Action {
	return &simpleAction{
		name: "run_database_backup",
		description: "Runs a scheduled database backup now, like **Backup Now** in Coolify. Coolify has no route for it: the action " +
			"sends `backup_now` in an update of the backup (`PATCH /databases/{uuid}/backups/{scheduled_backup_uuid}`), " +
			"which changes nothing else. The backup runs in the background." + usage("run_database_backup") +
			"\n\nNeeds an API token with the **write** and **deploy** permissions.",
		attributes: map[string]schema.Attribute{
			"database_uuid": uuidAttribute("UUID of the database."),
			"backup_uuid":   uuidAttribute("UUID of the backup schedule (`uuid` of `coolify_database_backup`)."),
		},
		invoke: func(ctx context.Context, c *client.Client, config actionConfig, resp *action.InvokeResponse) {
			database, backup := config.String("database_uuid"), config.String("backup_uuid")
			if resp.Diagnostics.HasError() {
				return
			}
			_, err := c.RunDatabaseBackup(ctx, database, backup)
			done(resp, "Error running the database backup", backup, "backup started", err)
		},
	}
}

// NewRunScheduledTaskAction returns the coolify_run_scheduled_task action.
func NewRunScheduledTaskAction() action.Action {
	attributes := map[string]schema.Attribute{
		"task_uuid": uuidAttribute("UUID of the scheduled task (`uuid` of `coolify_application_scheduled_task` or `coolify_service_scheduled_task`)."),
	}
	return &simpleAction{
		name: "run_scheduled_task",
		description: "Runs a scheduled task of an application or service now " +
			"(`POST /<applications|services>/{uuid}/scheduled-tasks/{task_uuid}/execute`). The task runs in the background." +
			usage("run_scheduled_task") + "\n\nNeeds an API token with the **deploy** permission.",
		attributes: attributes,
		validators: []action.ConfigValidator{parentAttributes(attributes, "application", "service")},
		invoke: func(ctx context.Context, c *client.Client, config actionConfig, resp *action.InvokeResponse) {
			kind, uuid := config.parent("application", "service")
			task := config.String("task_uuid")
			if resp.Diagnostics.HasError() {
				return
			}
			message, err := c.ExecuteScheduledTask(ctx, kind, uuid, task)
			done(resp, "Error running the scheduled task", task, message, err)
		},
	}
}

// NewRunDockerCleanupAction returns the coolify_run_docker_cleanup action.
func NewRunDockerCleanupAction() action.Action {
	return &simpleAction{
		name: "run_docker_cleanup",
		description: "Runs the Docker cleanup of a server now, like **Cleanup Now** in Coolify " +
			"(`POST /servers/{uuid}/docker-cleanup/run`): it removes unused Docker images and build cache. " +
			"The cleanup runs in the background." + usage("run_docker_cleanup") +
			"\n\nNeeds an API token with the **write** and **deploy** permissions.",
		attributes: map[string]schema.Attribute{
			"server_uuid": uuidAttribute("UUID of the server."),
			"delete_unused_volumes": schema.BoolAttribute{
				MarkdownDescription: "Also delete Docker volumes that no container uses. **This deletes data.** " +
					"Default: the server's setting (`delete_unused_volumes` of `coolify_server_docker_cleanup`).",
				Optional: true,
			},
			"delete_unused_networks": schema.BoolAttribute{
				MarkdownDescription: "Also delete Docker networks that no container uses. Default: the server's setting.",
				Optional:            true,
			},
		},
		invoke: func(ctx context.Context, c *client.Client, config actionConfig, resp *action.InvokeResponse) {
			uuid := config.String("server_uuid")
			var req client.RunDockerCleanupRequest
			if v := config.Bool("delete_unused_volumes"); !v.IsNull() {
				req.DeleteUnusedVolumes = v.ValueBoolPointer()
			}
			if v := config.Bool("delete_unused_networks"); !v.IsNull() {
				req.DeleteUnusedNetworks = v.ValueBoolPointer()
			}
			if resp.Diagnostics.HasError() {
				return
			}
			message, err := c.RunDockerCleanup(ctx, uuid, req)
			done(resp, "Error running the Docker cleanup", uuid, message, err)
		},
	}
}

// NewRunStorageBackupAction returns the coolify_run_storage_backup action.
func NewRunStorageBackupAction() action.Action {
	attributes := map[string]schema.Attribute{
		"storage_uuid": uuidAttribute("UUID of the storage that has a backup schedule (`coolify_<kind>_storage_backup`)."),
	}
	return &simpleAction{
		name: "run_storage_backup",
		description: "Runs the backup schedule of a persistent storage now " +
			"(`POST /<applications|services|databases>/{uuid}/storages/{storage_uuid}/backups/run`). The backup runs in the background." +
			usage("run_storage_backup") + "\n\nNeeds an API token with the **write** and **deploy** permissions.",
		attributes: attributes,
		validators: []action.ConfigValidator{parentAttributes(attributes, "application", "service", "database")},
		invoke: func(ctx context.Context, c *client.Client, config actionConfig, resp *action.InvokeResponse) {
			kind, uuid := config.parent("application", "service", "database")
			storage := config.String("storage_uuid")
			if resp.Diagnostics.HasError() {
				return
			}
			message, err := c.RunStorageBackup(ctx, kind, uuid, storage)
			done(resp, "Error running the storage backup", storage, message, err)
		},
	}
}

// NewRestartProxyAction returns the coolify_restart_proxy action.
func NewRestartProxyAction() action.Action {
	return &simpleAction{
		name: "restart_proxy",
		description: "Restarts the proxy (Traefik or Caddy) of a server, like **Restart Proxy** in Coolify " +
			"(`POST /servers/{uuid}/proxy/restart`), for example after a change of `coolify_server_proxy`. " +
			"Coolify refuses it while the server is not validated (\"Server is not functional.\"). The restart runs in the background." +
			usage("restart_proxy") + "\n\nNeeds an API token with the **deploy** permission.",
		attributes: map[string]schema.Attribute{"server_uuid": uuidAttribute("UUID of the server.")},
		invoke: func(ctx context.Context, c *client.Client, config actionConfig, resp *action.InvokeResponse) {
			uuid := config.String("server_uuid")
			if resp.Diagnostics.HasError() {
				return
			}
			message, err := c.RestartProxy(ctx, uuid)
			done(resp, "Error restarting the proxy", uuid, message, err)
		},
	}
}

// NewSyncDNSZonesAction returns the coolify_sync_dns_zones action.
func NewSyncDNSZonesAction() action.Action {
	return &simpleAction{
		name:    "sync_dns_zones",
		minimum: "4.6.0", // v4.5 has no POST /security/integration-tokens/{uuid}/sync-zones.
		description: "Reads the DNS zones of a Cloudflare integration token again " +
			"(`POST /security/integration-tokens/{uuid}/sync-zones`), for example after the token got access to a new zone. " +
			"The `coolify_dns_zone` data source and DNS records see the zones after it." + usage("sync_dns_zones") +
			"\n\nNeeds Coolify v4.6 and an API token with the **write** permission.",
		attributes: map[string]schema.Attribute{
			"integration_token_uuid": uuidAttribute("UUID of the Cloudflare integration token (`coolify_integration_token` with `type = \"cloudflare\"`)."),
		},
		invoke: func(ctx context.Context, c *client.Client, config actionConfig, resp *action.InvokeResponse) {
			uuid := config.String("integration_token_uuid")
			if resp.Diagnostics.HasError() {
				return
			}
			count, err := c.SyncDNSZones(ctx, uuid)
			if err != nil {
				resp.Diagnostics.AddError("Error reading the DNS zones", errorDetail(err))
				return
			}
			progress(resp, "%s: %d DNS zones", uuid, count)
		},
	}
}

// NewImportSecretManagerKeysAction returns the coolify_import_secret_manager_keys action.
func NewImportSecretManagerKeysAction() action.Action {
	attributes := map[string]schema.Attribute{}
	return &simpleAction{
		name:    "import_secret_manager_keys",
		minimum: "4.6.0", // v4.5 has no POST /{resource_type}/{uuid}/secret-manager/import.
		description: "Creates an environment variable `KEY={{vault.KEY}}` for every key of the secret manager of an application, " +
			"service or database that has no variable yet, like **Import all** in Coolify " +
			"(`POST /<applications|services|databases>/{uuid}/secret-manager/import`). Keys that are no valid variable names are skipped. " +
			"The variables are not in Terraform: to manage them, use the environment variable resources with `{{vault.KEY}}` values instead." +
			usage("import_secret_manager_keys") + "\n\nNeeds Coolify v4.6 and an API token with the **write** permission.",
		attributes: attributes,
		validators: []action.ConfigValidator{parentAttributes(attributes, "application", "service", "database")},
		invoke: func(ctx context.Context, c *client.Client, config actionConfig, resp *action.InvokeResponse) {
			kind, uuid := config.parent("application", "service", "database")
			if resp.Diagnostics.HasError() {
				return
			}
			result, err := c.ImportSecretManagerKeys(ctx, kind, uuid)
			if err != nil {
				resp.Diagnostics.AddError("Error importing the secret manager keys", errorDetail(err))
				return
			}
			progress(resp, "%s: imported %d keys: %s", uuid, len(result.Imported), strings.Join(result.Imported, ", "))
			if len(result.Skipped) > 0 {
				resp.Diagnostics.AddWarning("Keys skipped", "These keys are no valid environment variable names: "+strings.Join(result.Skipped, ", "))
			}
		},
	}
}
