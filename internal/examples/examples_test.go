package examples_test

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// The examples of the documentation (examples/, which go generate copies into docs/) are what users
// copy. TestAccExamples runs each one against a real Coolify, TestExamples against the Coolify
// emulator:
//
//   - every resource.tf, data-source.tf and action.tf is planned: valid HCL, real attribute names,
//     values that the plan-time validators take, the version checks of the provider, and data
//     sources that find what they look up;
//   - the examples in the table with apply = true are also applied and destroyed;
//   - an example refers to objects that it does not declare (coolify_project.example,
//     coolify_application.web, ...): the test adds them from fixtures, and the variables get the
//     values of variableValues as TF_VAR_ environment variables.
//
// TestExampleImports checks the import examples without a Coolify.

const examplesDir = "../../examples"

// example tells how the test runs one example file (its path below examples/). A file that is not
// in the table is planned.
type example struct {
	// apply applies the example and destroys it; only for cheap objects that change nothing else.
	apply bool
	// before are fixtures that the test applies before the plan: the objects that the example's
	// data sources look up by name, or the cloud token whose catalog they read.
	before []string
	// minimum is the first Coolify version that has what the example uses.
	minimum string
	// skip says why the example does not run against a real Coolify (TestExamples runs it).
	skip string
	// emulator adds what the Coolify API cannot create to the emulator.
	emulator func(*emulator.Emulator)
	// emulatorPlan says why the emulator only plans an example that a real Coolify applies.
	emulatorPlan string
}

