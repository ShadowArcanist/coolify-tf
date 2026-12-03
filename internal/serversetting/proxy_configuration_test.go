package serversetting_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The proxy configuration cases. Saving it needs the deploy permission and a functional server,
// and only a token with read:sensitive reads it, so _configuration changes the configuration of
// the localhost server, whose proxy serves the other tests: it adds a YAML comment to the
// configuration that Coolify has, puts the old one back and never restarts the proxy (the comment
// would be harmless there too). The proof: the file on this machine (the localhost server) has the
// comment, and has it no more after the restore. On the emulator the file checks do nothing.

func TestAccServerProxy_configuration(t *testing.T) {
	acctest.RequireProofs(t)
	acctest.LocalhostServerUUID(t) // skips without TF_ACC
	acctest.UsableLocalhost(t)
	tfresource.Test(t, testProxyConfiguration(t))
}

func TestServerProxy_configuration(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.AllowDeploy()
	emu.AllowReadSensitive()
	emu.ExpectRejections = true
	tfresource.UnitTest(t, testProxyConfiguration(t))
}

// _notFunctional: Coolify saves no configuration for a server that it never validated.
func TestAccServerProxy_notFunctional(t *testing.T) {
	acctest.Privileged(t)
	if os.Getenv(acctest.EnvTestDeploy) == "" {
		t.Skipf("saving the proxy configuration needs a token with the deploy permission: set %s=1 for such a token", acctest.EnvTestDeploy)
	}
	tfresource.Test(t, testProxyNotFunctional(t))
}

func TestServerProxy_notFunctional(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.AllowDeploy()
	emu.ExpectRejections = true
	tfresource.UnitTest(t, testProxyNotFunctional(t))
}

func testProxyNotFunctional(t *testing.T) tfresource.TestCase {
	return testCase(t, tfresource.TestStep{
		Config:      settingConfig(t, proxyType, "  configuration = \"services: {}\\n\"\n"),
		ExpectError: acctest.ErrorText("HTTP 400: Server is not functional."),
	})
}

func testProxyConfiguration(t *testing.T) tfresource.TestCase {
	uuid := acctest.LocalhostServerUUID(t)
	original := storedProxyConfiguration(t, uuid)
	marker := "# " + tfacctest.RandomWithPrefix("tfacc")
	changed := original + "\n" + marker + "\n"
	t.Cleanup(func() { restoreProxyConfiguration(t, uuid, original) })

	addr := proxyType.addr()
	config := func(body string) string {
		return fmt.Sprintf("resource \"coolify_server_proxy\" \"test\" {\n  server_uuid = %q\n%s}\n", uuid, body)
	}
	configuration := func(value string) string {
		return "  configuration = " + acctest.HCLString(value) + "\n"
	}
	stateIs := func(value string) []statecheck.StateCheck {
		return []statecheck.StateCheck{statecheck.ExpectKnownValue(addr, tfjsonpath.New("configuration"), knownvalue.StringExact(value))}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		// Destroying the resource keeps the configuration.
		CheckDestroy: checkProxyConfiguration(t, uuid, original, marker, false),
		Steps: []tfresource.TestStep{
			{
				Config: config(configuration(changed)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: stateIs(changed),
				Check:             checkProxyConfiguration(t, uuid, changed, marker, true),
			},
			{
				// The action refuses it before it saves anything.
				Config:      config(configuration("services:\n  traefik:\n    container_name: tfacc-proxy\n")),
				ExpectError: acctest.ErrorText("HTTP 422: The traefik container_name must be coolify-proxy. Coolify uses this name to manage the proxy."),
			},
			{
				Config: config(configuration(original)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: stateIs(original),
				Check:             checkProxyConfiguration(t, uuid, original, marker, false),
			},
			{
				// Without the attribute Terraform keeps what Coolify has and sends nothing.
				Config: config(""),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionNoop)},
				},
				ConfigStateChecks: stateIs(original),
			},
			{
				ResourceName:                         addr,
				ImportState:                          true,
				ImportStateId:                        uuid,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "server_uuid",
			},
		},
	}
}

// storedProxyConfiguration returns the proxy configuration that Coolify has for the server. Coolify
// saves it when it starts the proxy (ServerCheckJob on a usable server), so it waits up to 5 minutes.
func storedProxyConfiguration(t *testing.T, uuid string) string {
	t.Helper()
	var configuration string
	err := acctest.WaitFor(t.Context(), "the proxy configuration of the localhost server", 5*time.Minute, func(ctx context.Context) error {
		setting, err := acctest.Client(t).GetServerSetting(ctx, uuid, "proxy")
		if err != nil {
			return err
		}
		v, returned := setting["configuration"]
		if !returned {
			t.Fatal("GET /servers/{uuid}/proxy has no configuration: the test needs a token with read:sensitive")
		}
		configuration, _ = v.(string)
		if configuration == "" {
			return fmt.Errorf("not saved yet (proxy status %v)", setting["status"])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return configuration
}

// restoreProxyConfiguration saves the original configuration again when a failed test left another one.
func restoreProxyConfiguration(t *testing.T, uuid, original string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c := acctest.Client(t)
	setting, err := c.GetServerSetting(ctx, uuid, "proxy")
	if err == nil && setting["configuration"] == original {
		return
	}
	if _, err := c.SaveServerProxyConfiguration(ctx, uuid, original); err != nil {
		t.Errorf("restoring the proxy configuration of the localhost server: %v", err)
	}
}

// checkProxyConfiguration: Coolify has the configuration, and on a real Coolify the file on the
// server has the marker (or not).
func checkProxyConfiguration(t *testing.T, uuid, want, marker string, withMarker bool) tfresource.TestCheckFunc {
	return func(*terraform.State) error {
		setting, err := acctest.Client(t).GetServerSetting(t.Context(), uuid, "proxy")
		if err != nil {
			return err
		}
		if got := setting["configuration"]; got != want {
			return fmt.Errorf("configuration in Coolify:\n%v\nwant:\n%s", got, want)
		}
		if os.Getenv("TF_ACC") == "" {
			return nil // the emulator writes no file
		}
		file, err := proxyComposeFile(t.Context(), setting)
		if err != nil {
			return err
		}
		if strings.Contains(file, marker) != withMarker {
			return fmt.Errorf("the proxy's docker-compose.yml on the server has %q: %t, want %t:\n%s", marker, !withMarker, withMarker, file)
		}
		return nil
	}
}

// proxyComposeFile reads the docker-compose.yml of the proxy on this machine (the localhost
// server): /data/coolify is not readable for the test user, so a container of the Coolify image
// (already on the machine, no pull) reads it.
func proxyComposeFile(ctx context.Context, setting client.ServerSetting) (string, error) {
	dir := "/data/coolify/proxy" // Server::proxyPath()
	if setting["proxy_type"] == "CADDY" {
		dir += "/caddy"
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	image, err := exec.CommandContext(ctx, "docker", "inspect", "--format", "{{.Config.Image}}", "coolify").Output()
	if err != nil {
		return "", fmt.Errorf("the image of the coolify container: %w", err)
	}
	out, err := exec.CommandContext(ctx, "docker", "run", "--rm", "--entrypoint", "cat", "-v", dir+":/proxy:ro",
		strings.TrimSpace(string(image)), "/proxy/docker-compose.yml").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("reading %s/docker-compose.yml: %w: %s", dir, err, out)
	}
	return string(out), nil
}
