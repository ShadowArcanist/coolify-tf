package dns_test

import (
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/dns"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The DNS record tests run the same cases for both kinds: TestAcc<Kind>DNS_<case> against a real
// Coolify, Test<Kind>DNS_<case> against the Coolify emulator. Each config creates the parent with a
// domain tfacc-<random>.<zone> (an application from a Docker image, never deployed, or the
// it-tools service), a Cloudflare token and the record. Coolify creates the record at Cloudflare,
// so the real runs need a Cloudflare token and zone (acctest.CloudflareTarget) and a public address
// of the localhost server; CI has neither and skips them, except _validation.

// dnsType describes one DNS record resource for the shared cases.
type dnsType struct {
	name       string                               // resource type without coolify_
	parentAttr string                               // e.g. application_uuid
	parentType string                               // e.g. coolify_application
	path       string                               // API path of the parent, %s for its uuid
	parent     func(prefix, hostname string) string // config of the parent "test" with the domain
	newRes     func() resource.Resource
	// removeDomain gives the parent another domain through the API.
	removeDomain func(t *testing.T, uuid, hostname string) error
}

var (
	applicationDNSType = dnsType{
		name: "application_dns", parentAttr: "application_uuid", parentType: "coolify_application", path: "/applications/%s",
		parent: func(p, hostname string) string {
			return acctest.ApplicationConfig(p, acctest.NginxBlock("")+fmt.Sprintf("  domains = [%q]\n", "http://"+hostname)+tokenFirst)
		},
		newRes: dns.NewApplicationDNSResource,
		removeDomain: func(t *testing.T, uuid, hostname string) error {
			domains := "http://other-" + hostname
			return acctest.Client(t).UpdateApplication(t.Context(), uuid, client.UpdateApplicationRequest{
				ApplicationFields: client.ApplicationFields{Domains: &domains}})
		},
	}
	serviceDNSType = dnsType{
		name: "service_dns", parentAttr: "service_uuid", parentType: "coolify_service", path: "/services/%s",
		parent: func(p, hostname string) string {
			return acctest.ServiceConfig(p, fmt.Sprintf("  type = \"it-tools\"\n  urls = {\n    it-tools = %q\n  }\n", "http://"+hostname)+tokenFirst)
		},
		newRes: dns.NewServiceDNSResource,
		removeDomain: func(t *testing.T, uuid, hostname string) error {
			return acctest.Client(t).UpdateService(t.Context(), uuid, client.UpdateServiceRequest{
				URLs: []client.ServiceURL{{Name: "it-tools", URL: "http://other-" + hostname}}})
		},
	}
)

// tokenFirst makes the parent depend on the token, so a destroy deletes the parent (and Coolify
// releases its records) before the token, which Coolify refuses to delete while it manages records.
const tokenFirst = "  depends_on = [coolify_integration_token.test]\n"

func (k dnsType) addr() string { return "coolify_" + k.name + ".test" }

// target is one run of a case: the names and the Cloudflare token.
type target struct {
	prefix, hostname, token string
}

func newTarget(t *testing.T) target {
	token, zone := acctest.CloudflareTarget(t)
	prefix := tfacctest.RandomWithPrefix("tfacc")
	return target{prefix: prefix, hostname: prefix + "." + zone, token: token}
}

// config is the parent with the domain and the token and record of records.
func (k dnsType) config(tg target, body string) string {
	return k.parent(tg.prefix, tg.hostname) + k.records(tg, body)
}

// records is the token (without automatic DNS, so Coolify does not create the record on its own) and
// the record "test" with the attribute lines in body.
func (k dnsType) records(tg target, body string) string {
	return fmt.Sprintf(`
resource "coolify_integration_token" "test" {
  type          = "cloudflare"
  name          = %q
  token         = %q
  automatic_dns = false
}

resource "coolify_%s" "test" {
  %s = %s.test.uuid
  hostname = %q
%s
}
`, tg.prefix, tg.token, k.name, k.parentAttr, k.parentType, tg.hostname, body)
}

func (k dnsType) parentPath(attrs map[string]string) string {
	return fmt.Sprintf(k.path, url.PathEscape(attrs[k.parentAttr]))
}

func (k dnsType) testCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             k.checkDestroyed(t),
		Steps:                    steps,
	}
}

