# The users of the API token's team.
data "coolify_team_members" "all" {}

output "member_names" {
  value = data.coolify_team_members.all.members[*].name
}
