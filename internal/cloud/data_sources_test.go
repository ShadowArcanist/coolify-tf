package cloud_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/cloud"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Data source tests of coolify_cloud_token and coolify_cloud_init_script:
// TestAcc<Name>DataSource_<case> against a real Coolify, Test<Name>DataSource_<case> against the
// Coolify emulator. Each case creates what it reads. The cloud token cases need a real cloud
// token (acctest.CloudTokenTarget) and skip without one.
//   - _basic: find by uuid and by name; the values equal the resource's.
//   - _notFound: an unknown name, a name of two objects, and a wrong set of lookup attributes.

func TestAccCloudTokenDataSource_basic(t *testing.T) {
	tfresource.Test(t, testCloudTokenDataSourceBasic(t))
}

func TestAccCloudTokenDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testCloudTokenDataSourceNotFound(t))
}

func TestAccCloudInitScriptDataSource_basic(t *testing.T) {
	tfresource.Test(t, testCloudInitScriptDataSourceBasic(t))
}

func TestAccCloudInitScriptDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testCloudInitScriptDataSourceNotFound(t))
}

func TestCloudTokenDataSource_basic(t *testing.T) {
	acctest.NewCloudTestEmulator(t)
	tfresource.UnitTest(t, testCloudTokenDataSourceBasic(t))
}

func TestCloudTokenDataSource_notFound(t *testing.T) {
	acctest.NewCloudTestEmulator(t)
	tfresource.UnitTest(t, testCloudTokenDataSourceNotFound(t))
}

func TestCloudInitScriptDataSource_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testCloudInitScriptDataSourceBasic(t))
}

func TestCloudInitScriptDataSource_notFound(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testCloudInitScriptDataSourceNotFound(t))
}

func TestDataSources_schema(t *testing.T) {
	// The data sources must never give the secrets.
	if _, ok := acctest.DataSourceSchema(t, cloud.NewCloudTokenDataSource()).Attributes["token"]; ok {
		t.Error("the coolify_cloud_token data source must not have a token attribute")
	}
	if _, ok := acctest.DataSourceSchema(t, cloud.NewCloudInitScriptDataSource()).Attributes["script"]; ok {
		t.Error("the coolify_cloud_init_script data source must not have a script attribute")
	}
}

func testCloudTokenDataSourceBasic(t *testing.T) tfresource.TestCase {
	provider, token := acctest.CloudTokenTarget(t)
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: testCloudTokenConfig(tfacctest.RandomWithPrefix("tfacc"), provider, token) + `
data "coolify_cloud_token" "by_uuid" {
  uuid = coolify_cloud_token.test.uuid
}

data "coolify_cloud_token" "by_name" {
  name = coolify_cloud_token.test.name
}
`,
		ConfigStateChecks: append(
			acctest.SameAs("data.coolify_cloud_token.by_uuid", cloudTokenAddr, "uuid", "name", "cloud_provider"),
			acctest.SameAs("data.coolify_cloud_token.by_name", cloudTokenAddr, "uuid", "name", "cloud_provider")...),
	})
}

func testCloudTokenDataSourceNotFound(t *testing.T) tfresource.TestCase {
	provider, token := acctest.CloudTokenTarget(t)
	name := tfacctest.RandomWithPrefix("tfacc")
	resources := fmt.Sprintf(`
resource "coolify_cloud_token" "one" {
  name           = %[1]q
  cloud_provider = %[2]q
  token          = %[3]q
}

resource "coolify_cloud_token" "two" {
  name           = %[1]q
  cloud_provider = %[2]q
  token          = %[3]q
}
`, name, provider, token)
	return acctest.DataSourceCase(t,
		tfresource.TestStep{
			Config:      `data "coolify_cloud_token" "test" {}`,
			ExpectError: acctest.ExactlyOneOf,
		},
		tfresource.TestStep{
			Config:      `data "coolify_cloud_token" "test" { name = "tfacc-no-such-token" }`,
			ExpectError: acctest.ErrorText(`Coolify has no cloud token named "tfacc-no-such-token".`),
		},
		tfresource.TestStep{
			Config: resources + fmt.Sprintf(`
data "coolify_cloud_token" "test" {
  name       = %q
  depends_on = [coolify_cloud_token.one, coolify_cloud_token.two]
}
`, name),
			ExpectError: acctest.ErrorText(fmt.Sprintf(`Coolify has 2 cloud tokens named %q`, name)),
		},
		// The destroy at the end runs with the last config: only the resources.
		tfresource.TestStep{Config: resources},
	)
}

func testCloudInitScriptDataSourceBasic(t *testing.T) tfresource.TestCase {
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: testCloudInitScriptConfig(tfacctest.RandomWithPrefix("tfacc"), shellScript) + `
data "coolify_cloud_init_script" "by_uuid" {
  uuid = coolify_cloud_init_script.test.uuid
}

data "coolify_cloud_init_script" "by_name" {
  name = coolify_cloud_init_script.test.name
}
`,
		ConfigStateChecks: append(
			acctest.SameAs("data.coolify_cloud_init_script.by_uuid", cloudInitScriptAddr, "uuid", "name"),
			acctest.SameAs("data.coolify_cloud_init_script.by_name", cloudInitScriptAddr, "uuid", "name")...),
	})
}

func testCloudInitScriptDataSourceNotFound(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	resources := fmt.Sprintf(`
resource "coolify_cloud_init_script" "one" {
  name   = %[1]q
  script = %[2]q
}

resource "coolify_cloud_init_script" "two" {
  name   = %[1]q
  script = %[2]q
}
`, name, shellScript)
	return acctest.DataSourceCase(t,
		tfresource.TestStep{
			Config:      `data "coolify_cloud_init_script" "test" {}`,
			ExpectError: acctest.ExactlyOneOf,
		},
		tfresource.TestStep{
			Config:      `data "coolify_cloud_init_script" "test" { name = "tfacc-no-such-script" }`,
			ExpectError: acctest.ErrorText(`Coolify has no cloud-init script named "tfacc-no-such-script".`),
		},
		tfresource.TestStep{
			Config: resources + fmt.Sprintf(`
data "coolify_cloud_init_script" "test" {
  name       = %q
  depends_on = [coolify_cloud_init_script.one, coolify_cloud_init_script.two]
}
`, name),
			ExpectError: acctest.ErrorText(fmt.Sprintf(`Coolify has 2 cloud-init scripts named %q`, name)),
		},
		// The destroy at the end runs with the last config: only the resources.
		tfresource.TestStep{Config: resources},
	)
}
