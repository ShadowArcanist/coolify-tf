package setting_test

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/setting"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The instance email tests: TestAccSettingEmail_<case> runs against a real Coolify,
// TestSettingEmail_<case> against the Coolify emulator. Reading needs a root-team token (the CI
// token is one); changing needs write:sensitive, which the CI token does not have: those tests
// skip unless EnvTestWriteSensitive is set. They keep SMTP and Resend off.

// EnvTestWriteSensitive says that the token of the acceptance tests has the write:sensitive (or
// root) permission, so the tests that change the instance email settings run.
const EnvTestWriteSensitive = "COOLIFY_TEST_WRITE_SENSITIVE"

const emailAddr = "coolify_setting_email.test"

func requireWriteSensitive(t *testing.T) {
	t.Helper()
	acctest.Privileged(t)
	if os.Getenv(EnvTestWriteSensitive) == "" {
		t.Skipf("Changing the instance email settings needs write:sensitive: set %s=1 when the token has it", EnvTestWriteSensitive)
	}
}

// newEmulator starts the emulator with a token that has write:sensitive.
func newEmulator(t *testing.T) *emulator.Emulator {
	t.Helper()
	emu := emulator.New(t)
	emu.AllowWriteSensitive()
	t.Setenv(EnvTestWriteSensitive, "1")
	return emu
}

func TestAccSettingEmail_basic(t *testing.T)  { tfresource.Test(t, testSettingEmailBasic(t)) }
func TestAccSettingEmail_import(t *testing.T) { tfresource.Test(t, testSettingEmailImport(t)) }

func TestAccSettingEmail_update(t *testing.T) {
	requireWriteSensitive(t)
	acctest.SkipBelow(t, "4.7.0") // notification_from_address
	tfresource.Test(t, testSettingEmailUpdate(t))
}

func TestAccSettingEmail_disappears(t *testing.T) {
	requireWriteSensitive(t)
	tfresource.Test(t, testSettingEmailDisappears(t))
}

func TestAccSettingEmail_writeOnly(t *testing.T) {
	requireWriteSensitive(t)
	tfresource.Test(t, testSettingEmailWriteOnly(t))
}

func TestAccSettingEmail_validation(t *testing.T) { tfresource.Test(t, testSettingEmailValidation(t)) }

func TestSettingEmail_basic(t *testing.T) {
	newEmulator(t)
	tfresource.UnitTest(t, testSettingEmailBasic(t))
}

func TestSettingEmail_import(t *testing.T) {
	newEmulator(t)
	tfresource.UnitTest(t, testSettingEmailImport(t))
}

func TestSettingEmail_update(t *testing.T) {
	newEmulator(t)
	tfresource.UnitTest(t, testSettingEmailUpdate(t))
}

func TestSettingEmail_disappears(t *testing.T) {
	newEmulator(t)
	tfresource.UnitTest(t, testSettingEmailDisappears(t))
}

func TestSettingEmail_writeOnly(t *testing.T) {
	emu := newEmulator(t)
	tc := testSettingEmailWriteOnly(t)
	// The emulator keeps the hidden password: check what the provider sent.
	for i, want := range []string{"tfacc-password-1", "tfacc-password-1", "tfacc-password-2"} {
		check := tc.Steps[i].Check
		tc.Steps[i].Check = tfresource.ComposeTestCheckFunc(check, func(*terraform.State) error {
			if got := emu.Setting("/settings/email", "smtp_password"); got != want {
				return fmt.Errorf("stored smtp_password = %v, want %s", got, want)
			}
			return nil
		})
	}
	tfresource.UnitTest(t, tc)
}

func TestSettingEmail_validation(t *testing.T) {
	newEmulator(t)
	tfresource.UnitTest(t, testSettingEmailValidation(t))
}

// TestSettingEmail_missingWriteSensitive: without write:sensitive (like the CI token) Coolify's
// refusal reaches the user; an empty configuration only reads.
func TestSettingEmail_missingWriteSensitive(t *testing.T) {
	emulator.New(t).ExpectRejections = true
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{Config: testSettingEmailConfig(``)},
			{
				Config:      testSettingEmailConfig(`smtp_port = 2525`),
				ExpectError: acctest.ErrorText("HTTP 403: Missing required permissions: write:sensitive"),
			},
		},
	})
}

// TestSettingEmail_replace: every change is an update in place.
func TestSettingEmail_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, setting.NewEmailResource()))
}

func TestSettingEmail_schema(t *testing.T) {
	secrets := map[string]bool{"smtp_password": true, "smtp_password_wo": true, "resend_api_key": true, "resend_api_key_wo": true}
	for name, attr := range acctest.ResourceSchema(t, setting.NewEmailResource()).Attributes {
		if attr.IsSensitive() != secrets[name] {
			t.Errorf("attribute %s: Sensitive = %t, want %t", name, attr.IsSensitive(), secrets[name])
		}
		if want := name == "smtp_password_wo" || name == "resend_api_key_wo"; attr.IsWriteOnly() != want {
			t.Errorf("attribute %s: WriteOnly = %t, want %t", name, attr.IsWriteOnly(), want)
		}
	}
}

func checkEmailMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return acctest.CheckSettingsMatchAPI(t, emailAddr, (*client.Client).GetInstanceEmailSettings)
}

// testSettingEmailBasic: an empty configuration only reads the settings (no write:sensitive
// needed), the second plan is empty, and destroy leaves them as they are.
func testSettingEmailBasic(t *testing.T) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkEmailMatchesAPI(t),
		Steps: []tfresource.TestStep{
			{
				Config: testSettingEmailConfig(``),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(emailAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("id"), knownvalue.StringExact("instance")),
					statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("smtp_enabled"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("resend_enabled"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("smtp_password"), knownvalue.Null()),
				},
				Check: checkEmailMatchesAPI(t),
			},
		},
	}
}

