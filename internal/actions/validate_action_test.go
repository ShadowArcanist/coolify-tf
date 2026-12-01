package actions_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/actions"
	"github.com/coollabsio/coolify-terraform/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// The validations need only the write permission and run in CI: the server validation checks the
// localhost server over SSH (it changes nothing there), the S3 validation connects to AWS with a
// key that does not exist and expects the refusal. Installing a server is tested only without the
// deploy permission, so no test installs anything on localhost.

func TestAccValidateServer_basic(t *testing.T)      { accTest(t, testValidateServerBasic) }
func TestAccValidateServer_notFound(t *testing.T)   { accTest(t, testValidateServerNotFound) }
func TestAccValidateServer_noDeploy(t *testing.T)   { accNoDeployTest(t, testValidateServerNoDeploy) }
func TestAccValidateServer_validation(t *testing.T) { accTest(t, testValidateValidation) }
func TestAccValidateS3Storage_invalid(t *testing.T) { accTest(t, testValidateS3StorageInvalid) }
func TestAccValidateCloudToken_basic(t *testing.T)  { accTest(t, testValidateCloudTokenBasic) }

func TestValidateServer_basic(t *testing.T) { emulatorTest(t, testValidateServerBasic, false, false) }
func TestValidateServer_notFound(t *testing.T) {
	emulatorTest(t, testValidateServerNotFound, false, true)
}
func TestValidateServer_noDeploy(t *testing.T) {
	emulatorTest(t, testValidateServerNoDeploy, false, true)
}
func TestValidateServer_validation(t *testing.T) {
	emulatorTest(t, testValidateValidation, false, false)
}
func TestValidateS3Storage_invalid(t *testing.T) {
	emulatorTest(t, testValidateS3StorageInvalid, false, false)
}

func TestValidateS3Storage_valid(t *testing.T) {
	emu := emulator.New(t)
	emu.AcceptS3Key("tfacc-access-key")
	tfresource.UnitTest(t, actionTestCase(t, tfresource.TestStep{
		Config: validateS3StorageConfig(tfacctest.RandomWithPrefix("tfacc")),
		Check:  checkOperations(emu, op("validate s3-storages/%s", "coolify_s3_storage.test.uuid")),
	}))
}

func TestValidateCloudToken_basic(t *testing.T) {
	emu := acctest.NewCloudTestEmulator(t)
	actions.FastPolling(t)
	tfresource.UnitTest(t, testValidateCloudTokenBasic(t, emu))
}

// testValidateServerBasic: the validation of the localhost server starts.
func testValidateServerBasic(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config: validateServerConfig(""),
		Check:  checkOperations(emu, op("validate servers/%s", "data.coolify_server.localhost.uuid")),
	})
}

// validateServerConfig validates the localhost server after the create of a terraform_data
// resource; extra goes into the action's config.
func validateServerConfig(extra string) string {
	return fmt.Sprintf(`
data "coolify_server" "localhost" {
  name = "localhost"
}

action "coolify_validate_server" "test" {
  config {
    server_uuid = data.coolify_server.localhost.uuid
    %s
  }
}

resource "terraform_data" "test" {
  input = data.coolify_server.localhost.uuid
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_validate_server.test]
    }
  }
}
`, extra)
}

// testValidateServerNotFound: Coolify's 404 for a server it does not know fails the action.
func testValidateServerNotFound(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config:      validationConfig("coolify_validate_server", `server_uuid = "tfacc-missing"`),
		ExpectError: acctest.ErrorText("HTTP 404: Server not found."),
	})
}

// testValidateServerNoDeploy: install needs the deploy permission; Coolify refuses it before it
// does anything.
func testValidateServerNoDeploy(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config:      validateServerConfig("install = true"),
		ExpectError: acctest.ErrorText("Missing required permissions: deploy. Installing the server runs commands on it"),
	})
}

// testValidateValidation: plan-time checks of the validations.
func testValidateValidation(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	step := func(action, config, err string) tfresource.TestStep {
		return tfresource.TestStep{Config: validationConfig(action, config), PlanOnly: true, ExpectError: regexp.MustCompile(err)}
	}
	return actionTestCase(t,
		step("coolify_validate_server", ``, `The argument "server_uuid" is required`),
		step("coolify_validate_server", `server_uuid = ""`, "string length must be at least 1"),
		step("coolify_validate_s3_storage", `s3_storage_uuid = ""`, "string length must be at least 1"),
		step("coolify_validate_cloud_token", ``, `The argument "cloud_token_uuid" is required`),
		tfresource.TestStep{Config: validationConfig("coolify_validate_cloud_token", `cloud_token_uuid = "a"`), PlanOnly: true, ExpectNonEmptyPlan: true},
	)
}

// validateS3StorageConfig is an S3 storage at AWS that validates itself after its create.
func validateS3StorageConfig(name string) string {
	return fmt.Sprintf(`
resource "coolify_s3_storage" "test" {
  name     = %q
  endpoint = "https://s3.us-east-1.amazonaws.com"
  bucket   = "tfacc-bucket"
  region   = "us-east-1"
  key      = "tfacc-access-key"
  secret   = "tfacc-secret-key"
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_validate_s3_storage.test]
    }
  }
}

action "coolify_validate_s3_storage" "test" {
  config {
    s3_storage_uuid = coolify_s3_storage.test.uuid
  }
}
`, name)
}

// testValidateS3StorageInvalid: AWS does not know the key, so the validation fails the action.
func testValidateS3StorageInvalid(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config:      validateS3StorageConfig(tfacctest.RandomWithPrefix("tfacc")),
		ExpectError: acctest.ErrorText("The S3 storage is not valid"),
	})
}

// testValidateCloudTokenBasic: the cloud accepts the token. It needs a real cloud token.
func testValidateCloudTokenBasic(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	provider, token := acctest.CloudTokenTarget(t)
	return actionTestCase(t, tfresource.TestStep{
		Config: fmt.Sprintf(`
resource "coolify_cloud_token" "test" {
  name           = %q
  cloud_provider = %q
  token          = %q
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_validate_cloud_token.test]
    }
  }
}

action "coolify_validate_cloud_token" "test" {
  config {
    cloud_token_uuid = coolify_cloud_token.test.uuid
  }
}
`, tfacctest.RandomWithPrefix("tfacc"), provider, token),
		Check: checkOperations(emu, op("validate cloud-tokens/%s", "coolify_cloud_token.test.uuid")),
	})
}
