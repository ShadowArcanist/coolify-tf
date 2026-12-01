package storage_test

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/coollabsio/coolify-terraform/internal/storage"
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

// The storage tests run the same cases for every parent kind: TestAcc<Kind>Storage_<case> against
// a real Coolify, Test<Kind>Storage_<case> against the Coolify emulator. Each config creates the
// parent (an application, a database or a service, never deployed) and the storages. Paths stay
// in the resource directory: the CI token has no deploy permission.

// EnvTestDeploy says that the token of the acceptance tests has the deploy permission (or root),
// so the tests that write file content run. The CI token does not have it.
const EnvTestDeploy = "COOLIFY_TEST_DEPLOY"

// storageType describes one storage resource for the shared cases.
type storageType struct {
	name        string // "application_storage"
	parent      string // attribute with the parent's uuid
	expr        string // the parent's uuid in the config
	extra       string // more attributes of every storage (the container of a service)
	list        string // path of the list, with %s for the parent's uuid
	dir         string // configuration directory of the kind
	persistent  bool   // can have persistent volumes (services cannot)
	app         bool   // has is_preview_suffix_enabled
	parentHCL   func(prefix string) string
	newResource func() resource.Resource
}

var (
	applicationStorage = storageType{name: "application_storage", parent: "application_uuid", expr: "coolify_application.test.uuid",
		list: "/applications/%s/storages", dir: "/data/coolify/applications", persistent: true, app: true,
		parentHCL:   func(p string) string { return acctest.ApplicationConfig(p, acctest.NginxBlock("")) },
		newResource: storage.NewApplicationStorageResource}
	databaseStorage = storageType{name: "database_storage", parent: "database_uuid", expr: "coolify_postgresql.test.uuid",
		list: "/databases/%s/storages", dir: "/data/coolify/databases", persistent: true,
		parentHCL:   func(p string) string { return acctest.DatabaseConfig("coolify_postgresql", p, "") },
		newResource: storage.NewDatabaseStorageResource}
	serviceStorage = storageType{name: "service_storage", parent: "service_uuid", expr: "coolify_service.test.uuid",
		extra: "  resource_uuid = coolify_service.test.applications[0].uuid\n", list: "/services/%s/storages", dir: "/data/coolify/services",
		parentHCL:   func(p string) string { return acctest.ServiceConfig(p, `  type = "it-tools"`) },
		newResource: storage.NewServiceStorageResource}
	allStorageTypes = map[string]storageType{"application": applicationStorage, "database": databaseStorage, "service": serviceStorage}
)

func (s storageType) addr(name string) string { return "coolify_" + s.name + "." + name }

// storage is the storage resource called name with the body.
func (s storageType) storage(name, body string) string {
	return fmt.Sprintf("\nresource \"coolify_%s\" %q {\n  %s = %s\n%s%s\n}\n", s.name, name, s.parent, s.expr, s.extra, body)
}

// config is the parent and the storages.
func (s storageType) config(prefix string, storages ...string) string {
	return s.parentHCL(prefix) + strings.Join(storages, "")
}

// main is the storage "test" that every kind can have: the volume tfacc-data, or a file for a service.
func (s storageType) main() string {
	if s.persistent {
		return s.storage("test", "  type       = \"persistent\"\n  name       = \"tfacc-data\"\n  mount_path = \"/tfacc-data\"")
	}
	return s.storage("test", "  type       = \"file\"\n  mount_path = \"/tfacc-data/config.txt\"")
}

func (s storageType) testCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps:                    steps,
	}
}

func (s storageType) listPath(attrs map[string]string) string {
	return fmt.Sprintf(s.list, attrs[s.parent])
}

func (s storageType) importID(name string) tfresource.ImportStateIdFunc {
	return func(st *terraform.State) (string, error) {
		attrs := st.RootModule().Resources[s.addr(name)].Primary.Attributes
		return attrs[s.parent] + "/" + attrs["uuid"], nil
	}
}

