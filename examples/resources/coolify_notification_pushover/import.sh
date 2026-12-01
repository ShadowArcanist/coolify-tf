# The team of the API token has exactly one set of pushover notification settings: the import ID is
# always "pushover". Coolify does not return the secrets: the configured ones are taken into the state.
terraform import coolify_notification_pushover.example pushover
