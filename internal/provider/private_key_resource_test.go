package provider

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"golang.org/x/crypto/ssh"
)

// The private key tests follow the project tests: TestAccPrivateKey_<case> runs against a real
// Coolify, TestPrivateKey_<case> against the Coolify emulator.

const privateKeyAddr = "coolify_private_key.test"

func TestAccPrivateKey_basic(t *testing.T)      { tfresource.Test(t, testPrivateKeyBasic(t)) }
func TestAccPrivateKey_update(t *testing.T)     { tfresource.Test(t, testPrivateKeyUpdate(t)) }
func TestAccPrivateKey_import(t *testing.T)     { tfresource.Test(t, testPrivateKeyImport(t)) }
func TestAccPrivateKey_disappears(t *testing.T) { tfresource.Test(t, testPrivateKeyDisappears(t)) }
func TestAccPrivateKey_validation(t *testing.T) { tfresource.Test(t, testPrivateKeyValidation(t)) }
func TestAccPrivateKey_writeOnly(t *testing.T)  { tfresource.Test(t, testPrivateKeyWriteOnly(t)) }
func TestAccPrivateKey_changedOutside(t *testing.T) {
	tfresource.Test(t, testPrivateKeyChangedOutside(t))
}

func TestPrivateKey_basic(t *testing.T) {
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, testPrivateKeyBasic(t))
}

func TestPrivateKey_update(t *testing.T) {
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, testPrivateKeyUpdate(t))
}

func TestPrivateKey_import(t *testing.T) {
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, testPrivateKeyImport(t))
}

func TestPrivateKey_disappears(t *testing.T) {
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, testPrivateKeyDisappears(t))
}

func TestPrivateKey_writeOnly(t *testing.T) {
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, testPrivateKeyWriteOnly(t))
}

func TestPrivateKey_changedOutside(t *testing.T) {
	newCoolifyEmulator(t)
	tfresource.UnitTest(t, testPrivateKeyChangedOutside(t))
}

func TestPrivateKey_validation(t *testing.T) {
	newCoolifyEmulator(t).expectRejections = true
	tfresource.UnitTest(t, testPrivateKeyValidation(t))
}

// TestPrivateKey_readBackFails checks that a key whose read-back fails after create stays in
// the state (tainted) and is replaced on the next apply. Coolify refuses the same key twice,
// so a lost key would block every later apply.
func TestPrivateKey_readBackFails(t *testing.T) {
	emulator := newCoolifyEmulator(t)
	emulator.expectRejections = true
	emulator.failReadAfterCreate = true
	key := newTestKey(t)
	config := testPrivateKeyConfig(acctest.RandomWithPrefix("tfacc"), "", key.private)
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`Error reading private key after create`),
			},
			{
				Config: config,
				Check: func(*terraform.State) error {
					emulator.mu.Lock()
					defer emulator.mu.Unlock()
					if n := len(emulator.privateKeys); n != 1 {
						return fmt.Errorf("Coolify has %d private keys, want 1 (the tainted one replaced)", n)
					}
					return nil
				},
			},
		},
	})
}

// TestPrivateKey_replace: every change to a private key, also of the key itself, is an update
// in place (Coolify keeps the uuid, so servers that use the key keep it).
func TestPrivateKey_replace(t *testing.T) {
	checkRequiresReplace(t, resourceSchema(t, NewPrivateKeyResource()))
}

func TestPrivateKey_schema(t *testing.T) {
	for name, attr := range resourceSchema(t, NewPrivateKeyResource()).Attributes {
		if got, want := attr.IsSensitive(), name == "private_key" || name == "private_key_wo"; got != want {
			t.Errorf("attribute %s: Sensitive = %t, want %t", name, got, want)
		}
		if got, want := attr.IsWriteOnly(), name == "private_key_wo"; got != want {
			t.Errorf("attribute %s: WriteOnly = %t, want %t", name, got, want)
		}
	}
}

// testKey is a new Ed25519 key with the public key and fingerprint that Coolify must show.
type testKey struct {
	private, public, fingerprint string
}

func newTestKey(t *testing.T) testKey {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	pub := signer.PublicKey()
	return testKey{
		private:     string(pem.EncodeToMemory(block)),
		public:      strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))),
		fingerprint: strings.TrimPrefix(ssh.FingerprintSHA256(pub), "SHA256:"),
	}
}

