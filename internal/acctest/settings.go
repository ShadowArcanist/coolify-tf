package acctest

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// CheckSettingsMatchAPI compares the state of a settings resource (common.NewSettingsResource)
// with what get answers: every field of the answer that the state has must be equal (Coolify
// leaves out the hidden fields; the state's id is fixed, not the API's). Settings are never
// deleted, so it also serves as CheckDestroy: after a destroy, Coolify still has the values.
func CheckSettingsMatchAPI(t *testing.T, addr string, get func(*client.Client, context.Context) (client.Settings, error)) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[addr]
		if !ok {
			return fmt.Errorf("%s not in state", addr)
		}
		got, err := get(Client(t), t.Context())
		if err != nil {
			return err
		}
		compared := 0
		for name := range got {
			stateValue, inState := rs.Primary.Attributes[name]
			if name == "id" || !inState {
				continue
			}
			compared++
			var want string
			if stateValue == "true" || stateValue == "false" {
				if b, _, err := got.Bool(name); err == nil && b != nil {
					want = strconv.FormatBool(*b)
				}
			} else if v, _, err := got.String(name); err == nil && v != nil {
				want = *v
			}
			if stateValue != want {
				return fmt.Errorf("%s: state %s = %q, API = %q", addr, name, stateValue, want)
			}
		}
		if compared == 0 {
			return fmt.Errorf("%s: no field of the API answer is in the state", addr)
		}
		return nil
	}
}
