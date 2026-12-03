package env_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Race tests (acctest.RaceCase): a second side changes or deletes the variable at an exact point
// of an apply.

func TestAccApplicationEnv_racePlanApply(t *testing.T) {
	acctest.Race(t, applicationEnvRace, acctest.RacePlanApply)
}
func TestAccApplicationEnv_racePlanApplyDeleted(t *testing.T) {
	acctest.Race(t, applicationEnvRace, acctest.RacePlanApplyDeleted)
}
func TestAccApplicationEnv_raceCreateReadBack(t *testing.T) {
	acctest.Race(t, applicationEnvRace, acctest.RaceCreateReadBack)
}
func TestAccApplicationEnv_raceCreateDeleted(t *testing.T) {
	acctest.Race(t, applicationEnvRace, acctest.RaceCreateDeleted)
}
func TestAccApplicationEnv_raceUpdateReadBack(t *testing.T) {
	acctest.Race(t, applicationEnvRace, acctest.RaceUpdateReadBack)
}
func TestAccApplicationEnv_raceUpdateDeleted(t *testing.T) {
	acctest.Race(t, applicationEnvRace, acctest.RaceUpdateDeleted)
}
func TestAccApplicationEnv_raceDestroy(t *testing.T) {
	acctest.Race(t, applicationEnvRace, acctest.RaceDestroy)
}

func TestApplicationEnv_racePlanApply(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationEnvRace, acctest.RacePlanApply)
}
func TestApplicationEnv_racePlanApplyDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationEnvRace, acctest.RacePlanApplyDeleted)
}
func TestApplicationEnv_raceCreateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationEnvRace, acctest.RaceCreateReadBack)
}
func TestApplicationEnv_raceCreateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationEnvRace, acctest.RaceCreateDeleted)
}
func TestApplicationEnv_raceUpdateReadBack(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationEnvRace, acctest.RaceUpdateReadBack)
}
func TestApplicationEnv_raceUpdateDeleted(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationEnvRace, acctest.RaceUpdateDeleted)
}
func TestApplicationEnv_raceDestroy(t *testing.T) {
	acctest.RaceEmulated(t, acctest.NewDestinationTestEmulator, applicationEnvRace, acctest.RaceDestroy)
}

// envListPath returns the list path (/applications/{uuid}/envs) of a variable request path.
func envListPath(p string) string {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return "/" + strings.Join(parts[:3], "/")
}

// outsideEnv returns the variable with key in the list, as the second side sees it.
func outsideEnv(t *testing.T, list, key string) *client.EnvVar {
	envs, err := acctest.Outside(t).ListEnvs(t.Context(), list)
	acctest.Must(t, "list", err)
	for _, e := range envs {
		if e.Key == key {
			return &e
		}
	}
	t.Errorf("outside: no variable %s in %s", key, list)
	return nil
}

// applicationEnvRace: the configuration changes the comment; the second side sets is_literal.
func applicationEnvRace(t *testing.T) acctest.RaceTarget {
	target, _ := applicationEnvRaceKey(t)
	return target
}

// applicationEnvRaceKey is applicationEnvRace and the key of its variable.
func applicationEnvRaceKey(t *testing.T) (acctest.RaceTarget, string) {
	prefix := tfacctest.RandomWithPrefix("tfacc-race")
	key := envKey()
	return acctest.RaceTarget{
		Addr:   applicationEnvType.addr(),
		Field:  "comment",
		Values: [2]string{"first", "second"},
		Config: func(v string) string {
			return applicationEnvType.config(prefix, key, fmt.Sprintf("  value = \"plain\"\n  is_literal = false\n  comment = %q", v))
		},
		Create:   acctest.RaceRequest{Method: "POST", Path: `/applications/[^/]+/envs`},
		ReadBack: acctest.RaceRequest{Method: "GET", Path: `/applications/[^/]+/envs`},
		Update:   acctest.RaceRequest{Method: "PATCH", Path: `/applications/[^/]+/envs`},
		Delete:   acctest.RaceRequest{Method: "DELETE", Path: `/applications/[^/]+/envs/[^/]+`},
		// The update finds the variable in the list again.
		UpdateReadsBack: true,
		Change: func(t *testing.T, p string) {
			literal := true
			acctest.Must(t, "is_literal", acctest.Outside(t).UpdateEnv(t.Context(), envListPath(p),
				client.ApplicationEnvRequest{EnvRequest: client.EnvRequest{Key: &key, IsLiteral: &literal}}))
		},
		Remove: func(t *testing.T, p string) {
			list := envListPath(p)
			if e := outsideEnv(t, list, key); e != nil {
				acctest.Must(t, "delete", acctest.Outside(t).DeleteEnv(t.Context(), list+"/"+e.UUID))
			}
		},
		CheckAPI: func(string) tfresource.TestCheckFunc { return testCheckEnvMatchesAPI(t, applicationEnvType) },
	}, key
}

