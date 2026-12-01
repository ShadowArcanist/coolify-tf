# The branches of a repository, read with a GitHub app (at most 30).
data "coolify_github_app_branches" "website" {
  github_app_id = data.coolify_github_app.company.id
  repository    = "my-org/website"
}

output "branch_names" {
  value = data.coolify_github_app_branches.website.branches[*].name
}
