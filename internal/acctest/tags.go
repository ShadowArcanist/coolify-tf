package acctest

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// TaggedResource is a resource with a tags set, for the shared case.
type TaggedResource struct {
	Addr      string // e.g. coolify_application.test
	Kind      string // the API path part: application, database, service
	Config    func(project, body string) string
	Body      string // the other attributes, e.g. the source block
	Destroyed func(*testing.T) tfresource.TestCheckFunc
}

// ResourceTags: tags on create, a change in place (one tag added, one removed), a tag added
// outside Terraform that the next apply removes, and no tags.
func ResourceTags(t *testing.T, r TaggedResource) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	project, owned, web, db, extra := prefix, prefix+"-owned", prefix+"-web", prefix+"-db", prefix+"-extra"
	config := func(tags string) string {
		body := r.Body
		if tags != "" {
			body += "\n  tags = " + tags + "\n"
		}
		return r.Config(project, body) + fmt.Sprintf(`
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
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(r.Addr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(r.Addr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(r.Addr, tfjsonpath.New("tags"), state),
			},
			Check: CheckResourceTags(t, r, want...),
		}
	}
	both := fmt.Sprintf("[coolify_tag.owned.name, %q]", web)
	changed := fmt.Sprintf("[%q, %q]", web, db)
	return tfresource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if err := r.Destroyed(t)(s); err != nil {
				return err
			}
			return DeleteTags(t, prefix) // Coolify keeps the tags that the resource made
		},
		Steps: []tfresource.TestStep{
			step(both, plancheck.ResourceActionCreate, owned, web),
			step(changed, plancheck.ResourceActionUpdate, web, db),
			{
				// A tag added outside Terraform shows as a change.
				Config: config(changed),
				Check: func(s *terraform.State) error {
					uuid, err := StateUUID(r.Addr)(s)
					if err != nil {
						return err
					}
					return Client(t).AddResourceTags(t.Context(), common.ResourcePath(r.Kind, uuid), []string{extra})
				},
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(r.Addr, plancheck.ResourceActionUpdate)},
				},
				ExpectNonEmptyPlan: true,
			},
			step(changed, plancheck.ResourceActionUpdate, web, db),
			step("", plancheck.ResourceActionUpdate),
		},
	}
}

// CheckResourceTags compares the tags of the resource in the API with want.
func CheckResourceTags(t *testing.T, r TaggedResource, want ...string) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		uuid, err := StateUUID(r.Addr)(s)
		if err != nil {
			return err
		}
		tags, err := Client(t).ListResourceTags(t.Context(), common.ResourcePath(r.Kind, uuid))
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
			return fmt.Errorf("API tags of %s = %v, want %v", r.Addr, got, want)
		}
		return nil
	}
}

// DeleteTags deletes the tags whose name starts with prefix.
func DeleteTags(t *testing.T, prefix string) error {
	c := Client(t)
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
