package serversetting_test

import (
	"fmt"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/coollabsio/coolify-terraform/internal/serversetting"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The server setting tests run the same cases for every setting: TestAcc<Setting>_<case> against a
// real Coolify, Test<Setting>_<case> against the Coolify emulator. Each config creates a private key
// and a server at the test host (COOLIFY_TEST_SSH_HOST) that is never validated, so Coolify starts
// nothing on it (no log drain, scanner or proxy), and deletes both at the end. The Sentinel tests
// use a server that Coolify never reaches (serverConfig).
//
// log-drains and sentinel need a token with the deploy permission, which the CI token lacks: their
// acceptance tests run only with COOLIFY_TEST_DEPLOY=1, except _noDeploy, which proves the refusal.

// settingType describes one setting resource for the shared cases.
type settingType struct {
	name        string // "docker_cleanup": resource coolify_server_docker_cleanup
	path        string // "docker-cleanup": key of client.ServerSettingFields
	newResource func() resource.Resource
	deploy      bool // every change needs the deploy permission
	// minimum is the first Coolify version that has everything the acceptance tests use ("" for
	// client.MinimumVersion).
	minimum string

	// first is the body of the create, second of the update; base is what stays when the optional
	// attributes leave the config (the required ones). imported is the body of the import case
	// (second when empty): values that GET returns as configured.
	first, second, base, imported string
	firstChecks, secondChecks     map[string]knownvalue.Check

	secret   string            // a secret for _writeOnly ("" for none)
	invalid  map[string]string // config body: error that plan-time validation shows
	noDeploy string            // body that Coolify refuses without the deploy permission ("" for none)
	// refusal is a config (with its own server) that Coolify refuses with the error (nil for none).
	refusal func(t *testing.T, s settingType) (config, err string)
}

var (
	dockerCleanupType = settingType{
		name: "docker_cleanup", path: "docker-cleanup", newResource: serversetting.NewDockerCleanupResource,
		first: "  docker_cleanup_frequency = \"daily\"\n  docker_cleanup_threshold = 70\n  delete_unused_networks   = true\n",
		firstChecks: map[string]knownvalue.Check{
			"docker_cleanup_frequency": knownvalue.StringExact("daily"), "docker_cleanup_threshold": knownvalue.Int64Exact(70),
			"delete_unused_networks": knownvalue.Bool(true), "force_docker_cleanup": knownvalue.NotNull(),
			"delete_unused_volumes": knownvalue.NotNull(), "disable_application_image_retention": knownvalue.NotNull(),
		},
		second: "  docker_cleanup_frequency = \"0 3 * * *\"\n  docker_cleanup_threshold = 90\n  delete_unused_networks   = false\n" +
			"  force_docker_cleanup     = false\n  disable_application_image_retention = true\n",
		secondChecks: map[string]knownvalue.Check{
			"docker_cleanup_frequency": knownvalue.StringExact("0 3 * * *"), "docker_cleanup_threshold": knownvalue.Int64Exact(90),
			"delete_unused_networks": knownvalue.Bool(false), "force_docker_cleanup": knownvalue.Bool(false),
			"disable_application_image_retention": knownvalue.Bool(true),
		},
		invalid: map[string]string{
			"  docker_cleanup_frequency = \"sometimes\"\n": `Invalid frequency`,
			"  docker_cleanup_threshold = 100\n":           `value must be between 1 and 99`,
		},
		noDeploy: "  delete_unused_volumes = true\n",
	}
	// covers: coolify_server_log_drain.logdrain_axiom_api_key, coolify_server_log_drain.logdrain_axiom_api_key_wo, coolify_server_log_drain.logdrain_axiom_api_key_wo_version;
	// The write-only case sets the secret.
	logDrainType = settingType{
		name: "log_drain", path: "log-drains", newResource: serversetting.NewLogDrainResource, deploy: true,
		first: "  is_logdrain_axiom_enabled   = false\n  logdrain_axiom_dataset_name = \"tfacc-logs\"\n" +
			"  logdrain_axiom_domain       = \"eu-central-1.aws.edge.axiom.co\"\n  logdrain_cloudwatch_region  = \"eu-central-1\"\n" +
			"  logdrain_cloudwatch_group   = \"/tfacc/logs\"\n",
		firstChecks: map[string]knownvalue.Check{
			"is_logdrain_axiom_enabled": knownvalue.Bool(false), "logdrain_axiom_dataset_name": knownvalue.StringExact("tfacc-logs"),
			"logdrain_axiom_domain": knownvalue.StringExact("eu-central-1.aws.edge.axiom.co"), "logdrain_cloudwatch_region": knownvalue.StringExact("eu-central-1"),
			"logdrain_cloudwatch_group": knownvalue.StringExact("/tfacc/logs"), "is_logdrain_newrelic_enabled": knownvalue.Bool(false),
			"logdrain_axiom_api_key": knownvalue.Null(), "logdrain_custom_config_parser": knownvalue.Null(),
		},
		second: "  logdrain_axiom_dataset_name       = \"tfacc-logs-2\"\n  logdrain_newrelic_base_uri        = \"https://log-api.eu.newrelic.com/log/v1\"\n" +
			"  logdrain_cloudwatch_stream_prefix = \"tfacc\"\n",
		secondChecks: map[string]knownvalue.Check{
			"logdrain_axiom_dataset_name": knownvalue.StringExact("tfacc-logs-2"), "logdrain_cloudwatch_stream_prefix": knownvalue.StringExact("tfacc"),
			"logdrain_newrelic_base_uri": knownvalue.StringExact("https://log-api.eu.newrelic.com/log/v1"),
		},
		secret: "logdrain_axiom_api_key",
		invalid: map[string]string{
			"  is_logdrain_cloudwatch_enabled = true\n  is_logdrain_axiom_enabled = true\n": `Amazon CloudWatch Logs cannot be enabled together with another log drain`,
			"  logdrain_cloudwatch_region = \"Europe\"\n":                                   `must be an AWS region`,
			"  logdrain_axiom_api_key = \"key with spaces\"\n":                              `may only contain letters, numbers`,
		},
		noDeploy: "  logdrain_axiom_dataset_name = \"tfacc-logs\"\n",
		refusal: func(t *testing.T, s settingType) (string, string) {
			return settingConfig(t, s, "  is_logdrain_newrelic_enabled = true\n"),
				"The New Relic license key is required when New Relic log drain is enabled."
		},
	}
	// covers: coolify_server_sentinel.geoip_maxmind_license_key, coolify_server_sentinel.geoip_maxmind_license_key_wo, coolify_server_sentinel.geoip_maxmind_license_key_wo_version;
	// The write-only case sets the secret.
	sentinelType = settingType{
		name: "sentinel", path: "sentinel", newResource: serversetting.NewSentinelResource, deploy: true,
		first: "  is_metrics_enabled            = false\n  sentinel_metrics_history_days = 3\n  traffic_ip_mode               = \"anonymized\"\n" +
			"  traffic_topn                  = 50\n",
		firstChecks: map[string]knownvalue.Check{
			"is_metrics_enabled": knownvalue.Bool(false), "sentinel_metrics_history_days": knownvalue.Int64Exact(3),
			"traffic_ip_mode": knownvalue.StringExact("anonymized"), "traffic_topn": knownvalue.Int64Exact(50),
			"sentinel_push_interval_seconds": knownvalue.NotNull(), "sentinel_token": knownvalue.Null(), "sentinel_custom_url": knownvalue.Null(),
		},
		second: "  sentinel_metrics_history_days  = 14\n  sentinel_push_interval_seconds = 30\n  traffic_ip_mode                = \"off\"\n" +
			"  is_geoip_enabled               = false\n  traffic_retention_1d_days      = 30\n",
		secondChecks: map[string]knownvalue.Check{
			"sentinel_metrics_history_days": knownvalue.Int64Exact(14), "sentinel_push_interval_seconds": knownvalue.Int64Exact(30),
			"traffic_ip_mode": knownvalue.StringExact("off"), "is_geoip_enabled": knownvalue.Bool(false),
			"traffic_retention_1d_days": knownvalue.Int64Exact(30), "traffic_topn": knownvalue.Int64Exact(50),
		},
		secret: "geoip_maxmind_license_key",
		invalid: map[string]string{
			"  sentinel_push_interval_seconds = 5\n": `value must be at least 10`,
			"  traffic_ip_mode = \"partial\"\n":      `value must be one of`,
			"  sentinel_token = \"a token\"\n":       `may only contain letters, numbers`,
		},
		noDeploy: "  traffic_topn = 37\n",
	}
	imageScanningType = settingType{
		name: "image_scanning", path: "image-scanning", newResource: serversetting.NewImageScanningResource, minimum: "4.7.3",
		// is_image_scan_enabled stays false: turning it on pulls the scanner on the test host.
		first: "  image_scan_syft_timeout = 1200\n  image_scan_cpus         = 0.5\n",
		firstChecks: map[string]knownvalue.Check{
			"image_scan_syft_timeout": knownvalue.Int64Exact(1200), "image_scan_cpus": knownvalue.Float64Exact(0.5),
			"is_image_scan_enabled": knownvalue.Bool(false), "image_scan_memory_mb": knownvalue.NotNull(), "image_scan_grype_timeout": knownvalue.NotNull(),
		},
		second: "  image_scan_syft_timeout  = 300\n  image_scan_grype_timeout = 1800\n  image_scan_memory_mb     = 2048\n" +
			"  image_scan_cpus          = 1\n  is_image_scan_enabled    = false\n",
		secondChecks: map[string]knownvalue.Check{
			"image_scan_syft_timeout": knownvalue.Int64Exact(300), "image_scan_grype_timeout": knownvalue.Int64Exact(1800),
			"image_scan_memory_mb": knownvalue.Int64Exact(2048), "image_scan_cpus": knownvalue.Float64Exact(1),
		},
		invalid: map[string]string{
			"  image_scan_memory_mb = 1000\n": `value must be one of`,
			"  image_scan_cpus = 3\n":         `value must be one of`,
		},
	}
	cloudflareTunnelType = settingType{
		name: "cloudflare_tunnel", path: "cloudflare-tunnel", newResource: serversetting.NewCloudflareTunnelResource,
		first:        "  is_cloudflare_tunnel = true\n",
		firstChecks:  map[string]knownvalue.Check{"is_cloudflare_tunnel": knownvalue.Bool(true)},
		second:       "  is_cloudflare_tunnel = false\n",
		secondChecks: map[string]knownvalue.Check{"is_cloudflare_tunnel": knownvalue.Bool(false)},
		base:         "  is_cloudflare_tunnel = false\n",
		imported:     "  is_cloudflare_tunnel = true\n",
		invalid:      map[string]string{"": `The argument "is_cloudflare_tunnel" is required`},
		refusal: func(t *testing.T, s settingType) (string, string) {
			return acctest.ServerConfig(t, "tfacc-key-"+s.name, "tfacc-server-"+s.name, "") + `
data "coolify_server" "localhost" {
  name = "localhost"
}

resource "coolify_server_cloudflare_tunnel" "test" {
  server_uuid          = data.coolify_server.localhost.uuid
  is_cloudflare_tunnel = true
}
`, "Cloudflare Tunnel cannot be configured on the localhost server."
		},
	}
	proxyType = settingType{
		name: "proxy", path: "proxy", newResource: serversetting.NewProxyResource,
		// redirect_url goes through Coolify's DNS check: a public name that resolves.
		first: "  redirect_enabled             = false\n  redirect_url                 = \"https://example.com\"\n" +
			"  traefik_certificate_resolver = \"none\"\n  generate_exact_labels        = true\n",
		firstChecks: map[string]knownvalue.Check{
			"redirect_enabled": knownvalue.Bool(false), "redirect_url": knownvalue.StringExact("https://example.com"),
			"traefik_certificate_resolver": knownvalue.StringExact("none"), "generate_exact_labels": knownvalue.Bool(true),
			"proxy_error_page": knownvalue.Null(),
		},
		second: "  redirect_enabled             = true\n  redirect_url                 = \"\"\n  proxy_error_page             = \"<h1>tfacc</h1>\"\n" +
			"  traefik_certificate_resolver = \"letsencrypt\"\n  generate_exact_labels        = false\n",
		secondChecks: map[string]knownvalue.Check{
			"redirect_enabled": knownvalue.Bool(true), "redirect_url": knownvalue.StringExact(""),
			"proxy_error_page": knownvalue.StringExact("<h1>tfacc</h1>"), "traefik_certificate_resolver": knownvalue.StringExact("letsencrypt"),
		},
		imported: "  redirect_url                 = \"https://example.com\"\n  proxy_error_page             = \"<h1>tfacc</h1>\"\n" +
			"  traefik_certificate_resolver = \"letsencrypt\"\n",
		invalid: map[string]string{
			"  traefik_certificate_resolver = \"lets encrypt\"\n": `may only contain letters, numbers, _ and -`,
			"  redirect_url = \" https://example.com\"\n":         `must not start or end with whitespace`,
			"  configuration = \" \\n\"\n":                        `must contain more than white space`,
		},
		// Coolify checks the deploy permission before the server.
		noDeploy: "  configuration = \"services: {}\\n\"\n",
	}
	allSettingTypes = []settingType{dockerCleanupType, logDrainType, sentinelType, imageScanningType, cloudflareTunnelType, proxyType}
)

func (s settingType) addr() string { return "coolify_server_" + s.name + ".test" }

// setting is the setting resource "test" of the server.
func (s settingType) setting(server, body string) string {
	return fmt.Sprintf("\nresource \"coolify_server_%s\" \"test\" {\n  server_uuid = %s\n%s}\n", s.name, server, body)
}

// settingConfig is a new server with the setting resource.
func settingConfig(t *testing.T, s settingType, body string) string {
	return serverConfig(t, s) + s.setting("coolify_server.test.uuid", body)
}

// serverConfig is the private key "test" and the server "test" of the setting's tests: at the
// SSH test host, or for Sentinel at a documentation address that Coolify never reaches. A change
// of the Sentinel settings restarts Sentinel on any server, also one that was never validated
// (ServerSetting's updated hook, StartSentinel has no isFunctional check): at the test host (the CI
// runner) it would replace the localhost server's Sentinel container.
func serverConfig(t *testing.T, s settingType) string {
	config := acctest.ServerConfig(t, "tfacc-key-"+s.name, "tfacc-server-"+s.name, "")
	if s.path != "sentinel" {
		return config
	}
	host, _ := acctest.ServerTarget(t)
	// 192.0.2.12: TEST-NET-1, and another address than the other test servers (before v4.7
	// Coolify refuses a second server at the same address on any port).
	at := fmt.Sprintf("ip               = %q", host)
	if !strings.Contains(config, at) {
		t.Fatalf("acctest.ServerConfig has no line %s", at)
	}
	return strings.Replace(config, at, `ip               = "192.0.2.12"`, 1)
}

func testCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServersDeleted(t),
		Steps:                    steps,
	}
}

