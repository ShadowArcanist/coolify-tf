# Import an existing cloud-init script by its uuid.
# The first apply after the import sends the script again, because Coolify does not return it.
terraform import coolify_cloud_init_script.example x8gk0g4