func storageEmulatorTest(t *testing.T, s storageType, testCase func(*testing.T, storageType) tfresource.TestCase) {
	t.Helper()
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testCase(t, s))
}

// deployTest runs a case that writes file content: in the emulator with the deploy permission,
// against a real Coolify only when the token has it.
func deployTest(t *testing.T, s storageType, testCase func(*testing.T, storageType) tfresource.TestCase, acceptance bool) {
	t.Helper()
	if !acceptance {
		acctest.NewDestinationTestEmulator(t).AllowDeploy()
		tfresource.UnitTest(t, testCase(t, s))
		return
	}
	if os.Getenv("TF_ACC") != "" && os.Getenv(EnvTestDeploy) == "" {
		t.Skipf("Coolify writes file content at once, which needs a token with the deploy permission: set %s=1 for such a token", EnvTestDeploy)
	}
	tfresource.Test(t, testCase(t, s))
}

func TestAccApplicationStorage_basic(t *testing.T) {
	tfresource.Test(t, testStorageBasic(t, applicationStorage))
}
func TestAccApplicationStorage_update(t *testing.T) {
	tfresource.Test(t, testStorageUpdate(t, applicationStorage))
}
func TestAccApplicationStorage_mounts(t *testing.T) {
	tfresource.Test(t, testStorageMounts(t, applicationStorage))
}
func TestAccApplicationStorage_replace(t *testing.T) {
	tfresource.Test(t, testStorageReplace(t, applicationStorage))
}
func TestAccApplicationStorage_import(t *testing.T) {
	tfresource.Test(t, testStorageImport(t, applicationStorage))
}
func TestAccApplicationStorage_disappears(t *testing.T) {
	tfresource.Test(t, testStorageDisappears(t, applicationStorage))
}
func TestAccApplicationStorage_validation(t *testing.T) {
	tfresource.Test(t, testStorageValidation(t, applicationStorage))
}
func TestAccApplicationStorage_content(t *testing.T) {
	deployTest(t, applicationStorage, testStorageContent, true)
}
func TestAccApplicationStorage_writeOnly(t *testing.T) {
	deployTest(t, applicationStorage, testStorageWriteOnly, true)
}

func TestAccDatabaseStorage_basic(t *testing.T) {
	tfresource.Test(t, testStorageBasic(t, databaseStorage))
}
func TestAccDatabaseStorage_update(t *testing.T) {
	tfresource.Test(t, testStorageUpdate(t, databaseStorage))
}
func TestAccDatabaseStorage_mounts(t *testing.T) {
	tfresource.Test(t, testStorageMounts(t, databaseStorage))
}
func TestAccDatabaseStorage_replace(t *testing.T) {
	tfresource.Test(t, testStorageReplace(t, databaseStorage))
}
func TestAccDatabaseStorage_import(t *testing.T) {
	tfresource.Test(t, testStorageImport(t, databaseStorage))
}
func TestAccDatabaseStorage_disappears(t *testing.T) {
	tfresource.Test(t, testStorageDisappears(t, databaseStorage))
}
func TestAccDatabaseStorage_validation(t *testing.T) {
	tfresource.Test(t, testStorageValidation(t, databaseStorage))
}
func TestAccDatabaseStorage_content(t *testing.T) {
	deployTest(t, databaseStorage, testStorageContent, true)
}
func TestAccDatabaseStorage_writeOnly(t *testing.T) {
	deployTest(t, databaseStorage, testStorageWriteOnly, true)
}