// accTest runs a case against a real Coolify; a setting that needs the deploy permission only with
// COOLIFY_TEST_DEPLOY=1.
func accTest(t *testing.T, s settingType, testCase func(*testing.T, settingType) tfresource.TestCase) {
	t.Helper()
	if s.deploy {
		acctest.Privileged(t)
	}
	if s.deploy && os.Getenv("TF_ACC") != "" && os.Getenv(acctest.EnvTestDeploy) == "" {
		t.Skipf("every change of %s needs a token with the deploy permission: set %s=1 for such a token", s.path, acctest.EnvTestDeploy)
	}
	if s.minimum != "" && os.Getenv("TF_ACC") != "" {
		acctest.SkipBelow(t, s.minimum)
	}
	tfresource.Test(t, testCase(t, s))
}

// emulatorTest runs a case against the Coolify emulator (with the deploy permission when the setting needs it).
func emulatorTest(t *testing.T, s settingType, testCase func(*testing.T, settingType) tfresource.TestCase) {
	t.Helper()
	emu := acctest.NewDestinationTestEmulator(t)
	if s.deploy {
		emu.AllowDeploy()
	}
	tfresource.UnitTest(t, testCase(t, s))
}

// emulatorRejectTest is emulatorTest for a case in which Coolify refuses requests.
func emulatorRejectTest(t *testing.T, s settingType, testCase func(*testing.T, settingType) tfresource.TestCase) {
	t.Helper()
	emu := acctest.NewDestinationTestEmulator(t)
	emu.ExpectRejections = true
	if s.deploy {
		emu.AllowDeploy()
	}
	tfresource.UnitTest(t, testCase(t, s))
}