// Two writers on one variable: a variable with the key made in the Coolify UI before Terraform
// creates it, and a second configuration that manages the same key.

func TestAccApplicationEnv_raceDuplicateKey(t *testing.T) {
	tfresource.Test(t, testEnvRaceDuplicateKey(t))
}
func TestAccApplicationEnv_raceTwoConfigs(t *testing.T) {
	tfresource.Test(t, testEnvRaceTwoConfigs(t, true))
}

func TestApplicationEnv_raceDuplicateKey(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true // the 409 of the create
	tfresource.UnitTest(t, testEnvRaceDuplicateKey(t))
}
func TestApplicationEnv_raceTwoConfigs(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testEnvRaceTwoConfigs(t, false))
}

// applicationUUID returns the uuid of coolify_application.test in the state.
func applicationUUID(s *terraform.State) string {
	return s.RootModule().Resources["coolify_application.test"].Primary.Attributes["uuid"]
}

// testEnvRaceDuplicateKey: the key exists in Coolify (made in the UI) when Terraform creates it:
// Coolify answers 409 and the error names the import ID; after the import the configuration
// applies to it.
func testEnvRaceDuplicateKey(t *testing.T) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc-race")
	key := envKey()
	config := applicationEnvType.config(prefix, key, "  value = \"from terraform\"\n  comment = \"terraform\"")
	var app string
	return applicationEnvType.testCase(t,
		tfresource.TestStep{
			Config: applicationEnvType.parent(prefix),
			Check:  func(s *terraform.State) error { app = applicationUUID(s); return nil },
		},
		tfresource.TestStep{
			PreConfig: func() {
				value := "from the ui"
				_, _, err := acctest.Outside(t).CreateEnv(t.Context(), "/applications/"+app+"/envs", client.EnvRequest{Key: &key, Value: &value})
				acctest.Must(t, "create", err)
			},
			Config:      config,
			ExpectError: regexp.MustCompile(`already\s+exists\s+in\s+Coolify[\s\S]*import\s+it[\s\S]*id\s+=\s+"[a-z0-9]+/[a-z0-9]+"`),
		},
		tfresource.TestStep{
			Config:             config,
			ResourceName:       applicationEnvType.addr(),
			ImportState:        true,
			ImportStatePersist: true,
			ImportStateIdFunc: func(*terraform.State) (string, error) {
				e := outsideEnv(t, "/applications/"+app+"/envs", key)
				if e == nil {
					return "", fmt.Errorf("no variable %s", key)
				}
				return app + "/" + e.UUID, nil
			},
		},
		tfresource.TestStep{
			Config: config,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(applicationEnvType.addr(), tfjsonpath.New("comment"), knownvalue.StringExact("terraform")),
			},
			Check: testCheckEnvMatchesAPI(t, applicationEnvType),
		},
	)
}

