package database_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/coollabsio/terraform-provider-coolify/internal/database"
)

// TestDatabase_moveState: each type takes its community type; SierraJC has only PostgreSQL and MySQL.
func TestDatabase_moveState(t *testing.T) {
	state := `{"uuid":"d1","project_uuid":"p1","environment_uuid":"e1","server_uuid":"s1","destination_uuid":"n1"}`
	want := map[string]string{"uuid": "d1", "project_uuid": "p1", "environment_uuid": "e1", "server_uuid": "s1", "destination_uuid": "n1"}
	acctest.CheckMoveState(t, database.NewPostgresqlResource(), common.CoolifyTerraformProvider, "coolify_database_postgresql", state, want)
	acctest.CheckMoveState(t, database.NewPostgresqlResource(), common.SierraJCProvider, "coolify_postgresql_database", state, want)
	acctest.CheckMoveState(t, database.NewMysqlResource(), common.SierraJCProvider, "coolify_mysql_database", state, want)
	acctest.CheckMoveState(t, database.NewRedisResource(), common.CoolifyTerraformProvider, "coolify_database_redis", state, want)
	acctest.CheckMoveState(t, database.NewRedisResource(), common.CoolifyTerraformProvider, "coolify_database_postgresql", state, nil)
}
