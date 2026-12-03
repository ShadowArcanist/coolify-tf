package notification_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/coollabsio/terraform-provider-coolify/internal/notification"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// TestNotification_moveState: coolify-terraform's channels have our names; the state gets the fixed
// id, and the refresh reads the settings. Secrets do not move.
func TestNotification_moveState(t *testing.T) {
	for name, r := range map[string]func() resource.Resource{
		"email":    notification.NewEmailResource,
		"discord":  notification.NewDiscordResource,
		"slack":    notification.NewSlackResource,
		"telegram": notification.NewTelegramResource,
		"pushover": notification.NewPushoverResource,
		"webhook":  notification.NewWebhookResource,
	} {
		acctest.CheckMoveState(t, r(), common.CoolifyTerraformProvider, "coolify_notification_"+name,
			`{"id":"1","enabled":true,"webhook_url":"https://example.com/hook"}`, map[string]string{"id": name})
	}
	acctest.CheckMoveState(t, notification.NewSlackResource(), common.CoolifyTerraformProvider, "coolify_notification_discord", `{"id":"1"}`, nil)
}
