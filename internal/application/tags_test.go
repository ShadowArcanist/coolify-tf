package application_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// The tags set (common/tags.go) works the same for applications, databases and services: the
// shared case acctest.ResourceTags runs here, in the database tests (PostgreSQL) and in the service tests.

var taggedApplication = acctest.TaggedResource{
	Addr: applicationAddr, Kind: "application", Config: acctest.ApplicationConfig, Body: acctest.NginxBlock(""),
	Destroyed: testCheckApplicationDestroyed,
}

func TestAccApplication_tags(t *testing.T) {
	tfresource.Test(t, acctest.ResourceTags(t, taggedApplication))
}

func TestApplication_tags(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, acctest.ResourceTags(t, taggedApplication))
}

// TestApplication_tagsValidation: an empty set and names that Coolify would change fail at plan time.
func TestApplication_tagsValidation(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	project := tfacctest.RandomWithPrefix("tfacc")
	step := func(tags, want string) tfresource.TestStep {
		return tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, acctest.NginxBlock("")+"  tags = "+tags+"\n"),
			ExpectError: acctest.ErrorText(want),
		}
	}
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			step(`[]`, "set must contain at least 1 elements"),
			step(`["Web"]`, "must be lower case"),
			step(`["x"]`, "must be 2 to 255 characters"),
			{Config: acctest.PlacementConfig(project)}, // so the emulator gets a request
		},
	})
}
