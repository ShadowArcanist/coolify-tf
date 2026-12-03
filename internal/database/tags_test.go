package database_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// The tags set is shared by all database types: the shared case runs for PostgreSQL.

var taggedPostgresql = acctest.TaggedResource{
	Addr: postgresqlType.addr(), Kind: "database", Config: postgresqlType.config,
	Destroyed: func(t *testing.T) tfresource.TestCheckFunc {
		return testCheckDatabaseDestroyed(t, postgresqlType.resource)
	},
}

func TestAccPostgresql_tags(t *testing.T) {
	tfresource.Test(t, acctest.ResourceTags(t, taggedPostgresql))
}

func TestPostgresql_tags(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, acctest.ResourceTags(t, taggedPostgresql))
}
