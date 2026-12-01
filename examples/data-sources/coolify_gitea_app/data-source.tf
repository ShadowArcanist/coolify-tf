# A Gitea app added in the Coolify UI (the Coolify API cannot create Gitea apps).
data "coolify_gitea_app" "company" {
  name = "gitea"
}

output "gitea_app_uuid" {
  value = data.coolify_gitea_app.company.uuid
}
