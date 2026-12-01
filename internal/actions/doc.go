// Package actions holds the provider's Terraform actions: operations that do something once
// (deploy, start, stop, restart, validate) instead of managing an object. Terraform (>= 1.14) runs
// them only when the user asks: `terraform apply -invoke=action.coolify_deploy.<name>` or an
// `action_trigger` in a resource's lifecycle block. Resources never deploy as a side effect.
package actions