// accNoDeployTest runs _noDeploy against a real Coolify when the token lacks the deploy permission.
func accNoDeployTest(t *testing.T, s settingType) {
	t.Helper()
	if os.Getenv(acctest.EnvTestDeploy) != "" {
		t.Skipf("the token has the deploy permission (%s is set)", acctest.EnvTestDeploy)
	}
	tfresource.Test(t, testSettingNoDeploy(t, s))
}

// emulatorNoDeployTest runs _noDeploy against the emulator, whose token lacks the deploy permission.
func emulatorNoDeployTest(t *testing.T, s settingType) {
	t.Helper()
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testSettingNoDeploy(t, s))
}

func TestAccServerDockerCleanup_basic(t *testing.T) { accTest(t, dockerCleanupType, testSettingBasic) }
func TestAccServerDockerCleanup_update(t *testing.T) {
	accTest(t, dockerCleanupType, testSettingUpdate)
}
func TestAccServerDockerCleanup_replace(t *testing.T) {
	accTest(t, dockerCleanupType, testSettingReplace)
}
func TestAccServerDockerCleanup_import(t *testing.T) {
	accTest(t, dockerCleanupType, testSettingImport)
}
func TestAccServerDockerCleanup_disappears(t *testing.T) {
	accTest(t, dockerCleanupType, testSettingDisappears)
}
func TestAccServerDockerCleanup_destroy(t *testing.T) {
	accTest(t, dockerCleanupType, testSettingDestroy)
}
func TestAccServerDockerCleanup_validation(t *testing.T) {
	accTest(t, dockerCleanupType, testSettingValidation)
}
func TestAccServerDockerCleanup_noDeploy(t *testing.T) { accNoDeployTest(t, dockerCleanupType) }

