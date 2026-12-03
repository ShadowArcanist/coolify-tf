package team_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// TestTeam_olderCoolify: scan_images_on_new_servers needs Coolify v4.7 and fails at plan time on
// v4.6; the other setting works.
func TestTeam_olderCoolify(t *testing.T) {
	emulator.New(t).SetVersion("4.6.0")
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config: testTeamConfig("is_build_server_fallback_enabled = true\n  scan_images_on_new_servers = false"),
				ExpectError: acctest.ErrorText("coolify_team.scan_images_on_new_servers needs Coolify v4.7.0 or newer; " +
					"the instance runs v4.6.0"),
			},
			{
				Config: testTeamConfig("is_build_server_fallback_enabled = true"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(teamAddr, tfjsonpath.New("is_build_server_fallback_enabled"), knownvalue.Bool(true)),
				},
			},
		},
	})
}
