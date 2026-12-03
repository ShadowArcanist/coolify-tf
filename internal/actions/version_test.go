package actions_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestActions_olderCoolify: the actions whose routes came with Coolify v4.6 fail at plan time on
// Coolify v4.5 with the version they need.
func TestActions_olderCoolify(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).SetVersion("4.5.3")
	needs := func(action string) tfresource.TestStep {
		return tfresource.TestStep{
			Config: validationConfig(action, map[string]string{
				"coolify_sync_dns_zones":             `integration_token_uuid = "abc"`,
				"coolify_import_secret_manager_keys": `application_uuid = "abc"`,
			}[action]),
			ExpectError: acctest.ErrorText(action + " needs Coolify v4.6.0 or newer; the instance runs v4.5.3"),
		}
	}
	tfresource.UnitTest(t, actionTestCase(t, needs("coolify_sync_dns_zones"), needs("coolify_import_secret_manager_keys")))
}
