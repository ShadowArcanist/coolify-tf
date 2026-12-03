package database_test

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// The proof of delete_volumes: a started PostgreSQL has its data volume on the server (Docker
// names it after the database uuid). A destroy with the provider's default (false) removes the
// container and keeps the volume; a destroy with delete_volumes = true removes the volume too. It
// needs what TestAccPostgresql_login needs. On the emulator the steps run and the checks do nothing.

func TestAccPostgresql_deleteVolumes(t *testing.T) {
	acctest.RequireProofs(t)
	tfresource.Test(t, testDatabaseDeleteVolumes(t, true))
}

func TestPostgresql_deleteVolumes(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.AllowDeploy()
	tfresource.UnitTest(t, testDatabaseDeleteVolumes(t, false))
}

// testDatabaseDeleteVolumes: onCoolify says whether a real Coolify runs the steps (only then
// Docker is checked).
func testDatabaseDeleteVolumes(t *testing.T, onCoolify bool) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	d := postgresqlType
	config := func(deleteVolumes bool) string {
		return d.config(project, fmt.Sprintf("  delete_volumes = %t\n", deleteVolumes)) + fmt.Sprintf(`
action "coolify_start" "test" {
  config {
    database_uuid = %[1]s.uuid
  }
}

resource "terraform_data" "start" {
  input = %[1]s.uuid
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_start.test]
    }
  }
}
`, d.addr())
	}
	var uuids []string
	started := func(s *terraform.State) error {
		uuid := s.RootModule().Resources[d.addr()].Primary.Attributes["uuid"]
		uuids = append(uuids, uuid)
		if !onCoolify {
			return nil
		}
		t.Cleanup(func() { removeVolumes(t, uuid) })
		return acctest.WaitFor(t.Context(), "volume of "+uuid, 3*time.Minute, func(ctx context.Context) error {
			if names, err := dockerList(ctx, "volume", uuid); err != nil || len(names) == 0 {
				return fmt.Errorf("no volume: %v", err)
			}
			return nil
		})
	}
	destroyed := func(i int, keep bool) tfresource.TestCheckFunc {
		return func(*terraform.State) error {
			if !onCoolify {
				return nil
			}
			uuid := uuids[i]
			if !keep {
				return acctest.WaitFor(t.Context(), "volume of "+uuid+" deleted", 3*time.Minute, func(ctx context.Context) error {
					if names, err := dockerList(ctx, "volume", uuid); err != nil || len(names) > 0 {
						return fmt.Errorf("volumes %v: %v", names, err)
					}
					return nil
				})
			}
			err := acctest.WaitFor(t.Context(), "container of "+uuid+" removed", 3*time.Minute, func(ctx context.Context) error {
				if names, err := dockerList(ctx, "container", uuid); err != nil || len(names) > 0 {
					return fmt.Errorf("containers %v: %v", names, err)
				}
				return nil
			})
			if err != nil {
				return err
			}
			// Coolify deletes the volumes right after the container (DeleteResourceJob): give it time.
			select {
			case <-t.Context().Done():
				return t.Context().Err()
			case <-time.After(20 * time.Second):
			}
			if names, err := dockerList(t.Context(), "volume", uuid); err != nil || len(names) == 0 {
				return fmt.Errorf("the volume of %s is gone (%v), want it kept", uuid, err)
			}
			return nil
		}
	}
	return tfresource.TestCase{
		PreCheck: func() {
			acctest.PreCheck(t)
			if onCoolify {
				acctest.UsableLocalhost(t)
			}
		},
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		// Actions came with Terraform 1.14; OpenTofu (1.13 in CI) has none.
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
		CheckDestroy:           testCheckDatabaseDestroyed(t, d.resource),
		Steps: []tfresource.TestStep{
			{Config: config(false), Check: started},
			{Config: acctest.PlacementConfig(project), Check: destroyed(0, true)},
			{Config: config(true), Check: started},
			{Config: acctest.PlacementConfig(project), Check: destroyed(1, false)},
		},
	}
}

// dockerList returns the names of the Docker volumes or containers (kind) whose name contains
// part, at most 1 minute.
func dockerList(ctx context.Context, kind, part string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	args := []string{"volume", "ls", "-q", "--filter", "name=" + part}
	if kind == "container" {
		args = []string{"ps", "-a", "--format", "{{.Names}}", "--filter", "name=" + part}
	}
	out, err := exec.CommandContext(ctx, "docker", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("docker %s: %w", strings.Join(args, " "), err)
	}
	return strings.Fields(string(out)), nil
}

// removeVolumes removes the volumes that a kept-volume destroy leaves on the server.
func removeVolumes(t *testing.T, part string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	names, err := dockerList(ctx, "volume", part)
	if err != nil || len(names) == 0 {
		return
	}
	if out, err := exec.CommandContext(ctx, "docker", append([]string{"volume", "rm", "-f"}, names...)...).CombinedOutput(); err != nil {
		t.Logf("removing the volumes %v: %v: %s", names, err, out)
	}
}
