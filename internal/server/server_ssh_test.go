package server_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The SSH options of coolify_server (Coolify v4.7): the host key that Coolify trusts (create only)
// and remove_ssh_key, which removes the key from the server at the destroy.

func TestAccServer_sshHostKey(t *testing.T) {
	acctest.SkipBelow(t, "4.7.0")
	tfresource.Test(t, testServerSSHHostKey(t))
}

func TestAccServer_removeSSHKey(t *testing.T) {
	acctest.SkipBelow(t, "4.7.0")
	tfresource.Test(t, testServerRemoveSSHKey(t, nil))
}

func TestServer_sshHostKey(t *testing.T) {
	acctest.NewServerTestEmulator(t)
	tfresource.UnitTest(t, testServerSSHHostKey(t))
}

func TestServer_removeSSHKey(t *testing.T) {
	tfresource.UnitTest(t, testServerRemoveSSHKey(t, acctest.NewServerTestEmulator(t)))
}

// TestServer_sshHostKeyFirstConnection: a server without ssh_host_key gets the key that it sends on
// the first connection (the validation); that is no change for Terraform.
func TestServer_sshHostKeyFirstConnection(t *testing.T) {
	acctest.NewServerTestEmulator(t)
	key, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testServerConfig(t, key, name, "instant_validate = true"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("ssh_host_key"), knownvalue.Null()),
				},
				Check: func(s *terraform.State) error {
					server, err := serverFromAPI(t, s)
					if err != nil {
						return err
					}
					if server.Settings.SSHHostKey == nil || *server.Settings.SSHHostKeySource != "tofu" {
						return fmt.Errorf("Coolify has no host key from the first connection: %v", server.Settings.SSHHostKeySource)
					}
					return nil
				},
			},
		},
	})
}

// TestServer_removeSSHKeyRemoved: the only server with the key removes it from the server.
func TestServer_removeSSHKeyRemoved(t *testing.T) {
	emu := acctest.NewServerTestEmulator(t)
	var uuid string
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if got := emu.SSHKeyRemoval(uuid); got != "removed" {
				return fmt.Errorf("key removal = %q, want removed", got)
			}
			return testCheckServerDestroyed(t)(s)
		},
		Steps: []tfresource.TestStep{
			{
				Config: testServerConfig(t, tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc"), "remove_ssh_key = true"),
				Check:  rememberServerUUID(&uuid),
			},
		},
	})
}

// TestServer_removeSSHKeyFails: when Coolify cannot remove the key, it keeps the server and the
// destroy fails; with remove_ssh_key = false the destroy works.
func TestServer_removeSSHKeyFails(t *testing.T) {
	emu := acctest.NewServerTestEmulator(t)
	emu.ExpectRejections = true
	emu.RefuseSSH(func(ip string, port int64, privateKey string) string {
		return fmt.Sprintf("ssh: connect to host %s port %d: Connection timed out", ip, port)
	})
	key, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	var uuid string
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if got := emu.SSHKeyRemoval(uuid); got != "" {
				return fmt.Errorf("key removal = %q, want none", got)
			}
			return testCheckServerDestroyed(t)(s)
		},
		Steps: []tfresource.TestStep{
			{
				Config: testServerConfig(t, key, name, "remove_ssh_key = true"),
				Check:  rememberServerUUID(&uuid),
			},
			{
				Config:  testServerConfig(t, key, name, "remove_ssh_key = true"),
				Destroy: true,
				ExpectError: acctest.ErrorText("HTTP 422: The SSH key was not removed from the server, so the server was not deleted: " +
					"ssh: connect to host 192.0.2.10 port 22: Connection timed out"),
			},
			{
				Config: testServerConfig(t, key, name, ""),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverAddr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("remove_ssh_key"), knownvalue.Bool(false)),
				},
			},
		},
	})
}

