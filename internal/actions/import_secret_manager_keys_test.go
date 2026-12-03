package actions_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The import of secret manager keys needs a Vault secret manager: the variables of the secretmanager
// tests (CI sets them for the group "apps" with OpenBao, .github/scripts/ci-services.sh). The test
// writes its own secret with a key that is no variable name when it reaches the Vault API; else it
// imports the secrets at COOLIFY_TEST_SECRET_MANAGER_SETTINGS and cannot prove the skipped keys.
const (
	envSecretManagerType     = "COOLIFY_TEST_SECRET_MANAGER_TYPE"
	envSecretManagerToken    = "COOLIFY_TEST_SECRET_MANAGER_TOKEN"
	envSecretManagerBaseURL  = "COOLIFY_TEST_SECRET_MANAGER_BASE_URL"
	envSecretManagerSettings = "COOLIFY_TEST_SECRET_MANAGER_SETTINGS"
	// envSecretManagerAPIURL is the Vault API as the test process reaches it, when Coolify reaches
	// it at another address (CI: http://127.0.0.1:8200). Default: the base URL.
	envSecretManagerAPIURL = "COOLIFY_TEST_SECRET_MANAGER_API_URL"
)

// importSecrets are the secrets that the test writes: db-password is no variable name.
var importSecrets = []string{"API_KEY", "DB_PASSWORD", "db-password"}

// envKeyPattern copies ValidationPatterns::ENVIRONMENT_VARIABLE_KEY_PATTERN (the same in v4.6 and v4.7):
// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Support/ValidationPatterns.php#L113
var envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)

// vaultPlace is the Vault secret manager of the test and the place of the secrets.
type vaultPlace struct {
	token, baseURL, mount, path string
	written                     bool // the place holds importSecrets
}

// newVaultPlace reads the secret manager from the environment and skips the test without a Vault one.
func newVaultPlace(t *testing.T) vaultPlace {
	t.Helper()
	if os.Getenv(envSecretManagerType) != "vault" || os.Getenv(envSecretManagerToken) == "" {
		t.Skipf("%s=vault and %s are not set: the import needs a Vault secret manager", envSecretManagerType, envSecretManagerToken)
	}
	settings := map[string]string{}
	if raw := os.Getenv(envSecretManagerSettings); raw != "" {
		if err := json.Unmarshal([]byte(raw), &settings); err != nil {
			t.Fatalf("%s: %v", envSecretManagerSettings, err)
		}
	}
	place := vaultPlace{token: os.Getenv(envSecretManagerToken), baseURL: os.Getenv(envSecretManagerBaseURL),
		mount: settings["mount"], path: settings["path"]}
	if place.mount == "" {
		place.mount = "secret" // SecretManagerLink::fetchSecrets
	}
	return place
}

// writeSecrets writes importSecrets to a new place in KV version 2 of the Vault API and deletes it
// after the test. When the API cannot take them, the place stays the one of the settings.
func (p *vaultPlace) writeSecrets(t *testing.T) {
	t.Helper()
	api := os.Getenv(envSecretManagerAPIURL)
	if api == "" {
		api = p.baseURL
	}
	path := tfacctest.RandomWithPrefix("tfacc")
	data := map[string]string{}
	for _, key := range importSecrets {
		data[key] = tfacctest.RandString(24)
	}
	url := func(kind string) string {
		return fmt.Sprintf("%s/v1/%s/%s/%s", strings.TrimRight(api, "/"), p.mount, kind, path)
	}
	if err := p.vault(t.Context(), http.MethodPost, url("data"), map[string]any{"data": data}); err != nil {
		t.Logf("cannot write a secret through the Vault API at %s (%v): the test imports the secrets at %s/%s and does not prove "+
			"that keys that are no variable names are skipped; set %s to the API's address", api, err, p.mount, p.path, envSecretManagerAPIURL)
		return
	}
	ctx := context.WithoutCancel(t.Context()) // t.Context ends before the cleanup
	t.Cleanup(func() {
		if err := p.vault(ctx, http.MethodDelete, url("metadata"), nil); err != nil {
			t.Errorf("deleting the secret %s/%s: %v", p.mount, path, err)
		}
	})
	p.path, p.written = path, true
}

