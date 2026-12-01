# Import a server that Coolify bought at the cloud by its uuid. Coolify does not return the cloud
# token, the private key or the machine fields: the configured ones are taken as they are, without
# a new machine.
import {
  to = coolify_digitalocean_server.web
  id = "x8gk0g4"
}
