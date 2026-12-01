# A GitHub app added in the Coolify UI.
data "coolify_github_app" "company" {
  name = "my-coolify-app"
}

# Coolify's public GitHub source (public repositories only).
data "coolify_github_app" "public" {
  id = 0
}

output "github_app_uuid" {
  value = data.coolify_github_app.company.uuid
}
