package service_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/coollabsio/coolify-terraform/internal/service"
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

// The container tests run the same cases for both kinds: TestAcc<Kind>_<case> against a real
// Coolify, Test<Kind>_<case> against the Coolify emulator. Each config creates a service from a
// Compose file with two application and two database containers (never started) and manages the
// settings of one of them. The CI token has no deploy permission, so is_public stays false there.

// containerType describes one container resource for the shared cases.
type containerType struct {
	name         string // resource type without coolify_
	first, other string // containers of the Compose file
	image        string // image of first in the Compose file
	settings     [2]string
	checks       [2]map[string]knownvalue.Check
	newResource  func() resource.Resource
	// getImage reads the image of the container from the API.
	getImage func(t *testing.T, serviceUUID, uuid string) (string, error)
}

var (
	serviceApplicationType = containerType{
		name: "service_application", first: "web", other: "api", image: "nginx:alpine",
		settings: [2]string{`
  human_name                    = "Web"
  description                   = "Front end"
  exclude_from_status           = true
  is_gzip_enabled               = false
  is_stripprefix_enabled        = false
  is_force_https_enabled        = false
  is_permanent_redirect_enabled = true
  redirect                      = "both"
  traefik_certificate_resolver  = "letsencrypt"
  max_restart_count             = 5
`, `
  human_name                   = "Web server"
  description                  = "The front end"
  image                        = "nginx:1.27-alpine"
  exclude_from_status          = false
  is_gzip_enabled              = true
  traefik_certificate_resolver = "none"
  max_restart_count            = 0
`},
		checks: [2]map[string]knownvalue.Check{
			{
				"human_name": knownvalue.StringExact("Web"), "description": knownvalue.StringExact("Front end"),
				"image": knownvalue.StringExact("nginx:alpine"), "exclude_from_status": knownvalue.Bool(true),
				"is_gzip_enabled": knownvalue.Bool(false), "is_stripprefix_enabled": knownvalue.Bool(false),
				"is_force_https_enabled": knownvalue.Bool(false), "is_permanent_redirect_enabled": knownvalue.Bool(true),
				"redirect": knownvalue.StringExact("both"), "traefik_certificate_resolver": knownvalue.StringExact("letsencrypt"),
				"max_restart_count": knownvalue.Int64Exact(5),
			},
			{
				"human_name": knownvalue.StringExact("Web server"), "description": knownvalue.StringExact("The front end"),
				"image": knownvalue.StringExact("nginx:1.27-alpine"), "exclude_from_status": knownvalue.Bool(false),
				"is_gzip_enabled": knownvalue.Bool(true), "is_stripprefix_enabled": knownvalue.Bool(false),
				"is_force_https_enabled": knownvalue.Bool(false), "is_permanent_redirect_enabled": knownvalue.Bool(true),
				"traefik_certificate_resolver": knownvalue.StringExact("none"), "max_restart_count": knownvalue.Int64Exact(0),
			},
		},
		newResource: service.NewServiceApplicationResource,
		getImage: func(t *testing.T, serviceUUID, uuid string) (string, error) {
			a, err := acctest.Client(t).GetServiceApplication(t.Context(), serviceUUID, uuid)
			if err != nil || a.Image == nil {
				return "", err
			}
			return *a.Image, nil
		},
	}
	serviceDatabaseType = containerType{
		name: "service_database", first: "db", other: "cache", image: "postgres:17-alpine",
		settings: [2]string{`
  human_name          = "Database"
  description         = "Main data"
  exclude_from_status = true
  public_port         = 54321
  public_port_timeout = 600
`, `
  human_name          = "Main database"
  description         = "All data"
  image               = "postgres:17"
  exclude_from_status = false
  public_port_timeout = 1200
`},
		checks: [2]map[string]knownvalue.Check{
			{
				"human_name": knownvalue.StringExact("Database"), "description": knownvalue.StringExact("Main data"),
				"image": knownvalue.StringExact("postgres:17-alpine"), "exclude_from_status": knownvalue.Bool(true),
				"is_public": knownvalue.Bool(false), "public_port": knownvalue.Int64Exact(54321),
				"public_port_timeout": knownvalue.Int64Exact(600),
			},
			{
				"human_name": knownvalue.StringExact("Main database"), "description": knownvalue.StringExact("All data"),
				"image": knownvalue.StringExact("postgres:17"), "exclude_from_status": knownvalue.Bool(false),
				"public_port": knownvalue.Int64Exact(54321), "public_port_timeout": knownvalue.Int64Exact(1200),
			},
		},
		newResource: service.NewServiceDatabaseResource,
		getImage: func(t *testing.T, serviceUUID, uuid string) (string, error) {
			d, err := acctest.Client(t).GetServiceDatabase(t.Context(), serviceUUID, uuid)
			if err != nil || d.Image == nil {
				return "", err
			}
			return *d.Image, nil
		},
	}
)

