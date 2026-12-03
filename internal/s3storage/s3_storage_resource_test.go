package s3storage_test

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/s3storage"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The S3 storage tests follow the project tests: TestAccS3Storage_<case> runs against a real
// Coolify, TestS3Storage_<case> against the Coolify emulator. Creating or changing a storage
// does not connect to it, so the tests need no S3 server; Coolify only resolves the endpoint
// host and refuses private addresses, so the endpoints are public names that nobody connects to.

const s3StorageAddr = "coolify_s3_storage.test"

const (
	testS3Endpoint      = "https://s3.us-east-1.amazonaws.com"
	testS3OtherEndpoint = "https://s3.eu-central-1.amazonaws.com"
)

func TestAccS3Storage_basic(t *testing.T) { tfresource.Test(t, testS3StorageBasic(t)) }
func TestAccS3Storage_update(t *testing.T) {
	acctest.SkipBelow(t, "4.7.0") // uses type or skip_tls_verification
	tfresource.Test(t, testS3StorageUpdate(t))
}
func TestAccS3Storage_replace(t *testing.T) {
	acctest.SkipBelow(t, "4.7.0") // uses type or skip_tls_verification
	tfresource.Test(t, testS3StorageReplace(t))
}
func TestAccS3Storage_import(t *testing.T) {
	acctest.SkipBelow(t, "4.7.0") // uses type or skip_tls_verification
	tfresource.Test(t, testS3StorageImport(t))
}
func TestAccS3Storage_disappears(t *testing.T) { tfresource.Test(t, testS3StorageDisappears(t)) }
func TestAccS3Storage_validation(t *testing.T) { tfresource.Test(t, testS3StorageValidation(t)) }
func TestAccS3Storage_writeOnly(t *testing.T)  { tfresource.Test(t, testS3StorageWriteOnly(t, nil)) }
func TestAccS3Storage_types(t *testing.T) {
	acctest.SkipBelow(t, "4.7.0") // uses type or skip_tls_verification
	tfresource.Test(t, testS3StorageTypes(t))
}
func TestAccS3Storage_pathStyle(t *testing.T) { tfresource.Test(t, testS3StoragePathStyle(t)) }

func TestS3Storage_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testS3StorageBasic(t))
}

func TestS3Storage_update(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testS3StorageUpdate(t))
}

func TestS3Storage_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, s3storage.NewS3StorageResource()), "type")
	emulator.New(t)
	tfresource.UnitTest(t, testS3StorageReplace(t))
}

func TestS3Storage_import(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testS3StorageImport(t))
}

func TestS3Storage_disappears(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testS3StorageDisappears(t))
}

func TestS3Storage_validation(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testS3StorageValidation(t))
}

func TestS3Storage_writeOnly(t *testing.T) {
	emu := emulator.New(t)
	tfresource.UnitTest(t, testS3StorageWriteOnly(t, emu))
}

func TestS3Storage_types(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testS3StorageTypes(t))
}

func TestS3Storage_pathStyle(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testS3StoragePathStyle(t))
}

// TestS3Storage_readBackFails checks that a storage whose read-back fails after create stays in
// the state (tainted) and is replaced on the next apply.
func TestS3Storage_readBackFails(t *testing.T) {
	emu := emulator.New(t)
	emu.ExpectRejections = true
	emu.FailNextReadBack()
	config := testS3StorageConfig(tfacctest.RandomWithPrefix("tfacc"), s3Attrs(testS3Endpoint, "tfacc-bucket", "us-east-1")...)
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`Error reading S3 storage after create`),
			},
			{
				Config: config,
				Check: func(*terraform.State) error {
					if n := emu.Count("s3 storages"); n != 1 {
						return fmt.Errorf("Coolify has %d S3 storages, want 1 (the tainted one replaced)", n)
					}
					return nil
				},
			},
		},
	})
}

func TestS3Storage_schema(t *testing.T) {
	for name, attr := range acctest.ResourceSchema(t, s3storage.NewS3StorageResource()).Attributes {
		secret := name == "key" || name == "key_wo" || name == "secret" || name == "secret_wo"
		if got := attr.IsSensitive(); got != secret {
			t.Errorf("attribute %s: Sensitive = %t, want %t", name, got, secret)
		}
		if got, want := attr.IsWriteOnly(), strings.HasSuffix(name, "_wo"); got != want {
			t.Errorf("attribute %s: WriteOnly = %t, want %t", name, got, want)
		}
	}
}

