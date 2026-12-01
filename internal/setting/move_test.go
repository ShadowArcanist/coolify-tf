package setting_test

import (
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/common"
	"github.com/coollabsio/coolify-terraform/internal/setting"
)

// TestEmail_moveState: coolify-terraform's coolify_instance_email_settings moves into
// coolify_setting_email.
func TestEmail_moveState(t *testing.T) {
	acctest.CheckMoveState(t, setting.NewEmailResource(), common.CoolifyTerraformProvider, "coolify_instance_email_settings",
		`{"id":"instance","smtp_enabled":false}`, map[string]string{"id": "instance"})
}