func TestAccServiceStorage_basic(t *testing.T) {
	tfresource.Test(t, testStorageBasic(t, serviceStorage))
}
func TestAccServiceStorage_update(t *testing.T) {
	tfresource.Test(t, testStorageUpdate(t, serviceStorage))
}
func TestAccServiceStorage_mounts(t *testing.T) {
	tfresource.Test(t, testStorageMounts(t, serviceStorage))
}
func TestAccServiceStorage_replace(t *testing.T) {
	tfresource.Test(t, testStorageReplace(t, serviceStorage))
}
func TestAccServiceStorage_import(t *testing.T) {
	tfresource.Test(t, testStorageImport(t, serviceStorage))
}
func TestAccServiceStorage_disappears(t *testing.T) {
	tfresource.Test(t, testStorageDisappears(t, serviceStorage))
}
func TestAccServiceStorage_validation(t *testing.T) {
	tfresource.Test(t, testStorageValidation(t, serviceStorage))
}
func TestAccServiceStorage_content(t *testing.T) {
	deployTest(t, serviceStorage, testStorageContent, true)
}
func TestAccServiceStorage_writeOnly(t *testing.T) {
	deployTest(t, serviceStorage, testStorageWriteOnly, true)
}

func TestApplicationStorage_basic(t *testing.T) {
	storageEmulatorTest(t, applicationStorage, testStorageBasic)
}
func TestApplicationStorage_update(t *testing.T) {
	storageEmulatorTest(t, applicationStorage, testStorageUpdate)
}
func TestApplicationStorage_mounts(t *testing.T) {
	storageEmulatorTest(t, applicationStorage, testStorageMounts)
}
func TestApplicationStorage_replace(t *testing.T) {
	storageEmulatorTest(t, applicationStorage, testStorageReplace)
}
func TestApplicationStorage_import(t *testing.T) {
	storageEmulatorTest(t, applicationStorage, testStorageImport)
}
func TestApplicationStorage_disappears(t *testing.T) {
	storageEmulatorTest(t, applicationStorage, testStorageDisappears)
}
func TestApplicationStorage_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testStorageValidation(t, applicationStorage))
}
func TestApplicationStorage_content(t *testing.T) {
	deployTest(t, applicationStorage, testStorageContent, false)
}
func TestApplicationStorage_writeOnly(t *testing.T) {
	deployTest(t, applicationStorage, testStorageWriteOnly, false)
}
func TestApplicationStorage_readBackFails(t *testing.T) {
	testStorageReadBackFails(t, applicationStorage)
}

func TestDatabaseStorage_basic(t *testing.T) {
	storageEmulatorTest(t, databaseStorage, testStorageBasic)
}
func TestDatabaseStorage_update(t *testing.T) {
	storageEmulatorTest(t, databaseStorage, testStorageUpdate)
}
func TestDatabaseStorage_mounts(t *testing.T) {
	storageEmulatorTest(t, databaseStorage, testStorageMounts)
}
func TestDatabaseStorage_replace(t *testing.T) {
	storageEmulatorTest(t, databaseStorage, testStorageReplace)
}
func TestDatabaseStorage_import(t *testing.T) {
	storageEmulatorTest(t, databaseStorage, testStorageImport)
}
func TestDatabaseStorage_disappears(t *testing.T) {
	storageEmulatorTest(t, databaseStorage, testStorageDisappears)
}
func TestDatabaseStorage_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testStorageValidation(t, databaseStorage))
}
func TestDatabaseStorage_content(t *testing.T) {
	deployTest(t, databaseStorage, testStorageContent, false)
}
func TestDatabaseStorage_writeOnly(t *testing.T) {
	deployTest(t, databaseStorage, testStorageWriteOnly, false)
}
func TestDatabaseStorage_readBackFails(t *testing.T) { testStorageReadBackFails(t, databaseStorage) }

