package cloudserver_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/cloudserver"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// TestCloudServer_moveState: coolify-terraform's coolify_server_<cloud> moves with the uuid and the
// private key, but without the cloud token: the state then counts as imported, so the configured
// machine fields do not replace the server (that would buy a new machine).
func TestCloudServer_moveState(t *testing.T) {
	state := `{"uuid":"c1","name":"web","private_key_uuid":"k1","cloud_provider_token_uuid":"t1","location":"nbg1"}`
	for cloud, r := range map[string]func() resource.Resource{
		"hetzner":      cloudserver.NewHetznerServerResource,
		"digitalocean": cloudserver.NewDigitalOceanServerResource,
		"vultr":        cloudserver.NewVultrServerResource,
		"hostinger":    cloudserver.NewHostingerServerResource,
	} {
		acctest.CheckMoveState(t, r(), common.CoolifyTerraformProvider, "coolify_server_"+cloud, state,
			map[string]string{"uuid": "c1", "private_key_uuid": "k1", "cloud_token_uuid": ""})
	}
	acctest.CheckMoveState(t, cloudserver.NewVultrServerResource(), common.CoolifyTerraformProvider, "coolify_server_hetzner", state, nil)
}
