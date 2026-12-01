# Import an existing login by "<server_uuid>/<registry>". The first apply after the import logs
# in again, because Coolify does not return the password.
import {
  to = coolify_server_registry.ghcr
  id = "og888os/ghcr.io"
}