func emulatorTest(t *testing.T, k dnsType, testCase func(*testing.T, dnsType) tfresource.TestCase) {
	t.Helper()
	acctest.NewCloudflareTestEmulator(t)
	tfresource.UnitTest(t, testCase(t, k))
}

func TestAccApplicationDNS_basic(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testDNSBasic(t, applicationDNSType))
}
func TestAccApplicationDNS_update(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testDNSUpdate(t, applicationDNSType))
}
func TestAccApplicationDNS_replace(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testDNSReplace(t, applicationDNSType))
}
func TestAccApplicationDNS_import(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testDNSImport(t, applicationDNSType))
}
func TestAccApplicationDNS_disappears(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testDNSDisappears(t, applicationDNSType))
}
func TestAccApplicationDNS_validation(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testDNSValidation(t, applicationDNSType))
}
func TestAccApplicationDNS_errors(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testDNSErrors(t, applicationDNSType))
}
func TestAccServiceDNS_basic(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")
	tfresource.Test(t, testDNSBasic(t, serviceDNSType))
}
func TestAccServiceDNS_update(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")
	tfresource.Test(t, testDNSUpdate(t, serviceDNSType))
}
func TestAccServiceDNS_replace(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testDNSReplace(t, serviceDNSType))
}
func TestAccServiceDNS_import(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")
	tfresource.Test(t, testDNSImport(t, serviceDNSType))
}
func TestAccServiceDNS_disappears(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testDNSDisappears(t, serviceDNSType))
}
func TestAccServiceDNS_validation(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testDNSValidation(t, serviceDNSType))
}
func TestAccServiceDNS_errors(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")
	tfresource.Test(t, testDNSErrors(t, serviceDNSType))
}

func TestApplicationDNS_basic(t *testing.T)  { emulatorTest(t, applicationDNSType, testDNSBasic) }
func TestApplicationDNS_update(t *testing.T) { emulatorTest(t, applicationDNSType, testDNSUpdate) }
func TestApplicationDNS_replace(t *testing.T) {
	emulatorTest(t, applicationDNSType, testDNSReplace)
}
func TestApplicationDNS_import(t *testing.T) { emulatorTest(t, applicationDNSType, testDNSImport) }
func TestApplicationDNS_disappears(t *testing.T) {
	emulatorTest(t, applicationDNSType, testDNSDisappears)
}
func TestApplicationDNS_validation(t *testing.T) {
	acctest.NewCloudflareTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testDNSValidation(t, applicationDNSType))
}
func TestApplicationDNS_errors(t *testing.T) {
	acctest.NewCloudflareTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testDNSErrors(t, applicationDNSType))
}
func TestServiceDNS_basic(t *testing.T)   { emulatorTest(t, serviceDNSType, testDNSBasic) }
func TestServiceDNS_update(t *testing.T)  { emulatorTest(t, serviceDNSType, testDNSUpdate) }
func TestServiceDNS_replace(t *testing.T) { emulatorTest(t, serviceDNSType, testDNSReplace) }
func TestServiceDNS_import(t *testing.T)  { emulatorTest(t, serviceDNSType, testDNSImport) }
func TestServiceDNS_disappears(t *testing.T) {
	emulatorTest(t, serviceDNSType, testDNSDisappears)
}
func TestServiceDNS_validation(t *testing.T) {
	acctest.NewCloudflareTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testDNSValidation(t, serviceDNSType))
}
func TestServiceDNS_errors(t *testing.T) {
	acctest.NewCloudflareTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testDNSErrors(t, serviceDNSType))
}

