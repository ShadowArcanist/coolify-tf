# Import an existing cloud-init script by its uuid.
# The first apply after the import sends the script again, because Coolify does not return it.
import {
  to = coolify_cloud_init_script.example
  id = "x8gk0g4"
}