// testS3StorageConfig is the storage "test" with the given attribute lines.
func testS3StorageConfig(name string, attrs ...string) string {
	return fmt.Sprintf(`
resource "coolify_s3_storage" "test" {
  name = %q
  %s
}
`, name, strings.Join(attrs, "\n  "))
}

// s3Attrs are the attribute lines of an S3 storage with a key and a secret.
func s3Attrs(endpoint, bucket, region string, extra ...string) []string {
	return append([]string{
		fmt.Sprintf("endpoint = %q", endpoint),
		fmt.Sprintf("bucket   = %q", bucket),
		fmt.Sprintf("region   = %q", region),
		`key      = "tfacc-access-key"`,
		`secret   = "tfacc-secret-key"`,
	}, extra...)
}

func expect(addr, attr string, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(addr, tfjsonpath.New(attr), value)
}

// testS3StorageBasic: create, read back, no changes on second plan, delete.
func testS3StorageBasic(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckS3StorageDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testS3StorageConfig(name, s3Attrs(testS3Endpoint, "tfacc-bucket", "us-east-1", `description = "Created by Terraform tests"`)...),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s3StorageAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					expect(s3StorageAddr, "uuid", knownvalue.NotNull()),
					expect(s3StorageAddr, "type", knownvalue.StringExact("s3")),
					expect(s3StorageAddr, "name", knownvalue.StringExact(name)),
					expect(s3StorageAddr, "description", knownvalue.StringExact("Created by Terraform tests")),
					expect(s3StorageAddr, "endpoint", knownvalue.StringExact(testS3Endpoint)),
					expect(s3StorageAddr, "bucket", knownvalue.StringExact("tfacc-bucket")),
					expect(s3StorageAddr, "region", knownvalue.StringExact("us-east-1")),
					expect(s3StorageAddr, "use_path_style_endpoint", knownvalue.Bool(true)),
					expect(s3StorageAddr, "skip_tls_verification", knownvalue.Bool(false)),
					expect(s3StorageAddr, "is_usable", knownvalue.Bool(false)),
					expect(s3StorageAddr, "private_key_uuid", knownvalue.Null()),
					expect(s3StorageAddr, "key", knownvalue.StringExact("tfacc-access-key")),
					expect(s3StorageAddr, "secret", knownvalue.StringExact("tfacc-secret-key")),
				},
				Check: testCheckS3StorageMatchesAPI(t),
			},
			{
				// Without a description.
				Config: testS3StorageConfig(name, s3Attrs(testS3Endpoint, "tfacc-bucket", "us-east-1")...),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s3StorageAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{expect(s3StorageAddr, "description", knownvalue.Null())},
				Check:             testCheckS3StorageMatchesAPI(t),
			},
		},
	}
}

