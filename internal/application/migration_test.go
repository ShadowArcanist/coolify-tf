package application_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccApplication_migration: coolify-terraform's coolify_application_docker_image moves into
// coolify_application (acctest.MigrationSteps). Only with COOLIFY_TEST_MIGRATION=1.
func TestAccApplication_migration(t *testing.T) {
	acctest.RequireMigration(t)
	name := tfacctest.RandomWithPrefix("tfacc")
	p := acctest.NewLegacyPlacement(t, name)
	legacy := fmt.Sprintf(`
resource "coolify_application_docker_image" "legacy" {
%s  name          = %q
  docker_image  = "nginx:alpine"
  ports_exposes = "80"
}
`, p.Attributes(), name)
	ours := fmt.Sprintf(`
resource "coolify_application" "this" {
%s  name          = %q
  ports_exposes = "80"
  docker_image = {
    image = "nginx"
    tag   = "alpine"
  }
}
`, p.Attributes(), name)
	tc := applicationCase(t, acctest.MigrationSteps("coolify_application_docker_image.legacy", legacy, "coolify_application.this", ours)...)
	tc.ProtoV6ProviderFactories = nil // each step names its providers (the legacy one from the Registry)
	tfresource.Test(t, tc)
}
