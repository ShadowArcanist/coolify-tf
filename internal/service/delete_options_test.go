package service_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccService_deleteOptions(t *testing.T) { tfresource.Test(t, testServiceDeleteOptions(t, nil)) }

func TestService_deleteOptions(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testServiceDeleteOptions(t, emu))
}

// testServiceDeleteOptions: a destroy keeps the volumes and backups by default and sends every
// option; a changed option changes only the state and counts at the destroy (acctest.DeleteOptions).
// emu is the emulator, nil against a real Coolify.
func testServiceDeleteOptions(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	o := acctest.DeleteOptions{
		Addr:     serviceAddr,
		Config:   func(body string) string { return acctest.ServiceConfig(project, `  type = "it-tools"`+"\n"+body) },
		Without:  acctest.PlacementConfig(project),
		Networks: true,
		Gone: func(uuid string) error {
			if _, err := acctest.Client(t).GetService(t.Context(), uuid); !client.IsNotFound(err) {
				return fmt.Errorf("service %s after the destroy: %v, want 404", uuid, err)
			}
			return nil
		},
	}
	if emu != nil {
		o.Deleted = emu.DeleteOptions
	}
	return serviceCase(t, o.Steps(t)...)
}