// TestDNS_replaceSchema: everything but replace_existing_record creates a new record.
func TestDNS_replaceSchema(t *testing.T) {
	for _, k := range []dnsType{applicationDNSType, serviceDNSType} {
		t.Run(k.name, func(t *testing.T) {
			acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, k.newRes()), k.parentAttr, "hostname", "integration_token_uuid", "address")
		})
	}
}

// TestApplicationDNS_conflict: a record at Cloudflare that Coolify does not manage stops the create
// until replace_existing_record is set; the replaced record is not owned. Emulator only: the test
// cannot create a foreign record at Cloudflare.
func TestApplicationDNS_conflict(t *testing.T) {
	emu := acctest.NewCloudflareTestEmulator(t)
	emu.ExpectRejections = true
	k := applicationDNSType
	tg := newTarget(t)
	emu.AddCloudflareRecord(tg.hostname, "198.51.100.7")
	tfresource.UnitTest(t, k.testCase(t,
		tfresource.TestStep{
			Config:      k.config(tg, ""),
			ExpectError: regexp.MustCompile(`HTTP 409: DNS record already\s+points to 198\.51\.100\.7\.[\s\S]*replace_existing_record\s+=\s+true`),
		},
		tfresource.TestStep{
			Config: k.config(tg, "  replace_existing_record = true\n"),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("owned"), knownvalue.Bool(false)),
				statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("address"), knownvalue.StringExact("203.0.113.10")),
			},
			Check: func(*terraform.State) error {
				if got := emu.CloudflareRecords(tg.hostname); !slices.Equal(got, []string{"203.0.113.10"}) {
					return fmt.Errorf("Cloudflare has %v, want the replaced record only", got)
				}
				return nil
			},
		},
	))
}

// TestApplicationDNS_destroyReleases: a destroy while the application still uses the domain keeps
// the record (with a warning), and Coolify deletes the record it created when the domain is removed.
func TestApplicationDNS_destroyReleases(t *testing.T) {
	emu := acctest.NewCloudflareTestEmulator(t)
	k := applicationDNSType
	tg := newTarget(t)
	appOnly := k.parent(tg.prefix, tg.hostname) + fmt.Sprintf(`
resource "coolify_integration_token" "test" {
  type          = "cloudflare"
  name          = %q
  token         = %q
  automatic_dns = false
}
`, tg.prefix, tg.token)
	tfresource.UnitTest(t, k.testCase(t,
		tfresource.TestStep{Config: k.config(tg, "")},
		tfresource.TestStep{
			Config: appOnly,
			Check: func(*terraform.State) error {
				if got := emu.CloudflareRecords(tg.hostname); len(got) != 1 {
					return fmt.Errorf("Cloudflare has %v, want the kept record", got)
				}
				return nil
			},
		},
		tfresource.TestStep{
			Config: appOnly,
			Check: func(s *terraform.State) error {
				if err := k.removeDomain(t, s.RootModule().Resources["coolify_application.test"].Primary.Attributes["uuid"], tg.hostname); err != nil {
					return err
				}
				// Coolify releases the record of a removed domain in the background; the emulator on the next DNS request.
				if _, err := acctest.Client(t).ListDNSZones(t.Context()); err != nil {
					return err
				}
				if got := emu.CloudflareRecords(tg.hostname); len(got) != 0 {
					return fmt.Errorf("Cloudflare has %v, want no record after the domain was removed", got)
				}
				return nil
			},
			ExpectNonEmptyPlan: true,
		},
	))
}