// testSettingEmailImport: import with the ID "instance" gives the same state as the create.
func testSettingEmailImport(t *testing.T) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkEmailMatchesAPI(t),
		Steps: []tfresource.TestStep{
			{Config: testSettingEmailConfig(``)},
			{
				ResourceName:                         emailAddr,
				ImportState:                          true,
				ImportStateId:                        "instance",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "id",
			},
		},
	}
}

const emailSMTP = `
  smtp_enabled              = false
  smtp_from_address         = "tfacc@example.com"
  smtp_from_name            = "tfacc"
  notification_from_address = "tfacc-notifications@example.com"
  smtp_host                 = "smtp.example.com"
  smtp_port                 = %d
  smtp_encryption           = %q
  smtp_username             = "tfacc"
  smtp_password             = "tfacc-password"
  smtp_timeout              = 30
  smtp_ehlo_domain          = "tfacc.example.com"
  resend_enabled            = false
`

// testSettingEmailUpdate: the configured settings change in place; the hidden ones are kept from
// the configuration.
func testSettingEmailUpdate(t *testing.T) tfresource.TestCase {
	step := func(port int, encryption string, action plancheck.ResourceActionType) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testSettingEmailConfig(fmt.Sprintf(emailSMTP, port, encryption)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(emailAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("smtp_port"), knownvalue.Int64Exact(int64(port))),
				statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("smtp_encryption"), knownvalue.StringExact(encryption)),
				statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("smtp_host"), knownvalue.StringExact("smtp.example.com")),
				statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("smtp_password"), knownvalue.StringExact("tfacc-password")),
			},
			Check: checkEmailMatchesAPI(t),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkEmailMatchesAPI(t),
		Steps: []tfresource.TestStep{
			step(587, "starttls", plancheck.ResourceActionCreate),
			step(465, "tls", plancheck.ResourceActionUpdate),
		},
	}
}

// testSettingEmailDisappears: a setting changed outside Terraform shows as an update, and the next
// apply sets it again.
func testSettingEmailDisappears(t *testing.T) tfresource.TestCase {
	config := testSettingEmailConfig(`smtp_port = 587`)
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkEmailMatchesAPI(t),
		Steps: []tfresource.TestStep{
			{
				Config: config,
				Check: func(*terraform.State) error {
					_, err := acctest.Client(t).UpdateInstanceEmailSettings(t.Context(), map[string]any{"smtp_port": 2525})
					return err
				},
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(emailAddr, plancheck.ResourceActionUpdate)},
				},
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("smtp_port"), knownvalue.Int64Exact(587)),
				},
				Check: checkEmailMatchesAPI(t),
			},
		},
	}
}

// testSettingEmailWriteOnly: smtp_password_wo never reaches the state. A new value without a new
// version changes nothing; a new version sends it.
func testSettingEmailWriteOnly(t *testing.T) tfresource.TestCase {
	config := func(password string, version int) string {
		return testSettingEmailConfig(fmt.Sprintf(`smtp_password_wo = %q
  smtp_password_wo_version = %d`, password, version))
	}
	stateChecks := func(version int64) []statecheck.StateCheck {
		return []statecheck.StateCheck{
			statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("smtp_password"), knownvalue.Null()),
			statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("smtp_password_wo"), knownvalue.Null()),
			statecheck.ExpectKnownValue(emailAddr, tfjsonpath.New("smtp_password_wo_version"), knownvalue.Int64Exact(version)),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             checkEmailMatchesAPI(t),
		Steps: []tfresource.TestStep{
			{
				Config: config("tfacc-password-1", 1),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(emailAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: stateChecks(1),
				Check:             checkEmailMatchesAPI(t),
			},
			{
				// Terraform does not see the new value of a write-only attribute.
				Config:   config("tfacc-password-2", 1),
				PlanOnly: true,
				Check:    checkEmailMatchesAPI(t),
			},
			{
				Config: config("tfacc-password-2", 2),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(emailAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: stateChecks(2),
				Check:             checkEmailMatchesAPI(t),
			},
		},
	}
}

// testSettingEmailValidation: plan-time validation copies the controller's rules, and the import
// ID is fixed.
func testSettingEmailValidation(t *testing.T) tfresource.TestCase {
	step := func(body, want string) tfresource.TestStep {
		return tfresource.TestStep{Config: testSettingEmailConfig(body), ExpectError: regexp.MustCompile(want)}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			step(`smtp_from_address = "tfacc"`, `must be an email address`),
			step(`smtp_host = ""`, `string length must be at least 1`),
			step(`smtp_host = " smtp.example.com"`, `must not start or end with whitespace`),
			step(`smtp_port = 0`, `value must be between 1 and 65535`),
			step(`smtp_timeout = -1`, `value must be at least 0`),
			step(`smtp_encryption = "ssl"`, `value must be one of`),
			step(`smtp_ehlo_domain = "-tfacc.example.com"`, `must be a host name`),
			step(`smtp_password = "a"
  smtp_password_wo = "b"
  smtp_password_wo_version = 1`, `cannot be specified when`),
			step(`smtp_password_wo = "b"`, `smtp_password_wo_version`),
			{
				Config:        testSettingEmailConfig(``),
				ResourceName:  emailAddr,
				ImportState:   true,
				ImportStateId: "email",
				ExpectError:   acctest.ErrorText(`Import the instance email settings with the ID "instance"`),
			},
		},
	}
}

func testSettingEmailConfig(body string) string {
	return fmt.Sprintf(`
resource "coolify_setting_email" "test" {
  %s
}
`, body)
}