func TestServiceStorage_basic(t *testing.T) { storageEmulatorTest(t, serviceStorage, testStorageBasic) }
func TestServiceStorage_update(t *testing.T) {
	storageEmulatorTest(t, serviceStorage, testStorageUpdate)
}
func TestServiceStorage_mounts(t *testing.T) {
	storageEmulatorTest(t, serviceStorage, testStorageMounts)
}
func TestServiceStorage_replace(t *testing.T) {
	storageEmulatorTest(t, serviceStorage, testStorageReplace)
}
func TestServiceStorage_import(t *testing.T) {
	storageEmulatorTest(t, serviceStorage, testStorageImport)
}
func TestServiceStorage_disappears(t *testing.T) {
	storageEmulatorTest(t, serviceStorage, testStorageDisappears)
}
func TestServiceStorage_validation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testStorageValidation(t, serviceStorage))
}
func TestServiceStorage_content(t *testing.T) {
	deployTest(t, serviceStorage, testStorageContent, false)
}
func TestServiceStorage_writeOnly(t *testing.T) {
	deployTest(t, serviceStorage, testStorageWriteOnly, false)
}
func TestServiceStorage_readBackFails(t *testing.T) { testStorageReadBackFails(t, serviceStorage) }

// TestStorage_replace: only the parent, the type and the file attributes that update does not take
// replace the storage.
func TestStorage_replace(t *testing.T) {
	for kindName, s := range allStorageTypes {
		want := []string{s.parent, "type", "fs_path", "is_directory", "is_host_file"}
		if kindName == "service" {
			want = append(want, "resource_uuid")
		}
		t.Run(kindName, func(t *testing.T) {
			acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, s.newResource()), want...)
		})
	}
}

func TestStorage_schema(t *testing.T) {
	for kindName, s := range allStorageTypes {
		for name, attr := range acctest.ResourceSchema(t, s.newResource()).Attributes {
			if got, want := attr.IsSensitive(), name == "content" || name == "content_wo"; got != want {
				t.Errorf("%s: attribute %s: Sensitive = %t, want %t", kindName, name, got, want)
			}
			if got, want := attr.IsWriteOnly(), name == "content_wo"; got != want {
				t.Errorf("%s: attribute %s: WriteOnly = %t, want %t", kindName, name, got, want)
			}
		}
	}
}

// testStorageBasic: create a volume (a file for a service), read back, no changes on the second plan.
func testStorageBasic(t *testing.T, s storageType) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	checks := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("uuid"), knownvalue.NotNull()),
		statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("content"), knownvalue.Null()),
		statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("is_directory"), knownvalue.Bool(false)),
		statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("is_host_file"), knownvalue.Bool(false)),
	}
	if s.persistent {
		checks = append(checks,
			statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("type"), knownvalue.StringExact("persistent")),
			statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("name"), knownvalue.StringExact("tfacc-data")),
			statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("mount_path"), knownvalue.StringExact("/tfacc-data")),
			statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("fs_path"), knownvalue.Null()))
	} else {
		checks = append(checks,
			statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("type"), knownvalue.StringExact("file")),
			statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("name"), knownvalue.Null()),
			statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("mount_path"), knownvalue.StringExact("/tfacc-data/config.txt")),
			statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("fs_path"),
				knownvalue.StringRegexp(regexp.MustCompile(`^`+s.dir+`/[^/]+/tfacc-data/config\.txt$`))),
			statecheck.CompareValuePairs(s.addr("test"), tfjsonpath.New("resource_uuid"),
				"coolify_service.test", tfjsonpath.New("applications").AtSliceIndex(0).AtMapKey("uuid"), compare.ValuesSame()))
	}
	if s.app {
		checks = append(checks, statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("is_preview_suffix_enabled"), knownvalue.NotNull()))
	}
	return s.testCase(t, tfresource.TestStep{
		Config: s.config(prefix, s.main()),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr("test"), plancheck.ResourceActionCreate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: checks,
		Check:             testCheckStorageMatchesAPI(t, s, "test"),
	})
}

// fileBody is a file at the mount path, in the default place of the resource directory.
func fileBody(mountPath string) string {
	return fmt.Sprintf("  type       = \"file\"\n  mount_path = %q", mountPath)
}

