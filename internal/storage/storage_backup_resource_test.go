package storage_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/storage"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The backup schedule tests put a schedule on the storage "test" (a volume, or a directory for a
// service). The schedule runs once a year (1 January, 03:00), so it never runs during a test.
// Coolify has no API to read a schedule: the emulator cases also check what Coolify stored.

var backupResources = map[string]func() resource.Resource{
	"application": storage.NewApplicationStorageBackupResource,
	"database":    storage.NewDatabaseStorageBackupResource,
	"service":     storage.NewServiceStorageBackupResource,
}

func (s storageType) backupAddr() string { return "coolify_" + s.name + "_backup.test" }

// backupStorage is the storage "test" that can have a schedule.
func (s storageType) backupStorage() string {
	if s.persistent {
		return s.main()
	}
	return s.storage("test", "  type         = \"file\"\n  mount_path   = \"/data\"\n  is_directory = true\n  fs_path      = \"tfacc-data\"")
}

// backup is the schedule "test" of the storage "test" with the body.
func (s storageType) backup(body string) string {
	return fmt.Sprintf("\nresource \"coolify_%s_backup\" \"test\" {\n  %s = %s\n  storage_uuid = coolify_%s.test.uuid\n%s\n}\n",
		s.name, s.parent, s.expr, s.name, body)
}

func TestAccApplicationStorageBackup_basic(t *testing.T) {
	tfresource.Test(t, testStorageBackupBasic(t, applicationStorage, nil))
}
func TestAccApplicationStorageBackup_disappears(t *testing.T) {
	tfresource.Test(t, testStorageBackupDisappears(t, applicationStorage))
}
func TestAccApplicationStorageBackup_validation(t *testing.T) {
	tfresource.Test(t, testStorageBackupValidation(t, applicationStorage))
}
func TestAccDatabaseStorageBackup_basic(t *testing.T) {
	tfresource.Test(t, testStorageBackupBasic(t, databaseStorage, nil))
}
func TestAccDatabaseStorageBackup_disappears(t *testing.T) {
	tfresource.Test(t, testStorageBackupDisappears(t, databaseStorage))
}
func TestAccDatabaseStorageBackup_validation(t *testing.T) {
	tfresource.Test(t, testStorageBackupValidation(t, databaseStorage))
}
func TestAccServiceStorageBackup_basic(t *testing.T) {
	tfresource.Test(t, testStorageBackupBasic(t, serviceStorage, nil))
}
func TestAccServiceStorageBackup_disappears(t *testing.T) {
	tfresource.Test(t, testStorageBackupDisappears(t, serviceStorage))
}
func TestAccServiceStorageBackup_validation(t *testing.T) {
	tfresource.Test(t, testStorageBackupValidation(t, serviceStorage))
}

func TestApplicationStorageBackup_basic(t *testing.T) {
	tfresource.UnitTest(t, testStorageBackupBasic(t, applicationStorage, acctest.NewDestinationTestEmulator(t)))
}
func TestApplicationStorageBackup_disappears(t *testing.T) {
	storageEmulatorTest(t, applicationStorage, testStorageBackupDisappears)
}
func TestApplicationStorageBackup_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testStorageBackupValidation(t, applicationStorage))
}
func TestDatabaseStorageBackup_basic(t *testing.T) {
	tfresource.UnitTest(t, testStorageBackupBasic(t, databaseStorage, acctest.NewDestinationTestEmulator(t)))
}
func TestDatabaseStorageBackup_disappears(t *testing.T) {
	storageEmulatorTest(t, databaseStorage, testStorageBackupDisappears)
}
func TestDatabaseStorageBackup_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testStorageBackupValidation(t, databaseStorage))
}
func TestServiceStorageBackup_basic(t *testing.T) {
	tfresource.UnitTest(t, testStorageBackupBasic(t, serviceStorage, acctest.NewDestinationTestEmulator(t)))
}
func TestServiceStorageBackup_disappears(t *testing.T) {
	storageEmulatorTest(t, serviceStorage, testStorageBackupDisappears)
}
func TestServiceStorageBackup_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testStorageBackupValidation(t, serviceStorage))
}

// TestStorageBackup_replace: only the parent and the storage replace a schedule.
func TestStorageBackup_replace(t *testing.T) {
	for kindName, newResource := range backupResources {
		s := allStorageTypes[kindName]
		t.Run(kindName, func(t *testing.T) {
			acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, newResource()), s.parent, "storage_uuid")
		})
	}
}

