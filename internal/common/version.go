package common

import (
	"context"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// RequireVersion adds an error when the Coolify instance runs a version older than minimum, the first
// version that has item (e.g. "coolify_tag"). The Configure method of a resource, data source or
// action calls it, so Terraform stops at plan time instead of failing at apply with HTTP 404.
// c is nil before the provider is configured; then there is nothing to check.
func RequireVersion(ctx context.Context, c *client.Client, item, minimum string, diags *diag.Diagnostics) {
	if c == nil {
		return
	}
	if msg := c.NeedsVersion(ctx, item, minimum); msg != "" {
		diags.AddError("Coolify version too old", msg)
	}
}
