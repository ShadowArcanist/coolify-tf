package serversetting_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/coollabsio/terraform-provider-coolify/internal/serversetting"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// TestServerSetting_moveState: coolify-terraform's server settings have our names and move with
// the server uuid.
func TestServerSetting_moveState(t *testing.T) {
	for name, r := range map[string]func() resource.Resource{
		"docker_cleanup":    serversetting.NewDockerCleanupResource,
		"log_drain":         serversetting.NewLogDrainResource,
		"sentinel":          serversetting.NewSentinelResource,
		"image_scanning":    serversetting.NewImageScanningResource,
		"cloudflare_tunnel": serversetting.NewCloudflareTunnelResource,
		"proxy":             serversetting.NewProxyResource,
	} {
		acctest.CheckMoveState(t, r(), common.CoolifyTerraformProvider, "coolify_server_"+name, `{"server_uuid":"s1"}`,
			map[string]string{"server_uuid": "s1"})
	}
	acctest.CheckMoveState(t, serversetting.NewProxyResource(), common.CoolifyTerraformProvider, "coolify_server_sentinel",
		`{"server_uuid":"s1"}`, nil)
}
