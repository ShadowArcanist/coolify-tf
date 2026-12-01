package storage_test

import (
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/client"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Race tests (acctest.RaceCase): a second side changes or deletes the storage at an exact point of
// an apply.

func TestAccApplicationStorage_racePlanApply(t *testing.T) {
	acctest.Race(t, applicationStorageRace, acctest.RacePlanApply)
}
func TestAccApplicationStorage_racePlanApplyDeleted(t *testing.T) {
	acctest.Race(t, applicationStorageRace, acctest.RacePlanApplyDeleted)
}
func TestAccApplicationStorage_raceCreateReadBack(t *testing.T) {
	acctest.Race(t, applicationStorageRace, acctest.RaceCreateReadBack)
}
func TestAccApplicationStorage_raceCreateDeleted(t *testing.T) {
	acctest.Race(t, applicationStorageRace, acctest.RaceCreateDeleted)
}
func TestAccApplicationStorage_raceUpdateReadBack(t *testing.T) {
	acctest.Race(t, applicationStorageRace, acctest.RaceUpdateReadBack)
}
func TestAccApplicationStorage_raceUpdateDeleted(t *testing.T) {
	acctest.Race(t, applicationStorageRace, acctest.RaceUpdateDeleted)
}
func TestAccApplicationStorage_raceDestroy(t *testing.T) {
	acctest.Race(t, applicationStorageRace, acctest.RaceDestroy)
}

func TestApplicationStorage_racePlanApply(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationStorageRace, acctest.RacePlanApply)
}
func TestApplicationStorage_racePlanApplyDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationStorageRace, acctest.RacePlanApplyDeleted)
}
func TestApplicationStorage_raceCreateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationStorageRace, acctest.RaceCreateReadBack)
}
func TestApplicationStorage_raceCreateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationStorageRace, acctest.RaceCreateDeleted)
}
func TestApplicationStorage_raceUpdateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationStorageRace, acctest.RaceUpdateReadBack)
}
func TestApplicationStorage_raceUpdateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationStorageRace, acctest.RaceUpdateDeleted)
}
func TestApplicationStorage_raceDestroy(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationStorageRace, acctest.RaceDestroy)
}

// storageList returns the list path (/applications/{uuid}/storages) of a storage request path.
func storageList(p string) string {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return "/" + strings.Join(parts[:3], "/")
}

// outsideVolume returns the uuid of the persistent volume called name (without the prefix) in the
// list, as the second side sees it.
func outsideVolume(t *testing.T, list, name string) string {
	got, err := acctest.Outside(t).ListStorages(t.Context(), list)
	acctest.Must(t, "list", err)
	if err != nil {
		return ""
	}
	for _, s := range got.Persistent {
		if s.Name != nil && strings.HasSuffix(*s.Name, "-"+name) {
			return s.UUID
		}
	}
	t.Errorf("outside: no volume %s in %s", name, list)
	return ""
}

// applicationStorageRace: the configuration changes the mount path; the second side renames the
// volume. The update sends only what the configuration changes, so a rename after the plan ends
// in the clear error.
func applicationStorageRace(t *testing.T) acctest.RaceTarget {
	prefix := tfacctest.RandomWithPrefix("tfacc-race")
	s := applicationStorage
	return acctest.RaceTarget{
		Addr:   s.addr("test"),
		Field:  "mount_path",
		Values: [2]string{"/tfacc-first", "/tfacc-second"},
		Config: func(v string) string {
			return s.config(prefix, s.storage("test", "  type       = \"persistent\"\n  name       = \"tfacc-race\"\n  mount_path = \""+v+"\""))
		},
		Create:   acctest.RaceRequest{Method: "POST", Path: `/applications/[^/]+/storages`},
		ReadBack: acctest.RaceRequest{Method: "GET", Path: `/applications/[^/]+/storages`},
		Update:   acctest.RaceRequest{Method: "PATCH", Path: `/applications/[^/]+/storages`},
		Delete:   acctest.RaceRequest{Method: "DELETE", Path: `/applications/[^/]+/storages/[^/]+`},
		// The update finds the storage in the list again.
		UpdateReadsBack: true,
		PlanApplyFails:  true,
		Change: func(t *testing.T, p string) {
			list := storageList(p)
			if uuid := outsideVolume(t, list, "tfacc-race"); uuid != "" {
				name := path.Base(list[:len(list)-len("/storages")]) + "-tfacc-ui"
				acctest.Must(t, "rename", acctest.Outside(t).UpdateStorage(t.Context(), list, client.UpdateStorageRequest{UUID: uuid, Type: "persistent", Name: &name}))
			}
		},
		Remove: func(t *testing.T, p string) {
			list := storageList(p)
			if uuid := outsideVolume(t, list, "tfacc-race"); uuid != "" {
				acctest.Must(t, "delete", acctest.Outside(t).DeleteStorage(t.Context(), list+"/"+uuid))
			}
		},
		CheckAPI: func(string) tfresource.TestCheckFunc { return testCheckStorageMatchesAPI(t, s, "test") },
	}
}

// testStorageRaceDuplicateName: a volume with the name exists on the application (made in the UI)
// when Terraform creates it: Coolify's unique index answers 500, and the error names the import
// ID; after the import the configuration manages it.
func testStorageRaceDuplicateName(t *testing.T) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc-race")
	s := applicationStorage
	config := s.config(prefix, s.storage("test", "  type       = \"persistent\"\n  name       = \"tfacc-race\"\n  mount_path = \"/tfacc-race\""))
	var app string
	return s.testCase(t,
		tfresource.TestStep{
			Config: s.config(prefix),
			Check: func(st *terraform.State) error {
				app = st.RootModule().Resources["coolify_application.test"].Primary.Attributes["uuid"]
				return nil
			},
		},
		tfresource.TestStep{
			PreConfig: func() {
				name := "tfacc-race"
				_, err := acctest.Outside(t).CreateStorage(t.Context(), "/applications/"+app+"/storages",
					client.CreateStorageRequest{Type: "persistent", Name: &name, MountPath: "/from-the-ui"})
				acctest.Must(t, "create", err)
			},
			Config:      config,
			ExpectError: regexp.MustCompile(`already\s+exists\s+in\s+Coolify[\s\S]*import\s+it[\s\S]*id\s+=\s+"[a-z0-9]+/[a-z0-9]+"`),
		},
		tfresource.TestStep{
			Config: config, ResourceName: s.addr("test"), ImportState: true, ImportStatePersist: true,
			ImportStateIdFunc: func(*terraform.State) (string, error) {
				return app + "/" + outsideVolume(t, "/applications/"+app+"/storages", "tfacc-race"), nil
			},
		},
		tfresource.TestStep{Config: config, Check: testCheckStorageMatchesAPI(t, s, "test")},
	)
}

func TestAccApplicationStorage_raceDuplicateName(t *testing.T) {
	tfresource.Test(t, testStorageRaceDuplicateName(t))
}
func TestApplicationStorage_raceDuplicateName(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true // the 500 of the create
	tfresource.UnitTest(t, testStorageRaceDuplicateName(t))
}