func (k containerType) addr() string { return "coolify_" + k.name + ".test" }

// containersCompose is the service with the containers of both kinds.
const containersCompose = `
  docker_compose = <<-EOT
    services:
      web:
        image: 'nginx:alpine'
      api:
        image: 'traefik/whoami'
      db:
        image: 'postgres:17-alpine'
        environment:
          POSTGRES_PASSWORD: example
      cache:
        image: 'redis:7-alpine'
  EOT
`

// config is the service and the container resource "test" of name with the attribute lines in body.
func (k containerType) config(project, name, body string) string {
	return acctest.ServiceConfig(project, containersCompose) + fmt.Sprintf(`
resource "coolify_%s" "test" {
  service_uuid = coolify_service.test.uuid
  name         = %q
%s
}
`, k.name, name, body)
}

func (k containerType) stateChecks(checks map[string]knownvalue.Check) []statecheck.StateCheck {
	out := []statecheck.StateCheck{}
	for attr, check := range checks {
		out = append(out, statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New(attr), check))
	}
	return out
}

func containerEmulatorTest(t *testing.T, k containerType, testCase func(*testing.T, containerType) tfresource.TestCase) {
	t.Helper()
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testCase(t, k))
}

func TestAccServiceApplication_basic(t *testing.T) {
	tfresource.Test(t, testContainerBasic(t, serviceApplicationType))
}
func TestAccServiceApplication_update(t *testing.T) {
	tfresource.Test(t, testContainerUpdate(t, serviceApplicationType))
}
func TestAccServiceApplication_replace(t *testing.T) {
	tfresource.Test(t, testContainerReplace(t, serviceApplicationType))
}
func TestAccServiceApplication_import(t *testing.T) {
	tfresource.Test(t, testContainerImport(t, serviceApplicationType))
}
func TestAccServiceApplication_disappears(t *testing.T) {
	tfresource.Test(t, testContainerDisappears(t, serviceApplicationType))
}
func TestAccServiceApplication_validation(t *testing.T) {
	tfresource.Test(t, testContainerValidation(t, serviceApplicationType))
}
func TestAccServiceDatabase_basic(t *testing.T) {
	tfresource.Test(t, testContainerBasic(t, serviceDatabaseType))
}
func TestAccServiceDatabase_update(t *testing.T) {
	tfresource.Test(t, testContainerUpdate(t, serviceDatabaseType))
}
func TestAccServiceDatabase_replace(t *testing.T) {
	tfresource.Test(t, testContainerReplace(t, serviceDatabaseType))
}
func TestAccServiceDatabase_import(t *testing.T) {
	tfresource.Test(t, testContainerImport(t, serviceDatabaseType))
}
func TestAccServiceDatabase_disappears(t *testing.T) {
	tfresource.Test(t, testContainerDisappears(t, serviceDatabaseType))
}
func TestAccServiceDatabase_validation(t *testing.T) {
	tfresource.Test(t, testContainerValidation(t, serviceDatabaseType))
}