// testDNSBasic: create the record with Coolify's defaults (the server's first public address, the
// only token of the zone), read back, no changes on the second plan.
func testDNSBasic(t *testing.T, k dnsType) tfresource.TestCase {
	tg := newTarget(t)
	var address, recordType knownvalue.Check = knownvalue.NotNull(), knownvalue.NotNull()
	if addresses := acctest.DNSAddresses(); len(addresses) > 0 {
		address, recordType = knownvalue.StringExact(addresses[0]), knownvalue.StringExact(typeOf(addresses[0]))
	}
	return k.testCase(t, tfresource.TestStep{
		Config: k.config(tg, ""),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), plancheck.ResourceActionCreate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("uuid"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("hostname"), knownvalue.StringExact(tg.hostname)),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("address"), address),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("type"), recordType),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("owned"), knownvalue.Bool(true)),
			statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("replace_existing_record"), knownvalue.Bool(false)),
			statecheck.CompareValuePairs(k.addr(), tfjsonpath.New("integration_token_uuid"),
				"coolify_integration_token.test", tfjsonpath.New("uuid"), compare.ValuesSame()),
		},
		Check: testCheckDNSMatchesAPI(t, k),
	})
}

// testDNSUpdate: replace_existing_record is the only attribute that changes in place.
func testDNSUpdate(t *testing.T, k dnsType) tfresource.TestCase {
	tg := newTarget(t)
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(body string, action plancheck.ResourceActionType, replace bool) tfresource.TestStep {
		return tfresource.TestStep{
			Config: k.config(tg, body),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{sameUUID.AddStateValue(k.addr(), tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("replace_existing_record"), knownvalue.Bool(replace))},
			Check: testCheckDNSMatchesAPI(t, k),
		}
	}
	return k.testCase(t,
		step("", plancheck.ResourceActionCreate, false),
		// The configured token and address are the ones Coolify chose: no change.
		step("  integration_token_uuid = coolify_integration_token.test.uuid\n  replace_existing_record = true\n",
			plancheck.ResourceActionUpdate, true),
		step("", plancheck.ResourceActionUpdate, false),
	)
}

// testDNSReplace: another address (the server's other public address) is another record. The
// destroy keeps the old record, because the parent still uses the domain.
func testDNSReplace(t *testing.T, k dnsType) tfresource.TestCase {
	addresses := acctest.DNSAddresses()
	if len(addresses) < 2 {
		t.Skipf("%s needs a public IPv4 and IPv6 address of the localhost server", acctest.EnvTestDNSAddresses)
	}
	tg := newTarget(t)
	return k.testCase(t,
		tfresource.TestStep{Config: k.config(tg, fmt.Sprintf("  address = %q\n", addresses[0]))},
		tfresource.TestStep{
			Config: k.config(tg, fmt.Sprintf("  address = %q\n", addresses[1])),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), plancheck.ResourceActionDestroyBeforeCreate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("address"), knownvalue.StringExact(addresses[1])),
				statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("type"), knownvalue.StringExact(typeOf(addresses[1]))),
			},
			Check: testCheckDNSMatchesAPI(t, k),
		},
	)
}

// testDNSImport: import by "<parent_uuid>/<hostname>" gives the same state.
func testDNSImport(t *testing.T, k dnsType) tfresource.TestCase {
	tg := newTarget(t)
	return k.testCase(t,
		tfresource.TestStep{Config: k.config(tg, "")},
		tfresource.TestStep{
			ResourceName:                         k.addr(),
			ImportState:                          true,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "uuid",
			ImportStateIdFunc: func(s *terraform.State) (string, error) {
				attrs := s.RootModule().Resources[k.addr()].Primary.Attributes
				return attrs[k.parentAttr] + "/" + attrs["hostname"], nil
			},
		},
	)
}