// testStorageUpdate: the name and mount path of a volume and the mount path of a file change in
// place (same uuid); the path of the file on the server stays.
func testStorageUpdate(t *testing.T, s storageType) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	sameFile, sameFsPath := statecheck.CompareValue(compare.ValuesSame()), statecheck.CompareValue(compare.ValuesSame())
	sameVolume := statecheck.CompareValue(compare.ValuesSame())
	step := func(volume, mountPath, suffix string, action plancheck.ResourceActionType) tfresource.TestStep {
		storages := []string{s.storage("file", fileBody(mountPath))}
		addrs := []string{"file"}
		checks := []statecheck.StateCheck{
			sameFile.AddStateValue(s.addr("file"), tfjsonpath.New("uuid")),
			sameFsPath.AddStateValue(s.addr("file"), tfjsonpath.New("fs_path")),
			statecheck.ExpectKnownValue(s.addr("file"), tfjsonpath.New("mount_path"), knownvalue.StringExact(mountPath)),
		}
		planChecks := []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr("file"), action)}
		if s.persistent {
			body := fmt.Sprintf("  type       = \"persistent\"\n  name       = %q\n  mount_path = \"/%s\"\n%s", volume, volume, suffix)
			storages, addrs = append(storages, s.storage("test", body)), append(addrs, "test")
			checks = append(checks, sameVolume.AddStateValue(s.addr("test"), tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("name"), knownvalue.StringExact(volume)),
				statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("mount_path"), knownvalue.StringExact("/"+volume)))
			planChecks = append(planChecks, plancheck.ExpectResourceAction(s.addr("test"), action))
		}
		return tfresource.TestStep{
			Config: s.config(prefix, storages...),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             planChecks,
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: checks,
			Check:             testCheckStorageMatchesAPI(t, s, addrs...),
		}
	}
	suffix := ""
	if s.app {
		suffix = "  is_preview_suffix_enabled = false"
	}
	return s.testCase(t,
		step("tfacc-data", "/tfacc/one.txt", "", plancheck.ResourceActionCreate),
		step("tfacc-logs", "/tfacc/two.txt", suffix, plancheck.ResourceActionUpdate),
	)
}

// testStorageMounts: a file in the default place, a directory at a relative path in the resource
// directory (kept relative in the state) and a file of the server.
func testStorageMounts(t *testing.T, s storageType) tfresource.TestCase {
	return s.testCase(t, tfresource.TestStep{
		Config: s.config(tfacctest.RandomWithPrefix("tfacc"),
			s.storage("file", fileBody("/etc/tfacc/app.conf")),
			s.storage("dir", "  type         = \"file\"\n  mount_path   = \"/var/lib/tfacc\"\n  is_directory = true\n  fs_path      = \"tfacc/data\""),
			s.storage("host", "  type         = \"file\"\n  mount_path   = \"/etc/tfacc-hostname\"\n  is_host_file = true\n  fs_path      = \"/etc/hostname\""),
		),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(s.addr("file"), tfjsonpath.New("fs_path"),
				knownvalue.StringRegexp(regexp.MustCompile(`^`+s.dir+`/[^/]+/etc/tfacc/app\.conf$`))),
			statecheck.ExpectKnownValue(s.addr("dir"), tfjsonpath.New("fs_path"), knownvalue.StringExact("tfacc/data")),
			statecheck.ExpectKnownValue(s.addr("dir"), tfjsonpath.New("is_directory"), knownvalue.Bool(true)),
			statecheck.ExpectKnownValue(s.addr("host"), tfjsonpath.New("fs_path"), knownvalue.StringExact("/etc/hostname")),
			statecheck.ExpectKnownValue(s.addr("host"), tfjsonpath.New("is_host_file"), knownvalue.Bool(true)),
		},
		Check: testCheckStorageMatchesAPI(t, s, "file", "dir", "host"),
	})
}

