package privatekey_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/privatekey"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The random test gives one key strange and random names and descriptions (acctest.RandomTexts): a
// text that the validators accept must come back as it was configured; a refused one must fail at
// plan time.

func TestAccPrivateKey_random(t *testing.T) { tfresource.Test(t, testPrivateKeyRandom(t)) }

func TestPrivateKey_random(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testPrivateKeyRandom(t))
}

func testPrivateKeyRandom(t *testing.T) tfresource.TestCase {
	r := acctest.Rand(t)
	res := privatekey.NewPrivateKeyResource()
	fields := []acctest.RandomField{
		{Name: "name", Validators: acctest.StringValidators(t, res, "name"), Initial: tfacctest.RandomWithPrefix("tfacc"),
			Texts: acctest.Prefixed(acctest.RandomTexts(t, r, acctest.NameText, 255-len("tfacc-")))},
		{Name: "description", Validators: acctest.StringValidators(t, res, "description"),
			Texts: acctest.RandomTexts(t, r, acctest.DescriptionText, 255)},
	}
	key := acctest.NewTestKey(t).Private
	config := func(v map[string]string) string {
		return "resource \"coolify_private_key\" \"test\" {\n" + acctest.Attribute("name", v["name"]) +
			acctest.Attribute("description", v["description"]) + acctest.Attribute("private_key", key) + "}\n"
	}
	check := func(v map[string]string) tfresource.TestCheckFunc {
		return func(s *terraform.State) error {
			uuid, err := privateKeyUUIDFromState(s)
			if err != nil {
				return err
			}
			k, err := acctest.Client(t).GetPrivateKey(t.Context(), uuid)
			if err != nil {
				return err
			}
			return acctest.CheckValues(v, map[string]*string{"name": &k.Name, "description": k.Description})
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckPrivateKeyDestroyed(t),
		Steps:                    acctest.RandomSteps(t, r, privateKeyAddr, fields, config, check),
	}
}
