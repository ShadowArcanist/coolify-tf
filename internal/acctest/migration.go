package acctest

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/provider"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The end-to-end tests of `moved {}` from the coolify-terraform provider (TestAcc<Name>_migration):
// the real provider, downloaded from the Registry, creates an object; then our provider takes it
// with a moved block, without a replace. They run only with EnvTestMigration=1 (CI's migration
// job), because they download and run a third-party provider. That provider sees only the
// endpoint and token of the Coolify under test.

// EnvTestMigration turns on the migration tests.
const EnvTestMigration = "COOLIFY_TEST_MIGRATION"

// LegacyProviderVersion is the coolify-terraform release that the migration tests move from (a
// Registry version, chosen 2026-12-01; the schemas in docs-src/internal/migration.md were read at it).
const LegacyProviderVersion = "0.1.37"

// RequireMigration skips a migration test unless EnvTestMigration is 1.
func RequireMigration(t *testing.T) {
	t.Helper()
	if os.Getenv(EnvTestMigration) != "1" {
		t.Skipf("downloads the coolify-terraform provider from the Registry: set %s=1", EnvTestMigration)
	}
}

// LegacyEndpoint is the URL of Coolify for coolify-terraform: without /api/v1. It reads the
// token from COOLIFY_TOKEN, as ours does.
func LegacyEndpoint() string {
	return strings.TrimSuffix(strings.TrimRight(os.Getenv(provider.EnvEndpoint), "/"), "/api/v1")
}

// LegacyPlacement is where a migration test puts its object: a new project (made with the API,
// deleted after the test), its production environment and the localhost server.
type LegacyPlacement struct{ Project, Environment, Server string }

// NewLegacyPlacement makes the project name with the API; it is deleted when the test ends.
func NewLegacyPlacement(t *testing.T, name string) LegacyPlacement {
	t.Helper()
	c := Client(t)
	project, err := c.CreateProject(t.Context(), client.CreateProjectRequest{Name: name})
	if err != nil {
		t.Fatalf("creating the project of the migration test: %v", err)
	}
	// Coolify deletes the moved object in the background, and refuses to delete a project with
	// resources: try for a while.
	t.Cleanup(func() {
		err := WaitFor(context.Background(), "delete the project "+project, 2*time.Minute, func(ctx context.Context) error {
			if err := c.DeleteProject(ctx, project); err != nil && !client.IsNotFound(err) {
				return err
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	})
	env, err := c.GetEnvironment(t.Context(), project, "production")
	if err != nil {
		t.Fatalf("reading the production environment of %s: %v", project, err)
	}
	return LegacyPlacement{Project: project, Environment: env.UUID, Server: LocalhostServerUUID(t)}
}

// Attributes are the placement attributes of a resource of either provider.
func (p LegacyPlacement) Attributes() string {
	return fmt.Sprintf("  project_uuid     = %q\n  environment_uuid = %q\n  server_uuid      = %q\n", p.Project, p.Environment, p.Server)
}

// MigrationSteps: coolify-terraform creates the resource from (its config: legacy), then our
// provider takes it as to (ours) with a moved block: the plan moves it in place (no replace), the
// uuid stays and the plan after the apply is empty.
func MigrationSteps(from, legacy, to, ours string) []tfresource.TestStep {
	var uuid string
	return []tfresource.TestStep{
		{
			ExternalProviders: map[string]tfresource.ExternalProvider{
				"coolify": {Source: "coolify-terraform/coolify", VersionConstraint: LegacyProviderVersion},
			},
			Config: fmt.Sprintf("provider \"coolify\" {\n  endpoint = %q\n}\n", LegacyEndpoint()) + legacy,
			Check: func(s *terraform.State) error {
				uuid = s.RootModule().Resources[from].Primary.Attributes["uuid"]
				if uuid == "" {
					return fmt.Errorf("%s has no uuid", from)
				}
				return nil
			},
		},
		{
			// The old provider stays configured under another name while the state still uses it.
			ExternalProviders: map[string]tfresource.ExternalProvider{
				"legacy": {Source: "coolify-terraform/coolify", VersionConstraint: LegacyProviderVersion},
			},
			ProtoV6ProviderFactories: ProviderFactories,
			Config: fmt.Sprintf("provider \"legacy\" {\n  endpoint = %q\n}\n", LegacyEndpoint()) + ours +
				fmt.Sprintf("\nmoved {\n  from = %s\n  to   = %s\n}\n", from, to),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{ExpectMoved{From: from, To: to}},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: tfresource.TestCheckResourceAttrPtr(to, "uuid", &uuid),
		},
	}
}

// ExpectMoved expects that the plan moves From to To in place: no change, or an update of what
// coolify-terraform kept other than ours (never a replace).
type ExpectMoved struct{ From, To string }

func (e ExpectMoved) CheckPlan(ctx context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	for _, rc := range req.Plan.ResourceChanges {
		if rc.Address != e.To {
			continue
		}
		if rc.PreviousAddress != e.From {
			resp.Error = fmt.Errorf("%s: previous address %q, want %q", e.To, rc.PreviousAddress, e.From)
		} else if !rc.Change.Actions.NoOp() && !rc.Change.Actions.Update() {
			resp.Error = fmt.Errorf("%s: actions %v after the move, want no-op or update", e.To, rc.Change.Actions)
		}
		return
	}
	resp.Error = fmt.Errorf("%s is not in the plan", e.To)
}
