package common

import (
	"fmt"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

// FindByName returns the one item called name, or a message for the user when there is none or
// more than one. Names are not unique in Coolify: the message lists the uuids to choose from.
func FindByName[T any](items []T, nameOf, uuidOf func(T) string, name, kind string) (T, string) {
	var matches []T
	for _, item := range items {
		if nameOf(item) == name {
			matches = append(matches, item)
		}
	}
	var none T
	switch len(matches) {
	case 0:
		return none, fmt.Sprintf("Coolify has no %s named %q.", kind, name)
	case 1:
		return matches[0], ""
	}
	uuids := make([]string, len(matches))
	for i, m := range matches {
		uuids[i] = uuidOf(m)
	}
	return none, fmt.Sprintf("Coolify has %d %ss named %q (uuids %s). Use uuid to choose one.", len(matches), kind, name, strings.Join(uuids, ", "))
}

// ConfigureDataSource returns the API client that the provider's Configure made. It is nil
// before the provider is configured (e.g. during validation).
func ConfigureDataSource(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.Client {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. Please report this issue.", req.ProviderData))
	}
	return c
}

// LimitsDataSourceAttribute is the limits object of a data source: the same values as
// LimitsAttribute of the resources, read only. LimitsState fills it.
func LimitsDataSourceAttribute() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "Resource limits of the container, as Docker takes them. `0` means no limit.",
		Computed:            true,
		Attributes: map[string]schema.Attribute{
			"memory":             schema.StringAttribute{MarkdownDescription: "Memory limit, e.g. `512m`.", Computed: true},
			"memory_swap":        schema.StringAttribute{MarkdownDescription: "Memory plus swap limit.", Computed: true},
			"memory_swappiness":  schema.Int64Attribute{MarkdownDescription: "Swappiness, 0 to 100.", Computed: true},
			"memory_reservation": schema.StringAttribute{MarkdownDescription: "Soft memory limit.", Computed: true},
			"cpus":               schema.StringAttribute{MarkdownDescription: "Number of CPUs, e.g. `1.5`.", Computed: true},
			"cpuset":             schema.StringAttribute{MarkdownDescription: "CPUs that the container may use, e.g. `0-1`.", Computed: true},
			"cpu_shares":         schema.Int64Attribute{MarkdownDescription: "Relative CPU weight, e.g. `1024`.", Computed: true},
		},
	}
}
