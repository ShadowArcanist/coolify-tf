package databasebackup_test

import (
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/databasebackup"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The backup tests follow the scheduled task tests: TestAccDatabaseBackup_<case> runs against a
// real Coolify, TestDatabaseBackup_<case> against the Coolify emulator. Each config creates a
// PostgreSQL database (never started) and the backup. Backups need no deploy permission (only
// backup_now does, which the provider never sends). The S3 storages have public endpoints that
// nobody connects to: Coolify resolves the host and refuses private addresses, and creating a
// backup does not connect to the storage.

const backupAddr = "coolify_database_backup.test"

// The frequency of the enabled backups: once a year, so a CI run does not start a backup.
const yearly = "0 0 1 1 *"

// config is the PostgreSQL database "test", the S3 storages "a" and "b" and the backup "test" with
// the attributes in body.
func config(prefix, body string) string {
	return configOn(prefix, "test", body)
}

// configOn places the backup on the database "test" or "other" of parents.
func configOn(prefix, database, body string) string {
	return parents(prefix) + fmt.Sprintf(`
resource "coolify_database_backup" "test" {
  database_uuid = coolify_postgresql.%s.uuid
%s
}
`, database, body)
}

// parents are the PostgreSQL databases "test" and "other" and the S3 storages "a" and "b".
func parents(prefix string) string {
	return acctest.DatabaseConfig("coolify_postgresql", prefix, "") + fmt.Sprintf(`
resource "coolify_postgresql" "other" {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
}

resource "coolify_s3_storage" "a" {
  name     = "%[1]s-a"
  endpoint = "https://s3.us-east-1.amazonaws.com"
  bucket   = "tfacc-backups-a"
  region   = "us-east-1"
  key      = "tfacc-access-key"
  secret   = "tfacc-secret-key"
}

resource "coolify_s3_storage" "b" {
  name     = "%[1]s-b"
  endpoint = "https://s3.eu-central-1.amazonaws.com"
  bucket   = "tfacc-backups-b"
  region   = "eu-central-1"
  key      = "tfacc-access-key"
  secret   = "tfacc-secret-key"
}
`, prefix)
}

func expect(attr string, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(backupAddr, tfjsonpath.New(attr), value)
}

func testCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckDatabaseBackupDestroyed(t),
		Steps:                    steps,
	}
}

func emulatorTest(t *testing.T, testCase func(*testing.T) tfresource.TestCase) {
	t.Helper()
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testCase(t))
}

func TestAccDatabaseBackup_basic(t *testing.T)   { tfresource.Test(t, testDatabaseBackupBasic(t)) }
func TestAccDatabaseBackup_update(t *testing.T)  { tfresource.Test(t, testDatabaseBackupUpdate(t)) }
func TestAccDatabaseBackup_replace(t *testing.T) { tfresource.Test(t, testDatabaseBackupReplace(t)) }
func TestAccDatabaseBackup_import(t *testing.T)  { tfresource.Test(t, testDatabaseBackupImport(t)) }
func TestAccDatabaseBackup_disappears(t *testing.T) {
	tfresource.Test(t, testDatabaseBackupDisappears(t))
}
func TestAccDatabaseBackup_validation(t *testing.T) {
	tfresource.Test(t, testDatabaseBackupValidation(t))
}
func TestAccDatabaseBackup_deleteS3(t *testing.T) {
	tfresource.Test(t, testDatabaseBackupDeleteS3(t, nil))
}

func TestDatabaseBackup_basic(t *testing.T)      { emulatorTest(t, testDatabaseBackupBasic) }
func TestDatabaseBackup_update(t *testing.T)     { emulatorTest(t, testDatabaseBackupUpdate) }
func TestDatabaseBackup_import(t *testing.T)     { emulatorTest(t, testDatabaseBackupImport) }
func TestDatabaseBackup_disappears(t *testing.T) { emulatorTest(t, testDatabaseBackupDisappears) }

func TestDatabaseBackup_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, databasebackup.NewDatabaseBackupResource()), "database_uuid")
	emulatorTest(t, testDatabaseBackupReplace)
}

func TestDatabaseBackup_deleteS3(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testDatabaseBackupDeleteS3(t, emu))
}

func TestDatabaseBackup_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testDatabaseBackupValidation(t))
}

