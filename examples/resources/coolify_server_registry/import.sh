# Import an existing login by "<server_uuid>/<registry>". The first apply after the import logs
# in again, because Coolify does not return the password.
terraform import coolify_server_registry.ghcr og888os/ghcr.io
