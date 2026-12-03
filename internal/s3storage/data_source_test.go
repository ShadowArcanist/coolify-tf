package s3storage_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/s3storage"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Data source tests of coolify_s3_storage: TestAcc<Name>DataSource_<case> against a real Coolify,
// Test<Name>DataSource_<case> against the Coolify emulator. Each case creates what it reads.
//   - _basic: find by uuid and by name; the values equal the resource's.
//   - _notFound: an unknown name, a name of two storages, and a wrong set of lookup attributes.

func TestAccS3StorageDataSource_basic(t *testing.T) {
	tfresource.Test(t, testS3StorageDataSourceBasic(t))
}

func TestAccS3StorageDataSource_notFound(t *testing.T) {
	tfresource.Test(t, testS3StorageDataSourceNotFound(t))
}

func TestS3StorageDataSource_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testS3StorageDataSourceBasic(t))
}

func TestS3StorageDataSource_notFound(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testS3StorageDataSourceNotFound(t))
}

func TestS3StorageDataSource_schema(t *testing.T) {
	// The data source must never give the key or the secret.
	attrs := acctest.DataSourceSchema(t, s3storage.NewS3StorageDataSource()).Attributes
	for _, name := range []string{"key", "secret"} {
		if _, ok := attrs[name]; ok {
			t.Errorf("the coolify_s3_storage data source must not have a %s attribute", name)
		}
	}
}

var s3StorageDataSourceAttrs = []string{"uuid", "name", "type", "description", "endpoint", "bucket", "region",
	"use_path_style_endpoint", "skip_tls_verification", "private_key_uuid", "is_usable"}

func testS3StorageDataSourceBasic(t *testing.T) tfresource.TestCase {
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: testS3StorageConfig(tfacctest.RandomWithPrefix("tfacc"),
			s3Attrs(testS3Endpoint, "tfacc-bucket", "us-east-1", `description = "Found by Terraform tests"`)...) + `
data "coolify_s3_storage" "by_uuid" {
  uuid = coolify_s3_storage.test.uuid
}

data "coolify_s3_storage" "by_name" {
  name = coolify_s3_storage.test.name
}
`,
		ConfigStateChecks: append(
			acctest.SameAs("data.coolify_s3_storage.by_uuid", s3StorageAddr, s3StorageDataSourceAttrs...),
			acctest.SameAs("data.coolify_s3_storage.by_name", s3StorageAddr, s3StorageDataSourceAttrs...)...),
	})
}

func testS3StorageDataSourceNotFound(t *testing.T) tfresource.TestCase {
	name := tfacctest.RandomWithPrefix("tfacc")
	storage := func(label string) string {
		return fmt.Sprintf(`
resource "coolify_s3_storage" %q {
  name     = %q
  endpoint = %q
  bucket   = "tfacc-bucket"
  region   = "us-east-1"
  key      = "tfacc-access-key"
  secret   = "tfacc-secret-key"
}
`, label, name, testS3Endpoint)
	}
	resources := storage("one") + storage("two")
	return acctest.DataSourceCase(t,
		tfresource.TestStep{
			Config:      `data "coolify_s3_storage" "test" {}`,
			ExpectError: acctest.ExactlyOneOf,
		},
		tfresource.TestStep{
			Config:      `data "coolify_s3_storage" "test" { name = "tfacc-no-such-storage" }`,
			ExpectError: acctest.ErrorText(`Coolify has no S3 storage named "tfacc-no-such-storage".`),
		},
		tfresource.TestStep{
			Config: resources + fmt.Sprintf(`
data "coolify_s3_storage" "test" {
  name       = %q
  depends_on = [coolify_s3_storage.one, coolify_s3_storage.two]
}
`, name),
			ExpectError: acctest.ErrorText(fmt.Sprintf(`Coolify has 2 S3 storages named %q`, name)),
		},
		// The destroy at the end runs with the last config: only the resources.
		tfresource.TestStep{Config: resources},
	)
}
