# A key added in the Coolify UI; the data source gives its public key, never the private key.
data "coolify_private_key" "deploy" {
  name = "deploy-key"
}

output "deploy_public_key" {
  value = data.coolify_private_key.deploy.public_key
}
