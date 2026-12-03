package emulator

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/common"
)

// emulatorCall sends a request as the provider does and returns the status and the answer.
func emulatorCall(t *testing.T, method, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, os.Getenv("COOLIFY_ENDPOINT")+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("COOLIFY_TOKEN"))
	req.Header.Set("User-Agent", "terraform-provider-coolify/test")
	req.Header.Set("X-Devkit-Run", DevkitRun)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(answer)
}

// TestServers_sshOptions: the answers of create_server, update_server and delete_server for the
// host key, is_terminal_enabled and remove_ssh_key (ServersController.php at v4.7.10).
func TestServers_sshOptions(t *testing.T) {
	f := New(t)
	f.ExpectRejections = true
	f.privateKeys["key"] = &emulatedPrivateKey{ID: 1, UUID: "key", PrivateKey: "private", Fingerprint: "f"}
	hostKey := emulatorTOFUHostKey
	hostKeyJSON, _ := json.Marshal(hostKey + " root@host")
	server := func(ip string) string {
		status, answer := emulatorCall(t, http.MethodPost, "/servers",
			`{"name":"server","ip":"`+ip+`","private_key_uuid":"key","ssh_host_key":`+string(hostKeyJSON)+`}`)
		if status != http.StatusCreated {
			t.Fatalf("create: %d %s", status, answer)
		}
		var out struct{ UUID string }
		_ = json.Unmarshal([]byte(answer), &out)
		return out.UUID
	}
	settings := func(uuid string) map[string]any {
		_, answer := emulatorCall(t, http.MethodGet, "/servers/"+uuid, "")
		var out struct{ Settings map[string]any }
		_ = json.Unmarshal([]byte(answer), &out)
		return out.Settings
	}

	uuid := server("192.0.2.20")
	if s := settings(uuid); s["ssh_host_key"] != hostKey || s["ssh_host_key_source"] != "manual" || s["is_terminal_enabled"] != true {
		t.Errorf("settings after create = %v", s)
	}
	if status, answer := emulatorCall(t, http.MethodPatch, "/servers/"+uuid, `{"is_terminal_enabled":false}`); status != http.StatusCreated {
		t.Errorf("update: %d %s", status, answer)
	}
	if s := settings(uuid); s["is_terminal_enabled"] != false || s["ssh_host_key"] != hostKey {
		t.Errorf("settings after the update = %v", s)
	}
	// A new port forgets the host key (Server.php#L200-L203).
	if status, answer := emulatorCall(t, http.MethodPatch, "/servers/"+uuid, `{"port":2222}`); status != http.StatusCreated {
		t.Errorf("update: %d %s", status, answer)
	}
	if s := settings(uuid); s["ssh_host_key"] != nil || s["ssh_host_key_source"] != nil {
		t.Errorf("settings after the new port = %v", s)
	}

	// An application with an additional destination on the server is a resource of it.
	other := server("192.0.2.21")
	for id, d := range f.destinations {
		if d.ServerUUID == other {
			f.applications["app"] = &emulatedApplication{UUID: "app", DestinationUUID: "none"}
			f.applicationDestinations = map[string][]string{"app": {id}}
		}
	}

	long, _ := json.Marshal(hostKey + " " + strings.Repeat("x", common.SSHHostKeyMaxCharacters))
	for _, c := range []struct{ method, path, body, want string }{
		{http.MethodPost, "/servers", `{"ip":"192.0.2.22","private_key_uuid":"key","ssh_host_key":"ssh-ed25519 AAAA"}`,
			`{"errors":{"ssh_host_key":["The SSH host key must contain public key lines (\"type base64\") or known_hosts lines."]},"message":"Validation failed."}`},
		{http.MethodPost, "/servers", `{"ip":"192.0.2.22","private_key_uuid":"key","ssh_host_key":` + string(long) + `}`,
			`{"errors":{"ssh_host_key":["The ssh host key field must not be greater than 16384 characters."]},"message":"Validation failed."}`},
		{http.MethodPost, "/servers", `{"ip":"192.0.2.22","private_key_uuid":"key","ssh_host_key":5}`,
			`{"errors":{"ssh_host_key":["The ssh host key field must be a string."]},"message":"Validation failed."}`},
		{http.MethodPatch, "/servers/" + uuid, `{"is_terminal_enabled":"yes"}`,
			`{"errors":{"is_terminal_enabled":["The is terminal enabled field must be true or false."]},"message":"Validation failed."}`},
		{http.MethodDelete, "/servers/" + uuid + "?remove_ssh_key=maybe", "", `{"message":"remove_ssh_key must be a boolean."}`},
		{http.MethodDelete, "/servers/" + other + "?remove_ssh_key=yes", "",
			`{"message":"Delete the resources of the server first, then delete the server with remove_ssh_key."}`},
	} {
		if status, answer := emulatorCall(t, c.method, c.path, c.body); status != http.StatusUnprocessableEntity || strings.TrimSpace(answer) != c.want {
			t.Errorf("%s %s %.60s: %d %s, want 422 %s", c.method, c.path, c.body, status, answer, c.want)
		}
	}

	// "1" is true. The other server uses the key, and this one has no pinned host key any more, so
	// they can be one machine: Coolify keeps the key.
	if status, answer := emulatorCall(t, http.MethodDelete, "/servers/"+uuid+"?remove_ssh_key=1", ""); status != http.StatusOK {
		t.Errorf("delete: %d %s", status, answer)
	}
	if got := f.SSHKeyRemoval(uuid); got != "kept_for_other_server" {
		t.Errorf("key removal = %q, want kept_for_other_server", got)
	}
}
