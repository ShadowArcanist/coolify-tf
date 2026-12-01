# Import an existing GitLab app by its numeric id (the "id" in GET /api/v1/gitlab-apps).
# The first apply after the import sends the configured secrets again, because Coolify does not
# return them.
import {
  to = coolify_gitlab_app.example
  id = "2"
}