// testServerSSHHostKey: Coolify stores the keys of ssh_host_key without comments and host names;
// another form of the same keys is an update of the state only, other keys and a new port replace
// the server, and a removed ssh_host_key leaves the key in Coolify.
func testServerSSHHostKey(t *testing.T) tfresource.TestCase {
	key, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	hostKey, otherKey := acctest.NewTestKey(t).Public, acctest.NewTestKey(t).Public // "type base64", as Coolify stores it
	withComment, knownHosts := hostKey+" root@tfacc", "tfacc.example.com,192.0.2.10 "+hostKey
	step := func(extra string, action plancheck.ResourceActionType, state knownvalue.Check, pinned string) tfresource.TestStep {
		return tfresource.TestStep{
			Config: testServerConfig(t, key, name, extra),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverAddr, action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("ssh_host_key"), state)},
			Check: func(s *terraform.State) error {
				server, err := serverFromAPI(t, s)
				if err != nil {
					return err
				}
				if got := server.Settings.SSHHostKey; got == nil || *got != pinned {
					return fmt.Errorf("Coolify's host key = %v, want %q", got, pinned)
				}
				return nil
			},
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckServerDestroyed(t),
		Steps: []tfresource.TestStep{
			step("ssh_host_key = "+acctest.HCLString(withComment), plancheck.ResourceActionCreate, knownvalue.StringExact(withComment), hostKey),
			{
				// The import shows the key as Coolify stores it.
				ResourceName:                         serverAddr,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "uuid",
				ImportStateVerifyIgnore:              []string{"private_key_uuid", "instant_validate", "ssh_host_key"},
				ImportStateIdFunc:                    serverUUIDFromState,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if got := states[0].Attributes["ssh_host_key"]; got != hostKey {
						return fmt.Errorf("imported ssh_host_key = %q, want %q", got, hostKey)
					}
					return nil
				},
			},
			step("ssh_host_key = "+acctest.HCLString(knownHosts), plancheck.ResourceActionUpdate, knownvalue.StringExact(knownHosts), hostKey),
			step("ssh_host_key = "+acctest.HCLString(otherKey), plancheck.ResourceActionDestroyBeforeCreate, knownvalue.StringExact(otherKey), otherKey),
			step("ssh_host_key = "+acctest.HCLString(otherKey)+"\n  port = 2222", plancheck.ResourceActionDestroyBeforeCreate,
				knownvalue.StringExact(otherKey), otherKey),
			step("port = 2222", plancheck.ResourceActionUpdate, knownvalue.Null(), otherKey),
		},
	}
}

// testServerRemoveSSHKey: remove_ssh_key changes only the state, and the destroy sends it. Coolify
// keeps the key here, because the server "other" uses it on the same host: so the destroy connects
// nowhere. "test" depends on "other", so Terraform destroys it first. emu is the emulator, nil
// against a real Coolify.
func testServerRemoveSSHKey(t *testing.T, emu *emulator.Emulator) tfresource.TestCase {
	key, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	config := func(extra string) string {
		return testServerKeyConfig(t, key) + fmt.Sprintf(`
resource "coolify_server" "other" {
  name             = "%[1]s-other"
  ip               = "192.0.2.20"
  port             = 2222
  private_key_uuid = coolify_private_key.test.uuid
}

resource "coolify_server" "test" {
  name             = %[1]q
  ip               = "192.0.2.20"
  private_key_uuid = coolify_private_key.test.uuid
  %[2]s
  depends_on       = [coolify_server.other]
}
`, name, extra)
	}
	var uuid string
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if emu != nil {
				if removal := emu.SSHKeyRemoval(uuid); removal != "kept_for_other_server" {
					return fmt.Errorf("key removal = %q, want kept_for_other_server", removal)
				}
			}
			return testCheckServerDestroyed(t)(s)
		},
		Steps: []tfresource.TestStep{
			{
				Config: config(""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("remove_ssh_key"), knownvalue.Bool(false)),
				},
				Check: rememberServerUUID(&uuid),
			},
			{
				Config: config("remove_ssh_key = true"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serverAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(serverAddr, tfjsonpath.New("remove_ssh_key"), knownvalue.Bool(true)),
				},
			},
		},
	}
}

func rememberServerUUID(uuid *string) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		var err error
		*uuid, err = serverUUIDFromState(s)
		return err
	}
}

func serverFromAPI(t *testing.T, s *terraform.State) (*client.Server, error) {
	uuid, err := serverUUIDFromState(s)
	if err != nil {
		return nil, err
	}
	return acctest.Client(t).GetServer(t.Context(), uuid)
}
