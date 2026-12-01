package gitapp_test

import (
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The git app tests: TestAcc<Name>_<case> runs against a real Coolify, Test<Name>_<case> against
// the Coolify emulator. Coolify does not contact GitHub or GitLab when it stores an app, so the
// tests use made-up ids and secrets; only the URLs must resolve in DNS (SafeExternalUrl), so they
// point at github.com, gitlab.com and example.com.

// stateID returns the numeric id of the resource at addr: the import ID and the API path.
func stateID(addr string) func(*terraform.State) (string, error) {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[addr]
		if !ok {
			return "", fmt.Errorf("%s not in state", addr)
		}
		return rs.Primary.Attributes["id"], nil
	}
}

// stateIDNumber is stateID as a number.
func stateIDNumber(s *terraform.State, addr string) (int64, error) {
	id, err := stateID(addr)(s)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(id, 10, 64)
}

// keyConfig is the private key resource "name" with the key.
func keyConfig(name, privateKey string) string {
	return fmt.Sprintf(`
resource "coolify_private_key" %q {
  name        = %q
  private_key = %q
}
`, name, "tfacc-"+name, privateKey)
}

// compareAttrs returns an error for the first attribute whose state value is not the API value.
func compareAttrs(attrs map[string]string, want map[string]string) error {
	for name, value := range want {
		if attrs[name] != value {
			return fmt.Errorf("state %s = %q, API %s = %q", name, attrs[name], name, value)
		}
	}
	return nil
}

func ptrString[T any](v *T) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(*v)
}
