# The repositories that the installation of a GitHub app can access.
data "coolify_github_app_repositories" "company" {
  github_app_id = data.coolify_github_app.company.id
}

output "private_repositories" {
  value = [for r in data.coolify_github_app_repositories.company.repositories : r.full_name if r.private]
}