// keyStateChecks expects the public key and the fingerprint of key in the state. Against a real
// Coolify this proves that the provider shows them in the usual OpenSSH formats.
func keyStateChecks(key testKey) []statecheck.StateCheck {
	return []statecheck.StateCheck{
		statecheck.ExpectKnownValue(privateKeyAddr, tfjsonpath.New("private_key"), knownvalue.StringExact(key.private)),
		statecheck.ExpectKnownValue(privateKeyAddr, tfjsonpath.New("public_key"), knownvalue.StringExact(key.public)),
		statecheck.ExpectKnownValue(privateKeyAddr, tfjsonpath.New("fingerprint"), knownvalue.StringExact(key.fingerprint)),
	}
}

// testPrivateKeyBasic: create without a description (Coolify sets one), read back, no changes
// on the second plan, delete.
func testPrivateKeyBasic(t *testing.T) tfresource.TestCase {
	name := acctest.RandomWithPrefix("tfacc")
	key := newTestKey(t)
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckPrivateKeyDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testPrivateKeyConfig(name, "", key.private),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(privateKeyAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: append(keyStateChecks(key),
					statecheck.ExpectKnownValue(privateKeyAddr, tfjsonpath.New("uuid"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(privateKeyAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(privateKeyAddr, tfjsonpath.New("description"), knownvalue.StringExact("Created by Coolify via API")),
				),
				Check: testCheckPrivateKeyMatchesAPI(t),
			},
		},
	}
}

// testPrivateKeyUpdate: name, description and the key itself change in place (same uuid).
// Removing the description keeps it.
func testPrivateKeyUpdate(t *testing.T) tfresource.TestCase {
	name := acctest.RandomWithPrefix("tfacc")
	first, second := newTestKey(t), newTestKey(t)
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(name, description string, key testKey, action plancheck.ResourceActionType, unknown ...string) tfresource.TestStep {
		preApply := []plancheck.PlanCheck{plancheck.ExpectResourceAction(privateKeyAddr, action)}
		for _, attr := range unknown {
			preApply = append(preApply, plancheck.ExpectUnknownValue(privateKeyAddr, tfjsonpath.New(attr)))
		}
		return tfresource.TestStep{
			Config: testPrivateKeyConfig(name, description, key.private),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             preApply,
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: append(keyStateChecks(key),
				sameUUID.AddStateValue(privateKeyAddr, tfjsonpath.New("uuid")),
				statecheck.ExpectKnownValue(privateKeyAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
			),
			Check: testCheckPrivateKeyMatchesAPI(t),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckPrivateKeyDestroyed(t),
		Steps: []tfresource.TestStep{
			step(name, "first", first, plancheck.ResourceActionCreate),
			step(name+"-renamed", "second", first, plancheck.ResourceActionUpdate),
			step(name+"-renamed", "", first, plancheck.ResourceActionNoop), // keeps "second"
			step(name+"-renamed", "second", second, plancheck.ResourceActionUpdate, "public_key", "fingerprint"),
		},
	}
}

// testPrivateKeyImport: import by uuid gives the same state as the create, except the key,
// which Coolify does not return.
func testPrivateKeyImport(t *testing.T) tfresource.TestCase {
	name := acctest.RandomWithPrefix("tfacc")
	key := newTestKey(t)
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckPrivateKeyDestroyed(t),
		Steps: []tfresource.TestStep{
			{Config: testPrivateKeyConfig(name, "Imported by Terraform tests", key.private)},
			{
				ResourceName:                         privateKeyAddr,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "uuid",
				ImportStateVerifyIgnore:              []string{"private_key"},
				ImportStateIdFunc:                    privateKeyUUIDFromState,
			},
		},
	}
}

// testPrivateKeyDisappears: when the key is deleted outside Terraform, the next plan wants to
// create it again instead of failing.
func testPrivateKeyDisappears(t *testing.T) tfresource.TestCase {
	key := newTestKey(t)
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckPrivateKeyDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testPrivateKeyConfig(acctest.RandomWithPrefix("tfacc"), "", key.private),
				Check: func(s *terraform.State) error {
					uuid, err := privateKeyUUIDFromState(s)
					if err != nil {
						return err
					}
					return testClient(t).DeletePrivateKey(t.Context(), uuid)
				},
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(privateKeyAddr, plancheck.ResourceActionCreate)},
				},
				ExpectNonEmptyPlan: true,
			},
		},
	}
}

