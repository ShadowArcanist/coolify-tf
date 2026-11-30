# Import an existing private key by its uuid (shown in the key URL in the Coolify UI).
# The first apply after the import sends private_key again, because Coolify does not return it.
terraform import coolify_private_key.example x8gk0g4
