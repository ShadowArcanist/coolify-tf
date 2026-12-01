// Package secretmanager holds the secret manager source of an application, service or database
// (coolify_application_secret_manager, coolify_service_secret_manager,
// coolify_database_secret_manager): a link to a Doppler, Infisical or Vault coolify_integration_token,
// from which Coolify resolves {{vault.KEY}} in environment variables at each deployment. The
// coolify_<kind>_secret_manager_keys data sources list the key names of the linked source.
package secretmanager