var examples = map[string]example{
	// Actions: planned. An action_trigger plans the action; a deploy, start or stop needs the
	// deploy permission and a running object, so none is applied.
	"actions/coolify_import_secret_manager_keys/action.tf": {minimum: "4.6.0"},
	"actions/coolify_sync_dns_zones/action.tf":             {minimum: "4.6.0"},

	// Data sources that read at plan time what a fresh Coolify has, or what the fixtures in before
	// create.
	"data-sources/coolify_application/data-source.tf":                     {before: []string{"coolify_application.web"}},
	"data-sources/coolify_application_secret_manager_keys/data-source.tf": {minimum: "4.6.0"},
	"data-sources/coolify_cloud_init_script/data-source.tf":               {before: []string{"coolify_cloud_init_script.base"}},
	"data-sources/coolify_cloud_token/data-source.tf":                     {before: []string{"coolify_cloud_token.hetzner"}},
	"data-sources/coolify_database/data-source.tf":                        {before: []string{"coolify_postgresql.main"}},
	"data-sources/coolify_database_secret_manager_keys/data-source.tf":    {minimum: "4.6.0"},
	"data-sources/coolify_digitalocean_images/data-source.tf":             {before: []string{"coolify_cloud_token.digitalocean"}},
	"data-sources/coolify_digitalocean_regions/data-source.tf":            {before: []string{"coolify_cloud_token.digitalocean"}},
	"data-sources/coolify_digitalocean_sizes/data-source.tf":              {before: []string{"coolify_cloud_token.digitalocean"}},
	"data-sources/coolify_digitalocean_ssh_keys/data-source.tf":           {before: []string{"coolify_cloud_token.digitalocean"}},
	"data-sources/coolify_dns_zone/data-source.tf":                        {before: []string{"coolify_integration_token.cloudflare"}, minimum: "4.6.0"},
	"data-sources/coolify_gitea_app/data-source.tf": {minimum: "4.7.0",
		skip:     "the Coolify API cannot create a Gitea app",
		emulator: func(emu *emulator.Emulator) { emu.AddGiteaApp("gitea") }},
	"data-sources/coolify_github_app/data-source.tf": {before: []string{"coolify_github_app.company"}},
	"data-sources/coolify_github_app_branches/data-source.tf": {
		skip:     "reads the branches from GitHub with an installed GitHub app",
		emulator: addGithubApp},
	"data-sources/coolify_github_app_repositories/data-source.tf": {
		skip:     "reads the repositories from GitHub with an installed GitHub app",
		emulator: addGithubApp},
	"data-sources/coolify_gitlab_app/data-source.tf":                     {before: []string{"coolify_gitlab_app.company"}},
	"data-sources/coolify_hetzner_firewalls/data-source.tf":              {before: []string{"coolify_cloud_token.hetzner"}},
	"data-sources/coolify_hetzner_images/data-source.tf":                 {before: []string{"coolify_cloud_token.hetzner"}},
	"data-sources/coolify_hetzner_locations/data-source.tf":              {before: []string{"coolify_cloud_token.hetzner"}},
	"data-sources/coolify_hetzner_networks/data-source.tf":               {before: []string{"coolify_cloud_token.hetzner"}},
	"data-sources/coolify_hetzner_server_types/data-source.tf":           {before: []string{"coolify_cloud_token.hetzner"}},
	"data-sources/coolify_hetzner_ssh_keys/data-source.tf":               {before: []string{"coolify_cloud_token.hetzner"}},
	"data-sources/coolify_hostinger_catalog/data-source.tf":              {before: []string{"coolify_cloud_token.hostinger"}},
	"data-sources/coolify_hostinger_data_centers/data-source.tf":         {before: []string{"coolify_cloud_token.hostinger"}},
	"data-sources/coolify_hostinger_post_install_scripts/data-source.tf": {before: []string{"coolify_cloud_token.hostinger"}},
	"data-sources/coolify_hostinger_ssh_keys/data-source.tf":             {before: []string{"coolify_cloud_token.hostinger"}},
	"data-sources/coolify_hostinger_templates/data-source.tf":            {before: []string{"coolify_cloud_token.hostinger"}},
	"data-sources/coolify_private_key/data-source.tf":                    {before: []string{"coolify_private_key.deploy"}},
	"data-sources/coolify_project/data-source.tf":                        {before: []string{"coolify_project.shop"}},
	"data-sources/coolify_project_environment/data-source.tf":            {before: []string{"coolify_project.shop"}},
	"data-sources/coolify_s3_storage/data-source.tf":                     {before: []string{"coolify_s3_storage.backups"}},
	"data-sources/coolify_server_resources/data-source.tf":               {before: []string{"coolify_server.build"}},
	"data-sources/coolify_service/data-source.tf":                        {before: []string{"coolify_service.analytics"}},
	"data-sources/coolify_service_secret_manager_keys/data-source.tf":    {minimum: "4.6.0"},
	"data-sources/coolify_vultr_operating_systems/data-source.tf":        {before: []string{"coolify_cloud_token.vultr"}},
	"data-sources/coolify_vultr_plans/data-source.tf":                    {before: []string{"coolify_cloud_token.vultr"}},
	"data-sources/coolify_vultr_regions/data-source.tf":                  {before: []string{"coolify_cloud_token.vultr"}},
	"data-sources/coolify_vultr_ssh_keys/data-source.tf":                 {before: []string{"coolify_cloud_token.vultr"}},

	// Resources. apply: cheap objects that change nothing outside themselves and need no deploy
	// permission. The cloud servers read the fake clouds' catalogs at plan time.
	"resources/coolify_application/resource.tf":                {before: []string{"coolify_github_app.company_github"}},
	"resources/coolify_application_dns/resource.tf":            {minimum: "4.6.0"},
	"resources/coolify_application_env/resource.tf":            {apply: true},
	"resources/coolify_application_secret_manager/resource.tf": {minimum: "4.6.0"},
	"resources/coolify_clickhouse/resource.tf":                 {apply: true},
	"resources/coolify_cloud_init_script/resource.tf":          {apply: true},
	"resources/coolify_cloud_token/resource.tf":                {apply: true},
	"resources/coolify_database_env/resource.tf":               {apply: true},
	"resources/coolify_database_secret_manager/resource.tf":    {minimum: "4.6.0"},
	"resources/coolify_dragonfly/resource.tf":                  {apply: true},
	"resources/coolify_github_app/resource.tf":                 {apply: true},
	"resources/coolify_hetzner_server/resource.tf":             {before: []string{"coolify_cloud_token.hetzner"}},
	"resources/coolify_hostinger_server/resource.tf":           {before: []string{"coolify_cloud_token.hostinger"}},
	"resources/coolify_integration_token/resource.tf":          {minimum: "4.6.0"},
	"resources/coolify_keydb/resource.tf":                      {apply: true},
	"resources/coolify_mariadb/resource.tf":                    {apply: true},
	"resources/coolify_mongodb/resource.tf":                    {apply: true},
	"resources/coolify_mysql/resource.tf":                      {apply: true},
	"resources/coolify_postgresql/resource.tf":                 {apply: true},
	"resources/coolify_private_key/resource.tf":                {apply: true},
	"resources/coolify_project/resource.tf":                    {apply: true},
	"resources/coolify_project_env/resource.tf":                {apply: true},
	"resources/coolify_project_environment/resource.tf":        {apply: true},
	"resources/coolify_project_environment_env/resource.tf":    {apply: true},
	"resources/coolify_redis/resource.tf":                      {apply: true},
	"resources/coolify_s3_storage/resource.tf":                 {apply: true, minimum: "4.7.0"},
	"resources/coolify_server_docker_cleanup/resource.tf":      {apply: true},
	"resources/coolify_server_env/resource.tf":                 {apply: true},
	"resources/coolify_server_image_scanning/resource.tf":      {minimum: "4.7.3"},
	"resources/coolify_service_dns/resource.tf":                {minimum: "4.6.0"},
	"resources/coolify_service_secret_manager/resource.tf":     {minimum: "4.6.0"},
	"resources/coolify_service/resource.tf":                    {apply: true, emulatorPlan: "the emulator knows only the template it-tools"},
	"resources/coolify_setting_email/resource.tf":              {minimum: "4.7.0"},
	"resources/coolify_sqlite/resource.tf":                     {apply: true},
	"resources/coolify_tag/resource.tf":                        {apply: true},
	"resources/coolify_team/resource.tf":                       {minimum: "4.7.0"},
	"resources/coolify_team_env/resource.tf":                   {apply: true},
	"resources/coolify_vultr_server/resource.tf":               {before: []string{"coolify_cloud_token.vultr"}},
}

