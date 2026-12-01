# The instance has exactly one set of email settings: the import ID is always "instance".
# Coolify does not return the secrets: the configured ones are taken into the state.
terraform import coolify_setting_email.this instance
