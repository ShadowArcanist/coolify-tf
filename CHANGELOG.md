## 0.1.0 (Unreleased)

NOTES:

* Supports Coolify v4.5.1 to v4.7.10 and refuses older versions. Resources and attributes that a
  later Coolify added fail at plan time with the version they need. The API token needs the
  `read`, `write` and `delete` permissions (on Coolify v4.5, which has no `delete` permission:
  `read`, `write` and `deploy`).

NOTES:

* A destroy (or a replace) of an application, a database or a service keeps its Docker volumes:
  `delete_volumes` defaults to `false`. Set it to `true` to delete the data with the resource.

FEATURES:

* **Provider:** `TF_LOG=DEBUG` shows each request to Coolify (method, path, status, time; never the token or a body)

* **Server proxy:** `coolify_server_proxy` has `configuration`: the raw `docker-compose.yml` of the proxy. Coolify writes it to the server, and the proxy uses it at its next restart (`coolify_restart_proxy`). Needs the `deploy` permission and a validated server; read back only with `read:sensitive`

* **Actions:** `coolify_start`, `coolify_stop` and `coolify_restart` take `service_application_uuid` or `service_database_uuid` (with `service_uuid`) to start, stop or restart one container of a service

* **Migration:** `moved {}` blocks from the community providers `coolify-terraform/coolify` and `sierrajc/coolify`, and the guide "Migrate from the community providers"

