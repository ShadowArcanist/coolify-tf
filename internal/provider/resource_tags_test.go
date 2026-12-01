package provider

import (
	"fmt"
	"github.com/coollabsio/coolify-terraform/internal/common"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The tags set works the same for applications, databases and services (common/tags.go): the
// shared case runs for an application, a PostgreSQL database (all database types share the code)
// and a service.

// taggedResource is a resource with a tags set, for the shared case.
type taggedResource struct {
	addr      string // e.g. coolify_application.test
	kind      string // the API path part: application, database, service
	config    func(project, body string) string
	body      string // the other attributes, e.g. the source block
	destroyed func(*testing.T) tfresource.TestCheckFunc
}

var (
	taggedApplication = taggedResource{applicationAddr, "application", testApplicationConfig, nginxBlock(""), testCheckApplicationDestroyed}
	taggedPostgresql  = taggedResource{postgresqlType.addr(), "database", postgresqlType.config, "", func(t *testing.T) tfresource.TestCheckFunc {
		return testCheckDatabaseDestroyed(t, postgresqlType.resource)
	}}
	taggedService = taggedResource{"coolify_service.test", "service", testServiceConfig, `  type = "it-tools"`, testCheckServiceDestroyed}
)

func TestAccApplication_tags(t *testing.T) {
	tfresource.Test(t, testResourceTags(t, taggedApplication))
}
func TestAccPostgresql_tags(t *testing.T) { tfresource.Test(t, testResourceTags(t, taggedPostgresql)) }
func TestAccService_tags(t *testing.T)    { tfresource.Test(t, testResourceTags(t, taggedService)) }

func TestApplication_tags(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testResourceTags(t, taggedApplication))
}

func TestPostgresql_tags(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testResourceTags(t, taggedPostgresql))
}

func TestService_tags(t *testing.T) {
	newDestinationTestEmulator(t)
	tfresource.UnitTest(t, testResourceTags(t, taggedService))
}

// TestApplication_tagsValidation: an empty set and names that Coolify would change fail at plan time.
func TestApplication_tagsValidation(t *testing.T) {
	newDestinationTestEmulator(t)
	project := acctest.RandomWithPrefix("tfacc")
	step := func(tags, want string) tfresource.TestStep {
		return tfresource.TestStep{
			Config:      testApplicationConfig(project, nginxBlock("")+"  tags = "+tags+"\n"),
			ExpectError: errorText(want),
		}
	}
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			step(`[]`, "set must contain at least 1 elements"),
			step(`["Web"]`, "must be lower case"),
			step(`["x"]`, "must be 2 to 255 characters"),
			{Config: testApplicationPlacement(project)}, // so the emulator gets a request
		},
	})
}

// testResourceTags: tags on create, a change in place (one tag added, one removed), a tag added
// outside Terraform that the next apply removes, and no tags.
func testResourceTags(t *testing.T, r taggedResource) tfresource.TestCase {
	prefix := acctest.RandomWithPrefix("tfacc")
	project, owned, web, db, extra := prefix, prefix+"-owned", prefix+"-web", prefix+"-db", prefix+"-extra"
	config := func(tags string) string {
		body := r.body
		if tags != "" {
			body += "\n  tags = " + tags + "\n"
		}
		return r.config(project, body) + fmt.Sprintf(`
resource "coolify_tag" "owned" {
  name = %q
}
`, owned)
	}
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(tags string, action plancheck.ResourceActionType, want ...string) tfresource.TestStep {
		var state knownvalue.Check = knownvalue.Null()
		if len(want) > 0 {
			values := []knownvalue.Check{}
			for _, w := range want {
				values = append(values, knownvalue.StringExact(w))
			}
			state = knownvalue.SetExact(values)
		}
		return tfresource.TestStep{
			Config: config(tags),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(r.addr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(r.addr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(r.addr, tfjsonpath.New("tags"), state),
			},
			Check: testCheckResourceTags(t, r, want...),
		}
	}
	both := fmt.Sprintf("[coolify_tag.owned.name, %q]", web)
	changed := fmt.Sprintf("[%q, %q]", web, db)
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if err := r.destroyed(t)(s); err != nil {
				return err
			}
			return testDeleteTags(t, prefix) // Coolify keeps the tags that the resource made
		},
		Steps: []tfresource.TestStep{
			step(both, plancheck.ResourceActionCreate, owned, web),
			step(changed, plancheck.ResourceActionUpdate, web, db),
			{
				// A tag added outside Terraform shows as a change.
				Config: config(changed),
				Check: func(s *terraform.State) error {
					uuid, err := stateUUID(r.addr)(s)
					if err != nil {
						return err
					}
					return testClient(t).AddResourceTags(t.Context(), common.ResourcePath(r.kind, uuid), []string{extra})
				},
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(r.addr, plancheck.ResourceActionUpdate)},
				},
				ExpectNonEmptyPlan: true,
			},
			step(changed, plancheck.ResourceActionUpdate, web, db),
			step("", plancheck.ResourceActionUpdate),
		},
	}
}

// testCheckResourceTags compares the tags of the resource in the API with want.
func testCheckResourceTags(t *testing.T, r taggedResource, want ...string) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		uuid, err := stateUUID(r.addr)(s)
		if err != nil {
			return err
		}
		tags, err := testClient(t).ListResourceTags(t.Context(), common.ResourcePath(r.kind, uuid))
		if err != nil {
			return err
		}
		got := []string{}
		for _, tag := range tags {
			got = append(got, tag.Name)
		}
		slices.Sort(got)
		want = slices.Sorted(slices.Values(want))
		if !slices.Equal(got, want) {
			return fmt.Errorf("API tags of %s = %v, want %v", r.addr, got, want)
		}
		return nil
	}
}

// testDeleteTags deletes the tags whose name starts with prefix.
func testDeleteTags(t *testing.T, prefix string) error {
	c := testClient(t)
	tags, err := c.ListTags(t.Context())
	if err != nil {
		return err
	}
	for _, tag := range tags {
		if strings.HasPrefix(tag.Name, prefix) {
			if err := c.DeleteTag(t.Context(), tag.UUID); err != nil {
				return err
			}
		}
	}
	return nil
}