// testEnvRaceTwoConfigs: a second configuration imports the variable and sets another comment.
// Both applies succeed; the first configuration's next plan shows the change and its apply sets
// its value again. acceptance runs the second configuration with tfresource.Test.
func testEnvRaceTwoConfigs(t *testing.T, acceptance bool) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc-race")
	key := envKey()
	config := applicationEnvType.config(prefix, key, "  value = \"a\"\n  comment = \"first configuration\"")
	var app, uuid string
	return applicationEnvType.testCase(t,
		tfresource.TestStep{
			Config: config,
			Check: func(s *terraform.State) error {
				app, uuid = applicationUUID(s), s.RootModule().Resources[applicationEnvType.addr()].Primary.Attributes["uuid"]
				return nil
			},
		},
		tfresource.TestStep{
			PreConfig: func() {
				t.Run("second configuration", func(t *testing.T) {
					acctest.RunCase(t, acceptance, secondEnvConfiguration(t, app, uuid, key))
				})
			},
			Config:             config,
			PlanOnly:           true,
			ExpectNonEmptyPlan: true,
			ConfigPlanChecks: tfresource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(applicationEnvType.addr(), plancheck.ResourceActionUpdate),
			}},
		},
		tfresource.TestStep{
			Config: config,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(applicationEnvType.addr(), tfjsonpath.New("comment"), knownvalue.StringExact("first configuration")),
			},
			Check: testCheckEnvMatchesAPI(t, applicationEnvType),
		},
	)
}

// secondEnvConfiguration imports the variable, sets its comment, and then forgets it without
// deleting it (a removed block), so its end does not delete the first configuration's variable.
func secondEnvConfiguration(t *testing.T, app, uuid, key string) tfresource.TestCase {
	resourceBlock := fmt.Sprintf(`
resource "coolify_application_env" "second" {
  application_uuid = %q
  key              = %q
  value            = "b"
  comment          = "second configuration"
}
`, app, key)
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config: fmt.Sprintf("import {\n  to = coolify_application_env.second\n  id = %q\n}\n", app+"/"+uuid) + resourceBlock,
				Check: func(*terraform.State) error {
					if e := outsideEnv(t, "/applications/"+app+"/envs", key); e == nil || e.Comment == nil || *e.Comment != "second configuration" {
						return fmt.Errorf("Coolify does not have the comment of the second configuration: %+v", e)
					}
					return nil
				},
			},
			{Config: "removed {\n  from = coolify_application_env.second\n  lifecycle {\n    destroy = false\n  }\n}\n"},
		},
	}
}

// Coolify copies a new normal variable to a preview variable with the same key. A configuration
// with both creates them in any order (parallel); when the normal one comes first, the preview
// create gets 409, and the error says to import the copy.

func TestAccApplicationEnv_racePreviewCopy(t *testing.T) {
	tfresource.Test(t, testEnvRacePreviewCopy(t))
}
func TestApplicationEnv_racePreviewCopy(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true // the 409 of the preview create
	tfresource.UnitTest(t, testEnvRacePreviewCopy(t))
}

func testEnvRacePreviewCopy(t *testing.T) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc-race")
	key := envKey()
	config := applicationEnvType.config(prefix, key, "  value = \"normal\"") + fmt.Sprintf(`
resource "coolify_application_env" "preview" {
  application_uuid = coolify_application.test.uuid
  key              = %q
  value            = "preview"
  is_preview       = true
  depends_on       = [coolify_application_env.test]
}
`, key)
	return applicationEnvType.testCase(t,
		tfresource.TestStep{
			Config:      config,
			ExpectError: regexp.MustCompile(`already\s+exists\s+in\s+Coolify[\s\S]*Coolify\s+copies\s+every\s+new\s+normal\s+variable`),
		},
		tfresource.TestStep{
			Config: config, ResourceName: "coolify_application_env.preview", ImportState: true, ImportStatePersist: true,
			ImportStateIdFunc: func(s *terraform.State) (string, error) {
				app := applicationUUID(s)
				envs, err := acctest.Outside(t).ListEnvs(t.Context(), "/applications/"+app+"/envs")
				if err != nil {
					return "", err
				}
				for _, e := range envs {
					if e.Key == key && e.IsPreview {
						return app + "/" + e.UUID, nil
					}
				}
				return "", fmt.Errorf("no preview copy of %s", key)
			},
		},
		tfresource.TestStep{
			Config: config,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("coolify_application_env.preview", tfjsonpath.New("is_preview"), knownvalue.Bool(true)),
			},
			Check: testCheckEnvMatchesAPI(t, applicationEnvType),
		},
	)
}

// Many variables on one application in one apply, with Terraform's default parallelism (10): 30
// creates, 30 updates and 30 deletes run at the same time. Coolify may answer 429 (the client
// waits) and handles each request in its own transaction; at the end state, API and
// configuration must agree.

