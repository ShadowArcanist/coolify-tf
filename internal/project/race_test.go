package project_test

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Race tests (acctest.RaceCase): a second side changes or deletes the project at an exact point of
// an apply.

func TestAccProject_racePlanApply(t *testing.T) {
	acctest.Race(t, projectRace, acctest.RacePlanApply)
}
func TestAccProject_racePlanApplyDeleted(t *testing.T) {
	acctest.Race(t, projectRace, acctest.RacePlanApplyDeleted)
}
func TestAccProject_raceCreateReadBack(t *testing.T) {
	acctest.Race(t, projectRace, acctest.RaceCreateReadBack)
}
func TestAccProject_raceCreateDeleted(t *testing.T) {
	acctest.Race(t, projectRace, acctest.RaceCreateDeleted)
}
func TestAccProject_raceUpdateReadBack(t *testing.T) {
	acctest.Race(t, projectRace, acctest.RaceUpdateReadBack)
}
func TestAccProject_raceUpdateDeleted(t *testing.T) {
	acctest.Race(t, projectRace, acctest.RaceUpdateDeleted)
}
func TestAccProject_raceDestroy(t *testing.T) { acctest.Race(t, projectRace, acctest.RaceDestroy) }

func TestProject_racePlanApply(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, projectRace, acctest.RacePlanApply)
}
func TestProject_racePlanApplyDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, projectRace, acctest.RacePlanApplyDeleted)
}
func TestProject_raceCreateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, projectRace, acctest.RaceCreateReadBack)
}
func TestProject_raceCreateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, projectRace, acctest.RaceCreateDeleted)
}
func TestProject_raceUpdateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, projectRace, acctest.RaceUpdateReadBack)
}
func TestProject_raceUpdateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, projectRace, acctest.RaceUpdateDeleted)
}
func TestProject_raceDestroy(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, projectRace, acctest.RaceDestroy)
}

// projectRace: the configuration changes the name; the second side changes the description.
func projectRace(t *testing.T) acctest.RaceTarget {
	name := tfacctest.RandomWithPrefix("tfacc-race")
	item := `/projects/[^/]+`
	return acctest.RaceTarget{
		Addr:   projectAddr,
		Field:  "name",
		Values: [2]string{name, name + "-2"},
		Config: func(v string) string { return acctest.ProjectConfig(v, "terraform") },
		Create: acctest.RaceRequest{Method: "POST", Path: `/projects`}, ReadBack: acctest.RaceRequest{Method: "GET", Path: item},
		Update: acctest.RaceRequest{Method: "PATCH", Path: item}, Delete: acctest.RaceRequest{Method: "DELETE", Path: item},
		UpdateReadsBack: true,
		Change: func(t *testing.T, p string) {
			c := acctest.Outside(t)
			got, err := c.GetProject(t.Context(), path.Base(p))
			acctest.Must(t, "read", err)
			if err == nil {
				ui := "from the ui"
				acctest.Must(t, "description", c.UpdateProject(t.Context(), got.UUID, client.UpdateProjectRequest{Name: got.Name, Description: &ui}))
			}
		},
		Remove: func(t *testing.T, p string) {
			acctest.Must(t, "delete", acctest.Outside(t).DeleteProject(t.Context(), path.Base(p)))
		},
		CheckAPI:     func(string) tfresource.TestCheckFunc { return testCheckProjectMatchesAPI(t) },
		CheckDestroy: testCheckProjectDestroyed(t),
	}
}

func TestAccProjectEnvironment_racePlanApply(t *testing.T) {
	acctest.Race(t, environmentRace, acctest.RacePlanApply)
}
func TestAccProjectEnvironment_racePlanApplyDeleted(t *testing.T) {
	acctest.Race(t, environmentRace, acctest.RacePlanApplyDeleted)
}
func TestAccProjectEnvironment_raceCreateReadBack(t *testing.T) {
	acctest.Race(t, environmentRace, acctest.RaceCreateReadBack)
}
func TestAccProjectEnvironment_raceCreateDeleted(t *testing.T) {
	acctest.Race(t, environmentRace, acctest.RaceCreateDeleted)
}
func TestAccProjectEnvironment_raceUpdateReadBack(t *testing.T) {
	acctest.Race(t, environmentRace, acctest.RaceUpdateReadBack)
}
func TestAccProjectEnvironment_raceUpdateDeleted(t *testing.T) {
	acctest.Race(t, environmentRace, acctest.RaceUpdateDeleted)
}
func TestAccProjectEnvironment_raceDestroy(t *testing.T) {
	acctest.Race(t, environmentRace, acctest.RaceDestroy)
}

