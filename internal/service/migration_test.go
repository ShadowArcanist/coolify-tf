package service_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccService_migration: coolify-terraform's coolify_service (a one-click template) moves into
// coolify_service (acctest.MigrationSteps). Only with COOLIFY_TEST_MIGRATION=1.
func TestAccService_migration(t *testing.T) {
	acctest.RequireMigration(t)
	name := tfacctest.RandomWithPrefix("tfacc")
	p := acctest.NewLegacyPlacement(t, name)
	legacy := fmt.Sprintf(`
resource "coolify_service" "legacy" {
%s  name = %q
  type = "it-tools"
}
`, p.Attributes(), name)
	ours := fmt.Sprintf(`
resource "coolify_service" "this" {
%s  name = %q
  type = "it-tools"
}
`, p.Attributes(), name)
	tc := serviceCase(t, acctest.MigrationSteps("coolify_service.legacy", legacy, "coolify_service.this", ours)...)
	tc.ProtoV6ProviderFactories = nil // each step names its providers (the legacy one from the Registry)
	tfresource.Test(t, tc)
}
