# The database reads its secrets from the Doppler config "prd" of the project "billing" (a Doppler
# service account token, dp.sa.).
resource "coolify_database_secret_manager" "billing" {
  database_uuid          = coolify_postgresql.billing.uuid
  integration_token_uuid = coolify_integration_token.doppler.uuid
  doppler = {
    project = "billing"
    config  = "prd"
  }
}

# A Doppler service token (dp.st.) reads the config it was made for: no doppler settings.
resource "coolify_database_secret_manager" "cache" {
  database_uuid          = coolify_redis.cache.uuid
  integration_token_uuid = coolify_integration_token.doppler_cache.uuid
}