func TestProjectEnvironment_racePlanApply(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, environmentRace, acctest.RacePlanApply)
}
func TestProjectEnvironment_racePlanApplyDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, environmentRace, acctest.RacePlanApplyDeleted)
}
func TestProjectEnvironment_raceCreateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, environmentRace, acctest.RaceCreateReadBack)
}
func TestProjectEnvironment_raceCreateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, environmentRace, acctest.RaceCreateDeleted)
}
func TestProjectEnvironment_raceUpdateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, environmentRace, acctest.RaceUpdateReadBack)
}
func TestProjectEnvironment_raceUpdateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, environmentRace, acctest.RaceUpdateDeleted)
}
func TestProjectEnvironment_raceDestroy(t *testing.T) {
	acctest.RaceEmulated(t, emulator.New, environmentRace, acctest.RaceDestroy)
}

// environmentRace: the configuration changes the description; the second side renames the
// environment. Paths: POST /projects/{p}/environments, GET /projects/{p}/{env},
// PATCH and DELETE /projects/{p}/environments/{env}.
func environmentRace(t *testing.T) acctest.RaceTarget {
	project := tfacctest.RandomWithPrefix("tfacc-race")
	name := "race-" + tfacctest.RandString(8)
	item := `/projects/[^/]+/environments/[^/]+`
	// ids returns the project and environment uuid of a path.
	ids := func(p string) (string, string) {
		parts := strings.Split(strings.Trim(p, "/"), "/")
		return parts[1], parts[len(parts)-1]
	}
	return acctest.RaceTarget{
		Addr:   projectEnvironmentAddr,
		Field:  "description",
		Values: [2]string{"first", "second"},
		Config: func(v string) string { return acctest.ProjectEnvironmentConfig(project, name, v) },
		Create: acctest.RaceRequest{Method: "POST", Path: `/projects/[^/]+/environments`},
		// GET /projects/{p}/{env}; the project's own read is /projects/{p}.
		ReadBack: acctest.RaceRequest{Method: "GET", Path: `/projects/[^/]+/[^/]+`},
		Update:   acctest.RaceRequest{Method: "PATCH", Path: item}, Delete: acctest.RaceRequest{Method: "DELETE", Path: item},
		UpdateReadsBack: true,
		Change: func(t *testing.T, p string) {
			projectUUID, uuid := ids(p)
			c := acctest.Outside(t)
			got, err := c.GetEnvironment(t.Context(), projectUUID, uuid)
			acctest.Must(t, "read", err)
			if err == nil {
				acctest.Must(t, "rename", c.UpdateEnvironment(t.Context(), projectUUID, uuid, client.UpdateEnvironmentRequest{Name: name + "-ui", Description: got.Description}))
			}
		},
		Remove: func(t *testing.T, p string) {
			projectUUID, uuid := ids(p)
			acctest.Must(t, "delete", acctest.Outside(t).DeleteEnvironment(t.Context(), projectUUID, uuid))
		},
		CheckAPI:     func(string) tfresource.TestCheckFunc { return testCheckProjectEnvironmentMatchesAPI(t) },
		CheckDestroy: testCheckProjectEnvironmentDestroyed(t),
	}
}

// testEnvironmentRaceDuplicateName: an environment with the name exists in the project (made in
// the UI) when Terraform creates it: Coolify answers 409 and the error names the import ID; after
// the import the configuration manages it.
func testEnvironmentRaceDuplicateName(t *testing.T) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc-race")
	name := "race-" + tfacctest.RandString(8)
	config := acctest.ProjectEnvironmentConfig(project, name, "terraform")
	var projectUUID string
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckProjectEnvironmentDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: acctest.ProjectConfig(project, ""),
				Check: func(s *terraform.State) error {
					projectUUID = s.RootModule().Resources[projectAddr].Primary.Attributes["uuid"]
					return nil
				},
			},
			{
				PreConfig: func() {
					_, err := acctest.Outside(t).CreateEnvironment(t.Context(), projectUUID, client.CreateEnvironmentRequest{Name: name})
					acctest.Must(t, "create", err)
				},
				Config:      config,
				ExpectError: regexp.MustCompile(`already\s+exists\s+in\s+Coolify[\s\S]*import\s+it[\s\S]*id\s+=\s+"[a-z0-9]+/[a-z0-9]+"`),
			},
			{
				Config: config, ResourceName: projectEnvironmentAddr, ImportState: true, ImportStatePersist: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					got, err := acctest.Outside(t).GetEnvironment(t.Context(), projectUUID, name)
					if err != nil {
						return "", err
					}
					return projectUUID + "/" + got.UUID, nil
				},
			},
			{Config: config, Check: testCheckProjectEnvironmentMatchesAPI(t)},
		},
	}
}

func TestAccProjectEnvironment_raceDuplicateName(t *testing.T) {
	tfresource.Test(t, testEnvironmentRaceDuplicateName(t))
}
func TestProjectEnvironment_raceDuplicateName(t *testing.T) {
	emulator.New(t).ExpectRejections = true // the 409 of the create
	tfresource.UnitTest(t, testEnvironmentRaceDuplicateName(t))
}

// Two applies at the same time on one project: the first apply writes its description, then a
// second configuration (which imports the project) runs its whole apply before the first apply
// gets the answer of its write. Coolify keeps the second value: the second apply succeeds, the
// first one's read-back finds the other value and fails with the clear error, and its next apply
// sets its value again.