func TestServerDockerCleanup_basic(t *testing.T) {
	emulatorTest(t, dockerCleanupType, testSettingBasic)
}
func TestServerDockerCleanup_update(t *testing.T) {
	emulatorTest(t, dockerCleanupType, testSettingUpdate)
}
func TestServerDockerCleanup_replace(t *testing.T) {
	emulatorTest(t, dockerCleanupType, testSettingReplace)
}
func TestServerDockerCleanup_import(t *testing.T) {
	emulatorTest(t, dockerCleanupType, testSettingImport)
}
func TestServerDockerCleanup_disappears(t *testing.T) {
	emulatorTest(t, dockerCleanupType, testSettingDisappears)
}
func TestServerDockerCleanup_destroy(t *testing.T) {
	emulatorTest(t, dockerCleanupType, testSettingDestroy)
}
func TestServerDockerCleanup_validation(t *testing.T) {
	emulatorRejectTest(t, dockerCleanupType, testSettingValidation)
}
func TestServerDockerCleanup_noDeploy(t *testing.T) { emulatorNoDeployTest(t, dockerCleanupType) }

func TestAccServerLogDrain_basic(t *testing.T)      { accTest(t, logDrainType, testSettingBasic) }
func TestAccServerLogDrain_update(t *testing.T)     { accTest(t, logDrainType, testSettingUpdate) }
func TestAccServerLogDrain_replace(t *testing.T)    { accTest(t, logDrainType, testSettingReplace) }
func TestAccServerLogDrain_import(t *testing.T)     { accTest(t, logDrainType, testSettingImport) }
func TestAccServerLogDrain_disappears(t *testing.T) { accTest(t, logDrainType, testSettingDisappears) }
func TestAccServerLogDrain_destroy(t *testing.T)    { accTest(t, logDrainType, testSettingDestroy) }
func TestAccServerLogDrain_validation(t *testing.T) { accTest(t, logDrainType, testSettingValidation) }
func TestAccServerLogDrain_writeOnly(t *testing.T)  { accTest(t, logDrainType, testSettingWriteOnly) }
func TestAccServerLogDrain_noDeploy(t *testing.T)   { accNoDeployTest(t, logDrainType) }