// testPrivateKeyWriteOnly: private_key_wo never reaches the state. A new key without a new
// version changes nothing; a new version sends it. A change outside Terraform is put back.
func testPrivateKeyWriteOnly(t *testing.T) tfresource.TestCase {
	name := acctest.RandomWithPrefix("tfacc")
	first, second, other := newTestKey(t), newTestKey(t), newTestKey(t)
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	stateChecks := func(key testKey, version int64) []statecheck.StateCheck {
		return []statecheck.StateCheck{
			sameUUID.AddStateValue(privateKeyAddr, tfjsonpath.New("uuid")),
			statecheck.ExpectKnownValue(privateKeyAddr, tfjsonpath.New("private_key"), knownvalue.Null()),
			statecheck.ExpectKnownValue(privateKeyAddr, tfjsonpath.New("private_key_wo"), knownvalue.Null()),
			statecheck.ExpectKnownValue(privateKeyAddr, tfjsonpath.New("private_key_wo_version"), knownvalue.Int64Exact(version)),
			statecheck.ExpectKnownValue(privateKeyAddr, tfjsonpath.New("public_key"), knownvalue.StringExact(key.public)),
			statecheck.ExpectKnownValue(privateKeyAddr, tfjsonpath.New("fingerprint"), knownvalue.StringExact(key.fingerprint)),
		}
	}
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckPrivateKeyDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: testPrivateKeyWriteOnlyConfig(name, first.private, 1),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(privateKeyAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: stateChecks(first, 1),
				Check:             testCheckPrivateKeyMatchesAPI(t),
			},
			{
				// Terraform does not see the new value of a write-only attribute.
				Config:   testPrivateKeyWriteOnlyConfig(name, second.private, 1),
				PlanOnly: true,
			},
			{
				Config: testPrivateKeyWriteOnlyConfig(name, second.private, 2),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(privateKeyAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue(privateKeyAddr, tfjsonpath.New("fingerprint")),
					},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(privateKeyAddr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: stateChecks(second, 2),
				Check: func(s *terraform.State) error {
					// Change the key outside Terraform; the next step puts it back.
					uuid, err := privateKeyUUIDFromState(s)
					if err != nil {
						return err
					}
					return testClient(t).UpdatePrivateKey(t.Context(), uuid, client.UpdatePrivateKeyRequest{Name: name, PrivateKey: &other.private})
				},
				ExpectNonEmptyPlan: true,
			},
			{
				Config: testPrivateKeyWriteOnlyConfig(name, second.private, 2),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(privateKeyAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: stateChecks(second, 2),
				Check:             testCheckPrivateKeyMatchesAPI(t),
			},
		},
	}
}

func testPrivateKeyWriteOnlyConfig(name, privateKey string, version int) string {
	return fmt.Sprintf(`
resource "coolify_private_key" "test" {
  name                   = %q
  private_key_wo         = %q
  private_key_wo_version = %d
}
`, name, privateKey, version)
}

// testPrivateKeyChangedOutside: when someone changes the key in Coolify, the next plan updates
// it in place and the apply puts the configured key back.
func testPrivateKeyChangedOutside(t *testing.T) tfresource.TestCase {
	name := acctest.RandomWithPrefix("tfacc")
	configured, other := newTestKey(t), newTestKey(t)
	config := testPrivateKeyConfig(name, "", configured.private)
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckPrivateKeyDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					uuid, err := privateKeyUUIDFromState(s)
					if err != nil {
						return err
					}
					return testClient(t).UpdatePrivateKey(t.Context(), uuid, client.UpdatePrivateKeyRequest{Name: name, PrivateKey: &other.private})
				},
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(privateKeyAddr, plancheck.ResourceActionUpdate)},
				},
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(privateKeyAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: keyStateChecks(configured),
				Check:             testCheckPrivateKeyMatchesAPI(t),
			},
		},
	}
}

