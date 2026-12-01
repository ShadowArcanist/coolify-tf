package acctest

import (
	"fmt"
	"testing"

	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// DeleteOptions is a delete options test of an application, database or service: the resource at
// Addr, its config with extra attributes (Config) and the config without it (Without).
type DeleteOptions struct {
	Addr     string
	Config   func(body string) string
	Without  string
	Networks bool // the resource has delete_connected_networks
	// Gone returns an error unless the API answers 404 for the uuid.
	Gone func(uuid string) error
	// Deleted returns the options of the DELETE of the uuid that the emulator saw (nil when it was
	// not deleted); nil against a real Coolify.
	Deleted func(uuid string) map[string]bool
}

// Steps: a destroy with the defaults (keep the volumes and backups); the options changed, which
// changes only the state; a destroy with them. The API shows nothing of a deleted resource, so a
// real Coolify proves only that the destroy works with the options (404 after it); the emulator
// also checks the options of the DELETE. delete_backups = true needs Coolify v4.7: older versions
// get false.
func (o DeleteOptions) Steps(t *testing.T) []tfresource.TestStep {
	var uuids []string
	var want map[string]bool
	remember := func(s *terraform.State) error {
		uuids = append(uuids, s.RootModule().Resources[o.Addr].Primary.Attributes["uuid"])
		return nil
	}
	defaults := map[string]bool{"delete_volumes": false, "delete_backups": false, "delete_configurations": true, "docker_cleanup": true}
	if o.Networks {
		defaults["delete_connected_networks"] = true
	}
	var checks []statecheck.StateCheck
	for name, value := range defaults {
		checks = append(checks, statecheck.ExpectKnownValue(o.Addr, tfjsonpath.New(name), knownvalue.Bool(value)))
	}
	destroyed := func(i int, want func() map[string]bool) tfresource.TestCheckFunc {
		return func(*terraform.State) error {
			if err := o.Gone(uuids[i]); err != nil {
				return err
			}
			if o.Deleted == nil {
				return nil
			}
			got := o.Deleted(uuids[i])
			for name, value := range want() {
				if v, ok := got[name]; !ok || v != value {
					return fmt.Errorf("delete options of %s = %v, want %v", uuids[i], got, want())
				}
			}
			return nil
		}
	}
	changed := "  delete_volumes        = true\n  delete_configurations = false\n  docker_cleanup        = false\n"
	if o.Networks {
		changed += "  delete_connected_networks = false\n"
	}
	update := func(backups bool, skip func() (bool, error)) tfresource.TestStep {
		return tfresource.TestStep{
			SkipFunc: skip,
			Config:   o.Config(changed + fmt.Sprintf("  delete_backups        = %t\n", backups)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(o.Addr, plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: func(s *terraform.State) error {
				if o.Deleted != nil && o.Deleted(uuids[1]) != nil {
					return fmt.Errorf("%s was deleted, want only a state change", uuids[1])
				}
				want = map[string]bool{}
				for name := range defaults {
					want[name] = s.RootModule().Resources[o.Addr].Primary.Attributes[name] == "true"
				}
				return nil
			},
		}
	}
	below := Below(t, "4.7.0")
	return []tfresource.TestStep{
		{Config: o.Config(""), Check: remember, ConfigStateChecks: checks},
		{Config: o.Without, Check: destroyed(0, func() map[string]bool { return defaults })},
		{Config: o.Config(""), Check: remember},
		update(true, below),
		update(false, func() (bool, error) { old, err := below(); return !old, err }),
		{Config: o.Without, Check: destroyed(1, func() map[string]bool { return want })},
	}
}