// TestDatabaseBackup_readBackFails: a backup whose read-back fails after the create stays in the
// state (tainted) and is replaced on the next apply.
func TestDatabaseBackup_readBackFails(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.ExpectRejections = true
	prefix := tfacctest.RandomWithPrefix("tfacc")
	cfg := config(prefix, fmt.Sprintf("  frequency = %q\n", yearly))
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			// The parents first, so that the failing GET is the backup's read-back.
			{Config: parents(prefix)},
			{
				PreConfig:   emu.FailNextReadBack,
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Error reading database backup after create`),
			},
			{
				Config: cfg,
				Check: func(*terraform.State) error {
					if n := emu.Count("database backups"); n != 1 {
						return fmt.Errorf("Coolify has %d database backups, want 1 (the tainted one replaced)", n)
					}
					return nil
				},
			},
		},
	})
}

// testDatabaseBackupBasic: create with Coolify's defaults, read back, no changes on the second plan.
func testDatabaseBackupBasic(t *testing.T) tfresource.TestCase {
	return testCase(t, tfresource.TestStep{
		Config: config(tfacctest.RandomWithPrefix("tfacc"), fmt.Sprintf("  frequency = %q\n", yearly)),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(backupAddr, plancheck.ResourceActionCreate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: []statecheck.StateCheck{
			expect("uuid", knownvalue.NotNull()),
			expect("frequency", knownvalue.StringExact(yearly)),
			expect("enabled", knownvalue.Bool(true)),
			expect("save_s3", knownvalue.Bool(false)),
			expect("s3_storage_uuid", knownvalue.Null()),
			expect("s3_storage_uuids", knownvalue.Null()),
			expect("disable_local_backup", knownvalue.Bool(false)),
			// Coolify takes postgres_db of the database (default "postgres").
			expect("databases_to_backup", knownvalue.StringExact("postgres")),
			expect("dump_all", knownvalue.Bool(false)),
			expect("database_backup_retention_amount_locally", knownvalue.Int64Exact(0)),
			expect("database_backup_retention_days_locally", knownvalue.Int64Exact(0)),
			expect("database_backup_retention_max_storage_locally", knownvalue.Float64Exact(0)),
			expect("database_backup_retention_amount_s3", knownvalue.Int64Exact(0)),
			expect("database_backup_retention_days_s3", knownvalue.Int64Exact(0)),
			expect("database_backup_retention_max_storage_s3", knownvalue.Float64Exact(0)),
			expect("timeout", knownvalue.Int64Exact(3600)),
			expect("missing_backup_notification_days", knownvalue.Int64Exact(0)),
		},
		Check: testCheckDatabaseBackupMatchesAPI(t),
	})
}

// testDatabaseBackupUpdate: every field changes in place (same uuid), the S3 storages too; removed
// attributes go back to Coolify's defaults.
func testDatabaseBackupUpdate(t *testing.T) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(body string, action plancheck.ResourceActionType, checks ...statecheck.StateCheck) tfresource.TestStep {
		return tfresource.TestStep{
			Config: config(prefix, body),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(backupAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: append(checks, sameUUID.AddStateValue(backupAddr, tfjsonpath.New("uuid"))),
			Check:             testCheckDatabaseBackupMatchesAPI(t),
		}
	}
	return testCase(t,
		step(fmt.Sprintf("  frequency = %q\n", yearly), plancheck.ResourceActionCreate),
		step(`  frequency            = "*/30 * * * *"
  enabled              = false
  save_s3              = true
  s3_storage_uuid      = coolify_s3_storage.a.uuid
  disable_local_backup = true
  databases_to_backup  = "postgres,app"
  dump_all             = true
  timeout              = 120

  database_backup_retention_amount_locally      = 3
  database_backup_retention_days_locally        = 7
  database_backup_retention_max_storage_locally = 1.5
  database_backup_retention_amount_s3           = 10
  database_backup_retention_days_s3             = 30
  database_backup_retention_max_storage_s3      = 20.25
  missing_backup_notification_days              = 2
`, plancheck.ResourceActionUpdate,
			expect("frequency", knownvalue.StringExact("*/30 * * * *")),
			expect("enabled", knownvalue.Bool(false)),
			expect("save_s3", knownvalue.Bool(true)),
			statecheck.CompareValuePairs(backupAddr, tfjsonpath.New("s3_storage_uuid"), "coolify_s3_storage.a", tfjsonpath.New("uuid"), compare.ValuesSame()),
			expect("s3_storage_uuids", knownvalue.SetSizeExact(1)),
			expect("disable_local_backup", knownvalue.Bool(true)),
			expect("databases_to_backup", knownvalue.StringExact("postgres,app")),
			expect("dump_all", knownvalue.Bool(true)),
			expect("timeout", knownvalue.Int64Exact(120)),
			expect("database_backup_retention_amount_locally", knownvalue.Int64Exact(3)),
			expect("database_backup_retention_days_locally", knownvalue.Int64Exact(7)),
			expect("database_backup_retention_max_storage_locally", knownvalue.Float64Exact(1.5)),
			expect("database_backup_retention_amount_s3", knownvalue.Int64Exact(10)),
			expect("database_backup_retention_days_s3", knownvalue.Int64Exact(30)),
			expect("database_backup_retention_max_storage_s3", knownvalue.Float64Exact(20.25)),
			expect("missing_backup_notification_days", knownvalue.Int64Exact(2)),
		),
		// Two storages, b the primary one.
		step(`  frequency        = "*/30 * * * *"
  enabled          = false
  save_s3          = true
  s3_storage_uuids = [coolify_s3_storage.a.uuid, coolify_s3_storage.b.uuid]
  s3_storage_uuid  = coolify_s3_storage.b.uuid
`, plancheck.ResourceActionUpdate,
			expect("s3_storage_uuids", knownvalue.SetSizeExact(2)),
			statecheck.CompareValuePairs(backupAddr, tfjsonpath.New("s3_storage_uuid"), "coolify_s3_storage.b", tfjsonpath.New("uuid"), compare.ValuesSame()),
		),
		// Without s3_storage_uuid the primary storage stays: no change.
		step(`  frequency        = "*/30 * * * *"
  enabled          = false
  save_s3          = true
  s3_storage_uuids = [coolify_s3_storage.a.uuid, coolify_s3_storage.b.uuid]
`, plancheck.ResourceActionNoop,
			statecheck.CompareValuePairs(backupAddr, tfjsonpath.New("s3_storage_uuid"), "coolify_s3_storage.b", tfjsonpath.New("uuid"), compare.ValuesSame()),
		),
		// Without the S3 attributes the backup has no storage; databases_to_backup keeps its value.
		step(fmt.Sprintf("  frequency = %q\n", yearly), plancheck.ResourceActionUpdate,
			expect("enabled", knownvalue.Bool(true)),
			expect("save_s3", knownvalue.Bool(false)),
			expect("s3_storage_uuid", knownvalue.Null()),
			expect("s3_storage_uuids", knownvalue.Null()),
			expect("disable_local_backup", knownvalue.Bool(false)),
			expect("databases_to_backup", knownvalue.StringExact("postgres,app")),
			expect("dump_all", knownvalue.Bool(false)),
			expect("timeout", knownvalue.Int64Exact(3600)),
			expect("database_backup_retention_max_storage_s3", knownvalue.Float64Exact(0)),
		),
	)
}

// testDatabaseBackupReplace: a backup cannot move to another database, so a new database creates
// a new backup.
func testDatabaseBackupReplace(t *testing.T) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	body := fmt.Sprintf("  frequency = %q\n  enabled   = false\n", yearly)
	return testCase(t,
		tfresource.TestStep{Config: configOn(prefix, "test", body)},
		tfresource.TestStep{
			Config: configOn(prefix, "other", body),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(backupAddr, plancheck.ResourceActionDestroyBeforeCreate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: testCheckDatabaseBackupMatchesAPI(t),
		},
	)
}

// testDatabaseBackupImport: import by "<database_uuid>/<backup_uuid>" gives the same state.
func testDatabaseBackupImport(t *testing.T) tfresource.TestCase {
	return testCase(t,
		tfresource.TestStep{Config: config(tfacctest.RandomWithPrefix("tfacc"), `  frequency        = "0 3 * * *"
  enabled          = false
  save_s3          = true
  s3_storage_uuids = [coolify_s3_storage.a.uuid, coolify_s3_storage.b.uuid]
  timeout          = 600
`)},
		tfresource.TestStep{
			ResourceName:                         backupAddr,
			ImportState:                          true,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "uuid",
			ImportStateIdFunc: func(s *terraform.State) (string, error) {
				attrs := s.RootModule().Resources[backupAddr].Primary.Attributes
				return attrs["database_uuid"] + "/" + attrs["uuid"], nil
			},
		},
	)
}

// testDatabaseBackupDisappears: when the backup is deleted outside Terraform, the next plan wants
// to create it again instead of failing.
func testDatabaseBackupDisappears(t *testing.T) tfresource.TestCase {
	return testCase(t, tfresource.TestStep{
		Config: config(tfacctest.RandomWithPrefix("tfacc"), fmt.Sprintf("  frequency = %q\n", yearly)),
		Check: func(s *terraform.State) error {
			attrs := s.RootModule().Resources[backupAddr].Primary.Attributes
			return acctest.Client(t).DeleteDatabaseBackup(t.Context(), attrs["database_uuid"], attrs["uuid"], false)
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(backupAddr, plancheck.ResourceActionCreate)},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testDatabaseBackupDeleteS3: a destroy keeps the S3 copies by default; delete_s3 = true changes
// only the state (no request) and the next destroy sends it. No backup runs in the tests, so there
// are no S3 copies: a real Coolify proves only that it takes the option (the backup is gone after
// the destroy); the emulator also checks the delete_s3 that Coolify read. emu is nil against a
// real Coolify.
func testDatabaseBackupDeleteS3(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	var uuids []string
	var patchPath string // the PATCH path of the second backup
	remember := func(s *terraform.State) error {
		attrs := s.RootModule().Resources[backupAddr].Primary.Attributes
		uuids = append(uuids, attrs["uuid"])
		patchPath = "/databases/" + attrs["database_uuid"] + "/backups/" + attrs["uuid"]
		return nil
	}
	destroyed := func(i int, want bool) tfresource.TestCheckFunc {
		return func(*terraform.State) error {
			if emu == nil {
				return nil
			}
			if got, deleted := emu.DatabaseBackupDeleteS3(uuids[i]); !deleted || got != want {
				return fmt.Errorf("backup %s: deleted %t with delete_s3 = %t, want deleted with %t", uuids[i], deleted, got, want)
			}
			return nil
		}
	}
	var patches int
	countPatches := func(*terraform.State) error {
		if emu != nil {
			patches = len(emu.RequestBodies("PATCH", patchPath))
		}
		return nil
	}
	body := fmt.Sprintf("  frequency = %q\n", yearly)
	return testCase(t,
		tfresource.TestStep{Config: config(prefix, body), Check: remember, ConfigStateChecks: []statecheck.StateCheck{
			expect("delete_s3", knownvalue.Bool(false)),
		}},
		tfresource.TestStep{Config: parents(prefix), Check: destroyed(0, false)},
		tfresource.TestStep{Config: config(prefix, body), Check: tfresource.ComposeTestCheckFunc(remember, countPatches)},
		tfresource.TestStep{
			Config: config(prefix, body+"  delete_s3 = true\n"),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(backupAddr, plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{expect("delete_s3", knownvalue.Bool(true))},
			Check: func(s *terraform.State) error {
				if emu == nil {
					return nil
				}
				if n := len(emu.RequestBodies("PATCH", patchPath)); n != patches {
					return fmt.Errorf("the change of delete_s3 sent %d PATCH requests, want none", n-patches)
				}
				return testCheckDatabaseBackupMatchesAPI(t)(s)
			},
		},
		tfresource.TestStep{Config: parents(prefix), Check: destroyed(1, true)},
	)
}

// testDatabaseBackupValidation: plan-time validation copies Coolify's rules; a database type
// without backups reaches the user with Coolify's message.
func testDatabaseBackupValidation(t *testing.T) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	invalid := func(body string, message *regexp.Regexp) tfresource.TestStep {
		return tfresource.TestStep{Config: config(prefix, body), ExpectError: message}
	}
	return testCase(t,
		invalid(`  frequency = "every_day"`, regexp.MustCompile(`Invalid frequency`)),
		invalid(`  frequency = "0 0 31 2 *"`, regexp.MustCompile(`Invalid frequency`)),
		invalid(`  frequency = " daily"`, acctest.ErrorText("must not start or end with whitespace")),
		invalid("  frequency = \"daily\"\n  timeout = 59", acctest.ErrorText("value must be between 60 and 36000")),
		invalid("  frequency = \"daily\"\n  missing_backup_notification_days = 366", acctest.ErrorText("value must be between 0 and 365")),
		invalid("  frequency = \"daily\"\n  database_backup_retention_days_s3 = -1", acctest.ErrorText("value must be between 0 and")),
		invalid("  frequency = \"daily\"\n  database_backup_retention_max_storage_locally = -0.5", acctest.ErrorText("value must be at least 0")),
		invalid("  frequency = \"daily\"\n  databases_to_backup = \"app;drop\"", acctest.ErrorText(`Coolify refuses a database name with ";"`)),
		invalid("  frequency = \"daily\"\n  databases_to_backup = \"\"", acctest.ErrorText("string length must be at least 1")),
		invalid("  frequency = \"daily\"\n  save_s3 = true", acctest.ErrorText("Coolify needs s3_storage_uuid or s3_storage_uuids when save_s3 is true")),
		invalid("  frequency = \"daily\"\n  disable_local_backup = true", acctest.ErrorText("only when save_s3 is true")),
		invalid("  frequency = \"daily\"\n  s3_storage_uuids = []", acctest.ErrorText("set must contain at least 1 elements")),
		invalid(`  frequency        = "daily"
  s3_storage_uuids = [coolify_s3_storage.a.uuid]
  s3_storage_uuid  = "not-in-the-list"
`, acctest.ErrorText("Coolify needs s3_storage_uuid to be one of s3_storage_uuids")),
		tfresource.TestStep{
			// Redis, KeyDB and Dragonfly have no backups. The test keeps the Redis database out of
			// the other steps: the destroy at the end runs with this config.
			Config: acctest.DatabaseConfig("coolify_redis", prefix, "") + `
resource "coolify_database_backup" "test" {
  database_uuid = coolify_redis.test.uuid
  frequency     = "0 0 1 1 *"
}
`,
			ExpectError: acctest.ErrorText("HTTP 422: Scheduled backups are not supported for this database type."),
		},
	)
}

// findBackup returns the backup at backupAddr from the list of its database.
func findBackup(t *testing.T, s *terraform.State) (*client.DatabaseBackup, error) {
	attrs := s.RootModule().Resources[backupAddr].Primary.Attributes
	backups, err := acctest.Client(t).ListDatabaseBackups(t.Context(), attrs["database_uuid"])
	if err != nil {
		return nil, err
	}
	for i := range backups {
		if backups[i].UUID == attrs["uuid"] {
			return &backups[i], nil
		}
	}
	return nil, fmt.Errorf("backup %s not in the list of database %s", attrs["uuid"], attrs["database_uuid"])
}

// testCheckDatabaseBackupMatchesAPI compares the state with the list from the API.
func testCheckDatabaseBackupMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		b, err := findBackup(t, s)
		if err != nil {
			return err
		}
		attrs := s.RootModule().Resources[backupAddr].Primary.Attributes
		str := func(p *string) string {
			if p == nil {
				return ""
			}
			return *p
		}
		float := func(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
		want := map[string]string{
			"frequency": b.Frequency, "enabled": strconv.FormatBool(b.Enabled), "save_s3": strconv.FormatBool(b.SaveS3),
			"disable_local_backup": strconv.FormatBool(b.DisableLocalBackup), "databases_to_backup": str(b.DatabasesToBackup),
			"dump_all": strconv.FormatBool(b.DumpAll), "s3_storage_uuid": str(b.S3StorageUUID),
			"s3_storage_uuids.#":                            strconv.Itoa(len(b.S3StorageUUIDs)),
			"database_backup_retention_amount_locally":      strconv.FormatInt(b.RetentionAmountLocally, 10),
			"database_backup_retention_days_locally":        strconv.FormatInt(b.RetentionDaysLocally, 10),
			"database_backup_retention_max_storage_locally": float(b.RetentionMaxStorageLocally),
			"database_backup_retention_amount_s3":           strconv.FormatInt(b.RetentionAmountS3, 10),
			"database_backup_retention_days_s3":             strconv.FormatInt(b.RetentionDaysS3, 10),
			"database_backup_retention_max_storage_s3":      float(b.RetentionMaxStorageS3),
			"timeout":                          strconv.FormatInt(b.Timeout, 10),
			"missing_backup_notification_days": strconv.FormatInt(b.MissingBackupNotificationDays, 10),
		}
		if len(b.S3StorageUUIDs) == 0 {
			want["s3_storage_uuids.#"] = "" // null set
		}
		for attr, value := range want {
			if attrs[attr] != value {
				return fmt.Errorf("state %s = %q, API %q", attr, attrs[attr], value)
			}
		}
		return nil
	}
}

// testCheckDatabaseBackupDestroyed: after destroy the database is gone (404) or has no backup of
// the test.
func testCheckDatabaseBackupDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_database_backup" {
				continue
			}
			backups, err := acctest.Client(t).ListDatabaseBackups(t.Context(), rs.Primary.Attributes["database_uuid"])
			if client.IsNotFound(err) {
				continue
			}
			if err != nil {
				return err
			}
			for _, b := range backups {
				if b.UUID == rs.Primary.Attributes["uuid"] {
					return fmt.Errorf("database backup %s still exists", b.UUID)
				}
			}
		}
		return nil
	}
}
