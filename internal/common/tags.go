package common

import (
	"context"
	"net/url"
	"slices"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Applications, databases and services have tags. Create takes them in the body (Coolify only adds
// tags there, also on update), so changes go through POST and DELETE /<kind>/{uuid}/tags.

// TagsAttribute is the tags set; kind is "application", "database" or "service".
func TagsAttribute(kind string) schema.SetAttribute {
	return schema.SetAttribute{
		MarkdownDescription: "Names of the tags of the " + kind + " (lower case, 2 to 255 characters, without `<`). " +
			"Coolify creates a missing tag and keeps it when it is removed from the " + kind + "; use `coolify_tag` to own a tag. " +
			"Tags added outside Terraform are removed on the next apply. Omit it for no tags (an empty set is not allowed).",
		Optional:    true,
		ElementType: types.StringType,
		Validators:  []validator.Set{setvalidator.SizeAtLeast(1), setvalidator.ValueStringsAre(TagName()...)},
	}
}

// TagNames returns the names of a known tags set; nil when it is null.
func TagNames(ctx context.Context, tags types.Set, diags *diag.Diagnostics) []string {
	if tags.IsNull() || tags.IsUnknown() {
		return nil
	}
	var names []string
	diags.Append(tags.ElementsAs(ctx, &names, false)...)
	return names
}

// ResourcePath is the API path of an application, database or service, e.g. /applications/{uuid}.
func ResourcePath(kind, uuid string) string {
	return "/" + kind + "s/" + url.PathEscape(uuid)
}

// ReadTags returns the tags of the resource for the state: null when it has none.
func ReadTags(ctx context.Context, c *client.Client, path string, diags *diag.Diagnostics) types.Set {
	tags, err := c.ListResourceTags(ctx, path)
	if err != nil {
		diags.AddError("Error reading tags", err.Error())
		return types.SetNull(types.StringType)
	}
	if len(tags) == 0 {
		return types.SetNull(types.StringType)
	}
	names := make([]string, 0, len(tags))
	for _, t := range tags {
		names = append(names, t.Name)
	}
	v, d := types.SetValueFrom(ctx, types.StringType, names)
	diags.Append(d...)
	return v
}

// SyncTags gives the resource exactly the planned tags: it adds the missing ones and removes the others.
func SyncTags(ctx context.Context, c *client.Client, path string, plan types.Set, diags *diag.Diagnostics) {
	want := TagNames(ctx, plan, diags)
	current, err := c.ListResourceTags(ctx, path)
	if err != nil {
		diags.AddError("Error reading tags", err.Error())
		return
	}
	var add []string
	for _, name := range want {
		if !slices.ContainsFunc(current, func(t client.Tag) bool { return t.Name == name }) {
			add = append(add, name)
		}
	}
	if len(add) > 0 {
		if err := c.AddResourceTags(ctx, path, add); err != nil {
			diags.AddError("Error adding tags", err.Error())
			return
		}
	}
	for _, t := range current {
		if slices.Contains(want, t.Name) {
			continue
		}
		if err := c.RemoveResourceTag(ctx, path, t.UUID); err != nil && !client.IsNotFound(err) {
			diags.AddError("Error removing tag "+t.Name, err.Error())
			return
		}
	}
}
