package service_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/coollabsio/terraform-provider-coolify/internal/service"
)

// TestServiceApplication_moveState: coolify-terraform's coolify_service_application names the
// container by uuid; it goes into name (Read finds the container by uuid and sets its name).
// coolify-terraform has no resource for the database containers: coolify_service_database is imported.
func TestServiceApplication_moveState(t *testing.T) {
	acctest.CheckMoveState(t, service.NewServiceApplicationResource(), common.CoolifyTerraformProvider, "coolify_service_application",
		`{"service_uuid":"s1","uuid":"c1","name":"ghost"}`, map[string]string{"service_uuid": "s1", "name": "c1", "uuid": "c1"})
}