// addGithubApp gives the emulator the GitHub app of the fixture data.coolify_github_app.company,
// with the repository of the examples.
func addGithubApp(emu *emulator.Emulator) {
	emu.AddGithubApp("my-coolify-app", map[string][]string{"my-org/website": {"main", "develop"}})
}

// fixtures are the objects that examples refer to without declaring them, by address. A fixture can
// refer to other fixtures and to variables. Names that an example looks up are the example's
// ("web", "main-db", ...); the others start with tfacc-.
var fixtures = map[string]string{
	"coolify_project.example": `
resource "coolify_project" "example" {
  name = "tfacc-examples"
}`,
	"coolify_project.shop": `
resource "coolify_project" "shop" {
  name = "shop"
}`,
	"data.coolify_project.shop": `
data "coolify_project" "shop" {
  name = "shop"
}`,
	"data.coolify_project_environment.production": `
data "coolify_project_environment" "production" {
  project_uuid = coolify_project.example.uuid
  name         = "production"
}`,
	"coolify_project_environment.staging": `
resource "coolify_project_environment" "staging" {
  project_uuid = coolify_project.example.uuid
  name         = "staging"
}`,
	"data.coolify_server.localhost": acctest.TestServerData(),
	"coolify_private_key.tfacc": `
resource "coolify_private_key" "tfacc" {
  name        = "tfacc-examples"
  private_key = var.tfacc_private_key
}`,
	"coolify_private_key.deploy": `
resource "coolify_private_key" "deploy" {
  name        = "deploy-key"
  private_key = var.tfacc_deploy_key
}`,
	"coolify_private_key.example": `
resource "coolify_private_key" "example" {
  name        = "tfacc-examples-example"
  private_key = var.tfacc_example_key
}`,
	"coolify_private_key.worker": `
resource "coolify_private_key" "worker" {
  name        = "tfacc-examples-worker"
  private_key = var.tfacc_worker_key
}`,
	"coolify_server.build":   server("build", "192.0.2.11"),
	"coolify_server.eu":      server("eu", "192.0.2.12"),
	"coolify_server.example": server("example", "192.0.2.13"),
	"coolify_server.web":     server("web", "192.0.2.14"),
	"coolify_server.worker":  server("worker", "192.0.2.15"),
	"coolify_application.web": `
resource "coolify_application" "web" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  name             = "web"

  docker_image = {
    image = "nginx"
    tag   = "1.27-alpine"
  }
}`,
	"coolify_application_scheduled_task.clear_cache": `
resource "coolify_application_scheduled_task" "clear_cache" {
  application_uuid = coolify_application.web.uuid
  name             = "Clear cache"
  command          = "php artisan cache:clear"
  frequency        = "0 3 * * *"
}`,
	"coolify_application_storage.uploads": `
resource "coolify_application_storage" "uploads" {
  application_uuid = coolify_application.web.uuid
  type             = "persistent"
  name             = "uploads"
  mount_path       = "/app/uploads"
}`,
	"coolify_application_secret_manager.web": `
resource "coolify_application_secret_manager" "web" {
  application_uuid       = coolify_application.web.uuid
  integration_token_uuid = coolify_integration_token.vault.uuid
  vault = {
    mount = "secret"
    path  = "apps/web"
  }
}`,
	"coolify_postgresql.app":     postgresql("app", "tfacc-examples-app"),
	"coolify_postgresql.billing": postgresql("billing", "tfacc-examples-billing"),
	"coolify_postgresql.db":      postgresql("db", "tfacc-examples-db"),
	"coolify_postgresql.main":    postgresql("main", "main-db"),
	"coolify_redis.cache": `
resource "coolify_redis" "cache" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  name             = "tfacc-examples-cache"
}`,
	"coolify_database_backup.nightly": `
resource "coolify_database_backup" "nightly" {
  database_uuid = coolify_postgresql.app.uuid
  frequency     = "0 3 * * *"
}`,
	"coolify_database_storage.archive": `
resource "coolify_database_storage" "archive" {
  database_uuid = coolify_postgresql.main.uuid
  type          = "persistent"
  name          = "archive"
  mount_path    = "/var/lib/postgresql/archive"
}`,
	"coolify_database_secret_manager.billing": `
resource "coolify_database_secret_manager" "billing" {
  database_uuid          = coolify_postgresql.billing.uuid
  integration_token_uuid = coolify_integration_token.doppler.uuid
  doppler = {
    project = "billing"
    config  = "prd"
  }
}`,
	"coolify_service.analytics": `
resource "coolify_service" "analytics" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  name             = "umami"
  docker_compose   = <<-EOT
    services:
      umami:
        image: 'ghcr.io/umami-software/umami:3.5.0'
      postgresql:
        image: 'postgres:16-alpine'
  EOT
  urls = {
    umami = "https://analytics.example.com"
  }
}`,
	"coolify_service.app": `
resource "coolify_service" "app" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  name             = "tfacc-examples-app"
  docker_compose   = <<-EOT
    services:
      web:
        image: 'nginx:1.27-alpine'
      db:
        image: 'postgres:17-alpine'
  EOT
  urls = {
    web = "https://tfacc-examples-app.example.com"
  }
}`,
	"coolify_service.tools": `
resource "coolify_service" "tools" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  type             = "it-tools"
  urls = {
    it-tools = "https://tools.example.com"
  }
}`,
	"coolify_service.wordpress": `
resource "coolify_service" "wordpress" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  name             = "tfacc-examples-wordpress"
  docker_compose   = <<-EOT
    services:
      wordpress:
        image: 'wordpress:6'
      mariadb:
        image: 'mariadb:11'
  EOT
}`,
	"coolify_service_application.wordpress": `
resource "coolify_service_application" "wordpress" {
  service_uuid = coolify_service.wordpress.uuid
  name         = "wordpress"
}`,
	"coolify_service_database.mariadb": `
resource "coolify_service_database" "mariadb" {
  service_uuid = coolify_service.wordpress.uuid
  name         = "mariadb"
}`,
	"coolify_service_storage.data": `
resource "coolify_service_storage" "data" {
  service_uuid  = coolify_service.analytics.uuid
  resource_uuid = coolify_service.analytics.applications[0].uuid
  type          = "file"
  is_directory  = true
  fs_path       = "data"
  mount_path    = "/data"
}`,
	"coolify_service_secret_manager.tools": `
resource "coolify_service_secret_manager" "tools" {
  service_uuid           = coolify_service.tools.uuid
  integration_token_uuid = coolify_integration_token.infisical.uuid
  infisical = {
    project_id  = "6f0c2a1e-1b2c-4d5e-8f90-123456789abc"
    environment = "prod"
    secret_path = "/tools"
  }
}`,
	"coolify_integration_token.cloudflare": `
resource "coolify_integration_token" "cloudflare" {
  type             = "cloudflare"
  name             = "tfacc-examples-cloudflare"
  token_wo         = var.cloudflare_api_token
  token_wo_version = 1
}`,
	"coolify_integration_token.vault": `
resource "coolify_integration_token" "vault" {
  type             = "vault"
  name             = "tfacc-examples-vault"
  base_url         = "https://vault.example.com"
  token_wo         = var.vault_token
  token_wo_version = 1
}`,
	"coolify_integration_token.doppler": `
resource "coolify_integration_token" "doppler" {
  type             = "doppler"
  name             = "tfacc-examples-doppler"
  token_wo         = var.doppler_token
  token_wo_version = 1
}`,
	"coolify_integration_token.doppler_cache": `
resource "coolify_integration_token" "doppler_cache" {
  type             = "doppler"
  name             = "tfacc-examples-doppler-cache"
  token_wo         = var.doppler_token
  token_wo_version = 1
}`,
	"coolify_integration_token.infisical": `
resource "coolify_integration_token" "infisical" {
  type             = "infisical"
  name             = "tfacc-examples-infisical"
  base_url         = "https://app.infisical.com"
  client_id        = "tfacc-client"
  token_wo         = var.infisical_client_secret
  token_wo_version = 1
}`,
	"coolify_cloud_token.digitalocean": cloudToken("digitalocean", "tfacc-examples-digitalocean"),
	"coolify_cloud_token.hetzner":      cloudToken("hetzner", "Hetzner production"),
	"coolify_cloud_token.hostinger":    cloudToken("hostinger", "tfacc-examples-hostinger"),
	"coolify_cloud_token.vultr":        cloudToken("vultr", "tfacc-examples-vultr"),
	"coolify_cloud_init_script.base": `
resource "coolify_cloud_init_script" "base" {
  name   = "base packages"
  script = "#cloud-config\npackage_update: true\n"
}`,
	"coolify_s3_storage.backups": s3Storage("backups", "backups"),
	"coolify_s3_storage.offsite": s3Storage("offsite", "tfacc-examples-offsite"),
	"coolify_github_app.company": githubApp("company", "my-coolify-app"),
	// The GitHub app that the coolify_application example looks up.
	"coolify_github_app.company_github": githubApp("company_github", "company-github"),
	"data.coolify_github_app.company": `
data "coolify_github_app" "company" {
  name = "my-coolify-app"
}`,
	"coolify_gitlab_app.company": `
resource "coolify_gitlab_app" "company" {
  name     = "gitlab"
  html_url = "https://gitlab.com"
}`,
}

