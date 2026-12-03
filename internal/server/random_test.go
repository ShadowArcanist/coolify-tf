package server_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/server"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The random test gives one server (not validated, so Coolify runs nothing on it) strange and random
// names and descriptions (acctest.RandomTexts): a text that the validators accept must come back as
// it was configured; a refused one must fail at plan time.

func TestAccServer_random(t *testing.T) { tfresource.Test(t, testServerRandom(t)) }

func TestServer_random(t *testing.T) {
	acctest.NewServerTestEmulator(t)
	tfresource.UnitTest(t, testServerRandom(t))
}

func testServerRandom(t *testing.T) tfresource.TestCase {
	r := acctest.Rand(t)
	res := server.NewServerResource()
	fields := []acctest.RandomField{
		{Name: "name", Validators: acctest.StringValidators(t, res, "name"), Initial: tfacctest.RandomWithPrefix("tfacc"),
			Texts: acctest.Prefixed(acctest.RandomTexts(t, r, acctest.NameText, 255-len("tfacc-")))},
		{Name: "description", Validators: acctest.StringValidators(t, res, "description"),
			Texts: acctest.RandomTexts(t, r, acctest.DescriptionText, 255)},
	}
	host, key := acctest.ServerTarget(t)
	keyName := tfacctest.RandomWithPrefix("tfacc")
	config := func(v map[string]string) string {
		return "resource \"coolify_private_key\" \"test\" {\n" + acctest.Attribute("name", keyName) + acctest.Attribute("private_key", key) + "}\n\n" +
			"resource \"coolify_server\" \"test\" {\n" + acctest.Attribute("name", v["name"]) + acctest.Attribute("description", v["description"]) +
			acctest.Attribute("ip", host) + "  private_key_uuid = coolify_private_key.test.uuid\n}\n"
	}
	check := func(v map[string]string) tfresource.TestCheckFunc {
		return func(s *terraform.State) error {
			srv, err := acctest.Client(t).GetServer(t.Context(), s.RootModule().Resources[serverAddr].Primary.Attributes["uuid"])
			if err != nil {
				return err
			}
			return acctest.CheckValues(v, map[string]*string{"name": &srv.Name, "description": srv.Description})
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerDestroyed(t),
		Steps:                    acctest.RandomSteps(t, r, serverAddr, fields, config, check),
	}
}