func TestServerLogDrain_basic(t *testing.T)   { emulatorTest(t, logDrainType, testSettingBasic) }
func TestServerLogDrain_update(t *testing.T)  { emulatorTest(t, logDrainType, testSettingUpdate) }
func TestServerLogDrain_replace(t *testing.T) { emulatorTest(t, logDrainType, testSettingReplace) }
func TestServerLogDrain_import(t *testing.T)  { emulatorTest(t, logDrainType, testSettingImport) }
func TestServerLogDrain_disappears(t *testing.T) {
	emulatorTest(t, logDrainType, testSettingDisappears)
}
func TestServerLogDrain_destroy(t *testing.T) { emulatorTest(t, logDrainType, testSettingDestroy) }
func TestServerLogDrain_validation(t *testing.T) {
	emulatorRejectTest(t, logDrainType, testSettingValidation)
}
func TestServerLogDrain_writeOnly(t *testing.T) { emulatorTest(t, logDrainType, testSettingWriteOnly) }
func TestServerLogDrain_noDeploy(t *testing.T)  { emulatorNoDeployTest(t, logDrainType) }

func TestAccServerSentinel_basic(t *testing.T)      { accTest(t, sentinelType, testSettingBasic) }
func TestAccServerSentinel_update(t *testing.T)     { accTest(t, sentinelType, testSettingUpdate) }
func TestAccServerSentinel_replace(t *testing.T)    { accTest(t, sentinelType, testSettingReplace) }
func TestAccServerSentinel_import(t *testing.T)     { accTest(t, sentinelType, testSettingImport) }
func TestAccServerSentinel_disappears(t *testing.T) { accTest(t, sentinelType, testSettingDisappears) }
func TestAccServerSentinel_destroy(t *testing.T)    { accTest(t, sentinelType, testSettingDestroy) }
func TestAccServerSentinel_validation(t *testing.T) { accTest(t, sentinelType, testSettingValidation) }
func TestAccServerSentinel_writeOnly(t *testing.T)  { accTest(t, sentinelType, testSettingWriteOnly) }
func TestAccServerSentinel_noDeploy(t *testing.T)   { accNoDeployTest(t, sentinelType) }

func TestServerSentinel_basic(t *testing.T)   { emulatorTest(t, sentinelType, testSettingBasic) }
func TestServerSentinel_update(t *testing.T)  { emulatorTest(t, sentinelType, testSettingUpdate) }
func TestServerSentinel_replace(t *testing.T) { emulatorTest(t, sentinelType, testSettingReplace) }
func TestServerSentinel_import(t *testing.T)  { emulatorTest(t, sentinelType, testSettingImport) }
func TestServerSentinel_disappears(t *testing.T) {
	emulatorTest(t, sentinelType, testSettingDisappears)
}
func TestServerSentinel_destroy(t *testing.T) { emulatorTest(t, sentinelType, testSettingDestroy) }
func TestServerSentinel_validation(t *testing.T) {
	emulatorRejectTest(t, sentinelType, testSettingValidation)
}
func TestServerSentinel_writeOnly(t *testing.T) { emulatorTest(t, sentinelType, testSettingWriteOnly) }
func TestServerSentinel_noDeploy(t *testing.T)  { emulatorNoDeployTest(t, sentinelType) }

func TestAccServerImageScanning_basic(t *testing.T) { accTest(t, imageScanningType, testSettingBasic) }
func TestAccServerImageScanning_update(t *testing.T) {
	accTest(t, imageScanningType, testSettingUpdate)
}
func TestAccServerImageScanning_replace(t *testing.T) {
	accTest(t, imageScanningType, testSettingReplace)
}
func TestAccServerImageScanning_import(t *testing.T) {
	accTest(t, imageScanningType, testSettingImport)
}
func TestAccServerImageScanning_disappears(t *testing.T) {
	accTest(t, imageScanningType, testSettingDisappears)
}
func TestAccServerImageScanning_destroy(t *testing.T) {
	accTest(t, imageScanningType, testSettingDestroy)
}
func TestAccServerImageScanning_validation(t *testing.T) {
	accTest(t, imageScanningType, testSettingValidation)
}

func TestServerImageScanning_basic(t *testing.T) {
	emulatorTest(t, imageScanningType, testSettingBasic)
}
func TestServerImageScanning_update(t *testing.T) {
	emulatorTest(t, imageScanningType, testSettingUpdate)
}
func TestServerImageScanning_replace(t *testing.T) {
	emulatorTest(t, imageScanningType, testSettingReplace)
}
func TestServerImageScanning_import(t *testing.T) {
	emulatorTest(t, imageScanningType, testSettingImport)
}
func TestServerImageScanning_disappears(t *testing.T) {
	emulatorTest(t, imageScanningType, testSettingDisappears)
}
func TestServerImageScanning_destroy(t *testing.T) {
	emulatorTest(t, imageScanningType, testSettingDestroy)
}
func TestServerImageScanning_validation(t *testing.T) {
	emulatorRejectTest(t, imageScanningType, testSettingValidation)
}

func TestAccServerCloudflareTunnel_basic(t *testing.T) {
	accTest(t, cloudflareTunnelType, testSettingBasic)
}
func TestAccServerCloudflareTunnel_update(t *testing.T) {
	accTest(t, cloudflareTunnelType, testSettingUpdate)
}
func TestAccServerCloudflareTunnel_replace(t *testing.T) {
	accTest(t, cloudflareTunnelType, testSettingReplace)
}
func TestAccServerCloudflareTunnel_import(t *testing.T) {
	accTest(t, cloudflareTunnelType, testSettingImport)
}
func TestAccServerCloudflareTunnel_disappears(t *testing.T) {
	accTest(t, cloudflareTunnelType, testSettingDisappears)
}
func TestAccServerCloudflareTunnel_destroy(t *testing.T) {
	accTest(t, cloudflareTunnelType, testSettingDestroy)
}
func TestAccServerCloudflareTunnel_validation(t *testing.T) {
	accTest(t, cloudflareTunnelType, testSettingValidation)
}

