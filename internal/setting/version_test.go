package setting_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestSettingEmail_olderCoolify: Coolify v4.6 ignores the sender fields that v4.7 added without an
// error, so they fail at plan time.
func TestSettingEmail_olderCoolify(t *testing.T) {
	newEmulator(t).SetVersion("4.6.0")
	needs := func(attr string) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testSettingEmailConfig(attr + ` = "tfacc@example.com"`),
			ExpectError: acctest.ErrorText("coolify_setting_email." + attr +
				" needs Coolify v4.7.0 or newer; the instance runs v4.6.0"),
		}
	}
	tfresource.UnitTest(t, tfresource.TestCase{
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			needs("notification_from_address"),
			needs("resend_from_address"),
			{Config: testSettingEmailConfig(`smtp_from_name = "tfacc"`)},
		},
	})
}