// testS3StorageUpdate: every field except the type updates in place (same uuid). Without
// skip_tls_verification it goes back to false; without use_path_style_endpoint and is_usable
// they keep their values.
func testS3StorageUpdate(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(config string, checks ...statecheck.StateCheck) tfresource.TestStep {
		return tfresource.TestStep{
			Config: config,
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s3StorageAddr, plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: append(checks, sameUUID.AddStateValue(s3StorageAddr, tfjsonpath.New("uuid"))),
			Check:             testCheckS3StorageMatchesAPI(t),
		}
	}
	changed := []string{
		fmt.Sprintf("endpoint = %q", testS3OtherEndpoint),
		`bucket   = "tfacc-other-bucket"`,
		`region   = "eu-central-1"`,
		`key      = "tfacc-other-access-key"`,
		`secret   = "tfacc-other-secret-key"`,
		`description = "second"`,
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckS3StorageDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config:            testS3StorageConfig(name, s3Attrs(testS3Endpoint, "tfacc-bucket", "us-east-1", `description = "first"`)...),
				ConfigStateChecks: []statecheck.StateCheck{sameUUID.AddStateValue(s3StorageAddr, tfjsonpath.New("uuid"))},
			},
			step(testS3StorageConfig(name+"-renamed", append(changed,
				"use_path_style_endpoint = false", "skip_tls_verification = true", "is_usable = true")...),
				expect(s3StorageAddr, "name", knownvalue.StringExact(name+"-renamed")),
				expect(s3StorageAddr, "endpoint", knownvalue.StringExact(testS3OtherEndpoint)),
				expect(s3StorageAddr, "bucket", knownvalue.StringExact("tfacc-other-bucket")),
				expect(s3StorageAddr, "region", knownvalue.StringExact("eu-central-1")),
				expect(s3StorageAddr, "use_path_style_endpoint", knownvalue.Bool(false)),
				expect(s3StorageAddr, "skip_tls_verification", knownvalue.Bool(true)),
				expect(s3StorageAddr, "is_usable", knownvalue.Bool(true)),
				expect(s3StorageAddr, "key", knownvalue.StringExact("tfacc-other-access-key")),
				expect(s3StorageAddr, "secret", knownvalue.StringExact("tfacc-other-secret-key")),
			),
			step(testS3StorageConfig(name+"-renamed", changed[:5]...),
				expect(s3StorageAddr, "description", knownvalue.Null()),
				expect(s3StorageAddr, "use_path_style_endpoint", knownvalue.Bool(false)),
				expect(s3StorageAddr, "skip_tls_verification", knownvalue.Bool(false)),
				expect(s3StorageAddr, "is_usable", knownvalue.Bool(true)),
			),
			step(testS3StorageConfig(name+"-renamed", append(slices.Clone(changed[:5]), "is_usable = false")...),
				expect(s3StorageAddr, "is_usable", knownvalue.Bool(false)),
			),
		},
	}
}

// testS3StorageReplace: a new type creates a new storage.
func testS3StorageReplace(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckS3StorageDestroyed(t),
		Steps: []tfresource.TestStep{
			{Config: testS3StorageConfig(name, s3Attrs(testS3Endpoint, "tfacc-bucket", "us-east-1")...)},
			{
				Config: testS3StorageConfig(name, `type = "webdav"`, `endpoint = "https://example.com/remote.php/dav/files/tfacc"`,
					`key = "tfacc-user"`, `secret = "tfacc-password"`),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s3StorageAddr, plancheck.ResourceActionDestroyBeforeCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					expect(s3StorageAddr, "type", knownvalue.StringExact("webdav")),
					expect(s3StorageAddr, "bucket", knownvalue.Null()),
					expect(s3StorageAddr, "region", knownvalue.Null()),
				},
				Check: testCheckS3StorageMatchesAPI(t),
			},
		},
	}
}

// testS3StorageImport: import by uuid gives the same state as the create, except key and secret,
// which Coolify does not return.
func testS3StorageImport(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	importStep := tfresource.TestStep{
		ResourceName:                         s3StorageAddr,
		ImportState:                          true,
		ImportStateVerify:                    true,
		ImportStateVerifyIdentifierAttribute: "uuid",
		ImportStateIdFunc:                    acctest.StateUUID(s3StorageAddr),
		ImportStateVerifyIgnore:              []string{"key", "secret"},
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckS3StorageDestroyed(t),
		Steps: []tfresource.TestStep{
			{Config: testS3StorageConfig(name, s3Attrs(testS3Endpoint, "tfacc-bucket", "us-east-1", `description = "Imported by Terraform tests"`)...)},
			importStep,
			{Config: testS3StorageConfig(name, `type = "sftp"`, `endpoint = "sftp://example.com:2222/backups"`, `key = "tfacc-user"`, `secret = "tfacc-password"`)},
			importStep,
		},
	}
}

// testS3StorageDisappears: when the storage is deleted outside Terraform, the next plan wants to
// create it again instead of failing.
func testS3StorageDisappears(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckS3StorageDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testS3StorageConfig(name, s3Attrs(testS3Endpoint, "tfacc-bucket", "us-east-1")...),
				Check: func(s *terraform.State) error {
					uuid, err := acctest.StateUUID(s3StorageAddr)(s)
					if err != nil {
						return err
					}
					return acctest.Client(t).DeleteS3Storage(t.Context(), uuid)
				},
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(s3StorageAddr, plancheck.ResourceActionCreate)},
				},
				ExpectNonEmptyPlan: true,
			},
		},
	}
}