func TestServerCloudflareTunnel_basic(t *testing.T) {
	emulatorTest(t, cloudflareTunnelType, testSettingBasic)
}
func TestServerCloudflareTunnel_update(t *testing.T) {
	emulatorTest(t, cloudflareTunnelType, testSettingUpdate)
}
func TestServerCloudflareTunnel_replace(t *testing.T) {
	emulatorTest(t, cloudflareTunnelType, testSettingReplace)
}
func TestServerCloudflareTunnel_import(t *testing.T) {
	emulatorTest(t, cloudflareTunnelType, testSettingImport)
}
func TestServerCloudflareTunnel_disappears(t *testing.T) {
	emulatorTest(t, cloudflareTunnelType, testSettingDisappears)
}
func TestServerCloudflareTunnel_destroy(t *testing.T) {
	emulatorTest(t, cloudflareTunnelType, testSettingDestroy)
}
func TestServerCloudflareTunnel_validation(t *testing.T) {
	emulatorRejectTest(t, cloudflareTunnelType, testSettingValidation)
}

func TestAccServerProxy_basic(t *testing.T)      { accTest(t, proxyType, testSettingBasic) }
func TestAccServerProxy_update(t *testing.T)     { accTest(t, proxyType, testSettingUpdate) }
func TestAccServerProxy_replace(t *testing.T)    { accTest(t, proxyType, testSettingReplace) }
func TestAccServerProxy_import(t *testing.T)     { accTest(t, proxyType, testSettingImport) }
func TestAccServerProxy_disappears(t *testing.T) { accTest(t, proxyType, testSettingDisappears) }
func TestAccServerProxy_destroy(t *testing.T)    { accTest(t, proxyType, testSettingDestroy) }
func TestAccServerProxy_validation(t *testing.T) { accTest(t, proxyType, testSettingValidation) }
func TestAccServerProxy_noDeploy(t *testing.T)   { accNoDeployTest(t, proxyType) }

func TestServerProxy_basic(t *testing.T)      { emulatorTest(t, proxyType, testSettingBasic) }
func TestServerProxy_update(t *testing.T)     { emulatorTest(t, proxyType, testSettingUpdate) }
func TestServerProxy_replace(t *testing.T)    { emulatorTest(t, proxyType, testSettingReplace) }
func TestServerProxy_import(t *testing.T)     { emulatorTest(t, proxyType, testSettingImport) }
func TestServerProxy_disappears(t *testing.T) { emulatorTest(t, proxyType, testSettingDisappears) }
func TestServerProxy_destroy(t *testing.T)    { emulatorTest(t, proxyType, testSettingDestroy) }
func TestServerProxy_validation(t *testing.T) {
	emulatorRejectTest(t, proxyType, testSettingValidation)
}
func TestServerProxy_noDeploy(t *testing.T) { emulatorNoDeployTest(t, proxyType) }

// TestSettings_replace: only a new server replaces a setting resource.
func TestSettings_replace(t *testing.T) {
	for _, s := range allSettingTypes {
		acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, s.newResource()), "server_uuid")
	}
}

// TestSettings_schema: secrets are Sensitive with a write-only pair, the proxy configuration is
// Sensitive without one; the attributes are the fields that the provider sends
// (client.ServerSettingFields, and the proxy configuration with its own PUT).
func TestSettings_schema(t *testing.T) {
	for _, s := range allSettingTypes {
		sch := acctest.ResourceSchema(t, s.newResource())
		var fields []string
		for name, attr := range sch.Attributes {
			isPair := strings.HasSuffix(name, "_wo") || strings.HasSuffix(name, "_wo_version")
			secret := strings.HasSuffix(name, "_wo") || sch.Attributes[name+"_wo"] != nil || (s.path == "proxy" && name == "configuration")
			if got := attr.IsSensitive(); got != secret {
				t.Errorf("%s.%s: Sensitive = %t, want %t", s.name, name, got, secret)
			}
			if got := attr.IsWriteOnly(); got != strings.HasSuffix(name, "_wo") {
				t.Errorf("%s.%s: WriteOnly = %t", s.name, name, got)
			}
			if name != "server_uuid" && !isPair {
				fields = append(fields, name)
			}
		}
		want := slices.Clone(client.ServerSettingFields[s.path])
		if s.path == "proxy" {
			want = append(want, "configuration")
		}
		sort.Strings(fields)
		sort.Strings(want)
		if !slices.Equal(fields, want) {
			t.Errorf("%s: attributes %v, want the fields %v", s.name, fields, want)
		}
	}
}

func settingChecks(s settingType, checks map[string]knownvalue.Check) []statecheck.StateCheck {
	out := []statecheck.StateCheck{
		statecheck.CompareValuePairs(s.addr(), tfjsonpath.New("server_uuid"), "coolify_server.test", tfjsonpath.New("uuid"), compare.ValuesSame()),
	}
	for name, check := range checks {
		out = append(out, statecheck.ExpectKnownValue(s.addr(), tfjsonpath.New(name), check))
	}
	return out
}