// testPrivateKeyValidation: plan-time validation catches an empty description, whitespace
// around the name and a wrong choice of key attributes, and the
// refusals of Coolify (an invalid key, the same key twice) reach the user verbatim.
func testPrivateKeyValidation(t *testing.T) tfresource.TestCase {
	key := newTestKey(t)
	return tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testCheckPrivateKeyDestroyed(t),
		Steps: []tfresource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "coolify_private_key" "test" {
  name        = "tfacc-valid"
  description = ""
  private_key = %q
}
`, key.private),
				ExpectError: regexp.MustCompile(`string length must be at least 1`),
			},
			{
				Config: fmt.Sprintf(`
resource "coolify_private_key" "test" {
  name           = "tfacc-valid"
  private_key    = %q
  private_key_wo = %q
}
`, key.private, key.private),
				ExpectError: regexp.MustCompile(`Exactly one of these attributes must be configured:\s+\[private_key,private_key_wo\]`),
			},
			{
				Config: fmt.Sprintf(`
resource "coolify_private_key" "test" {
  name           = "tfacc-valid"
  private_key_wo = %q
}
`, key.private),
				ExpectError: regexp.MustCompile(`private_key_wo_version`),
			},
			{
				Config: `
resource "coolify_private_key" "test" {
  name = "tfacc-valid"
}
`,
				ExpectError: regexp.MustCompile(`Exactly one of these attributes must be configured:\s+\[private_key,private_key_wo\]`),
			},
			{
				Config:      testPrivateKeyConfig(" tfacc-valid", "", key.private),
				ExpectError: regexp.MustCompile(`must not start or end with whitespace`),
			},
			{
				Config:      testPrivateKeyConfig(acctest.RandomWithPrefix("tfacc"), "", key.public),
				ExpectError: regexp.MustCompile(`HTTP 422: The private key is invalid\.`),
			},
			{
				// Two resources with the same key: Coolify stores the first and refuses the second.
				// depends_on keeps the order: two parallel creates pass the controller's check and
				// get the model's "This private key already exists." instead.
				Config: testPrivateKeyConfig(acctest.RandomWithPrefix("tfacc"), "", key.private) + fmt.Sprintf(`
resource "coolify_private_key" "same" {
  name        = %q
  private_key = %q
  depends_on  = [coolify_private_key.test]
}
`, acctest.RandomWithPrefix("tfacc"), key.private),
				ExpectError: regexp.MustCompile(`HTTP 422: Private key already exists\.`),
			},
		},
	}
}

func testPrivateKeyConfig(name, description, privateKey string) string {
	if description == "" {
		return fmt.Sprintf(`
resource "coolify_private_key" "test" {
  name        = %q
  private_key = %q
}
`, name, privateKey)
	}
	return fmt.Sprintf(`
resource "coolify_private_key" "test" {
  name        = %q
  description = %q
  private_key = %q
}
`, name, description, privateKey)
}

func privateKeyUUIDFromState(s *terraform.State) (string, error) {
	rs, ok := s.RootModule().Resources[privateKeyAddr]
	if !ok {
		return "", fmt.Errorf("%s not in state", privateKeyAddr)
	}
	return rs.Primary.Attributes["uuid"], nil
}

// testCheckPrivateKeyMatchesAPI compares the state with a GET from the API.
func testCheckPrivateKeyMatchesAPI(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		uuid, err := privateKeyUUIDFromState(s)
		if err != nil {
			return err
		}
		key, err := testClient(t).GetPrivateKey(t.Context(), uuid)
		if err != nil {
			return err
		}
		attrs := s.RootModule().Resources[privateKeyAddr].Primary.Attributes
		want := map[string]string{
			"name":       key.Name,
			"public_key": strings.TrimSpace(key.PublicKey),
		}
		if key.Description != nil {
			want["description"] = *key.Description
		}
		if key.Fingerprint != nil {
			want["fingerprint"] = *key.Fingerprint
		}
		for attr, value := range want {
			if attrs[attr] != value {
				return fmt.Errorf("state %s = %q, API %s = %q", attr, attrs[attr], attr, value)
			}
		}
		return nil
	}
}

// testCheckPrivateKeyDestroyed expects a 404 for every private key left in the final state.
func testCheckPrivateKeyDestroyed(t *testing.T) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "coolify_private_key" {
				continue
			}
			uuid := rs.Primary.Attributes["uuid"]
			_, err := testClient(t).GetPrivateKey(t.Context(), uuid)
			if err == nil {
				return fmt.Errorf("private key %s still exists after destroy", uuid)
			}
			if !client.IsNotFound(err) {
				return fmt.Errorf("checking private key %s after destroy: %w", uuid, err)
			}
		}
		return nil
	}
}
