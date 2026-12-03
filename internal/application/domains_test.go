package application_test

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestAccApplication_domainPorts(t *testing.T) {
	tfresource.Test(t, testApplicationDomainPorts(t, nil))
}
func TestAccApplication_noDomain(t *testing.T) { tfresource.Test(t, testApplicationNoDomain(t)) }
func TestAccApplication_noindex(t *testing.T)  { tfresource.Test(t, testApplicationNoindex(t)) }

// TestApplication_domainPorts also checks the ports that Coolify keeps (the API never returns them).
func TestApplication_domainPorts(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationDomainPorts(t, emu))
}

func TestApplication_noDomain(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationNoDomain(t))
}

func TestApplication_noindex(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationNoindex(t))
}

var tfjsonpathUUID = tfjsonpath.New("uuid")

// hclList is the HCL list of the strings.
func hclList(items ...string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = fmt.Sprintf("%q", item)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func domainList(domains ...string) knownvalue.Check {
	var checks []knownvalue.Check
	for _, d := range domains {
		checks = append(checks, knownvalue.StringExact(d))
	}
	return knownvalue.ListExact(checks)
}

// testApplicationDomainPorts: a domain with a port keeps its configured form in the state; a new
// port and a removed port update in place. With emu, the ports that Coolify keeps are checked too.
func testApplicationDomainPorts(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	project, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	a, b := fmt.Sprintf("https://%s.example.com", name), fmt.Sprintf("https://%s-api.example.com", name)
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(action plancheck.ResourceActionType, ports map[string]any, domains ...string) tfresource.TestStep {
		s := fieldStep(t, acctest.ApplicationConfig(project, acctest.NginxBlock("")+"  domains = "+hclList(domains...)+"\n"), action,
			sameUUID.AddStateValue(applicationAddr, tfjsonpathUUID), map[string]knownvalue.Check{"domains": domainList(domains...)}, nil)
		if emu != nil {
			s.Check = tfresource.ComposeTestCheckFunc(s.Check, func(st *terraform.State) error {
				got := emu.ApplicationPortOverrides(st.RootModule().Resources[applicationAddr].Primary.Attributes["uuid"])
				if !maps.Equal(got, ports) {
					return fmt.Errorf("Coolify keeps the ports %v, want %v", got, ports)
				}
				return nil
			})
		}
		return s
	}
	return applicationCase(t,
		step(plancheck.ResourceActionCreate, map[string]any{a: 3000}, a+":3000", b),
		step(plancheck.ResourceActionUpdate, map[string]any{a: 4000, b: 8080}, a+":4000", b+":8080"),
		// Without the ports: the provider clears the domains first, or Coolify would keep them.
		step(plancheck.ResourceActionUpdate, nil, a, b),
	)
}

// testApplicationNoDomain: autogenerate_domain = false gives an application without a domain;
// removing the domains later removes them in Coolify.
func testApplicationNoDomain(t *testing.T) tfresource.TestCase {
	project, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	domain := fmt.Sprintf("https://%s.example.com", name)
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(body string, action plancheck.ResourceActionType, domains knownvalue.Check) tfresource.TestStep {
		return fieldStep(t, acctest.ApplicationConfig(project, acctest.NginxBlock("")+"  autogenerate_domain = false\n"+body), action,
			sameUUID.AddStateValue(applicationAddr, tfjsonpathUUID), map[string]knownvalue.Check{"domains": domains}, nil)
	}
	return applicationCase(t,
		step("", plancheck.ResourceActionCreate, knownvalue.Null()),
		step(fmt.Sprintf("  domains = [%q]\n", domain), plancheck.ResourceActionUpdate, domainList(domain)),
		step("", plancheck.ResourceActionUpdate, knownvalue.Null()),
	)
}

// testApplicationNoindex: noindex_domains is a subset of the domains; removing it clears it.
func testApplicationNoindex(t *testing.T) tfresource.TestCase {
	project, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	a, b := fmt.Sprintf("https://%s.example.com", name), fmt.Sprintf("https://%s-staging.example.com", name)
	domains := fmt.Sprintf("  domains = [%q, %q]\n", a+":3000", b)
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(body string, action plancheck.ResourceActionType, noindex knownvalue.Check) tfresource.TestStep {
		return fieldStep(t, acctest.ApplicationConfig(project, acctest.NginxBlock("")+domains+body), action,
			sameUUID.AddStateValue(applicationAddr, tfjsonpathUUID), map[string]knownvalue.Check{"noindex_domains": noindex}, nil)
	}
	return applicationCase(t,
		step(fmt.Sprintf("  noindex_domains = [%q]\n", a), plancheck.ResourceActionCreate, knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact(a)})),
		step(fmt.Sprintf("  noindex_domains = [%q, %q]\n", a, b), plancheck.ResourceActionUpdate,
			knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact(a), knownvalue.StringExact(b)})),
		step("", plancheck.ResourceActionUpdate, knownvalue.Null()),
	)
}