// testSettingBasic: create changes the configured fields and reads the others, the second plan is
// empty, and the state equals the API.
func testSettingBasic(t *testing.T, s settingType) tfresource.TestCase {
	return testCase(t, tfresource.TestStep{
		Config: settingConfig(t, s, s.first),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr(), plancheck.ResourceActionCreate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: settingChecks(s, s.firstChecks),
		Check:             testCheckSettingMatchesAPI(t, s),
	})
}

// testSettingUpdate: changes are updates in place; attributes that leave the config keep their
// value (they are no longer managed).
func testSettingUpdate(t *testing.T, s settingType) tfresource.TestCase {
	sameServer := statecheck.CompareValue(compare.ValuesSame())
	step := func(body string, action plancheck.ResourceActionType, checks map[string]knownvalue.Check) tfresource.TestStep {
		return tfresource.TestStep{
			Config: settingConfig(t, s, body),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: append(settingChecks(s, checks), sameServer.AddStateValue(s.addr(), tfjsonpath.New("server_uuid"))),
			Check:             testCheckSettingMatchesAPI(t, s),
		}
	}
	return testCase(t,
		step(s.first, plancheck.ResourceActionCreate, s.firstChecks),
		step(s.second, plancheck.ResourceActionUpdate, s.secondChecks),
		step(s.base, plancheck.ResourceActionNoop, s.secondChecks),
	)
}

// testSettingReplace: another server_uuid manages the settings of that server.
func testSettingReplace(t *testing.T, s settingType) tfresource.TestCase {
	other := `
resource "coolify_server" "other" {
  name             = "tfacc-server-other"
  ip               = "192.0.2.10" # TEST-NET-1: never reached; Coolify before v4.7 refuses the same IP on another port
  port             = 2222
  private_key_uuid = coolify_private_key.test.uuid
}
`
	servers := serverConfig(t, s) + other
	return testCase(t,
		tfresource.TestStep{Config: servers + s.setting("coolify_server.test.uuid", s.first)},
		tfresource.TestStep{
			Config: servers + s.setting("coolify_server.other.uuid", s.first),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr(), plancheck.ResourceActionDestroyBeforeCreate)},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.CompareValuePairs(s.addr(), tfjsonpath.New("server_uuid"), "coolify_server.other", tfjsonpath.New("uuid"), compare.ValuesSame()),
			},
			Check: testCheckSettingMatchesAPI(t, s),
		},
	)
}

// testSettingImport: import by the server uuid gives the state of the create, except the values
// that Coolify does not return.
func testSettingImport(t *testing.T, s settingType) tfresource.TestCase {
	body := s.imported
	if body == "" {
		body = s.second
	}
	var ignore []string
	for name, attr := range acctest.ResourceSchema(t, s.newResource()).Attributes {
		if a, ok := attr.(schema.StringAttribute); ok && a.Optional && !a.Computed {
			ignore = append(ignore, name) // hidden fields and secrets
		}
	}
	return testCase(t,
		tfresource.TestStep{Config: settingConfig(t, s, body)},
		tfresource.TestStep{
			ResourceName:                         s.addr(),
			ImportState:                          true,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "server_uuid",
			ImportStateVerifyIgnore:              ignore,
			ImportStateIdFunc:                    serverUUID,
		},
	)
}

