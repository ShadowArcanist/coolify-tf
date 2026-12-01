package env_test

import (
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/common"
	"github.com/coollabsio/coolify-terraform/internal/env"
)

// TestEnv_moveState: an environment_variable moves into the resource of the parent it has.
func TestEnv_moveState(t *testing.T) {
	app := `{"uuid":"v1","key":"PORT","application_uuid":"a1"}`
	acctest.CheckMoveState(t, env.NewApplicationEnvResource(), common.CoolifyTerraformProvider, "coolify_environment_variable", app,
		map[string]string{"uuid": "v1", "application_uuid": "a1"})
	acctest.CheckMoveState(t, env.NewDatabaseEnvResource(), common.CoolifyTerraformProvider, "coolify_environment_variable", app, nil)
	acctest.CheckMoveState(t, env.NewServiceEnvResource(), common.CoolifyTerraformProvider, "coolify_environment_variable",
		`{"uuid":"v2","key":"A","service_uuid":"s1"}`, map[string]string{"uuid": "v2", "service_uuid": "s1"})
}
