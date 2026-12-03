package privatekey_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/privatekey"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Data source tests of coolify_private_key: TestAcc<Name>DataSource_<case> against a real Coolify,
// Test<Name>DataSource_<case> against the Coolify emulator. Each case creates what it reads.
//   - _basic: find by uuid and by name; the values equal the resource's.
//   - _notFound: an unknown name, a name of two objects, and a wrong set of lookup attributes.

func TestAccPrivateKeyDataSource_basic(t *testing.T) {
	tfresource.Test(t, testPrivateKeyDataSourceBasic(t))
}

func TestAccPrivateKeyDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testPrivateKeyDataSourceNotFound(t))
}

func TestPrivateKeyDataSource_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testPrivateKeyDataSourceBasic(t))
}

func TestPrivateKeyDataSource_notFound(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testPrivateKeyDataSourceNotFound(t))
}

func TestPrivateKeyDataSource_schema(t *testing.T) {
	// The data source must never give the private key.
	if _, ok := acctest.DataSourceSchema(t, privatekey.NewPrivateKeyDataSource()).Attributes["private_key"]; ok {
		t.Error("the coolify_private_key data source must not have a private_key attribute")
	}
}

func testPrivateKeyDataSourceBasic(t *testing.T) tfresource.TestCase {
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: testPrivateKeyConfig(tfacctest.RandomWithPrefix("tfacc"), "Found by Terraform tests", acctest.NewTestKey(t).Private) + `
data "coolify_private_key" "by_uuid" {
  uuid = coolify_private_key.test.uuid
}

data "coolify_private_key" "by_name" {
  name = coolify_private_key.test.name
}
`,
		ConfigStateChecks: append(
			acctest.SameAs("data.coolify_private_key.by_uuid", privateKeyAddr, "uuid", "name", "description", "public_key", "fingerprint", "is_git_related"),
			acctest.SameAs("data.coolify_private_key.by_name", privateKeyAddr, "uuid", "name", "description", "public_key", "fingerprint", "is_git_related")...),
	})
}

func testPrivateKeyDataSourceNotFound(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	resources := fmt.Sprintf(`
resource "coolify_private_key" "one" {
  name        = %[1]q
  private_key = %[2]q
}

resource "coolify_private_key" "two" {
  name        = %[1]q
  private_key = %[3]q
}
`, name, acctest.NewTestKey(t).Private, acctest.NewTestKey(t).Private)
	return acctest.DataSourceCase(t,
		tfresource.TestStep{
			Config:      `data "coolify_private_key" "test" {}`,
			ExpectError: acctest.ExactlyOneOf,
		},
		tfresource.TestStep{
			Config:      `data "coolify_private_key" "test" { name = "tfacc-no-such-key" }`,
			ExpectError: acctest.ErrorText(`Coolify has no private key named "tfacc-no-such-key".`),
		},
		tfresource.TestStep{
			Config: resources + fmt.Sprintf(`
data "coolify_private_key" "test" {
  name       = %q
  depends_on = [coolify_private_key.one, coolify_private_key.two]
}
`, name),
			ExpectError: acctest.ErrorText(fmt.Sprintf(`Coolify has 2 private keys named %q`, name)),
		},
		// The destroy at the end runs with the last config: only the resources.
		tfresource.TestStep{Config: resources},
	)
}
