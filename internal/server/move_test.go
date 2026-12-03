package server_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/coollabsio/terraform-provider-coolify/internal/server"
)

// TestServer_moveState: servers of both community providers, coolify-terraform's destinations and
// registry logins move with their identity; the private key uuid moves too (Coolify does not return it).
func TestServer_moveState(t *testing.T) {
	for _, provider := range []string{common.CoolifyTerraformProvider, common.SierraJCProvider} {
		acctest.CheckMoveState(t, server.NewServerResource(), provider, "coolify_server",
			`{"uuid":"s1","id":3,"name":"web","ip":"10.0.0.2","private_key_uuid":"k1"}`,
			map[string]string{"uuid": "s1", "private_key_uuid": "k1"})
	}
	acctest.CheckMoveState(t, server.NewServerResource(), "registry.terraform.io/someone/other", "coolify_server", `{"uuid":"s1"}`, nil)
	acctest.CheckMoveState(t, server.NewServerDestinationResource(), common.CoolifyTerraformProvider, "coolify_destination",
		`{"uuid":"d1","server_uuid":"s1","network":"apps","name":"apps"}`, map[string]string{"uuid": "d1", "server_uuid": "s1"})
	acctest.CheckMoveState(t, server.NewServerRegistryResource(), common.CoolifyTerraformProvider, "coolify_server_docker_registry",
		`{"server_uuid":"s1","registry":"ghcr.io","username":"bot","password":"secret"}`,
		map[string]string{"server_uuid": "s1", "registry": "ghcr.io"})
}
