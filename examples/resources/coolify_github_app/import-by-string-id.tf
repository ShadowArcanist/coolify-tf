# Import an existing GitHub app by its numeric id (the "id" in GET /api/v1/github-apps).
# The first apply after the import sends the secrets and private_key_uuid again, because Coolify
# does not return them.
import {
  to = coolify_github_app.example
  id = "3"
}