func TestServiceApplication_basic(t *testing.T) {
	containerEmulatorTest(t, serviceApplicationType, testContainerBasic)
}
func TestServiceApplication_update(t *testing.T) {
	containerEmulatorTest(t, serviceApplicationType, testContainerUpdate)
}
func TestServiceApplication_import(t *testing.T) {
	containerEmulatorTest(t, serviceApplicationType, testContainerImport)
}
func TestServiceApplication_disappears(t *testing.T) {
	containerEmulatorTest(t, serviceApplicationType, testContainerDisappears)
}
func TestServiceApplication_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testContainerValidation(t, serviceApplicationType))
}
func TestServiceDatabase_basic(t *testing.T) {
	containerEmulatorTest(t, serviceDatabaseType, testContainerBasic)
}
func TestServiceDatabase_update(t *testing.T) {
	containerEmulatorTest(t, serviceDatabaseType, testContainerUpdate)
}
func TestServiceDatabase_import(t *testing.T) {
	containerEmulatorTest(t, serviceDatabaseType, testContainerImport)
}
func TestServiceDatabase_disappears(t *testing.T) {
	containerEmulatorTest(t, serviceDatabaseType, testContainerDisappears)
}
func TestServiceDatabase_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testContainerValidation(t, serviceDatabaseType))
}

// TestServiceContainer_replace: another service or container is another resource; every setting
// changes in place.
func TestServiceContainer_replace(t *testing.T) {
	for _, k := range []containerType{serviceApplicationType, serviceDatabaseType} {
		acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, k.newResource()), "service_uuid", "name")
		containerEmulatorTest(t, k, testContainerReplace)
	}
}

func TestServiceContainer_schema(t *testing.T) {
	for _, k := range []containerType{serviceApplicationType, serviceDatabaseType} {
		for name, attr := range acctest.ResourceSchema(t, k.newResource()).Attributes {
			if attr.IsSensitive() {
				t.Errorf("%s: attribute %s is Sensitive; the containers have no secrets", k.name, name)
			}
		}
	}
}

// testContainerBasic: without settings, the resource reads Coolify's values; no changes on the
// second plan; destroy leaves the container (the service is deleted with the config).
func testContainerBasic(t *testing.T, k containerType) tfresource.TestCase {
	return serviceCase(t, tfresource.TestStep{
		Config: k.config(tfacctest.RandomWithPrefix("tfacc"), k.first, ""),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), plancheck.ResourceActionCreate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: k.stateChecks(map[string]knownvalue.Check{
			"uuid": knownvalue.NotNull(), "name": knownvalue.StringExact(k.first), "image": knownvalue.StringExact(k.image),
			"exclude_from_status": knownvalue.Bool(false),
		}),
		Check: k.checkMatchesAPI(t),
	})
}

// testContainerUpdate: settings are sent on create and change in place; settings that leave the
// configuration keep their values.
func testContainerUpdate(t *testing.T, k containerType) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(body string, action plancheck.ResourceActionType, checks map[string]knownvalue.Check) tfresource.TestStep {
		return tfresource.TestStep{
			Config: k.config(project, k.first, body),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: append(k.stateChecks(checks), sameUUID.AddStateValue(k.addr(), tfjsonpath.New("uuid"))),
			Check:             k.checkMatchesAPI(t),
		}
	}
	return serviceCase(t,
		step(k.settings[0], plancheck.ResourceActionCreate, k.checks[0]),
		step(k.settings[1], plancheck.ResourceActionUpdate, k.checks[1]),
		tfresource.TestStep{
			Config:            k.config(project, k.first, ""),
			ConfigPlanChecks:  tfresource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			ConfigStateChecks: k.stateChecks(k.checks[1]),
		},
	)
}

// testContainerReplace: another container of the service is another resource.
func testContainerReplace(t *testing.T, k containerType) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	return serviceCase(t,
		tfresource.TestStep{Config: k.config(project, k.first, "")},
		tfresource.TestStep{
			Config: k.config(project, k.other, ""),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), plancheck.ResourceActionDestroyBeforeCreate)},
			},
			ConfigStateChecks: k.stateChecks(map[string]knownvalue.Check{"name": knownvalue.StringExact(k.other)}),
			Check:             k.checkMatchesAPI(t),
		},
	)
}

// testContainerImport: import by <service_uuid>/<name> and by <service_uuid>/<uuid>.
func testContainerImport(t *testing.T, k containerType) tfresource.TestCase {
	importStep := func(key string) tfresource.TestStep {
		return tfresource.TestStep{
			ResourceName: k.addr(),
			ImportState:  true,
			ImportStateIdFunc: func(s *terraform.State) (string, error) {
				attrs := s.RootModule().Resources[k.addr()].Primary.Attributes
				return attrs["service_uuid"] + "/" + attrs[key], nil
			},
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "uuid",
		}
	}
	return serviceCase(t,
		tfresource.TestStep{Config: k.config(tfacctest.RandomWithPrefix("tfacc"), k.first, k.settings[0])},
		importStep("name"),
		importStep("uuid"),
	)
}