// testStorageReplace: a new path on the server, or a file instead of a directory, creates a new storage.
func testStorageReplace(t *testing.T, s storageType) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	dir := func(fsPath string) string {
		return s.storage("test", fmt.Sprintf("  type         = \"file\"\n  mount_path   = \"/data\"\n  is_directory = true\n  fs_path      = %q", fsPath))
	}
	return s.testCase(t,
		tfresource.TestStep{Config: s.config(prefix, dir("tfacc-one"))},
		tfresource.TestStep{
			Config: s.config(prefix, dir("tfacc-two")),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr("test"), plancheck.ResourceActionDestroyBeforeCreate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: testCheckStorageMatchesAPI(t, s, "test"),
		},
		tfresource.TestStep{
			// A file instead of the directory: a new storage in the default place, not at the directory's path.
			Config: s.config(prefix, s.storage("test", fileBody("/data"))),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr("test"), plancheck.ResourceActionDestroyBeforeCreate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("is_directory"), knownvalue.Bool(false)),
				statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("fs_path"),
					knownvalue.StringRegexp(regexp.MustCompile(`^`+s.dir+`/[^/]+/data$`))),
			},
			Check: testCheckStorageMatchesAPI(t, s, "test"),
		},
	)
}

// testStorageImport: import by parent and uuid gives the same state. A directory imported with its
// absolute path is not replaced for the relative path in the configuration (the same directory).
func testStorageImport(t *testing.T, s storageType) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	dir := "  type         = \"file\"\n  mount_path   = \"/data\"\n  is_directory = true\n  fs_path      = \"tfacc-data\""
	both := s.config(prefix, s.main(), s.storage("dir", dir), s.storage("copy", dir))
	return s.testCase(t,
		tfresource.TestStep{Config: s.config(prefix, s.main(), s.storage("dir", dir))},
		tfresource.TestStep{
			ResourceName:                         s.addr("test"),
			ImportState:                          true,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "uuid",
			ImportStateIdFunc:                    s.importID("test"),
		},
		tfresource.TestStep{
			Config:             both,
			ResourceName:       s.addr("copy"),
			ImportState:        true,
			ImportStatePersist: true,
			ImportStateIdFunc:  s.importID("dir"),
			// The check gets every resource of the persisted state, in random order: "dir" keeps
			// the relative path, the imported "copy" (same storage) must have the absolute one.
			ImportStateCheck: func(states []*terraform.InstanceState) error {
				var paths []string
				for _, st := range states {
					if st.Attributes["mount_path"] == "/data" {
						if strings.HasPrefix(st.Attributes["fs_path"], s.dir+"/") {
							return nil
						}
						paths = append(paths, st.Attributes["fs_path"])
					}
				}
				return fmt.Errorf("no imported storage with the absolute fs_path, got %q", paths)
			},
		},
		tfresource.TestStep{
			// Two resources for one storage: the destroy deletes it once, the 404 of the second is success.
			Config: both,
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr("copy"), plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(s.addr("copy"), tfjsonpath.New("fs_path"), knownvalue.StringExact("tfacc-data")),
			},
		},
	)
}

