package client

// SpecMissingFields are fields that the controller accepts but the spec does not list (the spec
// is not exact, AGENTS.md quirk 12), by operation id. Each entry names the controller line that
// allows it. Only tests read it: TestRequestsMatchSpec checks the request types with it, and the
// emulator checks every request that the provider sends in a test.
var SpecMissingFields = map[string][]string{
	// $allowedFields and the validator of update_server:
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L769
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L798
	"update-server-by-uuid": {"is_terminal_enabled"},
	// $allowedFields of the MongoDB branch of create_database():
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L2698
	"create-database-mongodb": {"mongo_initdb_root_password", "mongo_initdb_database"},
	// $allowedFields of create_env and update_env_by_uuid of ApplicationsController:
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4661
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4311
	"create-env-by-application-uuid": {"is_runtime", "is_buildtime", "comment"},
	"update-env-by-application-uuid": {"is_runtime", "is_buildtime", "comment"},
	// The validators of create_env and update_env_by_uuid (no allowed-fields check there):
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L4286
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L4004
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L1866
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L1584
	"create-env-by-database-uuid": {"comment"},
	"update-env-by-database-uuid": {"comment"},
	"create-env-by-service-uuid":  {"comment"},
	"update-env-by-service-uuid":  {"comment"},
	// $allAllowedFields and the validator of create_storage (host file mounts):
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L5917
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L4569
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L2588
	"create-storage-by-application-uuid": {"is_host_file"},
	"create-storage-by-database-uuid":    {"is_host_file"},
	"create-storage-by-service-uuid":     {"is_host_file"},
	// The spec has no request body for the notification channels: the allowed fields are the
	// model's $fillable without team_id (allowedFields), checked with the rules of channelConfig:
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/NotificationsController.php#L27-L219
	"update-current-team-email-notifications":    NotificationFields["email"],
	"update-current-team-discord-notifications":  NotificationFields["discord"],
	"update-current-team-slack-notifications":    NotificationFields["slack"],
	"update-current-team-telegram-notifications": NotificationFields["telegram"],
	"update-current-team-pushover-notifications": NotificationFields["pushover"],
	"update-current-team-webhook-notifications":  NotificationFields["webhook"],
	// The spec has no request body for the instance email settings: FIELDS and the validator of update():
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/InstanceEmailSettingsController.php#L15-L21
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/InstanceEmailSettingsController.php#L59-L76
	"update-instance-email-settings": InstanceEmailFields,
	// The spec has no request body for the DigitalOcean, Vultr and Hostinger creates: $allowedFields
	// (without the deprecated cloud_provider_token_id):
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DigitalOceanController.php#L219-L232
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/VultrController.php#L202-L215
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/HostingerController.php#L135-L147
	"create-digitalocean-server": {"cloud_provider_token_uuid", "region", "size", "image", "name", "private_key_uuid",
		"enable_ipv6", "monitoring", "digitalocean_ssh_key_ids", "cloud_init_script", "instant_validate"},
	"create-vultr-server": {"cloud_provider_token_uuid", "region", "plan", "os_id", "name", "private_key_uuid",
		"enable_ipv6", "disable_public_ipv4", "vultr_ssh_key_ids", "cloud_init_script", "instant_validate"},
	"create-hostinger-server": {"cloud_provider_token_uuid", "item_id", "data_center_id", "template_id", "name",
		"private_key_uuid", "enable_backups", "public_key_ids", "post_install_script_id", "instant_validate"},
	// One $allowedFields serves every create variant, and the update has its own; the spec lists
	// fewer fields per variant:
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1617
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L3668
	"create-dockerfile-application": {"publish_directory", "install_command", "build_command", "start_command", "is_static", "is_spa",
		"static_image", "custom_network_aliases", "custom_nginx_configuration", "git_commit_sha", "watch_paths", "is_auto_deploy_enabled",
		"is_preserve_repository_enabled", "health_check_type", "health_check_command", "dockerfile_location", "dockerfile_target_build",
		"docker_compose_location", "docker_compose_custom_start_command", "docker_compose_custom_build_command", "docker_compose_domains"},
	"create-dockerimage-application": {"base_directory", "publish_directory", "install_command", "build_command", "start_command", "is_static",
		"is_spa", "static_image", "custom_network_aliases", "custom_nginx_configuration", "git_commit_sha", "watch_paths",
		"is_auto_deploy_enabled", "is_preserve_repository_enabled", "health_check_type", "health_check_command", "dockerfile_location",
		"dockerfile_target_build", "docker_compose_location", "docker_compose_custom_start_command", "docker_compose_custom_build_command",
		"docker_compose_domains"},
	"create-private-deploy-key-application": {"custom_network_aliases", "custom_nginx_configuration", "health_check_type", "health_check_command"},
	"create-private-gitea-app-application":  {"custom_network_aliases", "custom_nginx_configuration", "health_check_type", "health_check_command"},
	"create-private-github-app-application": {"custom_network_aliases", "custom_nginx_configuration", "health_check_type", "health_check_command"},
	"create-public-application":             {"custom_network_aliases", "custom_nginx_configuration", "health_check_type", "health_check_command"},
	"update-application-by-uuid": {"static_image", "custom_network_aliases", "custom_nginx_configuration", "is_http_basic_auth_enabled",
		"http_basic_auth_username", "http_basic_auth_password", "health_check_type", "health_check_command"},
}
