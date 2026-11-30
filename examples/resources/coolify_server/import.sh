# Import an existing server by its uuid (shown in the server URL in the Coolify UI), e.g. the
# "localhost" server that Coolify runs on. Coolify does not return private_key_uuid: the first
# apply after the import sends it again.
terraform import coolify_server.example ws8wkkg