func server(name, ip string) string {
	return fmt.Sprintf(`
resource "coolify_server" %q {
  name             = "tfacc-examples-%s"
  ip               = %q
  private_key_uuid = coolify_private_key.tfacc.uuid
}`, name, name, ip)
}

func postgresql(name, dbName string) string {
	return fmt.Sprintf(`
resource "coolify_postgresql" %q {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  name             = %q
}`, name, dbName)
}

func cloudToken(cloud, name string) string {
	return fmt.Sprintf(`
resource "coolify_cloud_token" %q {
  name             = %q
  cloud_provider   = %q
  token_wo         = var.tfacc_cloud_token
  token_wo_version = 1
}`, cloud, name, cloud)
}

func s3Storage(name, storageName string) string {
	return fmt.Sprintf(`
resource "coolify_s3_storage" %q {
  name     = %q
  endpoint = "https://s3.eu-central-1.amazonaws.com"
  bucket   = "tfacc-examples"
  region   = "eu-central-1"
  key      = "tfacc-key"
  secret   = var.s3_secret_key
}`, name, storageName)
}

func githubApp(name, appName string) string {
	return fmt.Sprintf(`
resource "coolify_github_app" %q {
  name            = %q
  html_url        = "https://github.com"
  app_id          = 123456
  installation_id = 7891011
  client_id       = "Iv1.0123456789abcdef"
  client_secret   = var.github_app_client_secret
  webhook_secret  = var.github_app_webhook_secret
  private_key_uuid = coolify_private_key.tfacc.uuid
}`, name, appName)
}

