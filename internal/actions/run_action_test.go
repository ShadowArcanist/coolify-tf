package actions_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// The run-now actions need the deploy permission (except sync_dns_zones and
// import_secret_manager_keys, which need a real Cloudflare token or secret manager). Docker cleanup
// and the proxy restart use a server at the test host that is never validated, so Coolify runs
// nothing on a real server.

func TestAccRunDatabaseBackup_basic(t *testing.T) { accDeployTest(t, testRunDatabaseBackupBasic) }
func TestAccRunDatabaseBackup_noDeploy(t *testing.T) {
	accNoDeployTest(t, testRunDatabaseBackupNoDeploy)
}
func TestAccRunScheduledTask_basic(t *testing.T)    { accDeployTest(t, testRunScheduledTaskBasic) }
func TestAccRunDockerCleanup_basic(t *testing.T)    { accDeployTest(t, testRunDockerCleanupBasic) }
func TestAccRunDockerCleanup_noDeploy(t *testing.T) { accNoDeployTest(t, testRunDockerCleanupNoDeploy) }
func TestAccRestartProxy_notFunctional(t *testing.T) {
	accDeployTest(t, testRestartProxyNotFunctional)
}
func TestAccRunStorageBackup_basic(t *testing.T) { accDeployTest(t, testRunStorageBackupBasic) }
func TestAccSyncDNSZones_basic(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")
	accTest(t, testSyncDNSZonesBasic)
}

func TestRunDatabaseBackup_basic(t *testing.T) {
	emulatorTest(t, testRunDatabaseBackupBasic, true, false)
}
func TestRunDatabaseBackup_noDeploy(t *testing.T) {
	emulatorTest(t, testRunDatabaseBackupNoDeploy, false, true)
}
func TestRunScheduledTask_basic(t *testing.T) {
	emulatorTest(t, testRunScheduledTaskBasic, true, false)
}
func TestRunDockerCleanup_basic(t *testing.T) {
	emulatorTest(t, testRunDockerCleanupBasic, true, false)
}
func TestRunDockerCleanup_noDeploy(t *testing.T) {
	emulatorTest(t, testRunDockerCleanupNoDeploy, false, true)
}
func TestRestartProxy_notFunctional(t *testing.T) {
	emulatorTest(t, testRestartProxyNotFunctional, true, true)
}
func TestRunStorageBackup_basic(t *testing.T) {
	emulatorTest(t, testRunStorageBackupBasic, true, false)
}

// TestRestartProxy_basic restarts the proxy of the localhost server, which only the emulator may.
func TestRestartProxy_basic(t *testing.T) {
	emulatorTest(t, func(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
		return actionTestCase(t, tfresource.TestStep{
			Config: `
data "coolify_server" "localhost" {
  name = "localhost"
}

action "coolify_restart_proxy" "test" {
  config {
    server_uuid = data.coolify_server.localhost.uuid
  }
}

resource "terraform_data" "test" {
  input = data.coolify_server.localhost.uuid
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_restart_proxy.test]
    }
  }
}
`,
			Check: checkOperations(emu, op("restart proxies/%s", "data.coolify_server.localhost.uuid")),
		})
	}, true, false)
}

func TestSyncDNSZones_basic(t *testing.T) {
	emu := acctest.NewCloudflareTestEmulator(t)
	tfresource.UnitTest(t, testSyncDNSZonesBasic(t, emu))
}

// databaseBackupConfig is a PostgreSQL database with a backup schedule that runs once a year,
// and the backup "now" after the create of the schedule.
func databaseBackupConfig() string {
	return acctest.DatabaseConfig("coolify_postgresql", tfacctest.RandomWithPrefix("tfacc"), "") + `
resource "coolify_database_backup" "test" {
  database_uuid = coolify_postgresql.test.uuid
  frequency     = "0 0 1 1 *"
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_run_database_backup.test]
    }
  }
}

action "coolify_run_database_backup" "test" {
  config {
    database_uuid = coolify_postgresql.test.uuid
    backup_uuid   = coolify_database_backup.test.uuid
  }
}
`
}

func testRunDatabaseBackupBasic(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{Config: databaseBackupConfig()})
}

// testRunDatabaseBackupNoDeploy: Coolify refuses backup_now without the deploy permission.
func testRunDatabaseBackupNoDeploy(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config:      databaseBackupConfig(),
		ExpectError: acctest.ErrorText("Missing required permissions: deploy. A backup that runs now copies the database"),
	})
}

// testRunScheduledTaskBasic: a disabled task of an application runs now.
func testRunScheduledTaskBasic(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config: acctest.ApplicationConfig(tfacctest.RandomWithPrefix("tfacc"), acctest.NginxBlock("")) + `
resource "coolify_application_scheduled_task" "test" {
  application_uuid = coolify_application.test.uuid
  name             = "tfacc-task"
  command          = "echo hello"
  frequency        = "0 0 1 1 *"
  enabled          = false
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_run_scheduled_task.test]
    }
  }
}

action "coolify_run_scheduled_task" "test" {
  config {
    application_uuid = coolify_application.test.uuid
    task_uuid        = coolify_application_scheduled_task.test.uuid
  }
}
`,
		Check: checkOperations(emu, op("run scheduled-tasks/%s", "coolify_application_scheduled_task.test.uuid")),
	})
}

