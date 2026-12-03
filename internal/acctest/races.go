package acctest

import (
	"context"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/provider"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Race tests (Test<Name>_race<Case>, TestAcc<Name>_race<Case>) change an object from a second side
// (the Coolify UI, the API, a second Terraform run) at an exact point of an apply. Whatever happens,
// the provider must end in one of two ways: the apply succeeds, the state equals the configuration
// and the next plan is empty; or the apply fails with a clear error and the state holds only what
// Coolify has. Never "Provider produced inconsistent result", never a silent success after the object
// was deleted.

// Outside is the client of the second side: the same API and token as the provider, with the
// User-Agent emulator.OutsideUserAgent, so hooks do not count its requests.
func Outside(t *testing.T) *client.Client {
	t.Helper()
	c, err := client.New(client.Config{
		Endpoint:   os.Getenv(provider.EnvEndpoint),
		Token:      os.Getenv(provider.EnvToken),
		UserAgent:  emulator.OutsideUserAgent,
		DevkitRun:  os.Getenv(provider.EnvDevkitRun),
		DevkitTest: devkitTest(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// RaceProxy puts hooks in front of the real Coolify of an acceptance test: a reverse proxy on
// loopback that the provider talks to (COOLIFY_ENDPOINT points at it). Without TF_ACC the test
// skips and the hooks do nothing.
func RaceProxy(t *testing.T) *emulator.Hooks {
	t.Helper()
	hooks := emulator.NewHooks(t)
	endpoint := os.Getenv(provider.EnvEndpoint)
	if os.Getenv("TF_ACC") == "" || endpoint == "" {
		return hooks
	}
	target, err := url.Parse(strings.TrimSuffix(strings.TrimSuffix(endpoint, "/"), "/api/v1"))
	if err != nil {
		t.Fatalf("%s: %v", provider.EnvEndpoint, err)
	}
	proxy := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(target)
		r.Out.Host = target.Host
	}}
	srv := httptest.NewServer(hooks.Wrap(proxy))
	t.Cleanup(srv.Close)
	t.Setenv(provider.EnvEndpoint, srv.URL+"/api/v1")
	return hooks
}

// BeforeApply is a pre-apply plan check that runs fn: the plan is saved, the apply has not started.
// It is the point between `terraform plan -out` and `terraform apply`. fn fails the test itself.
func BeforeApply(fn func()) plancheck.PlanCheck { return beforeApply(fn) }

type beforeApply func()

func (b beforeApply) CheckPlan(ctx context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	b()
}

// Must marks the test failed when an outside change fails. It does not stop the test: hooks run in
// the goroutine of an HTTP handler, where t.Fatal is not allowed.
func Must(t *testing.T, what string, err error) {
	t.Helper()
	if err != nil {
		t.Errorf("outside change %s: %v", what, err)
	}
}

// RunCase runs c with tfresource.Test (acceptance) or tfresource.UnitTest (emulator): for a second
// configuration that a race test runs in a subtest.
func RunCase(t *testing.T, acceptance bool, c tfresource.TestCase) {
	if acceptance {
		tfresource.Test(t, c)
		return
	}
	tfresource.UnitTest(t, c)
}

// RaceTarget is one resource in the race cases (RaceCase). Its configuration differs in one field;
// a second side changes another configured field (Change) or deletes the object (Remove) at the
// timing point of the case.
type RaceTarget struct {
	Addr   string
	Field  string              // the attribute that the configuration changes
	Values [2]string           // its value in the first and in the second configuration
	Config func(string) string // the whole configuration with this value in Field

	// The provider's requests, as API paths without /api/v1 (regular expressions): the create, its
	// read-back (empty when create answers the object), the update, and the delete (empty when
	// Coolify cannot delete the object, e.g. settings).
	Create, ReadBack, Update, Delete RaceRequest
	// UpdateReadsBack is true when the update reads the object again after the write (false when
	// the write answers the object).
	UpdateReadsBack bool
	// PlanApplyFails is true when the update sends only the changed fields: a change of another
	// field after the plan then ends in the "changed in Coolify" error instead of Terraform's value.
	PlanApplyFails bool

	// Change changes a configured attribute other than Field to a value that the configuration does
	// not have; Remove deletes the object. path is the API path of the request at the hook (or of
	// the update for the plan-apply cases).
	Change, Remove func(t *testing.T, path string)
	// CheckAPI checks that Coolify has the configuration with this value.
	CheckAPI     func(value string) tfresource.TestCheckFunc
	CheckDestroy tfresource.TestCheckFunc
}

// RaceRequest is the method and path pattern of a request.
type RaceRequest struct{ Method, Path string }

// RaceCase is one timing point. Run it with Race (real Coolify) and RaceEmulated (emulator).
type RaceCase struct {
	rejects bool // the provider gets a 4xx other than 404 on GET/DELETE
	build   func(t *testing.T, r RaceTarget, hooks *emulator.Hooks) []tfresource.TestStep
}

// Race runs the case against a real Coolify (TF_ACC), through RaceProxy.
func Race(t *testing.T, target func(*testing.T) RaceTarget, c RaceCase) {
	hooks := RaceProxy(t)
	tfresource.Test(t, raceTestCase(t, target(t), c, hooks))
}

// RaceEmulated runs the case against the emulator that newEmulator starts.
func RaceEmulated(t *testing.T, newEmulator func(*testing.T) *emulator.Emulator, target func(*testing.T) RaceTarget, c RaceCase) {
	emu := newEmulator(t)
	emu.ExpectRejections = c.rejects
	tfresource.UnitTest(t, raceTestCase(t, target(t), c, emu.Hooks()))
}

func raceTestCase(t *testing.T, r RaceTarget, c RaceCase, hooks *emulator.Hooks) tfresource.TestCase {
	steps := c.build(t, r, hooks)
	if steps == nil {
		t.Skip("this timing point does not exist for " + r.Addr)
	}
	return tfresource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProviderFactories,
		CheckDestroy:             r.CheckDestroy,
		Steps:                    steps,
	}
}

// ChangedInCoolify matches the error of a create or update whose read-back found another writer's
// change (provider.appliedServer).
var ChangedInCoolify = regexp.MustCompile(`Coolify\s+has\s+other\s+values\s+than\s+planned`)

// gone matches the error of a read-back that does not find the object.
var gone = regexp.MustCompile(`(?i)not\s+found|is\s+not\s+in\s+the\s+list`)

// raceConverged is the last step of every case: the configuration applies, the state and Coolify
// have it, the next plan is empty.
func raceConverged(r RaceTarget, value string, plan ...plancheck.PlanCheck) tfresource.TestStep {
	return tfresource.TestStep{
		Config:           r.Config(value),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{PreApply: plan},
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(r.Addr, tfjsonpath.New(r.Field), knownvalue.StringExact(value)),
		},
		Check: r.CheckAPI(value),
	}
}

func hookPath(r RaceRequest) (string, string) { return r.Method, r.Path }

// RacePlanApply: another field changes after the plan; the apply changes Field. The update sends
// every configured field, so Terraform's values win (or, with PlanApplyFails, the clear error).
var RacePlanApply = RaceCase{build: func(t *testing.T, r RaceTarget, hooks *emulator.Hooks) []tfresource.TestStep {
	step := raceConverged(r, r.Values[1])
	step.PreConfig = func() {
		m, p := hookPath(r.Update)
		hooks.Before(m, p, 1, func(path string) { r.Change(t, path) })
	}
	if r.PlanApplyFails {
		step = tfresource.TestStep{PreConfig: step.PreConfig, Config: r.Config(r.Values[1]), ExpectError: ChangedInCoolify}
	}
	return []tfresource.TestStep{{Config: r.Config(r.Values[0])}, step, raceConverged(r, r.Values[1])}
}}

// RacePlanApplyDeleted: the object is deleted after the plan: the update fails with "not found" and
// the next plan creates it again.
var RacePlanApplyDeleted = RaceCase{rejects: true, build: func(t *testing.T, r RaceTarget, hooks *emulator.Hooks) []tfresource.TestStep {
	if r.Remove == nil {
		return nil
	}
	return []tfresource.TestStep{
		{Config: r.Config(r.Values[0])},
		{
			PreConfig: func() {
				m, p := hookPath(r.Update)
				hooks.Before(m, p, 1, func(path string) { r.Remove(t, path) })
			},
			Config:      r.Config(r.Values[1]),
			ExpectError: regexp.MustCompile(`(?i)not\s+found`),
		},
		raceConverged(r, r.Values[1], plancheck.ExpectResourceAction(r.Addr, plancheck.ResourceActionCreate)),
	}
}}

// RaceCreateReadBack: another field changes between the create and its read-back: the clear error,
// the state holds what Coolify has (tainted), and the next apply replaces it.
var RaceCreateReadBack = RaceCase{build: func(t *testing.T, r RaceTarget, hooks *emulator.Hooks) []tfresource.TestStep {
	if r.ReadBack.Path == "" {
		return nil
	}
	return []tfresource.TestStep{
		{
			PreConfig: func() {
				m, p := hookPath(r.ReadBack)
				hooks.Before(m, p, 1, func(path string) { r.Change(t, path) })
			},
			Config:      r.Config(r.Values[0]),
			ExpectError: ChangedInCoolify,
		},
		raceConverged(r, r.Values[0]),
	}
}}

// RaceCreateDeleted: the object is deleted between the create and its read-back: an error, and the
// next plan creates it again.
var RaceCreateDeleted = RaceCase{build: func(t *testing.T, r RaceTarget, hooks *emulator.Hooks) []tfresource.TestStep {
	if r.ReadBack.Path == "" || r.Remove == nil {
		return nil
	}
	return []tfresource.TestStep{
		{
			PreConfig: func() {
				m, p := hookPath(r.ReadBack)
				hooks.Before(m, p, 1, func(path string) { r.Remove(t, path) })
			},
			Config:      r.Config(r.Values[0]),
			ExpectError: gone,
		},
		raceConverged(r, r.Values[0], plancheck.ExpectResourceAction(r.Addr, plancheck.ResourceActionCreate)),
	}
}}

// RaceUpdateReadBack: another field changes between the update and its read-back: the clear error
// (or, when the update answers the object, drift that the next plan shows), then the next apply
// sets the configuration.
var RaceUpdateReadBack = RaceCase{build: func(t *testing.T, r RaceTarget, hooks *emulator.Hooks) []tfresource.TestStep {
	step := tfresource.TestStep{
		PreConfig: func() {
			m, p := hookPath(r.Update)
			hooks.After(m, p, 1, func(path string) { r.Change(t, path) })
		},
		Config: r.Config(r.Values[1]),
	}
	if r.UpdateReadsBack {
		step.ExpectError = ChangedInCoolify
	} else {
		step.ExpectNonEmptyPlan = true
		step.ConfigPlanChecks.PostApplyPostRefresh = []plancheck.PlanCheck{plancheck.ExpectResourceAction(r.Addr, plancheck.ResourceActionUpdate)}
	}
	return []tfresource.TestStep{{Config: r.Config(r.Values[0])}, step, raceConverged(r, r.Values[1])}
}}

// RaceUpdateDeleted: the object is deleted between the update and its read-back: an error (or, when
// the update answers the object, a plan that creates it again).
var RaceUpdateDeleted = RaceCase{build: func(t *testing.T, r RaceTarget, hooks *emulator.Hooks) []tfresource.TestStep {
	if r.Remove == nil {
		return nil
	}
	step := tfresource.TestStep{
		PreConfig: func() {
			m, p := hookPath(r.Update)
			hooks.After(m, p, 1, func(path string) { r.Remove(t, path) })
		},
		Config: r.Config(r.Values[1]),
	}
	if r.UpdateReadsBack {
		step.ExpectError = gone
	} else {
		step.ExpectNonEmptyPlan = true
		step.ConfigPlanChecks.PostApplyPostRefresh = []plancheck.PlanCheck{plancheck.ExpectResourceAction(r.Addr, plancheck.ResourceActionCreate)}
	}
	return []tfresource.TestStep{
		{Config: r.Config(r.Values[0])}, step,
		raceConverged(r, r.Values[1], plancheck.ExpectResourceAction(r.Addr, plancheck.ResourceActionCreate)),
	}
}}

// RaceDestroy: the object is deleted in Coolify while Terraform destroys it: the destroy succeeds.
var RaceDestroy = RaceCase{build: func(t *testing.T, r RaceTarget, hooks *emulator.Hooks) []tfresource.TestStep {
	if r.Remove == nil {
		return nil
	}
	step := raceConverged(r, r.Values[0])
	check := step.Check
	step.Check = func(s *terraform.State) error {
		m, p := hookPath(r.Delete)
		hooks.Before(m, p, 1, func(path string) { r.Remove(t, path) })
		return check(s)
	}
	return []tfresource.TestStep{step}
}}

// changingUIFor bounds how long ChangingUI changes an object.
const changingUIFor = 10 * time.Second

// ChangingUI plays a user who keeps changing the object in the UI while Terraform updates it: from
// the update request until the answer of the read-back (the readBackNth matching request), a
// goroutine calls change with a counter every 200 ms, for at most changingUIFor. It waits 1 s
// before the update and 1 s after it, so the changes surround the write. After the read-back the
// object is calm again, so the plans after the apply see a fixed value.
//
// The race tests that use it assert only the invariants (ChangingUIStep): they cannot know who
// wins.
func ChangingUI(t *testing.T, hooks *emulator.Hooks, update, readBack RaceRequest, readBackNth int, change func(t *testing.T, path string, i int)) {
	stop, done := make(chan struct{}), make(chan struct{})
	var stopOnce sync.Once
	var started atomic.Bool
	halt := func() {
		stopOnce.Do(func() { close(stop) })
		if !started.Load() {
			return
		}
		select {
		case <-done:
		case <-time.After(changingUIFor):
		}
	}
	t.Cleanup(halt)
	pause := func() {
		select {
		case <-stop:
		case <-time.After(time.Second):
		}
	}
	hooks.Before(update.Method, update.Path, 1, func(path string) {
		started.Store(true)
		go func() {
			defer close(done)
			deadline := time.After(changingUIFor)
			tick := time.NewTicker(200 * time.Millisecond)
			defer tick.Stop()
			for i := 0; ; i++ {
				change(t, path, i)
				select {
				case <-stop:
					return
				case <-deadline:
					return
				case <-tick.C:
				}
			}
		}()
		pause()
	})
	hooks.After(update.Method, update.Path, 1, func(string) { pause() })
	// Stop the user before Coolify answers the read-back: a change that lands after it would make
	// the state (from the read-back) older than Coolify, which is no error of the provider.
	hooks.Before(readBack.Method, readBack.Path, readBackNth, func(string) { halt() })
}

// ChangingUIErrors is the ErrorCheck of a test case with ChangingUI: while *running is true, the
// only error it accepts is the clear "changed in Coolify" error (the user won); never "Provider
// produced inconsistent result" or any other error.
func ChangingUIErrors(t *testing.T, running *bool) func(error) error {
	return func(err error) error {
		if *running && ChangedInCoolify.MatchString(err.Error()) && !strings.Contains(err.Error(), "inconsistent result") {
			t.Log("the user in the UI won; Terraform reported it")
			return nil
		}
		return err
	}
}
