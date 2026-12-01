# The team of the API token has exactly one set of webhook notification settings: the import ID is
# always "webhook". Coolify does not return the secrets: the configured ones are taken into the state.
terraform import coolify_notification_webhook.example webhook