// variableValues are the values of the variables of the examples and fixtures, by name. A
// variable that is not here fails the test.
func variableValues(t *testing.T) map[string]string {
	// Coolify refuses a private key that it has already: every key variable gets its own.
	key := func() string { return acctest.NewTestKey(t).Private }
	return map[string]string{
		"axiom_api_key": "xaat-tfacc-examples",
		// A plan only needs a token that is not empty; an apply skips without the real one.
		"cloudflare_api_token":      cmp.Or(os.Getenv(acctest.EnvTestCloudflareToken), "tfacc-cloudflare-token"),
		"database_url":              "postgres://app:tfacc-password@db:5432/app",
		"db_password":               "tfacc-password-1",
		"deploy_key":                key(),
		"discord_webhook_url":       "https://discord.com/api/webhooks/123/tfacc",
		"docs_password":             "tfacc-password-1",
		"doppler_token":             "dp.st.tfacc",
		"ghcr_token":                "ghp_tfacc",
		"github_app_client_secret":  "tfacc-client-secret",
		"github_app_private_key":    key(),
		"github_app_webhook_secret": "tfacc-webhook-secret",
		"gitlab_client_secret":      "tfacc-client-secret",
		"hetzner_token":             os.Getenv(acctest.EnvTestCloudToken),
		"infisical_client_secret":   "tfacc-infisical-secret",
		"pushover_api_token":        "tfacc-pushover-token",
		"resend_api_key":            "re_tfacc",
		"root_password":             "tfacc-password-1",
		"s3_access_key_id":          "tfacc-key",
		"s3_secret_key":             "tfacc-secret",
		"server_ssh_key":            key(),
		"slack_webhook_url":         "https://hooks.slack.com/services/T000/B000/tfacc",
		"smtp_password":             "tfacc-password-1",
		"storage_box_ssh_key":       key(),
		"telegram_bot_token":        "123456:tfacc",
		"tfacc_cloud_token":         os.Getenv(acctest.EnvTestCloudToken),
		"tfacc_private_key":         key(),
		"tfacc_deploy_key":          key(),
		"tfacc_example_key":         key(),
		"tfacc_worker_key":          key(),
		"vault_token":               orDefault(os.Getenv("COOLIFY_TEST_SECRET_MANAGER_TOKEN"), "tfacc-vault-token"),
	}
}

