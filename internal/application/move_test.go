package application_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/application"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
)

// TestApplication_moveState: every application type of coolify-terraform moves into
// coolify_application with its placement.
func TestApplication_moveState(t *testing.T) {
	state := `{"uuid":"a1","project_uuid":"p1","environment_uuid":"e1","server_uuid":"s1","destination_uuid":"n1","git_repository":"x"}`
	want := map[string]string{"uuid": "a1", "project_uuid": "p1", "environment_uuid": "e1", "server_uuid": "s1", "destination_uuid": "n1"}
	for _, typ := range []string{"coolify_application", "coolify_application_docker_image", "coolify_application_github_app"} {
		acctest.CheckMoveState(t, application.NewApplicationResource(), common.CoolifyTerraformProvider, typ, state, want)
	}
	acctest.CheckMoveState(t, application.NewApplicationResource(), common.SierraJCProvider, "coolify_application", state, nil)
	acctest.CheckMoveState(t, application.NewApplicationDestinationResource(), common.CoolifyTerraformProvider, "coolify_application_destination",
		`{"application_uuid":"a1","destination_uuid":"n2"}`, map[string]string{"application_uuid": "a1", "destination_uuid": "n2"})
}
