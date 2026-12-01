# The OAuth application of a self-hosted GitLab. Pass the secret in as an ephemeral variable:
# with client_secret_wo, Terraform never stores it in the plan or the state.
variable "gitlab_client_secret" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_gitlab_app" "example" {
  name         = "gitlab"
  html_url     = "https://gitlab.example.com"
  group_name   = "platform"
  client_id    = "0123456789abcdef"
  redirect_uri = "https://coolify.example.com/source/gitlab/callback"

  client_secret_wo         = var.gitlab_client_secret
  client_secret_wo_version = 1 # change it to send a new secret
}
