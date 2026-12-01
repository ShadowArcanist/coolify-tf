package application

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Unexported functions that the tests (package application_test) use.
var (
	NormalizedGitRepository = normalizedGitRepository
	DerefString             = derefString
	SecretNames             = func() []string {
		var out []string
		for _, s := range appSecrets {
			out = append(out, s.name)
		}
		return out
	}
	FieldNames = func() []string {
		var out []string
		for _, f := range appFields {
			out = append(out, f.name)
		}
		return out
	}
)

var (
	SplitPort    = splitPort
	DomainsState = domainsState
)

// ValidDomains tells whether the validator of domains accepts the list.
func ValidDomains(domains ...string) bool {
	l, _ := types.ListValueFrom(context.Background(), types.StringType, domains)
	resp := &validator.ListResponse{}
	domainsValidator{}.ValidateList(context.Background(), validator.ListRequest{Path: path.Root("domains"), ConfigValue: l}, resp)
	return !resp.Diagnostics.HasError()
}
