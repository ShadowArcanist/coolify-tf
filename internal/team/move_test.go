package team_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/coollabsio/terraform-provider-coolify/internal/team"
)

// TestTeam_moveState: coolify-terraform's coolify_team_settings moves into coolify_team.
func TestTeam_moveState(t *testing.T) {
	acctest.CheckMoveState(t, team.NewTeamResource(), common.CoolifyTerraformProvider, "coolify_team_settings",
		`{"id":"0","scan_images_on_new_servers":true}`, map[string]string{"id": "team"})
}
