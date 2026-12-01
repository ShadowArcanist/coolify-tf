# Import an existing storage by its uuid (shown in the storage URL in the Coolify UI).
# The first apply after the import sends key and secret again, because Coolify does not return them.
import {
  to = coolify_s3_storage.backups
  id = "og888os"
}
