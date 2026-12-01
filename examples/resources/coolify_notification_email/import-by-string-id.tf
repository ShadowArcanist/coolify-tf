# The team of the API token has exactly one set of email notification settings: the import ID is
# always "email". Coolify does not return the secrets: the configured ones are taken into the state.
import {
  to = coolify_notification_email.example
  id = "email"
}