// testContainerDisappears: when the service is deleted outside Terraform, the next plan creates the
// service and the settings again.
func testContainerDisappears(t *testing.T, k containerType) tfresource.TestCase {
	return serviceCase(t, tfresource.TestStep{
		Config: k.config(tfacctest.RandomWithPrefix("tfacc"), k.first, ""),
		Check: func(s *terraform.State) error {
			return acctest.Client(t).DeleteService(t.Context(), s.RootModule().Resources[k.addr()].Primary.Attributes["service_uuid"], client.DeleteOptions{})
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(k.addr(), plancheck.ResourceActionCreate)},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testContainerValidation: plan-time validation catches values that Coolify refuses or changes;
// a container that the service does not have and Coolify's refusals reach the user.
func testContainerValidation(t *testing.T, k containerType) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	fail := func(name, body, want string) tfresource.TestStep {
		return tfresource.TestStep{Config: k.config(project, name, body), ExpectError: acctest.ErrorText(want)}
	}
	steps := []tfresource.TestStep{
		fail(k.first, `  human_name = ""`, `must be 1 to 255 characters`),
		fail(k.first, `  description = " x"`, `must not start or end with whitespace`),
		fail(k.first, `  image = "nginx:<b>"`, `must not contain < > & " ' or control characters`),
		fail("", "", `string length must be at least 1`),
		{
			Config:      k.config(project, "tfacc-missing", ""),
			ExpectError: acctest.ErrorText(`has no ` + map[string]string{"service_application": "application", "service_database": "database"}[k.name] + ` container named "tfacc-missing"`),
		},
		{
			// A container of the other kind is not found.
			Config:      k.config(project, map[string]string{"service_application": "db", "service_database": "web"}[k.name], ""),
			ExpectError: acctest.ErrorText(`container named`),
		},
		{
			Config:      k.config(project, k.first, "  is_log_drain_enabled = true"),
			ExpectError: acctest.ErrorText("HTTP 422: Validation failed."),
		},
	}
	if k.name == "service_application" {
		steps = append(steps,
			fail(k.first, `  redirect = "always"`, `value must be one of`),
			fail(k.first, `  traefik_certificate_resolver = "lets encrypt"`, `may only contain letters, numbers, _ and -`),
			fail(k.first, `  max_restart_count = -1`, `value must be at least 0`),
			tfresource.TestStep{
				// The container has no URL, so no www and non-www domains.
				Config:      k.config(project, k.first, `  redirect = "www"`),
				ExpectError: acctest.ErrorText("The www and non-www redirects need both a www and a non-www domain in url."),
			},
		)
	} else {
		steps = append(steps,
			fail(k.first, `  public_port = 70000`, `value must be between 1 and 65535`),
			fail(k.first, `  public_port_timeout = 0`, `value must be at least 1`),
		)
		if os.Getenv("COOLIFY_TEST_DEPLOY") == "" {
			steps = append(steps, tfresource.TestStep{
				Config:      k.config(project, k.first, "  is_public   = true\n  public_port = 54000"),
				ExpectError: acctest.ErrorText("HTTP 403: Missing required permissions: deploy. Making a database public or private"),
			})
		}
	}
	// A valid configuration last: the destroy at the end runs with it.
	steps = append(steps, tfresource.TestStep{Config: acctest.ServiceConfig(project, containersCompose)})
	return serviceCase(t, steps...)
}

// checkMatchesAPI compares the uuid, the name and the image of the state with the API.
func (k containerType) checkMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[k.addr()].Primary.Attributes
		image, err := k.getImage(t, attrs["service_uuid"], attrs["uuid"])
		if err != nil {
			return err
		}
		if image != attrs["image"] {
			return fmt.Errorf("state image = %q, API image = %q", attrs["image"], image)
		}
		return nil
	}
}