// testServerActionConfig is a server at the test host (never validated) and the action with the
// body, after the create of the server.
func testServerActionConfig(t *testing.T, action, body string) string {
	return acctest.ServerConfig(t, tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc"), fmt.Sprintf(`
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.%s.test]
    }
  }`, action)) + fmt.Sprintf(`
action %q "test" {
  config {
    server_uuid = coolify_server.test.uuid
    %s
  }
}
`, action, body)
}

// testRunDockerCleanupBasic: the cleanup with the networks but not the volumes.
func testRunDockerCleanupBasic(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config: testServerActionConfig(t, "coolify_run_docker_cleanup", "delete_unused_volumes  = false\n    delete_unused_networks = true"),
		Check: checkOperations(emu,
			op("run docker-cleanup/%s delete_unused_volumes=false delete_unused_networks=true", "coolify_server.test.uuid")),
	})
}

func testRunDockerCleanupNoDeploy(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config:      testServerActionConfig(t, "coolify_run_docker_cleanup", ""),
		ExpectError: acctest.ErrorText("Missing required permissions: deploy The API token of the provider needs the deploy permission"),
	})
}

// testRestartProxyNotFunctional: Coolify refuses the restart on a server that is not validated.
func testRestartProxyNotFunctional(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config:      testServerActionConfig(t, "coolify_restart_proxy", ""),
		ExpectError: acctest.ErrorText("HTTP 400: Server is not functional."),
	})
}

// testRunStorageBackupBasic: the backup schedule of a volume runs now.
func testRunStorageBackupBasic(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	return actionTestCase(t, tfresource.TestStep{
		Config: acctest.ApplicationConfig(tfacctest.RandomWithPrefix("tfacc"), acctest.NginxBlock("")) + `
resource "coolify_application_storage" "test" {
  application_uuid = coolify_application.test.uuid
  type             = "persistent"
  name             = "data"
  mount_path       = "/data"
}

resource "coolify_application_storage_backup" "test" {
  application_uuid = coolify_application.test.uuid
  storage_uuid     = coolify_application_storage.test.uuid
  frequency        = "0 0 1 1 *"
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_run_storage_backup.test]
    }
  }
}

action "coolify_run_storage_backup" "test" {
  config {
    application_uuid = coolify_application.test.uuid
    storage_uuid     = coolify_application_storage.test.uuid
  }
}
`,
		Check: checkOperations(emu, op("run storage-backups/%s", "coolify_application_storage.test.uuid")),
	})
}

// testSyncDNSZonesBasic: the zones of a Cloudflare token are read again. It needs a real token.
func testSyncDNSZonesBasic(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	token, _ := acctest.CloudflareTarget(t)
	return actionTestCase(t, tfresource.TestStep{
		Config: acctest.CloudflareTokenConfig(tfacctest.RandomWithPrefix("tfacc"), token) + `
action "coolify_sync_dns_zones" "test" {
  config {
    integration_token_uuid = coolify_integration_token.test.uuid
  }
}

resource "terraform_data" "test" {
  input = coolify_integration_token.test.uuid
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_sync_dns_zones.test]
    }
  }
}
`,
		Check: checkOperations(emu, op("sync integration-tokens/%s", "coolify_integration_token.test.uuid")),
	})
}

// TestImportSecretManagerKeys_basic: the keys of a Vault source become environment variables; a
// key that is no variable name is skipped. Only the emulator runs it: a real run needs a secret
// manager (see the secretmanager tests).
func TestImportSecretManagerKeys_basic(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.AcceptIntegrationToken("tfacc-vault-token")
	emu.SetSecretManagerKeys("tfacc-vault-token", "DB_PASSWORD", "API_KEY", "db-password")
	prefix := tfacctest.RandomWithPrefix("tfacc")
	tfresource.UnitTest(t, actionTestCase(t, tfresource.TestStep{
		Config: acctest.ApplicationConfig(prefix, acctest.NginxBlock("")+"  depends_on = [coolify_integration_token.test]\n") + fmt.Sprintf(`
resource "coolify_integration_token" "test" {
  type     = "vault"
  name     = "%s-vault"
  token    = "tfacc-vault-token"
  base_url = "https://vault.example.com"
}

resource "coolify_application_secret_manager" "test" {
  application_uuid       = coolify_application.test.uuid
  integration_token_uuid = coolify_integration_token.test.uuid
  vault = {
    mount = "secret"
    path  = "tfacc/web"
  }
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_import_secret_manager_keys.test]
    }
  }
}

action "coolify_import_secret_manager_keys" "test" {
  config {
    application_uuid = coolify_application.test.uuid
  }
}
`, prefix),
		Check: checkOperations(emu, op("import secret-manager/%s API_KEY DB_PASSWORD", "coolify_application.test.uuid")),
	}))
}