func TestAccApplicationEnv_raceMany(t *testing.T) { tfresource.Test(t, testEnvRaceMany(t)) }
func TestApplicationEnv_raceMany(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testEnvRaceMany(t))
}

const manyEnvs = 30

func testEnvRaceMany(t *testing.T) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc-race")
	keyPrefix := envKey() + "_"
	config := func(comment string) string {
		return applicationEnvType.parent(prefix) + fmt.Sprintf(`
resource "coolify_application_env" "many" {
  count            = %d
  application_uuid = coolify_application.test.uuid
  key              = "%s${count.index}"
  value            = "value ${count.index}"
  comment          = %q
}
`, manyEnvs, keyPrefix, comment)
	}
	return applicationEnvType.testCase(t,
		tfresource.TestStep{Config: config("first"), Check: checkManyEnvs(t, keyPrefix, manyEnvs, "first")},
		tfresource.TestStep{Config: config("second"), Check: checkManyEnvs(t, keyPrefix, manyEnvs, "second")},
		tfresource.TestStep{Config: applicationEnvType.parent(prefix), Check: checkManyEnvs(t, keyPrefix, 0, "")},
	)
}

// checkManyEnvs: Coolify has exactly n normal variables with the key prefix, each with the comment
// and in the state (coolify_application_env.many) with its uuid.
func checkManyEnvs(t *testing.T, keyPrefix string, n int, comment string) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		envs, err := acctest.Client(t).ListEnvs(t.Context(), "/applications/"+applicationUUID(s)+"/envs")
		if err != nil {
			return err
		}
		inState := map[string]string{} // uuid: key
		for addr, rs := range s.RootModule().Resources {
			if strings.HasPrefix(addr, "coolify_application_env.many") {
				inState[rs.Primary.Attributes["uuid"]] = rs.Primary.Attributes["key"]
			}
		}
		found := 0
		for _, e := range envs {
			if e.IsPreview || !strings.HasPrefix(e.Key, keyPrefix) {
				continue
			}
			found++
			if key, ok := inState[e.UUID]; !ok || key != e.Key {
				return fmt.Errorf("Coolify has %s (%s), the state does not", e.Key, e.UUID)
			}
			if e.Comment == nil || *e.Comment != comment {
				return fmt.Errorf("%s: Coolify has the comment %v, want %q", e.Key, e.Comment, comment)
			}
		}
		if found != n || len(inState) != n {
			return fmt.Errorf("Coolify has %d variables, the state %d, want %d", found, len(inState), n)
		}
		return nil
	}
}

// A user keeps turning is_literal on and off in the Coolify UI while Terraform updates the variable
// (acctest.ChangingUI, a few seconds). Who wins is open; the apply either succeeds with the
// configuration or fails with the clear error, and the next apply sets the configuration.

func TestAccApplicationEnv_raceChangingUI(t *testing.T) {
	tfresource.Test(t, testEnvRaceChangingUI(t, acctest.RaceProxy(t)))
}
func TestApplicationEnv_raceChangingUI(t *testing.T) {
	tfresource.UnitTest(t, testEnvRaceChangingUI(t, acctest.NewDestinationTestEmulator(t).Hooks()))
}

func testEnvRaceChangingUI(t *testing.T, hooks *emulator.Hooks) tfresource.TestCase {
	target, key := applicationEnvRaceKey(t)
	var running bool
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		ErrorCheck:               acctest.ChangingUIErrors(t, &running),
		Steps: []tfresource.TestStep{
			{Config: target.Config("first")},
			{
				PreConfig: func() {
					running = true
					// GET 1 of the list is the refresh of the plan, GET 2 the read-back of the update.
					acctest.ChangingUI(t, hooks, target.Update, target.ReadBack, 2, func(t *testing.T, p string, i int) {
						literal := i%2 == 0
						acctest.Must(t, "is_literal", acctest.Outside(t).UpdateEnv(t.Context(), envListPath(p),
							client.ApplicationEnvRequest{EnvRequest: client.EnvRequest{Key: &key, IsLiteral: &literal}}))
					})
				},
				Config: target.Config("second"),
				Check:  target.CheckAPI("second"),
			},
			{
				PreConfig: func() { running = false },
				Config:    target.Config("second"),
				Check:     target.CheckAPI("second"),
			},
		},
	}
}
