package env_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/coollabsio/terraform-provider-coolify/internal/env"
	"github.com/hashicorp/terraform-plugin-framework/resource"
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

// TestEnv_moveStateShared: a shared_environment_variable moves into the resource of its scope; its
// env_id (a string) becomes the numeric id. The environment scope names the environment by name or
// uuid, so it does not move (import it).
func TestEnv_moveStateShared(t *testing.T) {
	const typ = "coolify_shared_environment_variable"
	team := `{"id":"team:3","env_id":"3","scope":"team","key":"A"}`
	project := `{"id":"project:p1:4","env_id":"4","scope":"project","project_uuid":"p1","key":"A"}`
	server := `{"id":"server:s1:5","env_id":"5","scope":"server","server_uuid":"s1","key":"A"}`
	environment := `{"id":"environment:p1:staging:6","env_id":"6","scope":"environment","project_uuid":"p1","environment":"staging","key":"A"}`

	teamEnv, projectEnv := env.NewResource("team_env"), env.NewResource("project_env")
	serverEnv, environmentEnv := env.NewResource("server_env"), env.NewResource("project_environment_env")
	acctest.CheckMoveState(t, teamEnv(), common.CoolifyTerraformProvider, typ, team, map[string]string{"id": "3"})
	acctest.CheckMoveState(t, projectEnv(), common.CoolifyTerraformProvider, typ, project, map[string]string{"id": "4", "project_uuid": "p1"})
	acctest.CheckMoveState(t, serverEnv(), common.CoolifyTerraformProvider, typ, server, map[string]string{"id": "5", "server_uuid": "s1"})
	for _, state := range []string{team, server, environment} {
		acctest.CheckMoveState(t, projectEnv(), common.CoolifyTerraformProvider, typ, state, nil)
	}
	acctest.CheckMoveState(t, teamEnv(), common.CoolifyTerraformProvider, typ, project, nil)
	mover, ok := environmentEnv().(resource.ResourceWithMoveState)
	if !ok {
		t.Fatal("project_environment_env does not implement MoveState")
	}
	if movers := mover.MoveState(t.Context()); movers != nil {
		t.Errorf("project_environment_env has %d state movers, want none", len(movers))
	}
}