// testS3StorageWriteOnly: key_wo and secret_wo never reach the state. A new value without a new
// version changes nothing; a new version sends it. Against the emulator, credentials returns
// what Coolify stored (the API hides it).
func testS3StorageWriteOnly(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	config := func(key, secret string, version int) string {
		return testS3StorageConfig(name, fmt.Sprintf("endpoint = %q", testS3Endpoint), `bucket = "tfacc-bucket"`, `region = "us-east-1"`,
			fmt.Sprintf("key_wo = %q", key), fmt.Sprintf("key_wo_version = %d", version),
			fmt.Sprintf("secret_wo = %q", secret), fmt.Sprintf("secret_wo_version = %d", version))
	}
	stateChecks := func(version int64) []statecheck.StateCheck {
		checks := []statecheck.StateCheck{sameUUID.AddStateValue(s3StorageAddr, tfjsonpath.New("uuid"))}
		for _, attr := range []string{"key", "key_wo", "secret", "secret_wo"} {
			checks = append(checks, expect(s3StorageAddr, attr, knownvalue.Null()))
		}
		return append(checks, expect(s3StorageAddr, "key_wo_version", knownvalue.Int64Exact(version)),
			expect(s3StorageAddr, "secret_wo_version", knownvalue.Int64Exact(version)))
	}
	stored := func(key, secret string) tfresource.TestCheckFunc {
		return func(s *terraform.State) error {
			if emu == nil {
				return nil // A real Coolify does not show them to the test token.
			}
			uuid, err := acctest.StateUUID(s3StorageAddr)(s)
			if err != nil {
				return err
			}
			gotKey, gotSecret, _ := emu.S3StorageCredentials(uuid)
			if gotKey != key || gotSecret != secret {
				return fmt.Errorf("Coolify has key %q and secret %q, want %q and %q", gotKey, gotSecret, key, secret)
			}
			return nil
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckS3StorageDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: config("tfacc-key-1", "tfacc-secret-1", 1),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s3StorageAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: stateChecks(1),
				Check:             tfresource.ComposeTestCheckFunc(testCheckS3StorageMatchesAPI(t), stored("tfacc-key-1", "tfacc-secret-1")),
			},
			{
				// Terraform does not see the new value of a write-only attribute.
				Config:   config("tfacc-key-2", "tfacc-secret-2", 1),
				PlanOnly: true,
			},
			{
				Config: config("tfacc-key-2", "tfacc-secret-2", 2),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s3StorageAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: stateChecks(2),
				Check:             tfresource.ComposeTestCheckFunc(testCheckS3StorageMatchesAPI(t), stored("tfacc-key-2", "tfacc-secret-2")),
			},
		},
	}
}

