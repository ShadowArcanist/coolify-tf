package application_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccApplication_deleteOptions(t *testing.T) {
	tfresource.Test(t, testApplicationDeleteOptions(t, nil))
}

func TestApplication_deleteOptions(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationDeleteOptions(t, emu))
}

// testApplicationDeleteOptions: a destroy keeps the volumes and backups by default and sends every
// option; a changed option changes only the state and counts at the destroy (acctest.DeleteOptions).
// emu is the emulator, nil against a real Coolify.
func testApplicationDeleteOptions(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	o := acctest.DeleteOptions{
		Addr:     applicationAddr,
		Config:   func(body string) string { return acctest.ApplicationConfig(project, acctest.NginxBlock("")+body) },
		Without:  acctest.PlacementConfig(project),
		Networks: true,
		Gone: func(uuid string) error {
			if _, err := acctest.Client(t).GetApplication(t.Context(), uuid); !client.IsNotFound(err) {
				return fmt.Errorf("application %s after the destroy: %v, want 404", uuid, err)
			}
			return nil
		},
	}
	if emu != nil {
		o.Deleted = func(uuid string) map[string]bool {
			query := emu.ApplicationDeleteOptions(uuid)
			if query == nil {
				return nil
			}
			out := map[string]bool{}
			for name := range query {
				out[name] = query.Get(name) == "true"
			}
			return out
		}
	}
	return applicationCase(t, o.Steps(t)...)
}
