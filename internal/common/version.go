package common

import (
	"context"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
)

// RequireVersion adds an error when the Coolify instance runs a version older than minimum, the
// first version that has item (e.g. "coolify_tag"). The Configure method of a resource, data
// source or action calls it, so Terraform stops at plan time instead of failing at apply with
// HTTP 404. c is nil before the provider is configured; then there is nothing to check.
func RequireVersion(ctx context.Context, c *client.Client, item, minimum string, diags *diag.Diagnostics) {
	if c == nil {
		return
	}
	if msg := c.NeedsVersion(ctx, item, minimum); msg != "" {
		diags.AddError("Coolify version too old", msg)
	}
}

// VersionedAttribute is a top-level attribute that needs a newer Coolify than
// client.MinimumVersion.
type VersionedAttribute struct {
	Name    string
	Minimum string
	// Needs says whether the configured value needs Minimum (e.g. only true, or only some forms of
	// a string). When nil, every value that is set does.
	Needs func(attr.Value) bool
}

// RequireAttributeVersions adds an attribute error for each attribute of the configuration that
// needs a newer Coolify than the instance runs. ModifyPlan calls it; on destroy the configuration
// is null and there is nothing to check. Unknown values are checked again at apply.
func RequireAttributeVersions(ctx context.Context, c *client.Client, typeName string, config tfsdk.Config,
	attrs []VersionedAttribute, diags *diag.Diagnostics) {
	if c == nil || config.Raw.IsNull() {
		return
	}
	values := ValuesFrom(ctx, config.Get, diags)
	for _, a := range attrs {
		v, ok := values[a.Name]
		if !ok || v.IsNull() || v.IsUnknown() || (a.Needs != nil && !a.Needs(v)) {
			continue
		}
		if msg := c.NeedsVersion(ctx, typeName+"."+a.Name, a.Minimum); msg != "" {
			diags.AddAttributeError(path.Root(a.Name), "Coolify version too old", msg)
		}
	}
}
