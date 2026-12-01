package database_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccPostgresql_migration: coolify-terraform's coolify_database_postgresql moves into
// coolify_postgresql (acctest.MigrationSteps). Only with COOLIFY_TEST_MIGRATION=1.
func TestAccPostgresql_migration(t *testing.T) {
	acctest.RequireMigration(t)
	name := tfacctest.RandomWithPrefix("tfacc")
	p := acctest.NewLegacyPlacement(t, name)
	legacy := fmt.Sprintf(`
resource "coolify_database_postgresql" "legacy" {
%s  name          = %q
  postgres_user = "tfacc_user"
  postgres_db   = "tfacc_db"
}
`, p.Attributes(), name)
	ours := fmt.Sprintf(`
resource "coolify_postgresql" "this" {
%s  name          = %q
  postgres_user = "tfacc_user"
  postgres_db   = "tfacc_db"
}
`, p.Attributes(), name)
	tfresource.Test(t, postgresqlType.testCase(t, acctest.MigrationSteps("coolify_database_postgresql.legacy", legacy, "coolify_postgresql.this", ours)...))
}