// testStorageDisappears: when the storage is deleted outside Terraform, the next plan wants to
// create it again instead of failing.
func testStorageDisappears(t *testing.T, s storageType) tfresource.TestCase {
	return s.testCase(t, tfresource.TestStep{
		Config: s.config(tfacctest.RandomWithPrefix("tfacc"), s.main()),
		Check: func(st *terraform.State) error {
			attrs := st.RootModule().Resources[s.addr("test")].Primary.Attributes
			return acctest.Client(t).DeleteStorage(t.Context(), s.listPath(attrs)+"/"+attrs["uuid"])
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr("test"), plancheck.ResourceActionCreate)},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testStorageValidation: plan-time validation copies Coolify's rules; API errors reach the user
// verbatim.
func testStorageValidation(t *testing.T, s storageType) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	fail := func(body, message string) tfresource.TestStep {
		return tfresource.TestStep{Config: s.config(prefix, s.storage("test", body)), ExpectError: acctest.ErrorText(message)}
	}
	steps := []tfresource.TestStep{
		fail("  type       = \"file\"\n  mount_path = \"data\"", `must be an absolute path`),
		fail("  type       = \"file\"\n  mount_path = \"/data\"\n  name       = \"data\"", `name is only for type persistent`),
		fail("  type       = \"file\"\n  mount_path = \"/data/../etc\"", `must not contain "." or ".." segments`),
		fail("  type       = \"file\"\n  mount_path = \"/data\"\n  fs_path    = \"a//b\"", `must not be "/", contain "//"`),
		fail("  type         = \"file\"\n  mount_path   = \"/data\"\n  is_directory = true", `A directory or host file needs fs_path`),
		fail("  type         = \"file\"\n  mount_path   = \"/data\"\n  is_host_file = true\n  fs_path      = \"hostname\"", `The fs_path of a host file must be absolute.`),
		fail("  type       = \"file\"\n  mount_path = \"/data\"\n  content    = \"a\"\n  content_wo = \"b\"\n  content_wo_version = 1", `Invalid Attribute Combination`),
	}
	if s.persistent {
		steps = append(steps,
			fail("  type       = \"persistent\"\n  mount_path = \"/data\"", `A persistent storage needs a name`),
			fail("  type       = \"persistent\"\n  name       = \"-data\"\n  mount_path = \"/data\"", `must contain only letters, numbers`),
			fail("  type       = \"persistent\"\n  name       = \"data\"\n  mount_path = \"/data\"\n  fs_path    = \"data\"", `fs_path is only for type file`))
	} else {
		steps = append(steps, fail("  type       = \"persistent\"\n  name       = \"data\"\n  mount_path = \"/data\"", `value must be one of`))
	}
	if os.Getenv(EnvTestDeploy) == "" {
		steps = append(steps, tfresource.TestStep{
			Config: s.config(prefix, s.storage("test", "  type       = \"file\"\n  mount_path = \"/tfacc.conf\"\n  content    = \"listen 80;\"")),
			ExpectError: acctest.ErrorText("HTTP 403: Missing required permissions: deploy. Coolify writes the file content on the server " +
				"immediately, so it needs a token with the deploy permission."),
		})
	}
	if !s.persistent {
		steps = append(steps, tfresource.TestStep{
			Config: s.config(prefix, fmt.Sprintf("\nresource \"coolify_%s\" \"test\" {\n  %s = %s\n  resource_uuid = \"tfacc-missing\"\n%s\n}\n",
				s.name, s.parent, s.expr, fileBody("/data"))),
			ExpectError: acctest.ErrorText("HTTP 404: Service resource not found."),
		})
	}
	// The destroy at the end runs with this config.
	return s.testCase(t, append(steps, tfresource.TestStep{Config: s.config(prefix)})...)
}

// testStorageContent: the content of a file is set, changed in place and removed.
func testStorageContent(t *testing.T, s storageType) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(content string, action plancheck.ResourceActionType) tfresource.TestStep {
		body, want := fileBody("/etc/tfacc.conf"), knownvalue.Check(knownvalue.Null())
		if content != "" {
			body, want = body+fmt.Sprintf("\n  content    = %q", content), knownvalue.StringExact(content)
		}
		return tfresource.TestStep{
			Config: s.config(prefix, s.storage("test", body)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr("test"), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				sameUUID.AddStateValue(s.addr("test"), tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("content"), want),
			},
		}
	}
	return s.testCase(t,
		step("listen 80;", plancheck.ResourceActionCreate),
		step("listen 8080;", plancheck.ResourceActionUpdate),
		step("", plancheck.ResourceActionUpdate),
	)
}