// testDNSDisappears: when the domain is removed from the parent outside Terraform, Coolify releases
// the record and the next plan wants to create it again.
func testDNSDisappears(t *testing.T, k dnsType) tfresource.TestCase {
	tg := newTarget(t)
	return k.testCase(t, tfresource.TestStep{
		Config: k.config(tg, ""),
		Check: func(s *terraform.State) error {
			return k.removeDomain(t, s.RootModule().Resources[k.addr()].Primary.Attributes[k.parentAttr], tg.hostname)
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), plancheck.ResourceActionCreate)},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testDNSValidation: plan-time validation copies Coolify's form of hostnames and addresses. It needs
// no Cloudflare token: nothing is created. The last step asks the API for a zone that no token has.
func testDNSValidation(t *testing.T, k dnsType) tfresource.TestCase {
	tg := target{prefix: tfacctest.RandomWithPrefix("tfacc"), token: "tfacc-unused"}
	tg.hostname = tg.prefix + ".example.com"
	invalid := func(body string, message string) tfresource.TestStep {
		return tfresource.TestStep{Config: k.config(tg, body), ExpectError: acctest.ErrorText(message)}
	}
	withHostname := func(hostname string) tfresource.TestStep {
		other := tg
		other.hostname = hostname
		return tfresource.TestStep{Config: k.parent(tg.prefix, tg.hostname) + k.records(other, ""),
			ExpectError: acctest.ErrorText("must be a lower-case host name without a final dot")}
	}
	return k.testCase(t,
		withHostname("TFACC.example.com"),
		withHostname("tfacc.example.com."),
		invalid("  address = \"server.example.com\"\n", "must be an IPv4 or IPv6 address"),
		invalid("  address = \"2001:DB8:0::10\"\n", "must be an IPv4 or IPv6 address, IPv6 in its short lower-case form"),
		invalid("  integration_token_uuid = \"\"\n", "string length must be at least 1"),
		tfresource.TestStep{
			Config:      `data "coolify_dns_zone" "missing" { name = "tfacc-missing.invalid" }`,
			ExpectError: acctest.ErrorText(`No Cloudflare token of the team can access the zone "tfacc-missing.invalid".`),
		},
	)
}

// testDNSErrors: Coolify's checks of a record reach the user: a hostname that the parent does not use
// and an address that is not one of the server's.
func testDNSErrors(t *testing.T, k dnsType) tfresource.TestCase {
	tg := newTarget(t)
	return k.testCase(t,
		tfresource.TestStep{
			Config:      k.parent(tg.prefix, "other-"+tg.hostname) + k.records(tg, ""),
			ExpectError: acctest.ErrorText(tg.hostname + " is not a domain of this resource."),
		},
		tfresource.TestStep{
			Config:      k.config(tg, "  address = \"192.0.2.99\"\n"),
			ExpectError: acctest.ErrorText("The address must be a public address of the server"),
		},
	)
}

func typeOf(address string) string {
	if netip.MustParseAddr(address).Is6() {
		return "AAAA"
	}
	return "A"
}

// testCheckDNSMatchesAPI compares the state with the record in the DNS status of the parent.
func testCheckDNSMatchesAPI(t *testing.T, k dnsType) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[k.addr()].Primary.Attributes
		status, err := acctest.Client(t).GetDNSStatus(t.Context(), k.parentPath(attrs))
		if err != nil {
			return err
		}
		h := status.Hostname(attrs["hostname"])
		if h == nil {
			return fmt.Errorf("the parent does not use %s", attrs["hostname"])
		}
		for _, rec := range h.Records {
			if rec.UUID != attrs["uuid"] {
				continue
			}
			want := map[string]string{"address": rec.Address, "type": rec.Type, "owned": fmt.Sprint(rec.Owned), "integration_token_uuid": ""}
			if rec.IntegrationTokenUUID != nil {
				want["integration_token_uuid"] = *rec.IntegrationTokenUUID
			}
			for attr, value := range want {
				if attrs[attr] != value {
					return fmt.Errorf("state %s = %q, API %q", attr, attrs[attr], value)
				}
			}
			return nil
		}
		return fmt.Errorf("record %s not in the DNS status of %s", attrs["uuid"], attrs["hostname"])
	}
}

// checkDestroyed: after destroy the parent is gone (404); Coolify then releases its records.
func (k dnsType) checkDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_"+k.name {
				continue
			}
			_, err := acctest.Client(t).GetDNSStatus(t.Context(), k.parentPath(rs.Primary.Attributes))
			if !client.IsNotFound(err) {
				return fmt.Errorf("%s still exists (err %v)", k.parentPath(rs.Primary.Attributes), err)
			}
		}
		return nil
	}
}
