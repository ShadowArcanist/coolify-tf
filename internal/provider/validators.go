package provider

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// trimmed refuses a value that starts or ends with whitespace. Coolify trims every string it
// receives (Laravel's TrimStrings middleware), so it would store a value that is not the
// configured one and Terraform would fail with "Provider produced inconsistent result".
func trimmed() validator.String {
	return stringvalidator.RegexMatches(regexp.MustCompile(`^(\S(?s:.*\S)?)?$`),
		"must not start or end with whitespace, because Coolify removes it")
}
