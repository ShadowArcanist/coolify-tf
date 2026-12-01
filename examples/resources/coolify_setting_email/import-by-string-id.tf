# The instance has exactly one set of email settings: the import ID is always "instance".
# Coolify does not return the secrets: the configured ones are taken into the state.
import {
  to = coolify_setting_email.this
  id = "instance"
}