func orDefault(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func TestAccExamples(t *testing.T) {
	for _, file := range exampleFiles(t) {
		t.Run(file, func(t *testing.T) {
			e := examples[file]
			if e.skip != "" {
				t.Skip(e.skip)
			}
			if e.minimum != "" {
				acctest.SkipBelow(t, e.minimum)
			}
			tfresource.Test(t, exampleCase(t, file, e))
		})
	}
}

func TestExamples(t *testing.T) {
	for _, file := range exampleFiles(t) {
		t.Run(file, func(t *testing.T) {
			e := examples[file]
			if e.emulatorPlan != "" {
				e.apply = false
			}
			emu := acctest.NewCloudflareTestEmulator(t)
			t.Setenv(acctest.EnvTestCloudProvider, "hetzner")
			t.Setenv(acctest.EnvTestCloudToken, "emulator-cloud-token")
			t.Setenv(acctest.EnvTestFakeClouds, "1") // the emulator has every cloud
			emu.AcceptIntegrationToken("tfacc-vault-token")
			if e.emulator != nil {
				e.emulator(emu)
			}
			tfresource.UnitTest(t, exampleCase(t, file, e))
		})
	}
}

// exampleFiles returns the examples below examplesDir: resource.tf, data-source.tf and action.tf.
// provider/provider.tf is not run: it points the provider at coolify.example.com.
func exampleFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, pattern := range []string{"resources/*/resource.tf", "data-sources/*/data-source.tf", "actions/*/action.tf"} {
		matches, err := filepath.Glob(filepath.Join(examplesDir, pattern))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range matches {
			files = append(files, filepath.ToSlash(strings.TrimPrefix(m, examplesDir+string(filepath.Separator))))
		}
	}
	if len(files) == 0 {
		t.Fatalf("no examples in %s", examplesDir)
	}
	for file := range examples {
		if !slices.Contains(files, file) {
			t.Errorf("examples has %s, but there is no such file", file)
		}
	}
	return files
}