* **Provider:** `endpoint`, `token` and `allow_insecure` settings with `COOLIFY_ENDPOINT`, `COOLIFY_TOKEN` and `COOLIFY_ALLOW_INSECURE` fallbacks
* **New Resource:** `coolify_project`
* **New Resource:** `coolify_private_key`
* **New Resource:** `coolify_project_environment`
* **New Resource:** `coolify_server`
* **New Resource:** `coolify_server_destination`
* **New Resource:** `coolify_application` (Docker image, public git repository, Dockerfile, deploy key, GitHub app and Gitea app sources; about 90 attributes; domains with ports; moves between environments in place; destroy options that keep volumes by default; `docker_compose_domains`; `force_domain_override`)
* **New Resource:** `coolify_postgresql`
* **New Resource:** `coolify_redis`
* **New Resource:** `coolify_mysql`
* **New Resource:** `coolify_mariadb`
* **New Resource:** `coolify_mongodb`
* **New Resource:** `coolify_keydb`
* **New Resource:** `coolify_dragonfly`
* **New Resource:** `coolify_clickhouse`
* **New Resource:** `coolify_sqlite`
* **New Resource:** `coolify_service` (one-click template or Docker Compose file; flags, `force_domain_override`, moves between environments in place, destroy options)
* **New Resource:** `coolify_application_env`
* **New Resource:** `coolify_database_env`
* **New Resource:** `coolify_service_env`
* **New Resource:** `coolify_team_env`
* **New Resource:** `coolify_project_env`
* **New Resource:** `coolify_project_environment_env`
* **New Resource:** `coolify_server_env`
* **New Resource:** `coolify_tag`
* **New Resource:** `coolify_application_scheduled_task`
* **New Resource:** `coolify_service_scheduled_task`
* **New Resource:** `coolify_s3_storage`
* **New Resource:** `coolify_github_app`
* **New Resource:** `coolify_gitlab_app`
* **New Resource:** `coolify_application_storage`
* **New Resource:** `coolify_database_storage`
* **New Resource:** `coolify_service_storage`
* **New Resource:** `coolify_application_storage_backup`
* **New Resource:** `coolify_database_storage_backup`
* **New Resource:** `coolify_service_storage_backup`
* **New Resource:** `coolify_cloud_token`
* **New Resource:** `coolify_cloud_init_script`
* **New Resource:** `coolify_database_backup`
* **New Resource:** `coolify_integration_token`
* **New Resource:** `coolify_application_dns`
* **New Resource:** `coolify_service_dns`
* **New Resource:** `coolify_notification_email`
* **New Resource:** `coolify_notification_discord`
* **New Resource:** `coolify_notification_slack`
* **New Resource:** `coolify_notification_telegram`
* **New Resource:** `coolify_notification_pushover`
* **New Resource:** `coolify_notification_webhook`
* **New Resource:** `coolify_team`
* **New Resource:** `coolify_setting_email`
* **New Resource:** `coolify_server_docker_cleanup`
* **New Resource:** `coolify_server_log_drain`
* **New Resource:** `coolify_server_sentinel`
* **New Resource:** `coolify_server_image_scanning`
* **New Resource:** `coolify_server_cloudflare_tunnel`
* **New Resource:** `coolify_server_proxy`
* **New Resource:** `coolify_server_registry`
* **New Resource:** `coolify_application_destination`
* **New Resource:** `coolify_service_application`
* **New Resource:** `coolify_service_database`
* **New Resource:** `coolify_application_secret_manager`
* **New Resource:** `coolify_service_secret_manager`
* **New Resource:** `coolify_database_secret_manager`
* **New Resource:** `coolify_hetzner_server`
* **New Resource:** `coolify_digitalocean_server`
* **New Resource:** `coolify_vultr_server`
* **New Resource:** `coolify_hostinger_server`
* **Tags:** a `tags` set on `coolify_application`, the database resources and `coolify_service`
* **New Data Source:** `coolify_project`
* **New Data Source:** `coolify_project_environment`
* **New Data Source:** `coolify_private_key`
* **New Data Source:** `coolify_server`
* **New Data Source:** `coolify_server_destination`
* **New Data Source:** `coolify_application`
* **New Data Source:** `coolify_database`
* **New Data Source:** `coolify_service`
* **New Data Source:** `coolify_s3_storage`
* **New Data Source:** `coolify_github_app`
* **New Data Source:** `coolify_gitlab_app`
* **New Data Source:** `coolify_gitea_app`
* **New Data Source:** `coolify_cloud_token`
* **New Data Source:** `coolify_cloud_init_script`
* **New Data Source:** `coolify_dns_zone`
* **New Data Source:** `coolify_application_secret_manager_keys`
* **New Data Source:** `coolify_service_secret_manager_keys`
* **New Data Source:** `coolify_database_secret_manager_keys`
* **New Data Source:** `coolify_hetzner_locations`
* **New Data Source:** `coolify_hetzner_server_types`
* **New Data Source:** `coolify_hetzner_images`
* **New Data Source:** `coolify_hetzner_ssh_keys`
* **New Data Source:** `coolify_hetzner_firewalls`
* **New Data Source:** `coolify_hetzner_networks`
* **New Data Source:** `coolify_digitalocean_regions`
* **New Data Source:** `coolify_digitalocean_sizes`
* **New Data Source:** `coolify_digitalocean_images`
* **New Data Source:** `coolify_digitalocean_ssh_keys`
* **New Data Source:** `coolify_vultr_regions`
* **New Data Source:** `coolify_vultr_plans`
* **New Data Source:** `coolify_vultr_operating_systems`
* **New Data Source:** `coolify_vultr_ssh_keys`
* **New Data Source:** `coolify_hostinger_data_centers`
* **New Data Source:** `coolify_hostinger_catalog`
* **New Data Source:** `coolify_hostinger_templates`
* **New Data Source:** `coolify_hostinger_ssh_keys`
* **New Data Source:** `coolify_hostinger_post_install_scripts`
* **New Data Source:** `coolify_team`
* **New Data Source:** `coolify_team_members`
* **New Data Source:** `coolify_destinations`
* **New Data Source:** `coolify_server_domains`
* **New Data Source:** `coolify_server_resources`
* **New Data Source:** `coolify_resources`
* **New Data Source:** `coolify_github_app_repositories`
* **New Data Source:** `coolify_github_app_branches`
* **New Action:** `coolify_deploy`
* **New Action:** `coolify_start`
* **New Action:** `coolify_stop`
* **New Action:** `coolify_restart`
* **New Action:** `coolify_validate_server`
* **New Action:** `coolify_validate_s3_storage`
* **New Action:** `coolify_validate_cloud_token`
* **New Action:** `coolify_run_database_backup`
* **New Action:** `coolify_run_scheduled_task`
* **New Action:** `coolify_run_docker_cleanup`
* **New Action:** `coolify_run_storage_backup`
* **New Action:** `coolify_restart_proxy`
* **New Action:** `coolify_sync_dns_zones`
* **New Action:** `coolify_import_secret_manager_keys`
