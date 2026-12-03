package project_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/provider"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The coolify-terraform release that TestAccProject_migration moves from (a Registry version,
// chosen 2026-12-01; the schemas in docs-src/internal/migration.md were read at this version).
const legacyProviderVersion = "0.1.37"

// TestAccProject_migration is the end-to-end check of `moved {}` from a community provider: the
// real coolify-terraform provider (downloaded from the Registry) creates a project, then our
// provider takes it with a moved block, without a replace. It runs only with
// COOLIFY_TEST_MIGRATION=1, because it downloads and runs a third-party provider.
func TestAccProject_migration(t *testing.T) {
	if os.Getenv("COOLIFY_TEST_MIGRATION") != "1" {
		t.Skip("downloads the coolify-terraform provider from the Registry: set COOLIFY_TEST_MIGRATION=1")
	}
	tfresource.Test(t, testProjectMigration(t))
}

func testProjectMigration(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	// coolify-terraform takes the URL of Coolify without /api/v1; both read the token from
	// COOLIFY_TOKEN.
	base := strings.TrimSuffix(strings.TrimRight(os.Getenv(provider.EnvEndpoint), "/"), "/api/v1")
	var uuid string
	return tfresource.TestCase{
		PreCheck:     func() { acctest.PreCheck(t) },
		CheckDestroy: testCheckProjectDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				ExternalProviders: map[string]tfresource.ExternalProvider{
					"coolify": {Source: "coolify-terraform/coolify", VersionConstraint: legacyProviderVersion},
				},
				Config: fmt.Sprintf(`
provider "coolify" {
  endpoint = %q
}

resource "coolify_project" "legacy" {
  name = %q
}
`, base, name),
				Check: func(s *terraform.State) error {
					uuid = s.RootModule().Resources["coolify_project.legacy"].Primary.Attributes["uuid"]
					if uuid == "" {
						return fmt.Errorf("coolify_project.legacy has no uuid")
					}
					return nil
				},
			},
			{
				// The old provider stays configured under another name while the state still uses it.
				ExternalProviders: map[string]tfresource.ExternalProvider{
					"legacy": {Source: "coolify-terraform/coolify", VersionConstraint: legacyProviderVersion},
				},
				ProtoV6ProviderFactories: acctest.ProviderFactories,
				Config: fmt.Sprintf(`
provider "legacy" {
  endpoint = %q
}

resource "coolify_project" "this" {
  name = %q
}

moved {
  from = coolify_project.legacy
  to   = coolify_project.this
}
`, base, name),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{expectMovedNoOp{from: "coolify_project.legacy", to: "coolify_project.this"}},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: tfresource.TestCheckResourceAttrPtr("coolify_project.this", "uuid", &uuid),
			},
		},
	}
}

// expectMovedNoOp expects that the plan moves from to to and changes nothing else.
type expectMovedNoOp struct{ from, to string }

func (e expectMovedNoOp) CheckPlan(ctx context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	for _, rc := range req.Plan.ResourceChanges {
		if rc.Address != e.to {
			continue
		}
		if rc.PreviousAddress != e.from {
			resp.Error = fmt.Errorf("%s: previous address %q, want %q", e.to, rc.PreviousAddress, e.from)
		} else if !rc.Change.Actions.NoOp() {
			resp.Error = fmt.Errorf("%s: actions %v after the move, want no-op", e.to, rc.Change.Actions)
		}
		return
	}
	resp.Error = fmt.Errorf("%s is not in the plan", e.to)
}
