package acctest

import (
	"os"
	"strings"
	"sync"
	"testing"
)

// EnvTestPrivileged splits the acceptance tests between the CI groups so that each test runs once
// per Coolify version. "skip": the tests that need more than the documented token (Privileged)
// skip, because the group with every permission runs them. "only": every other test skips (that
// group). Unset (a local run): every test runs as far as the token allows.
const EnvTestPrivileged = "COOLIFY_TEST_PRIVILEGED"

// privileged holds the names of the top-level tests that called Privileged.
var privileged sync.Map

// Privileged marks the test as one that needs more than the documented token (read, write,
// delete): deploy, read:sensitive, write:sensitive, a proof setup or bought cloud machines. Call
// it before tfresource.Test (PreCheck reads the mark). With EnvTestPrivileged=skip it skips.
func Privileged(t *testing.T) {
	t.Helper()
	privileged.Store(topLevel(t), true)
	if os.Getenv("TF_ACC") != "" && os.Getenv(EnvTestPrivileged) == "skip" {
		t.Skip("needs more permissions than the documented token: the CI group full runs it")
	}
}

// skipUnprivileged skips a test that did not call Privileged when EnvTestPrivileged=only.
func skipUnprivileged(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" || os.Getenv(EnvTestPrivileged) != "only" {
		return
	}
	if _, ok := privileged.Load(topLevel(t)); !ok {
		t.Skip("needs only the documented token: the other CI groups run it")
	}
}

func topLevel(t *testing.T) string {
	name, _, _ := strings.Cut(t.Name(), "/")
	return name
}