// testStorageWriteOnly: the write-only content never reaches the state; a new version sends it.
func testStorageWriteOnly(t *testing.T, s storageType) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	config := func(content string, version int) string {
		return s.config(prefix, s.storage("test", fileBody("/etc/tfacc.conf")+
			fmt.Sprintf("\n  content_wo = %q\n  content_wo_version = %d", content, version)))
	}
	return s.testCase(t,
		tfresource.TestStep{Config: config("one", 1), ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("content"), knownvalue.Null()),
			statecheck.ExpectKnownValue(s.addr("test"), tfjsonpath.New("content_wo"), knownvalue.Null()),
		}},
		tfresource.TestStep{Config: config("two", 1), PlanOnly: true},
		tfresource.TestStep{
			Config: config("two", 2),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr("test"), plancheck.ResourceActionUpdate)},
			},
		},
	)
}

// testStorageReadBackFails: a read-back that fails after the create leaves the storage in the
// state (tainted), so the next apply replaces it instead of leaving it in Coolify unknown.
func testStorageReadBackFails(t *testing.T, s storageType) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.ExpectRejections = true
	prefix := tfacctest.RandomWithPrefix("tfacc")
	tfresource.UnitTest(t, s.testCase(t,
		tfresource.TestStep{Config: s.config(prefix)},
		tfresource.TestStep{
			PreConfig:   emu.FailNextReadBack,
			Config:      s.config(prefix, s.main()),
			ExpectError: regexp.MustCompile(`Error reading storage`),
		},
		tfresource.TestStep{
			Config: s.config(prefix, s.main()),
			Check: func(st *terraform.State) error {
				attrs := st.RootModule().Resources[s.addr("test")].Primary.Attributes
				list, err := acctest.Client(t).ListStorages(t.Context(), s.listPath(attrs))
				if err != nil {
					return err
				}
				if n := len(list.Persistent) + len(list.File); n != 1 {
					return fmt.Errorf("Coolify has %d storages, want 1 (the tainted one replaced)", n)
				}
				return nil
			},
		},
	))
}

// testCheckStorageMatchesAPI compares the state of the storages with the list from the API.
func testCheckStorageMatchesAPI(t *testing.T, s storageType, names ...string) tfresource.TestCheckFunc {
	return func(st *terraform.State) error {
		for _, name := range names {
			attrs := st.RootModule().Resources[s.addr(name)].Primary.Attributes
			list, err := acctest.Client(t).ListStorages(t.Context(), s.listPath(attrs))
			if err != nil {
				return err
			}
			if err := storageMatches(s, attrs, list); err != nil {
				return fmt.Errorf("%s: %w", s.addr(name), err)
			}
		}
		return nil
	}
}

func storageMatches(s storageType, attrs map[string]string, list *client.Storages) error {
	for typ, storages := range map[string][]client.Storage{"persistent": list.Persistent, "file": list.File} {
		for _, got := range storages {
			if got.UUID != attrs["uuid"] {
				continue
			}
			want := map[string]string{"type": typ, "mount_path": got.MountPath,
				"is_directory": fmt.Sprint(got.IsDirectory), "is_host_file": fmt.Sprint(got.IsHostFile)}
			if got.Name != nil {
				want["name"] = strings.TrimPrefix(*got.Name, attrs[s.parent]+"-")
			}
			if got.FsPath != nil {
				want["fs_path"] = *got.FsPath
				if fs := attrs["fs_path"]; !strings.HasPrefix(fs, "/") {
					want["fs_path"] = strings.TrimPrefix(*got.FsPath, s.dir+"/"+attrs[s.parent]+"/")
				}
			}
			if s.app {
				want["is_preview_suffix_enabled"] = fmt.Sprint(got.IsPreviewSuffixEnabled == nil || *got.IsPreviewSuffixEnabled)
			}
			if !s.persistent {
				want["resource_uuid"] = got.ResourceUUID
			}
			for attr, value := range want {
				if attrs[attr] != value {
					return fmt.Errorf("state %s = %q, API %q", attr, attrs[attr], value)
				}
			}
			return nil
		}
	}
	return fmt.Errorf("storage %s not in the list of %s", attrs["uuid"], s.listPath(attrs))
}
