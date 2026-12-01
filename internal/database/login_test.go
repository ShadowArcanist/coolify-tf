package database_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// The proof that a database takes the login that Terraform set: started with the coolify_start
// action, it answers on its public port to a client of the same image (docker run --network host,
// as the CLI's live tests do), refuses a wrong password, and closes the port when is_public turns
// false. On a real Coolify it needs the deploy permission (COOLIFY_TEST_DEPLOY=1), Docker for the
// test process, and a Coolify on its own localhost server (CI). On the emulator the steps run, but
// the login checks do nothing.

func TestAccPostgresql_login(t *testing.T) { accLoginTest(t, postgresqlLogin) }
func TestAccRedis_login(t *testing.T)      { accLoginTest(t, redisLogin) }

func TestPostgresql_login(t *testing.T) { emulatorLoginTest(t, postgresqlLogin) }
func TestRedis_login(t *testing.T)      { emulatorLoginTest(t, redisLogin) }

// loginProof is a database type with a client that logs in.
type loginProof struct {
	d     databaseType
	image string
	port  int // public port, not used by another test (testDatabasePublic uses 20000 to 29999)
	// secret is the configuration of the login with this password.
	secret func(password string) string
	// login runs the client of the image against host:port with the password.
	login   func(ctx context.Context, image, host string, port int, password string) (stdout, all string, err error)
	want    string         // stdout of a login with the right password
	refused *regexp.Regexp // output of a login with a wrong password
}

var postgresqlLogin = loginProof{
	d:     postgresqlType,
	image: "postgres:18-alpine",
	port:  54329,
	secret: func(password string) string {
		return fmt.Sprintf(`  postgres_user                = "shopper"
  postgres_db                  = "shop"
  postgres_password_wo         = %q
  postgres_password_wo_version = 1
`, password)
	},
	login: func(ctx context.Context, image, host string, port int, password string) (string, string, error) {
		return dockerRun(ctx, []string{"PGPASSWORD=" + password}, image,
			"psql", "-h", host, "-p", strconv.Itoa(port), "-U", "shopper", "-d", "shop",
			"-tAc", "select current_user || '/' || current_database()")
	},
	want:    "shopper/shop",
	refused: regexp.MustCompile(`password authentication failed for user "shopper"`),
}

var redisLogin = loginProof{
	d:     redisType,
	image: "redis:7.4-alpine",
	port:  56379,
	secret: func(password string) string {
		return fmt.Sprintf(`  redis_password_wo         = %q
  redis_password_wo_version = 1
`, password)
	},
	login: func(ctx context.Context, image, host string, port int, password string) (string, string, error) {
		// redis-cli reads the password of the default user from REDISCLI_AUTH; some versions end
		// with 0 also after an error answer, so the output tells.
		stdout, all, err := dockerRun(ctx, []string{"REDISCLI_AUTH=" + password}, image,
			"redis-cli", "-h", host, "-p", strconv.Itoa(port), "ping")
		if err == nil && strings.TrimSpace(stdout) != "PONG" {
			err = fmt.Errorf("no PONG")
		}
		return stdout, all, err
	},
	want:    "PONG",
	refused: regexp.MustCompile(`WRONGPASS|NOAUTH`),
}

// accLoginTest runs the case against a real Coolify when the token has the deploy permission.
func accLoginTest(t *testing.T, p loginProof) {
	t.Helper()
	if os.Getenv("TF_ACC") != "" && os.Getenv(acctest.EnvTestDeploy) == "" {
		t.Skipf("starting a database needs a token with the deploy permission: set %s=1 for such a token", acctest.EnvTestDeploy)
	}
	tfresource.Test(t, testDatabaseLogin(t, p, true))
}

// emulatorLoginTest runs the case against the emulator, with a token that may deploy.
func emulatorLoginTest(t *testing.T, p loginProof) {
	t.Helper()
	emu := acctest.NewDestinationTestEmulator(t)
	emu.AllowDeploy()
	tfresource.UnitTest(t, testDatabaseLogin(t, p, false))
}

// testDatabaseLogin: a public database, started after its create, takes the login that Terraform
// set and refuses a wrong password; when it is no longer public, its port answers no more. onCoolify
// says whether a real Coolify runs the steps (only then the logins are checked).
func testDatabaseLogin(t *testing.T, p loginProof, onCoolify bool) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	password := tfacctest.RandomWithPrefix("tfacc-pw")
	config := func(public bool) string {
		return p.d.config(project, fmt.Sprintf("  image       = %q\n  is_public   = %t\n  public_port = %d\n", p.image, public, p.port)+
			p.secret(password)) + fmt.Sprintf(`
action "coolify_start" "test" {
  config {
    database_uuid = %[1]s.uuid
  }
}

# Starts the database after its create. (An action_trigger in the database itself is a cycle for
# Terraform when the database changes.)
resource "terraform_data" "start" {
  input = %[1]s.uuid
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_start.test]
    }
  }
}
`, p.d.addr())
	}
	login := func(ctx context.Context, password string) (string, string, error) {
		return p.login(ctx, p.image, acctest.ServerHost(t), p.port, password)
	}
	check := func(f func() error) tfresource.TestCheckFunc {
		return func(*terraform.State) error {
			if !onCoolify {
				return nil
			}
			return f()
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
		CheckDestroy:           testCheckDatabaseDestroyed(t, p.d.resource),
		Steps: []tfresource.TestStep{
			{
				Config: config(true),
				Check: check(func() error {
					// Coolify starts the proxy of the public port a moment after the database.
					var stdout string
					err := acctest.WaitFor(t.Context(), "login to the database", 3*time.Minute, func(ctx context.Context) error {
						out, all, err := login(ctx, password)
						if err != nil {
							return fmt.Errorf("%w: %s", err, strings.TrimSpace(all))
						}
						stdout = out
						return nil
					})
					if err != nil {
						return err
					}
					if got := strings.TrimSpace(stdout); got != p.want {
						return fmt.Errorf("the login answered %q, want %q", got, p.want)
					}
					_, all, err := login(t.Context(), "tfacc-wrong-password")
					if err == nil {
						return fmt.Errorf("a wrong password was accepted: %s", all)
					}
					if !p.refused.MatchString(all) {
						return fmt.Errorf("a wrong password failed, but not as refused (want %s): %s", p.refused, all)
					}
					return nil
				}),
			},
			{
				// Without the public port, the login from outside fails.
				Config: config(false),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(p.d.addr(), plancheck.ResourceActionUpdate)},
				},
				Check: check(func() error {
					return acctest.WaitFor(t.Context(), "closed public port", 3*time.Minute, func(ctx context.Context) error {
						if out, _, err := login(ctx, password); err == nil {
							return fmt.Errorf("the login still works: %s", strings.TrimSpace(out))
						}
						return nil
					})
				}),
			},
		},
	}
}

// dockerRun runs a command of the image on the network of this machine (docker run --rm --network
// host) with the environment variables, at most 2 minutes (a pull included). It returns stdout,
// stdout followed by stderr, and an error when the command fails.
func dockerRun(ctx context.Context, env []string, image string, command ...string) (string, string, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return "", "", fmt.Errorf("the login test needs docker: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	args := []string{"run", "--rm", "--network", "host"}
	for _, e := range env {
		name, _, _ := strings.Cut(e, "=")
		args = append(args, "-e", name) // the value comes from the environment, not the arguments
	}
	args = append(args, image)
	cmd := exec.CommandContext(ctx, "docker", append(args, command...)...)
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.String(), stdout.String() + stderr.String(), err
}
