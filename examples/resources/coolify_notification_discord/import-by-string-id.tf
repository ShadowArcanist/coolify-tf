# The team of the API token has exactly one set of discord notification settings: the import ID is
# always "discord". Coolify does not return the secrets: the configured ones are taken into the state.
import {
  to = coolify_notification_discord.example
  id = "discord"
}
