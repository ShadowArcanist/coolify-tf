package provider_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestProvider_itemVersions: resources and data sources that a Coolify version after the minimum
// added fail at plan time on an older instance, with the version they need. The uuids do not
// exist: the check comes before any request for the item.
func TestProvider_itemVersions(t *testing.T) {
	for _, c := range []struct {
		item, version, config string
	}{
		{"coolify_application_dns", "4.6.0", `resource "coolify_application_dns" "x" {
  application_uuid = "a"
  hostname         = "app.example.com"
}`},
		{"coolify_service_dns", "4.6.0", `resource "coolify_service_dns" "x" {
  service_uuid = "s"
  hostname     = "app.example.com"
}`},
		{"coolify_integration_token", "4.6.0", `resource "coolify_integration_token" "x" {
  type             = "cloudflare"
  name             = "x"
  token_wo         = "t"
  token_wo_version = 1
}`},
		{"coolify_application_secret_manager", "4.6.0", `resource "coolify_application_secret_manager" "x" {
  application_uuid       = "a"
  integration_token_uuid = "i"
}`},
		{"coolify_dns_zone", "4.6.0", `data "coolify_dns_zone" "x" {
  name = "example.com"
}`},
		{"coolify_application_secret_manager_keys", "4.6.0", `data "coolify_application_secret_manager_keys" "x" {
  application_uuid = "a"
}`},
		{"coolify_gitea_app", "4.7.0", `data "coolify_gitea_app" "x" {
  name = "gitea"
}`},
	} {
		t.Run(c.item, func(t *testing.T) {
			emulator.New(t).SetVersion("4.5.3")
			tfresource.UnitTest(t, tfresource.TestCase{
				ProtoV6ProviderFactories: acctest.ProviderFactories,
				Steps: []tfresource.TestStep{{
					Config:      c.config,
					ExpectError: acctest.ErrorText(c.item + " needs Coolify v" + c.version + " or newer; the instance runs v4.5.3"),
				}},
			})
		})
	}
}