// vault sends a request to the Vault API.
func (p vaultPlace) vault(ctx context.Context, method, url string, body any) error {
	var in bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&in).Encode(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, url, &in)
	if err != nil {
		return err
	}
	req.Header.Set("X-Vault-Token", p.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

func TestAccImportSecretManagerKeys_basic(t *testing.T) {
	acctest.SkipBelow(t, "4.6.0")
	place := newVaultPlace(t)
	if os.Getenv("TF_ACC") != "" {
		place.writeSecrets(t)
	}
	accTest(t, func(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
		return testImportSecretManagerKeysBasic(t, emu, place)
	})
}

func TestImportSecretManagerKeys_basic(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.AcceptIntegrationToken("tfacc-vault-token")
	emu.SetSecretManagerKeys("tfacc-vault-token", importSecrets...)
	place := vaultPlace{token: "tfacc-vault-token", baseURL: "https://vault.example.com", mount: "secret", path: "tfacc/web", written: true}
	tfresource.UnitTest(t, testImportSecretManagerKeysBasic(t, emu, place))
}

// importConfig is an application with a Vault source, the keys of the source, and the import after
// the create and each update of terraform_data.test (input run). The action names the application,
// so the trigger is on terraform_data (one on the application is a cycle).
func importConfig(prefix string, place vaultPlace, run int) string {
	return acctest.ApplicationConfig(prefix, acctest.NginxBlock("")+"  depends_on = [coolify_integration_token.test]\n") + fmt.Sprintf(`
resource "coolify_integration_token" "test" {
  type     = "vault"
  name     = "%s-vault"
  token    = %q
  base_url = %q
}

resource "coolify_application_secret_manager" "test" {
  application_uuid       = coolify_application.test.uuid
  integration_token_uuid = coolify_integration_token.test.uuid
  vault = {
    mount = %q
    path  = %q
  }
}

data "coolify_application_secret_manager_keys" "test" {
  application_uuid = coolify_application_secret_manager.test.application_uuid
}

action "coolify_import_secret_manager_keys" "test" {
  config {
    application_uuid = coolify_application.test.uuid
  }
}

resource "terraform_data" "test" {
  input      = %d
  depends_on = [coolify_application_secret_manager.test]
  lifecycle {
    action_trigger {
      events  = [after_create, after_update]
      actions = [action.coolify_import_secret_manager_keys.test]
    }
  }
}
`, prefix, place.token, place.baseURL, place.mount, place.path, run)
}

// testImportSecretManagerKeysBasic: each key of the source that is a variable name becomes a variable
// of the application (and its preview copy), a key that is none is skipped, and a second run
// imports nothing new. The application takes its variables with it at the destroy.
func testImportSecretManagerKeysBasic(t *testing.T, emu *emulator.Emulator, place vaultPlace) tfresource.TestCase {
	prefix := tfacctest.RandomWithPrefix("tfacc")
	var first []string // the variables after the first import
	return actionTestCase(t,
		tfresource.TestStep{
			Config: importConfig(prefix, place, 1),
			Check: tfresource.ComposeAggregateTestCheckFunc(
				checkImported(t, place, &first),
				checkOperations(emu, op("import secret-manager/%s API_KEY DB_PASSWORD", "coolify_application.test.uuid")),
			),
		},
		tfresource.TestStep{
			Config: importConfig(prefix, place, 2),
			Check: tfresource.ComposeAggregateTestCheckFunc(
				func(s *terraform.State) error {
					var second []string
					if err := checkImported(t, place, &second)(s); err != nil {
						return err
					}
					if !slices.Equal(second, first) {
						return fmt.Errorf("the second import changed the variables: %v, before %v", second, first)
					}
					return nil
				},
				checkOperations(emu, op("import secret-manager/%s", "coolify_application.test.uuid")),
			),
		},
	)
}

// checkImported expects one normal and one preview variable for each key of the source that is a
// variable name, and none for the others, and stores the variables as "key preview uuid" lines.
// The values ({{vault.KEY}}) need read:sensitive, which the CI token lacks.
func checkImported(t *testing.T, place vaultPlace, envs *[]string) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		keys, err := stateList(s, "data.coolify_application_secret_manager_keys.test", "keys")
		if err != nil {
			return err
		}
		if place.written && !slices.Equal(keys, slices.Sorted(slices.Values(importSecrets))) {
			return fmt.Errorf("keys of the source: %v, want %v", keys, importSecrets)
		}
		var want []string
		for _, key := range keys {
			if envKeyPattern.MatchString(key) {
				want = append(want, key+" false", key+" true")
			}
		}
		if len(want) == 0 {
			return fmt.Errorf("the source has no key to import: %v", keys)
		}
		uuid, err := stateValue(s, "coolify_application.test.uuid")
		if err != nil {
			return err
		}
		list, err := acctest.Client(t).ListEnvs(t.Context(), "/applications/"+uuid+"/envs")
		if err != nil {
			return err
		}
		var got []string
		*envs = nil
		for _, e := range list {
			got = append(got, e.Key+" "+strconv.FormatBool(e.IsPreview))
			*envs = append(*envs, e.Key+" "+strconv.FormatBool(e.IsPreview)+" "+e.UUID)
		}
		slices.Sort(got)
		slices.Sort(want)
		slices.Sort(*envs)
		if !slices.Equal(got, want) {
			return fmt.Errorf("variables (key is_preview): %v, want %v (keys of the source: %v)", got, want, keys)
		}
		return nil
	}
}

// stateList returns the list attribute of the resource at addr.
func stateList(s *terraform.State, addr, attr string) ([]string, error) {
	rs, ok := s.RootModule().Resources[addr]
	if !ok {
		return nil, fmt.Errorf("%s not in state", addr)
	}
	n, err := strconv.Atoi(rs.Primary.Attributes[attr+".#"])
	if err != nil {
		return nil, fmt.Errorf("%s.%s: %v", addr, attr, err)
	}
	out := make([]string, n)
	for i := range out {
		out[i] = rs.Primary.Attributes[fmt.Sprintf("%s.%d", attr, i)]
	}
	return out, nil
}
