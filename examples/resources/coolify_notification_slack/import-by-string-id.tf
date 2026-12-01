# The team of the API token has exactly one set of slack notification settings: the import ID is
# always "slack". Coolify does not return the secrets: the configured ones are taken into the state.
import {
  to = coolify_notification_slack.example
  id = "slack"
}