// testS3StorageTypes: SFTP (password, then a private key, then the password again), FTPS and
// WebDAV storages. They have no bucket and no region.
func testS3StorageTypes(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	others := fmt.Sprintf(`
resource "coolify_private_key" "test" {
  name        = %[1]q
  private_key = %[2]q
}

resource "coolify_s3_storage" "ftps" {
  name     = "%[1]s-ftps"
  type     = "ftps"
  endpoint = "ftps://example.com/backups"
  key      = "tfacc-user"
  secret   = "tfacc-password"
}

resource "coolify_s3_storage" "webdav" {
  name     = "%[1]s-webdav"
  type     = "webdav"
  endpoint = "https://example.com/remote.php/dav/files/tfacc"
  key      = "tfacc-user"
  secret   = "tfacc-password"
}
`, name, acctest.NewTestKey(t).Private)
	sftp := func(login string) string {
		return others + testS3StorageConfig(name, `type = "sftp"`, `endpoint = "sftp://example.com:2222/backups"`, `key = "tfacc-user"`, login)
	}
	noS3Fields := func(addr, storageType string) []statecheck.StateCheck {
		return []statecheck.StateCheck{
			expect(addr, "type", knownvalue.StringExact(storageType)),
			expect(addr, "bucket", knownvalue.Null()),
			expect(addr, "region", knownvalue.Null()),
			expect(addr, "use_path_style_endpoint", knownvalue.Bool(true)),
			expect(addr, "skip_tls_verification", knownvalue.Bool(false)),
			expect(addr, "private_key_uuid", knownvalue.Null()),
		}
	}
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckS3StorageDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: sftp(`secret = "tfacc-password"`),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: append(append(append(noS3Fields(s3StorageAddr, "sftp"),
					noS3Fields("coolify_s3_storage.ftps", "ftps")...),
					noS3Fields("coolify_s3_storage.webdav", "webdav")...),
					sameUUID.AddStateValue(s3StorageAddr, tfjsonpath.New("uuid"))),
				Check: testCheckS3StorageMatchesAPI(t),
			},
			{
				Config: sftp(`private_key_uuid = coolify_private_key.test.uuid`),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s3StorageAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					sameUUID.AddStateValue(s3StorageAddr, tfjsonpath.New("uuid")),
					statecheck.CompareValuePairs(s3StorageAddr, tfjsonpath.New("private_key_uuid"), "coolify_private_key.test", tfjsonpath.New("uuid"), compare.ValuesSame()),
					expect(s3StorageAddr, "secret", knownvalue.Null()),
				},
				Check: testCheckS3StorageMatchesAPI(t),
			},
			{
				Config: sftp(`secret = "tfacc-new-password"`),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s3StorageAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					sameUUID.AddStateValue(s3StorageAddr, tfjsonpath.New("uuid")),
					expect(s3StorageAddr, "private_key_uuid", knownvalue.Null()),
				},
				Check: testCheckS3StorageMatchesAPI(t),
			},
		},
	}
}

// testS3StoragePathStyle: without use_path_style_endpoint, Coolify uses virtual-hosted-style URLs
// for Alibaba Cloud OSS endpoints.
func testS3StoragePathStyle(t *testing.T) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckS3StorageDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testS3StorageConfig(tfacctest.RandomWithPrefix("tfacc"), s3Attrs("https://oss-cn-hangzhou.aliyuncs.com", "tfacc-bucket", "oss-cn-hangzhou")...),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{expect(s3StorageAddr, "use_path_style_endpoint", knownvalue.Bool(false))},
				Check:             testCheckS3StorageMatchesAPI(t),
			},
		},
	}
}

