package secretmanager_test

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/secretmanager"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The keys data source tests: TestAcc<Kind>SecretManagerKeysDataSource_<case> against a real Coolify,
// Test<Kind>SecretManagerKeysDataSource_<case> against the emulator. _basic needs a secret manager with
// the key of envKey at the place of envSettings; _notFound needs none and runs in CI.

const keysAddr = "data.coolify_%s_secret_manager_keys.test"

func (k parentType) keys(parent string) string {
	return fmt.Sprintf(`
data "coolify_%s_secret_manager_keys" "test" {
  %s = %s
}
`, k.name, k.attr, parent)
}

func TestAccApplicationSecretManagerKeysDataSource_basic(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testKeysBasic(t, applicationType))
}
func TestAccApplicationSecretManagerKeysDataSource_notFound(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testKeysNotFound(t, applicationType))
}
func TestAccServiceSecretManagerKeysDataSource_basic(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testKeysBasic(t, serviceType))
}
func TestAccDatabaseSecretManagerKeysDataSource_notFound(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")

	tfresource.Test(t, testKeysNotFound(t, databaseType))
}

func TestApplicationSecretManagerKeysDataSource_basic(t *testing.T) {
	emulatorTest(t, applicationType, testKeysBasic)
}
func TestApplicationSecretManagerKeysDataSource_notFound(t *testing.T) {
	newVaultEmulator(t)
	tfresource.UnitTest(t, testKeysNotFound(t, applicationType))
}
func TestServiceSecretManagerKeysDataSource_basic(t *testing.T) {
	emulatorTest(t, serviceType, testKeysBasic)
}
func TestDatabaseSecretManagerKeysDataSource_notFound(t *testing.T) {
	newVaultEmulator(t)
	tfresource.UnitTest(t, testKeysNotFound(t, databaseType))
}

// TestApplicationSecretManagerKeysDataSource_failing: an error of the secret manager reaches the user.
func TestApplicationSecretManagerKeysDataSource_failing(t *testing.T) {
	emu := newVaultEmulator(t)
	emu.ExpectRejections = true
	emu.AcceptIntegrationToken("tfacc-broken-vault") // accepted, but its secret manager has no keys
	t.Setenv(envToken, "tfacc-broken-vault")
	k := applicationType
	tg := newTarget(t)
	tfresource.UnitTest(t, acctest.DataSourceCase(t,
		tfresource.TestStep{
			Config:      k.config(tg) + k.keys(k.addr()+"."+k.attr),
			ExpectError: acctest.ErrorText("Could not fetch keys:"),
		},
		tfresource.TestStep{Config: k.config(tg)},
	))
}

func TestSecretManagerKeysDataSource_schema(t *testing.T) {
	for _, d := range []func() datasource.DataSource{secretmanager.NewApplicationSecretManagerKeysDataSource,
		secretmanager.NewServiceSecretManagerKeysDataSource, secretmanager.NewDatabaseSecretManagerKeysDataSource} {
		acctest.DataSourceSchema(t, d())
	}
}

// testKeysBasic: the keys of the linked source include envKey. The data source reads after the source
// is created (it refers to the source).
func testKeysBasic(t *testing.T, k parentType) tfresource.TestCase {
	tg := newTarget(t)
	if tg.key == "" {
		t.Skipf("%s is not set", envKey)
	}
	addr := fmt.Sprintf(keysAddr, k.name)
	return k.testCase(t, tfresource.TestStep{
		Config: k.config(tg) + k.keys(k.addr()+"."+k.attr),
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.CompareValuePairs(addr, tfjsonpath.New(k.attr), k.addr(), tfjsonpath.New(k.attr), compare.ValuesSame()),
		},
		Check: func(s *terraform.State) error {
			attrs := s.RootModule().Resources[addr].Primary.Attributes
			n, _ := strconv.Atoi(attrs["keys.#"])
			var keys []string
			for i := range n {
				keys = append(keys, attrs["keys."+strconv.Itoa(i)])
			}
			if !slices.Contains(keys, tg.key) || !slices.IsSorted(keys) {
				return fmt.Errorf("keys %v, want %s in a sorted list", keys, tg.key)
			}
			return nil
		},
	})
}

// testKeysNotFound: a parent without a source and a missing parent are errors. The last step has no
// data source, so the destroy works.
func testKeysNotFound(t *testing.T, k parentType) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	title := map[string]string{"application": "Application", "service": "Service", "database": "Database"}[k.name]
	return acctest.DataSourceCase(t,
		tfresource.TestStep{
			Config:      k.hcl(prefix, "") + k.keys(k.expr),
			ExpectError: acctest.ErrorText("The resource has no secret manager source."),
		},
		tfresource.TestStep{
			Config:      k.hcl(prefix, "") + k.keys(`"tfacc-missing"`),
			ExpectError: acctest.ErrorText(title + " not found."),
		},
		tfresource.TestStep{
			Config:            k.hcl(prefix, ""),
			ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue(k.expr[:len(k.expr)-5], tfjsonpath.New("uuid"), knownvalue.NotNull())},
		},
	)
}
