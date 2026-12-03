terraform {
  required_providers {
    coolify = {
      source  = "coollabsio/coolify"
      version = "~> 0.1.0"
    }
  }
}

# The endpoint and token can also be set with the COOLIFY_ENDPOINT and
# COOLIFY_TOKEN environment variables. Prefer the environment variable for the
# token so it never ends up in your configuration files.
provider "coolify" {
  endpoint = "https://coolify.example.com/api/v1"
}