// exampleCase plans (or applies) the example with the fixtures it refers to; the fixtures in
// e.before are applied first.
func exampleCase(t *testing.T, file string, e example) tfresource.TestCase {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(examplesDir, file))
	if err != nil {
		t.Fatal(err)
	}
	// The examples name the server that Coolify runs on; the tests use COOLIFY_TEST_SERVER.
	example := strings.ReplaceAll(string(text), `name = "localhost"`, fmt.Sprintf("name = %q", acctest.TestServer()))
	values := variableValues(t)

	var steps []tfresource.TestStep
	var applied string // what Coolify creates
	if len(e.before) > 0 {
		applied = strings.Join(fixtureClosure(t, "", e.before), "\n")
		setVariables(t, applied, values)
		steps = append(steps, tfresource.TestStep{Config: applied})
	}
	config := example + "\n" + strings.Join(fixtureClosure(t, example, append(references(example), e.before...)), "\n")
	setVariables(t, config, values)
	if e.apply {
		applied = config
	}
	skipWithoutAccounts(t, applied)
	if e.apply {
		steps = append(steps, tfresource.TestStep{Config: config})
	} else {
		// The marker makes every plan non-empty, also of an example with only data sources.
		steps = append(steps, tfresource.TestStep{
			Config:             config + "\nresource \"terraform_data\" \"tfacc_plan\" {}\n",
			PlanOnly:           true,
			ExpectNonEmptyPlan: true,
		})
	}
	c := tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps:                    steps,
	}
	if actionBlock.MatchString(example) {
		// Actions came with Terraform 1.14; OpenTofu (1.13 in CI) has none.
		c.TerraformVersionChecks = []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)}
	}
	return c
}

// skipWithoutAccounts skips the test when the configuration creates a cloud or Cloudflare token
// and the test has none (CI has them for the fake clouds and the fake Cloudflare).
func skipWithoutAccounts(t *testing.T, config string) {
	t.Helper()
	for _, m := range cloudProvider.FindAllStringSubmatch(config, -1) {
		acctest.CloudTarget(t, m[1])
	}
	if strings.Contains(config, `"cloudflare"`) {
		acctest.CloudflareTarget(t)
	}
}

var (
	cloudProvider = regexp.MustCompile(`cloud_provider\s*=\s*"(\w+)"`)
	actionBlock   = regexp.MustCompile(`(?m)^action\s+"`)
	// A block that declares an address: resource, data source, action or variable.
	declaration = regexp.MustCompile(`(?m)^(resource|data|action)\s+"([\w-]+)"\s+"([\w-]+)"|^variable\s+"([\w-]+)"`)
	// A reference to a resource, data source or variable (not the action.x.y of an action).
	reference = regexp.MustCompile(`(?:^|[^\w.])((?:data\.)?coolify_\w+\.\w+|var\.\w+)`)
	comment   = regexp.MustCompile(`(?m)#.*$`)
)

