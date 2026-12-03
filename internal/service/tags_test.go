package service_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

var taggedService = acctest.TaggedResource{
	Addr: serviceAddr, Kind: "service", Config: acctest.ServiceConfig, Body: `  type = "it-tools"`,
	Destroyed: testCheckServiceDestroyed,
}

func TestAccService_tags(t *testing.T) { tfresource.Test(t, acctest.ResourceTags(t, taggedService)) }

func TestService_tags(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, acctest.ResourceTags(t, taggedService))
}