// testStorageBackupBasic: create a schedule, change it in place (same uuid), remove a setting (it
// goes back to the default), and destroy it before the storage (Coolify refuses the other order).
// With the emulator (emu), it also checks what Coolify stored.
func testStorageBackupBasic(t *testing.T, s storageType, emu *emulator.Emulator) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(body string, action plancheck.ResourceActionType, want map[string]any) tfresource.TestStep {
		checks := []statecheck.StateCheck{sameUUID.AddStateValue(s.backupAddr(), tfjsonpath.New("uuid"))}
		for name, value := range want {
			var check knownvalue.Check
			switch v := value.(type) {
			case string:
				check = knownvalue.StringExact(v)
			case bool:
				check = knownvalue.Bool(v)
			case int:
				check = knownvalue.Int64Exact(int64(v))
			case float64:
				check = knownvalue.Float64Exact(v)
			}
			checks = append(checks, statecheck.ExpectKnownValue(s.backupAddr(), tfjsonpath.New(name), check))
		}
		return tfresource.TestStep{
			Config: s.config(prefix, s.backupStorage(), s.backup(body)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.backupAddr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: checks,
			Check:             testCheckStorageBackupStored(s, emu, want),
		}
	}
	return s.testCase(t,
		step("  frequency = \"0 3 1 1 *\"", plancheck.ResourceActionCreate, map[string]any{
			"frequency": "0 3 1 1 *", "enabled": true, "save_s3": false, "stop_during_backup": false,
			"retention_amount_locally": 7, "retention_days_locally": 0, "retention_max_storage_locally": 0.0, "timeout": 36000}),
		// The S3 retention is kept without save_s3 too (for a later upload).
		step(`  frequency = "yearly"
  enabled = false
  retention_amount_locally = 3
  retention_max_storage_locally = 1.5
  timeout = 600
  retention_amount_s3 = 5
  retention_days_s3 = 30
  retention_max_storage_s3 = 2.5
  missing_backup_notification_days = 3`,
			plancheck.ResourceActionUpdate, map[string]any{
				"frequency": "yearly", "enabled": false, "retention_amount_locally": 3, "retention_max_storage_locally": 1.5, "timeout": 600,
				"retention_amount_s3": 5, "retention_days_s3": 30, "retention_max_storage_s3": 2.5, "missing_backup_notification_days": 3}),
		step("  frequency = \"yearly\"\n  enabled = false", plancheck.ResourceActionUpdate, map[string]any{
			"retention_amount_locally": 7, "retention_max_storage_locally": 0.0, "timeout": 36000,
			"retention_amount_s3": 7, "retention_days_s3": 0, "retention_max_storage_s3": 0.0, "missing_backup_notification_days": 0}),
	)
}

// testCheckStorageBackupStored compares the emulator's schedule with want (nothing on a real
// Coolify: it has no API to read a schedule).
func testCheckStorageBackupStored(s storageType, emu *emulator.Emulator, want map[string]any) tfresource.TestCheckFunc {
	return func(st *terraform.State) error {
		if emu == nil {
			return nil
		}
		attrs := st.RootModule().Resources[s.backupAddr()].Primary.Attributes
		stored := emu.StorageBackup(attrs["storage_uuid"])
		if stored == nil {
			return fmt.Errorf("storage %s has no backup schedule in the emulator", attrs["storage_uuid"])
		}
		if stored["uuid"] != attrs["uuid"] {
			return fmt.Errorf("schedule uuid %v, state %s", stored["uuid"], attrs["uuid"])
		}
		for name, value := range want {
			got := stored[name]
			if n, ok := value.(int); ok {
				value = float64(n) // JSON numbers
			}
			if got != value {
				return fmt.Errorf("stored %s = %v, want %v", name, got, value)
			}
		}
		return nil
	}
}

// testStorageBackupDisappears: when the storage is deleted outside Terraform (its schedule first),
// the next plan wants to create both again.
func testStorageBackupDisappears(t *testing.T, s storageType) tfresource.TestCase {
	return s.testCase(t, tfresource.TestStep{
		Config: s.config(tfacctest.RandomWithPrefix("tfacc"), s.backupStorage(), s.backup(`  frequency = "0 3 1 1 *"`)),
		Check: func(st *terraform.State) error {
			attrs := st.RootModule().Resources[s.addr("test")].Primary.Attributes
			item := s.listPath(attrs) + "/" + attrs["uuid"]
			if err := acctest.Client(t).DeleteStorageBackup(t.Context(), item+"/backups"); err != nil {
				return err
			}
			return acctest.Client(t).DeleteStorage(t.Context(), item)
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(s.addr("test"), plancheck.ResourceActionCreate),
				plancheck.ExpectResourceAction(s.backupAddr(), plancheck.ResourceActionCreate),
			},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testStorageBackupValidation: plan-time validation copies the S3 and range rules; API errors reach
// the user verbatim.
func testStorageBackupValidation(t *testing.T, s storageType) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	fail := func(body, message string) tfresource.TestStep {
		return tfresource.TestStep{Config: s.config(prefix, s.backupStorage(), s.backup(body)), ExpectError: acctest.ErrorText(message)}
	}
	steps := []tfresource.TestStep{
		fail("  frequency = \"daily\"\n  save_s3 = true", "save_s3 needs s3_storage_uuids."),
		fail("  frequency = \"daily\"\n  s3_storage_uuids = [\"x\"]", "s3_storage_uuids needs save_s3 = true."),
		fail("  frequency = \"daily\"\n  disable_local_backup = true", "Local backups can only be disabled when S3 backups are enabled"),
		fail("  frequency = \"daily\"\n  timeout = 30", "Attribute timeout value must be between 60 and 36000"),
		fail("  frequency = \"every day\"", "The frequency must be a valid cron or human expression."),
		{
			// A file (not a directory) cannot be backed up.
			Config:      s.config(prefix, s.storage("test", fileBody("/tfacc.conf")), s.backup(`  frequency = "daily"`)),
			ExpectError: regexp.MustCompile(`Only directory file storages can be backed up\.`),
		},
	}
	if !acctest.CanDeploy(t) {
		steps = append(steps, fail("  frequency = \"0 3 1 1 *\"\n  stop_during_backup = true",
			"HTTP 403: Missing required permissions: deploy. A backup that stops the containers needs a token with the deploy permission."))
	}
	// The destroy at the end runs with this config.
	return s.testCase(t, append(steps, tfresource.TestStep{Config: s.config(prefix)})...)
}
