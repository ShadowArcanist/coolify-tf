package provider

import (
	"fmt"
	"strings"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
)

// findByName returns the one item called name, or a message for the user when there is none or
// more than one. Names are not unique in Coolify: the message lists the uuids to choose from.
func findByName[T any](items []T, nameOf, uuidOf func(T) string, name, kind string) (T, string) {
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

// configureDataSource returns the API client that the provider's Configure made. It is nil
// before the provider is configured (e.g. during validation).
func configureDataSource(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.Client {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. Please report this issue.", req.ProviderData))
	}
	return c
}
