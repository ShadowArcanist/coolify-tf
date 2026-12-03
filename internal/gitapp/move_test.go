package gitapp_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/coollabsio/terraform-provider-coolify/internal/gitapp"
)

// TestGitApp_moveState: the numeric id of coolify-terraform's apps moves into the Int64 id.
func TestGitApp_moveState(t *testing.T) {
	acctest.CheckMoveState(t, gitapp.NewGithubAppResource(), common.CoolifyTerraformProvider, "coolify_github_app",
		`{"id":7,"uuid":"g1","name":"ci","app_id":12,"installation_id":34,"private_key_uuid":"k1","client_secret":"x"}`,
		map[string]string{"id": "7", "private_key_uuid": "k1"})
	acctest.CheckMoveState(t, gitapp.NewGitlabAppResource(), common.CoolifyTerraformProvider, "coolify_gitlab_app",
		`{"id":8,"uuid":"l1","name":"gl","html_url":"https://gitlab.example.com"}`, map[string]string{"id": "8"})
	acctest.CheckMoveState(t, gitapp.NewGitlabAppResource(), common.CoolifyTerraformProvider, "coolify_github_app", `{"id":8}`, nil)
}
