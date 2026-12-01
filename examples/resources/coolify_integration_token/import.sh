# Import an existing token by its uuid.
# The first apply after the import sends the token again, because Coolify never returns it.
terraform import coolify_integration_token.cloudflare og888os