// declared returns the addresses that the configuration declares.
func declared(config string) map[string]bool {
	out := map[string]bool{}
	for _, m := range declaration.FindAllStringSubmatch(config, -1) {
		switch m[1] {
		case "resource":
			out[m[2]+"."+m[3]] = true
		case "":
			out["var."+m[4]] = true
		default:
			out[m[1]+"."+m[2]+"."+m[3]] = true
		}
	}
	return out
}

// references returns the addresses that the configuration refers to, without its comments.
func references(config string) []string {
	var out []string
	for _, m := range reference.FindAllStringSubmatch(comment.ReplaceAllString(config, ""), -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// fixtureClosure returns the fixtures of the addresses that config does not declare, and of the
// addresses that they refer to, sorted by address. A variable without a fixture is a string.
func fixtureClosure(t *testing.T, config string, addrs []string) []string {
	t.Helper()
	have := declared(config)
	add := map[string]string{}
	queue := slices.Clone(addrs)
	for len(queue) > 0 {
		addr := queue[0]
		queue = queue[1:]
		if have[addr] || add[addr] != "" {
			continue
		}
		fixture, ok := fixtures[addr]
		switch {
		case ok:
		case strings.HasPrefix(addr, "var."):
			fixture = fmt.Sprintf("\nvariable %q {\n  type      = string\n  sensitive = true\n}", strings.TrimPrefix(addr, "var."))
		default:
			t.Fatalf("no fixture for %s: add one to fixtures", addr)
		}
		add[addr] = fixture
		queue = append(queue, references(fixture)...)
	}
	out := make([]string, 0, len(add))
	for _, addr := range slices.Sorted(maps.Keys(add)) {
		out = append(out, add[addr])
	}
	return out
}

// setVariables sets TF_VAR_<name> for every variable that config declares.
func setVariables(t *testing.T, config string, values map[string]string) {
	t.Helper()
	for addr := range declared(config) {
		name, ok := strings.CutPrefix(addr, "var.")
		if !ok {
			continue
		}
		value, ok := values[name]
		if !ok {
			t.Fatalf("no value for variable %s: add one to variableValues", name)
		}
		t.Setenv("TF_VAR_"+name, value)
	}
}

// TestExampleImports checks each import example (import-by-string-id.tf) against the import.sh of
// the same resource: the same address and import ID, and the address is of that resource. An import
// block is not valid without the resource's configuration, so the import is not run.
func TestExampleImports(t *testing.T) {
	importBlock := regexp.MustCompile(`(?s)import\s*\{\s*to\s*=\s*([\w.]+)\s*id\s*=\s*"([^"]+)"\s*\}`)
	importCommand := regexp.MustCompile(`(?m)^terraform import (\S+) (\S+)$`)
	files, err := filepath.Glob(filepath.Join(examplesDir, "resources", "*", "import-by-string-id.tf"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no import examples: %v", err)
	}
	for _, file := range files {
		dir := filepath.Dir(file)
		block, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		command, err := os.ReadFile(filepath.Join(dir, "import.sh"))
		if err != nil {
			t.Errorf("%s: %v", dir, err)
			continue
		}
		b := importBlock.FindStringSubmatch(string(block))
		c := importCommand.FindStringSubmatch(string(command))
		if b == nil || c == nil {
			t.Errorf("%s: no import block (%v) or terraform import command (%v)", dir, b != nil, c != nil)
			continue
		}
		if b[1] != c[1] || b[2] != c[2] {
			t.Errorf("%s: import block %s %q, import.sh %s %q", dir, b[1], b[2], c[1], c[2])
		}
		if typ, _, _ := strings.Cut(b[1], "."); typ != filepath.Base(dir) {
			t.Errorf("%s: imports to %s", dir, b[1])
		}
	}
}
