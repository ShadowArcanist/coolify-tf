resource "coolify_team_env" "example" {
  key     = "SENTRY_DSN"
  value   = "https://key@sentry.example.com/1"
  comment = "Use as {{team.SENTRY_DSN}}"
}
