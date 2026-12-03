package scheduledtask_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/coollabsio/terraform-provider-coolify/internal/scheduledtask"
)

func TestScheduledTask_moveState(t *testing.T) {
	state := `{"uuid":"t1","name":"backup","application_uuid":"a1"}`
	acctest.CheckMoveState(t, scheduledtask.NewApplicationScheduledTaskResource(), common.CoolifyTerraformProvider, "coolify_scheduled_task", state,
		map[string]string{"uuid": "t1", "application_uuid": "a1"})
	acctest.CheckMoveState(t, scheduledtask.NewServiceScheduledTaskResource(), common.CoolifyTerraformProvider, "coolify_scheduled_task", state, nil)
}
