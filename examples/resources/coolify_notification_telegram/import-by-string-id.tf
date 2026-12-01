# The team of the API token has exactly one set of telegram notification settings: the import ID is
# always "telegram". Coolify does not return the secrets: the configured ones are taken into the state.
import {
  to = coolify_notification_telegram.example
  id = "telegram"
}
