package project_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/coollabsio/terraform-provider-coolify/internal/project"
)

// TestProject_moveState: `moved {}` blocks from the community providers take the identity; any
// other source moves nothing.
func TestProject_moveState(t *testing.T) {
	for _, provider := range []string{common.CoolifyTerraformProvider, common.SierraJCProvider} {
		acctest.CheckMoveState(t, project.NewProjectResource(), provider, "coolify_project", `{"uuid":"p1","name":"web","id":4}`,
			map[string]string{"uuid": "p1"})
	}
	acctest.CheckMoveState(t, project.NewProjectResource(), "registry.terraform.io/someone/other", "coolify_project", `{"uuid":"p1"}`, nil)
	acctest.CheckMoveState(t, project.NewProjectEnvironmentResource(), common.CoolifyTerraformProvider, "coolify_environment",
		`{"uuid":"e1","project_uuid":"p1","name":"staging","id":9}`, map[string]string{"uuid": "e1", "project_uuid": "p1"})
}