func TestAccProject_raceConcurrentApply(t *testing.T) {
	tfresource.Test(t, testProjectRaceConcurrentApply(t, acctest.RaceProxy(t), true))
}
func TestProject_raceConcurrentApply(t *testing.T) {
	tfresource.UnitTest(t, testProjectRaceConcurrentApply(t, emulator.New(t).Hooks(), false))
}

func testProjectRaceConcurrentApply(t *testing.T, hooks *emulator.Hooks, acceptance bool) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc-race")
	var uuid string
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckProjectDestroyed(t),
		Steps: []tfresource.TestStep{{
			Config: acctest.ProjectConfig(name, "first"),
			Check: func(s *terraform.State) error {
				uuid = s.RootModule().Resources[projectAddr].Primary.Attributes["uuid"]
				return nil
			},
		}, {
			PreConfig: func() {
				hooks.After("PATCH", `/projects/[^/]+`, 1, func(string) {
					t.Run("second apply", func(t *testing.T) {
						acctest.RunCase(t, acceptance, secondProjectConfiguration(t, uuid, name))
					})
				})
			},
			Config:      acctest.ProjectConfig(name, "first configuration"),
			ExpectError: acctest.ChangedInCoolify,
		}, {
			Config:            acctest.ProjectConfig(name, "first configuration"),
			ConfigStateChecks: projectConfigured(name, "first configuration"),
			Check:             testCheckProjectMatchesAPI(t),
		}},
	}
}

// secondProjectConfiguration imports the project, sets its description, and then forgets it
// without deleting it (a removed block).
func secondProjectConfiguration(t *testing.T, uuid, name string) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config: fmt.Sprintf("import {\n  to = coolify_project.second\n  id = %q\n}\n", uuid) + fmt.Sprintf(`
resource "coolify_project" "second" {
  name        = %q
  description = "second configuration"
}
`, name),
				Check: func(*terraform.State) error {
					got, err := acctest.Outside(t).GetProject(t.Context(), uuid)
					if err != nil {
						return err
					}
					if got.Description == nil || *got.Description != "second configuration" {
						return fmt.Errorf("Coolify does not have the description of the second configuration: %v", got.Description)
					}
					return nil
				},
			},
			{Config: "removed {\n  from = coolify_project.second\n  lifecycle {\n    destroy = false\n  }\n}\n"},
		},
	}
}

// projectConfigured checks that the state holds the configuration.
func projectConfigured(name, description string) []statecheck.StateCheck {
	return []statecheck.StateCheck{
		statecheck.ExpectKnownValue(projectAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
		statecheck.ExpectKnownValue(projectAddr, tfjsonpath.New("description"), knownvalue.StringExact(description)),
	}
}

// A user keeps changing the description in the Coolify UI while Terraform updates the project
// (acctest.ChangingUI, a few seconds). Who wins is open; the apply either succeeds with the
// configuration or fails with the clear error, and the next apply sets the configuration.

func TestAccProject_raceChangingUI(t *testing.T) {
	tfresource.Test(t, testProjectRaceChangingUI(t, acctest.RaceProxy(t)))
}
func TestProject_raceChangingUI(t *testing.T) {
	tfresource.UnitTest(t, testProjectRaceChangingUI(t, emulator.New(t).Hooks()))
}

func testProjectRaceChangingUI(t *testing.T, hooks *emulator.Hooks) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc-race")
	item := acctest.RaceRequest{Method: "PATCH", Path: `/projects/[^/]+`}
	var running bool
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckProjectDestroyed(t),
		ErrorCheck:               acctest.ChangingUIErrors(t, &running),
		Steps: []tfresource.TestStep{
			{Config: acctest.ProjectConfig(name, "first")},
			{
				PreConfig: func() {
					running = true
					// GET 1 is the refresh of the plan, GET 2 the read-back of the update.
					acctest.ChangingUI(t, hooks, item, acctest.RaceRequest{Method: "GET", Path: `/projects/[^/]+`}, 2, func(t *testing.T, p string, i int) {
						c := acctest.Outside(t)
						got, err := c.GetProject(t.Context(), path.Base(p))
						if err == nil {
							ui := fmt.Sprintf("from the ui %d", i)
							err = c.UpdateProject(t.Context(), got.UUID, client.UpdateProjectRequest{Name: got.Name, Description: &ui})
						}
						acctest.Must(t, "description", err)
					})
				},
				Config:            acctest.ProjectConfig(name+"-2", "terraform"),
				ConfigStateChecks: projectConfigured(name+"-2", "terraform"),
				Check:             testCheckProjectMatchesAPI(t),
			},
			{
				PreConfig:         func() { running = false },
				Config:            acctest.ProjectConfig(name+"-2", "terraform"),
				ConfigStateChecks: projectConfigured(name+"-2", "terraform"),
				Check:             testCheckProjectMatchesAPI(t),
			},
		},
	}
}