// testSettingDisappears: when the server is deleted outside Terraform, the next plan creates the
// server and the setting again.
func testSettingDisappears(t *testing.T, s settingType) tfresource.TestCase {
	return testCase(t, tfresource.TestStep{
		Config: settingConfig(t, s, s.first),
		Check: func(st *terraform.State) error {
			uuid, err := serverUUID(st)
			if err != nil {
				return err
			}
			return acctest.Client(t).DeleteServer(t.Context(), uuid)
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr(), plancheck.ResourceActionCreate)},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testSettingDestroy: destroying the resource only removes it from the state; Coolify keeps the values.
func testSettingDestroy(t *testing.T, s settingType) tfresource.TestCase {
	var created map[string]string
	return testCase(t,
		tfresource.TestStep{
			Config: settingConfig(t, s, s.first),
			Check: func(st *terraform.State) error {
				created = st.RootModule().Resources[s.addr()].Primary.Attributes
				return nil
			},
		},
		tfresource.TestStep{
			Config: serverConfig(t, s),
			Check: func(*terraform.State) error {
				if err := compareWithAPI(t, s, created); err != nil {
					return fmt.Errorf("after the destroy: %w", err)
				}
				return nil
			},
		},
	)
}

// testSettingValidation: plan-time validation refuses values that Coolify refuses, and Coolify's
// own refusals reach the user verbatim.
func testSettingValidation(t *testing.T, s settingType) tfresource.TestCase {
	steps := []tfresource.TestStep{{Config: settingConfig(t, s, s.first)}}
	bodies := make([]string, 0, len(s.invalid))
	for body := range s.invalid {
		bodies = append(bodies, body)
	}
	sort.Strings(bodies)
	for _, body := range bodies {
		steps = append(steps, tfresource.TestStep{
			Config: settingConfig(t, s, body), PlanOnly: true, ExpectError: acctest.ErrorText(s.invalid[body]),
		})
	}
	if s.refusal != nil {
		config, err := s.refusal(t, s)
		steps = append(steps, tfresource.TestStep{Config: config, ExpectError: acctest.ErrorText(err)})
	}
	steps = append(steps, tfresource.TestStep{Config: settingConfig(t, s, s.first)}) // the destroy at the end runs with this config
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServersDeleted(t),
		Steps:                    steps,
	}
}

// testSettingNoDeploy: without the deploy permission Coolify refuses the change with 403.
func testSettingNoDeploy(t *testing.T, s settingType) tfresource.TestCase {
	return testCase(t,
		tfresource.TestStep{
			Config:      settingConfig(t, s, s.noDeploy),
			ExpectError: acctest.ErrorText("HTTP 403: Missing required permissions: deploy"),
		},
	)
}

// testSettingWriteOnly: the write-only form of a secret is never stored, and only a new version sends it again.
func testSettingWriteOnly(t *testing.T, s settingType) tfresource.TestCase {
	body := func(value string, version int) string {
		return fmt.Sprintf("  %s_wo = %q\n  %s_wo_version = %d\n", s.secret, value, s.secret, version)
	}
	checks := func(version int64) []statecheck.StateCheck {
		return []statecheck.StateCheck{
			statecheck.ExpectKnownValue(s.addr(), tfjsonpath.New(s.secret), knownvalue.Null()),
			statecheck.ExpectKnownValue(s.addr(), tfjsonpath.New(s.secret+"_wo"), knownvalue.Null()),
			statecheck.ExpectKnownValue(s.addr(), tfjsonpath.New(s.secret+"_wo_version"), knownvalue.Int64Exact(version)),
		}
	}
	return testCase(t,
		tfresource.TestStep{Config: settingConfig(t, s, body("tfacc-first-1", 1)), ConfigStateChecks: checks(1)},
		tfresource.TestStep{Config: settingConfig(t, s, body("tfacc-second-2", 1)), PlanOnly: true}, // same version: no change
		tfresource.TestStep{
			Config: settingConfig(t, s, body("tfacc-second-2", 2)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(s.addr(), plancheck.ResourceActionUpdate)},
			},
			ConfigStateChecks: checks(2),
		},
		// The plain attribute stores the value in the state.
		tfresource.TestStep{
			Config:            settingConfig(t, s, fmt.Sprintf("  %s = \"tfacc-third-3\"\n", s.secret)),
			ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue(s.addr(), tfjsonpath.New(s.secret), knownvalue.StringExact("tfacc-third-3"))},
		},
	)
}

// serverUUID returns the uuid of the server "test" in the state.
func serverUUID(st *terraform.State) (string, error) {
	rs, ok := st.RootModule().Resources["coolify_server.test"]
	if !ok {
		return "", fmt.Errorf("coolify_server.test not in state")
	}
	return rs.Primary.Attributes["uuid"], nil
}

// testCheckSettingMatchesAPI compares the state with GET.
func testCheckSettingMatchesAPI(t *testing.T, s settingType) tfresource.TestCheckFunc {
	return func(st *terraform.State) error {
		rs, ok := st.RootModule().Resources[s.addr()]
		if !ok {
			return fmt.Errorf("%s not in state", s.addr())
		}
		return compareWithAPI(t, s, rs.Primary.Attributes)
	}
}

// compareWithAPI compares state attributes with GET: every field that Coolify returns. Configured
// forms of the same value count as equal ("daily" and its cron expression, "" and "none" for null).
func compareWithAPI(t *testing.T, s settingType, attrs map[string]string) error {
	setting, err := acctest.Client(t).GetServerSetting(t.Context(), attrs["server_uuid"], s.path)
	if err != nil {
		return err
	}
	attributes := acctest.ResourceSchema(t, s.newResource()).Attributes
	for _, field := range client.ServerSettingFields[s.path] {
		api, returned := setting[field]
		if a, ok := attributes[field].(schema.StringAttribute); !returned || (ok && !a.Computed) {
			continue // hidden: returned only with read:sensitive, and the state keeps the configured value
		}
		state := attrs[field]
		want := ""
		switch v := api.(type) {
		case nil:
			if state == "" || state == "none" {
				continue
			}
		case float64:
			want = strconv.FormatFloat(v, 'f', -1, 64)
		default:
			want = fmt.Sprint(v)
		}
		if state != want && (state != "daily" || want != "0 0 * * *") {
			return fmt.Errorf("%s: state %q, API %q", field, state, want)
		}
	}
	return nil
}

// testCheckServersDeleted: the destroy deleted the test servers (the settings go with them).
func testCheckServersDeleted(t *testing.T) tfresource.TestCheckFunc {
	return func(st *terraform.State) error {
		for addr, rs := range st.RootModule().Resources {
			if rs.Type != "coolify_server" || strings.HasPrefix(addr, "data.") {
				continue
			}
			if _, err := acctest.Client(t).GetServer(t.Context(), rs.Primary.Attributes["uuid"]); !client.IsNotFound(err) {
				return fmt.Errorf("server %s still exists (err %v)", rs.Primary.Attributes["uuid"], err)
			}
		}
		return nil
	}
}