// testS3StorageValidation checks that plan-time validation catches what Coolify refuses for the
// type of the storage.
func testS3StorageValidation(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	sftp := func(attrs ...string) string {
		return testS3StorageConfig(name, append([]string{`type = "sftp"`, `endpoint = "sftp://example.com/backups"`, `key = "tfacc-user"`}, attrs...)...)
	}
	invalid := func(config, message string) tfresource.TestStep {
		return tfresource.TestStep{Config: config, ExpectError: acctest.ErrorText(message)}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckS3StorageDestroyed(t),
		Steps: []tfresource.TestStep{
			invalid(testS3StorageConfig(name, fmt.Sprintf("endpoint = %q", testS3Endpoint), `region = "us-east-1"`, `key = "k"`, `secret = "s"`),
				"A storage of type s3 needs bucket."),
			invalid(testS3StorageConfig(name, fmt.Sprintf("endpoint = %q", testS3Endpoint), `bucket = "tfacc-bucket"`, `region = "us-east-1"`, `key = "k"`),
				"A storage of type s3 needs secret or secret_wo."),
			invalid(testS3StorageConfig(name, s3Attrs(testS3Endpoint, "tfacc-bucket", "us-east-1", `private_key_uuid = "abc"`)...),
				"Coolify accepts private_key_uuid only for a storage of type sftp, not s3."),
			invalid(testS3StorageConfig(name, `type = "webdav"`, `endpoint = "https://example.com/dav"`, `bucket = "tfacc-bucket"`, `key = "k"`, `secret = "s"`),
				"Coolify accepts bucket only for a storage of type s3, not webdav."),
			invalid(testS3StorageConfig(name, `type = "ftps"`, `endpoint = "ftps://example.com"`, `skip_tls_verification = true`, `key = "k"`, `secret = "s"`),
				"Coolify accepts skip_tls_verification only for a storage of type s3, not ftps."),
			invalid(sftp(), "A storage of type sftp needs secret, secret_wo or private_key_uuid."),
			invalid(sftp(`secret = "s"`, `private_key_uuid = "abc"`), "Set private_key_uuid or a secret, not both"),
			invalid(testS3StorageConfig(name, `type = "sftp"`, `endpoint = "https://example.com/backups"`, `key = "k"`, `secret = "s"`),
				"The endpoint of this type must use the sftp scheme."),
			invalid(testS3StorageConfig(name, s3Attrs("https://user:pass@s3.example.com", "tfacc-bucket", "us-east-1")...),
				"The endpoint must not contain a username or password"),
			invalid(testS3StorageConfig(name, s3Attrs("s3.us-east-1.amazonaws.com", "tfacc-bucket", "us-east-1")...),
				"The endpoint must be a URL with a host"),
			invalid(testS3StorageConfig(name, `type = "webdav"`, `endpoint = "https://example.com/dav"`, `key = "user\"name"`, `secret = "s"`),
				"must not contain \" or control characters"),
			invalid(testS3StorageConfig(name, s3Attrs(testS3Endpoint, "tfacc_bucket", "us-east-1")...), "must be a valid S3 bucket name"),
			invalid(testS3StorageConfig(name, s3Attrs(testS3Endpoint, "tfacc..bucket", "us-east-1")...), "must be a valid S3 bucket name"),
			invalid(testS3StorageConfig(name, s3Attrs(testS3Endpoint, "192.168.1.1", "us-east-1")...), "must be a valid S3 bucket name"),
			invalid(testS3StorageConfig(name, s3Attrs(testS3Endpoint, "tfacc-bucket", " us-east-1")...), "must not start or end with whitespace"),
			invalid(testS3StorageConfig(name, s3Attrs(testS3Endpoint, "tfacc-bucket", "us-east-1", `type = "gcs"`)...), `value must be one of`),
			invalid(testS3StorageConfig(name, fmt.Sprintf("endpoint = %q", testS3Endpoint), `bucket = "tfacc-bucket"`, `region = "us-east-1"`, `secret = "s"`),
				"Exactly one of these attributes must be configured: [key,key_wo]"),
			{Config: testS3StorageConfig(name, s3Attrs(testS3Endpoint, "tfacc-bucket", "us-east-1")...)},
		},
	}
}

// testCheckS3StorageMatchesAPI compares every storage in the state with a GET from the API.
func testCheckS3StorageMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for addr, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_s3_storage" {
				continue
			}
			got, err := acctest.Client(t).GetS3Storage(t.Context(), rs.Primary.Attributes["uuid"])
			if err != nil {
				return err
			}
			deref := func(p *string) string {
				if p == nil {
					return ""
				}
				return *p
			}
			region := deref(got.Region)
			if got.Type != "s3" {
				region = "" // a placeholder of the other types
			}
			for attr, want := range map[string]string{
				"type":                    got.Type,
				"name":                    got.Name,
				"description":             deref(got.Description),
				"endpoint":                got.Endpoint,
				"bucket":                  deref(got.Bucket),
				"region":                  region,
				"use_path_style_endpoint": strconv.FormatBool(got.UsePathStyleEndpoint),
				"skip_tls_verification":   strconv.FormatBool(got.SkipTLSVerification),
				"private_key_uuid":        deref(got.PrivateKeyUUID),
				"is_usable":               strconv.FormatBool(got.IsUsable),
			} {
				if rs.Primary.Attributes[attr] != want {
					return fmt.Errorf("%s: state %s = %q, API %s = %q", addr, attr, rs.Primary.Attributes[attr], attr, want)
				}
			}
		}
		return nil
	}
}

// testCheckS3StorageDestroyed expects a 404 for every storage left in the final state.
func testCheckS3StorageDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_s3_storage" {
				continue
			}
			_, err := acctest.Client(t).GetS3Storage(t.Context(), rs.Primary.Attributes["uuid"])
			if err == nil {
				return fmt.Errorf("S3 storage %s still exists after destroy", rs.Primary.Attributes["uuid"])
			}
			if !client.IsNotFound(err) {
				return fmt.Errorf("checking S3 storage %s after destroy: %w", rs.Primary.Attributes["uuid"], err)
			}
		}
		return nil
	}
}
