# A GitLab app added in the Coolify UI.
data "coolify_gitlab_app" "company" {
  name = "gitlab"
}

output "gitlab_api_url" {
  value = data.coolify_gitlab_app.company.api_url
}
