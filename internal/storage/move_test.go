package storage_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/coollabsio/terraform-provider-coolify/internal/storage"
)

// TestStorage_moveState: a storage moves into the resource of its parent; a service storage keeps
// its container.
func TestStorage_moveState(t *testing.T) {
	acctest.CheckMoveState(t, storage.NewServiceStorageResource(), common.CoolifyTerraformProvider, "coolify_storage",
		`{"uuid":"v1","service_uuid":"s1","resource_uuid":"c1"}`, map[string]string{"uuid": "v1", "service_uuid": "s1", "resource_uuid": "c1"})
	acctest.CheckMoveState(t, storage.NewApplicationStorageResource(), common.CoolifyTerraformProvider, "coolify_storage",
		`{"uuid":"v1","service_uuid":"s1","resource_uuid":"c1"}`, nil)
}
