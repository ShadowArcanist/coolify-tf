package s3storage_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// TestS3Storage_olderCoolify: on Coolify v4.6 a type other than s3, skip_tls_verification = true
// and private_key_uuid fail at plan time; an s3 storage is created without the fields that
// Coolify before v4.7 refuses (type and skip_tls_verification).
func TestS3Storage_olderCoolify(t *testing.T) {
	emu := emulator.New(t)
	emu.SetVersion("4.6.0")
	name := tfacctest.RandomWithPrefix("tfacc")
	needs := func(attr string) *regexp.Regexp {
		return acctest.ErrorText("coolify_s3_storage." + attr + " needs Coolify v4.7.0 or newer; the instance runs v4.6.0")
	}
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckS3StorageDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config:      testS3StorageConfig(name, `type = "webdav"`, `endpoint = "https://example.com/dav"`, `key = "k"`, `secret = "s"`),
				ExpectError: needs("type"),
			},
			{
				Config:      testS3StorageConfig(name, s3Attrs(testS3Endpoint, "tfacc-bucket", "us-east-1", `skip_tls_verification = true`)...),
				ExpectError: needs("skip_tls_verification"),
			},
			{
				Config: testS3StorageConfig(name, `type = "sftp"`, `endpoint = "sftp://example.com/backups"`, `key = "k"`,
					`private_key_uuid = "abc"`),
				ExpectError: needs("private_key_uuid"),
			},
			{
				Config: testS3StorageConfig(name, s3Attrs(testS3Endpoint, "tfacc-bucket", "us-east-1", `type = "s3"`, `skip_tls_verification = false`)...),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					expect(s3StorageAddr, "type", knownvalue.StringExact("s3")),
					expect(s3StorageAddr, "skip_tls_verification", knownvalue.Bool(false)),
				},
				Check: func(*terraform.State) error {
					bodies := emu.RequestBodies(http.MethodPost, "/s3-storages")
					if len(bodies) != 1 {
						return fmt.Errorf("%d creates, want 1", len(bodies))
					}
					var sent map[string]any
					if err := json.Unmarshal([]byte(bodies[0]), &sent); err != nil {
						return err
					}
					for _, field := range []string{"type", "skip_tls_verification", "private_key_uuid"} {
						if _, ok := sent[field]; ok {
							return fmt.Errorf("create sent %s, which Coolify before v4.7 refuses: %s", field, bodies[0])
						}
					}
					return nil
				},
			},
		},
	})
}
