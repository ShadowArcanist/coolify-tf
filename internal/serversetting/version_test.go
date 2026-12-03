package serversetting_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// TestServerImageScanning_olderCoolify: the image scanning settings need Coolify v4.7 (the route
// is new), the memory limit v4.7.2 and the other limits v4.7.3.
func TestServerImageScanning_olderCoolify(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.SetVersion("4.6.0")
	tfresource.UnitTest(t, testCase(t, tfresource.TestStep{
		Config:      settingConfig(t, imageScanningType, "  is_image_scan_enabled = false\n"),
		ExpectError: acctest.ErrorText("coolify_server_image_scanning needs Coolify v4.7.0 or newer; the instance runs v4.6.0"),
	}))
}

func TestServerImageScanning_olderCoolifyLimits(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.SetVersion("4.7.2")
	tfresource.UnitTest(t, testCase(t,
		tfresource.TestStep{
			Config: settingConfig(t, imageScanningType, "  image_scan_cpus = 1\n"),
			ExpectError: acctest.ErrorText("coolify_server_image_scanning.image_scan_cpus needs Coolify v4.7.3 or newer; " +
				"the instance runs v4.7.2"),
		},
		tfresource.TestStep{
			Config: settingConfig(t, imageScanningType, "  image_scan_memory_mb = 2048\n"),
			ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue("coolify_server_image_scanning.test",
				tfjsonpath.New("image_scan_memory_mb"), knownvalue.Int64Exact(2048))},
		},
	))
}
