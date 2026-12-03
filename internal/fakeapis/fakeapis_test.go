package fakeapis_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/fakeapis"
	"golang.org/x/crypto/ssh"
)

// clock is a fake time that the tests move on.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// fake is a fakeapis.Server with pool servers in temporary directories.
type fake struct {
	t     *testing.T
	s     *fakeapis.Server
	clock *clock
	pool  []fakeapis.PoolServer
}

func newFake(t *testing.T, poolSize int) *fake {
	t.Helper()
	f := &fake{t: t, clock: &clock{now: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}}
	for i := range poolSize {
		f.pool = append(f.pool, fakeapis.PoolServer{IP: "172.30.0." + string(rune('1'+i)), Dir: t.TempDir()})
	}
	f.s = fakeapis.New(fakeapis.Config{Pool: f.pool, Boot: 5 * time.Second, Now: f.clock.Now})
	return f
}

// call sends a request with the token to the URL and decodes the JSON answer.
func (f *fake) call(method, url, token string, body any) (int, any) {
	f.t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			f.t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	r := httptest.NewRequest(method, url, reader)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	f.s.Handler().ServeHTTP(w, r)
	var out any
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			f.t.Fatalf("%s %s: answer is not JSON: %v: %s", method, url, err, w.Body.String())
		}
	}
	return w.Code, out
}

// ok calls with the cloud token and fails unless the status is want.
func (f *fake) ok(method, url string, body any, want int) map[string]any {
	f.t.Helper()
	token := fakeapis.DefaultCloudToken
	if strings.Contains(url, fakeapis.HostCloudflare) {
		token = fakeapis.DefaultCloudflareToken
	}
	status, out := f.call(method, url, token, body)
	if status != want {
		f.t.Fatalf("%s %s: status %d, want %d: %v", method, url, status, want, out)
	}
	m, _ := out.(map[string]any)
	return m
}

// authorizedKeys returns the authorized_keys of the first pool server.
func (f *fake) authorizedKeys() string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.pool[0].Dir, "authorized_keys"))
	if err != nil {
		f.t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(f.pool[0].Dir, "authorized_keys"))
	if err != nil || st.Mode().Perm() != 0o600 {
		f.t.Errorf("authorized_keys: mode %v (%v), want 0600", st.Mode().Perm(), err)
	}
	return string(b)
}

func newPublicKey(t *testing.T) (key, md5 string) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub))) + " tfacc", ssh.FingerprintLegacyMD5(sshPub)
}

func get(v any, path ...any) any {
	for _, p := range path {
		switch p := p.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[p]
		case int:
			l, _ := v.([]any)
			if p >= len(l) {
				return nil
			}
			v = l[p]
		}
	}
	return v
}

// TestAuth: every fake refuses another token in its own error shape, and takes its own token on the
// call that Coolify uses to check a new token.
func TestAuth(t *testing.T) {
	f := newFake(t, 0)
	for _, c := range []struct {
		url     string
		token   string
		refusal string // a field of the 401 answer
	}{
		{"https://api.hetzner.cloud/v1/servers", fakeapis.DefaultCloudToken, "error"},
		{"https://api.digitalocean.com/v2/account", fakeapis.DefaultCloudToken, "id"},
		{"https://api.vultr.com/v2/account", fakeapis.DefaultCloudToken, "error"},
		{"https://developers.hostinger.com/api/vps/v1/virtual-machines", fakeapis.DefaultCloudToken, "message"},
		{"https://api.cloudflare.com/client/v4/user/tokens/verify", fakeapis.DefaultCloudflareToken, "errors"},
	} {
		if status, out := f.call(http.MethodGet, c.url, "invalid-cloud-token", nil); status != http.StatusUnauthorized || get(out, c.refusal) == nil {
			t.Errorf("GET %s with another token: %d %v, want 401 with %q", c.url, status, out, c.refusal)
		}
		if status, out := f.call(http.MethodGet, c.url, "", nil); status != http.StatusUnauthorized {
			t.Errorf("GET %s without a token: %d %v, want 401", c.url, status, out)
		}
		if status, out := f.call(http.MethodGet, c.url, c.token, nil); status != http.StatusOK {
			t.Errorf("GET %s: %d %v, want 200", c.url, status, out)
		}
	}
	if status, _ := f.call(http.MethodGet, "https://api.cloudflare.com/client/v4/user/tokens/verify", fakeapis.DefaultCloudToken, nil); status != http.StatusUnauthorized {
		t.Errorf("Cloudflare took the cloud token: %d", status)
	}
	_, out := f.call(http.MethodGet, "https://api.cloudflare.com/client/v4/user/tokens/verify", fakeapis.DefaultCloudflareToken, nil)
	if get(out, "result", "status") != "active" || get(out, "success") != true {
		t.Errorf("token verify: %v, want an active token", out)
	}
}

// TestCatalogs: each cloud answers the lists of fakeapis.Catalogs in its own form, which Coolify
// passes through.
func TestCatalogs(t *testing.T) {
	f := newFake(t, 0)
	for _, c := range []struct {
		catalog, url string
		path         []any // the list in the answer
	}{
		{"/hetzner/locations", "https://api.hetzner.cloud/v1/locations?page=1&per_page=50", []any{"locations"}},
		{"/hetzner/server-types", "https://api.hetzner.cloud/v1/server_types?page=1&per_page=50", []any{"server_types"}},
		{"/hetzner/images", "https://api.hetzner.cloud/v1/images?type=system&page=1&per_page=50", []any{"images"}},
		{"/hetzner/ssh-keys", "https://api.hetzner.cloud/v1/ssh_keys?page=1&per_page=50", []any{"ssh_keys"}},
		{"/hetzner/firewalls", "https://api.hetzner.cloud/v1/firewalls", []any{"firewalls"}},
		{"/hetzner/networks", "https://api.hetzner.cloud/v1/networks", []any{"networks"}},
		{"/digitalocean/regions", "https://api.digitalocean.com/v2/regions?page=1&per_page=50", []any{"regions"}},
		{"/digitalocean/sizes", "https://api.digitalocean.com/v2/sizes", []any{"sizes"}},
		{"/digitalocean/images", "https://api.digitalocean.com/v2/images?type=distribution", []any{"images"}},
		{"/digitalocean/ssh-keys", "https://api.digitalocean.com/v2/account/keys", []any{"ssh_keys"}},
		{"/vultr/regions", "https://api.vultr.com/v2/regions?per_page=100", []any{"regions"}},
		{"/vultr/plans", "https://api.vultr.com/v2/plans", []any{"plans"}},
		{"/vultr/os", "https://api.vultr.com/v2/os", []any{"os"}},
		{"/vultr/ssh-keys", "https://api.vultr.com/v2/ssh-keys", []any{"ssh_keys"}},
		{"/hostinger/data-centers", "https://developers.hostinger.com/api/vps/v1/data-centers", nil},
		{"/hostinger/templates", "https://developers.hostinger.com/api/vps/v1/templates", nil},
		{"/hostinger/catalog", "https://developers.hostinger.com/api/billing/v1/catalog?category=VPS", nil},
		{"/hostinger/ssh-keys", "https://developers.hostinger.com/api/vps/v1/public-keys", []any{"data"}},
		{"/hostinger/post-install-scripts", "https://developers.hostinger.com/api/vps/v1/post-install-scripts", []any{"data"}},
	} {
		status, out := f.call(http.MethodGet, c.url, fakeapis.DefaultCloudToken, nil)
		want, err := json.Marshal(fakeapis.Catalogs[c.catalog])
		if err != nil {
			t.Fatal(err)
		}
		var wantList any
		if err := json.Unmarshal(want, &wantList); err != nil {
			t.Fatal(err)
		}
		if got := get(out, c.path...); status != http.StatusOK || !reflect.DeepEqual(got, wantList) {
			t.Errorf("GET %s: %d %v, want %v", c.url, status, got, wantList)
		}
	}
	// One page each, as Coolify reads it.
	if out := f.ok(http.MethodGet, "https://api.hetzner.cloud/v1/locations", nil, 200); get(out, "meta", "pagination", "next_page") != nil {
		t.Errorf("Hetzner next_page = %v, want null", get(out, "meta", "pagination", "next_page"))
	}
	if out := f.ok(http.MethodGet, "https://api.vultr.com/v2/regions", nil, 200); get(out, "meta", "links", "next") != "" {
		t.Errorf("Vultr next = %v, want empty", get(out, "meta", "links", "next"))
	}
}

// TestHetznerMachine: Coolify's create flow; the machine becomes the pool server with the keys,
// runs after the start, and a delete gives the server back with no keys.
func TestHetznerMachine(t *testing.T) {
	f := newFake(t, 1)
	key, md5 := newPublicKey(t)
	uploaded := f.ok(http.MethodPost, "https://api.hetzner.cloud/v1/ssh_keys", map[string]any{"name": "tfacc", "public_key": key}, http.StatusCreated)
	if got := get(uploaded, "ssh_key", "fingerprint"); got != md5 {
		t.Errorf("fingerprint %v, want %s", got, md5)
	}
	if status, out := f.call(http.MethodPost, "https://api.hetzner.cloud/v1/ssh_keys", fakeapis.DefaultCloudToken,
		map[string]any{"name": "again", "public_key": key}); status != http.StatusConflict || get(out, "error", "code") != "uniqueness_error" {
		t.Errorf("same key again: %d %v, want 409 uniqueness_error", status, out)
	}
	keyID := get(uploaded, "ssh_key", "id")
	created := f.ok(http.MethodPost, "https://api.hetzner.cloud/v1/servers", map[string]any{
		"name": "tfacc-one", "server_type": "cx23", "image": 161547269, "location": "nbg1", "start_after_create": true,
		"ssh_keys": []any{keyID, 1001}, "public_net": map[string]any{"enable_ipv4": true, "enable_ipv6": true}, "user_data": "#!/bin/sh",
	}, http.StatusCreated)
	server := get(created, "server")
	if get(server, "status") != "initializing" || get(server, "public_net", "ipv4", "ip") != f.pool[0].IP {
		t.Errorf("created server %v, want initializing with the pool address", server)
	}
	if got := get(server, "public_net", "ipv6", "ip"); !strings.HasSuffix(strOf(got), "::/64") {
		t.Errorf("ipv6 %v, want a /64 network", got)
	}
	if got := f.authorizedKeys(); !strings.Contains(got, key+"\n") || !strings.Contains(got, "ops@laptop") {
		t.Errorf("authorized_keys = %q, want the uploaded key and key 1001", got)
	}
	url := "https://api.hetzner.cloud/v1/servers/" + idOf(get(server, "id"))
	f.clock.add(5 * time.Second)
	if got := get(f.ok(http.MethodGet, url, nil, 200), "server", "status"); got != "running" {
		t.Errorf("status after the start %v, want running", got)
	}
	f.ok(http.MethodPost, url+"/actions/enable_backup", nil, http.StatusCreated)
	if st := f.s.State(); st.Machines["hetzner"] != 1 || st.PoolFree != 0 {
		t.Errorf("state %+v, want 1 Hetzner machine and no free pool server", st)
	}
	f.ok(http.MethodDelete, url, nil, http.StatusOK)
	if got := f.authorizedKeys(); got != "" {
		t.Errorf("authorized_keys after the delete = %q, want empty", got)
	}
	if status, out := f.call(http.MethodGet, url, fakeapis.DefaultCloudToken, nil); status != http.StatusNotFound || get(out, "error", "code") != "not_found" {
		t.Errorf("GET of a deleted server: %d %v, want 404 not_found", status, out)
	}
	if st := f.s.State(); st.Machines["hetzner"] != 0 || st.PoolFree != 1 {
		t.Errorf("state %+v, want no machine and the pool server free", st)
	}
}

func idOf(v any) string {
	if n, ok := v.(float64); ok {
		return strconv.FormatInt(int64(n), 10)
	}
	s, _ := v.(string)
	return s
}

func listLen(v any) int {
	l, _ := v.([]any)
	return len(l)
}

func strOf(v any) string {
	s, _ := v.(string)
	return s
}

// TestRefusals: a create with a value that the cloud does not have is refused, and nothing is sold.
func TestRefusals(t *testing.T) {
	f := newFake(t, 1)
	for _, c := range []struct {
		url   string
		body  map[string]any
		want  int
		field []any // where the answer names the refusal
		value any
	}{
		{"https://api.hetzner.cloud/v1/servers", map[string]any{"name": "x", "server_type": "cx23", "image": 161547269, "location": "xyz1"},
			422, []any{"error", "details", "fields", 0, "name"}, "location"},
		{"https://api.hetzner.cloud/v1/servers", map[string]any{"name": "x", "server_type": "cpx11", "image": 161547269, "location": "nbg1"},
			422, []any{"error", "details", "fields", 0, "name"}, "server_type"},
		{"https://api.hetzner.cloud/v1/servers", map[string]any{"name": "x", "server_type": "cx23", "image": 161547269, "location": "nbg1", "ssh_keys": []any{42}},
			422, []any{"error", "details", "fields", 0, "name"}, "ssh_keys"},
		{"https://api.digitalocean.com/v2/droplets", map[string]any{"name": "x", "region": "xyz1", "size": "s-1vcpu-1gb", "image": "ubuntu-24-04-x64"},
			422, []any{"id"}, "unprocessable_entity"},
		{"https://api.vultr.com/v2/instances", map[string]any{"region": "fra", "plan": "vc2-1c-2gb", "os_id": 2284},
			400, []any{"error"}, "Plan is not available in the selected region."},
		{"https://developers.hostinger.com/api/vps/v1/virtual-machines", map[string]any{"item_id": "hostingercom-vps-kvm9-usd-1m",
			"setup": map[string]any{"data_center_id": 9, "template_id": 1077}}, 422, []any{"message"}, "The given data was invalid."},
	} {
		status, out := f.call(http.MethodPost, c.url, fakeapis.DefaultCloudToken, c.body)
		if status != c.want || get(out, c.field...) != c.value {
			t.Errorf("POST %s %v: %d %v, want %d with %v", c.url, c.body, status, out, c.want, c.value)
		}
	}
	if st := f.s.State(); st.Machines["hetzner"]+st.Machines["digitalocean"]+st.Machines["vultr"]+st.Machines["hostinger"] != 0 || st.PoolFree != 1 {
		t.Errorf("state %+v, want nothing sold", st)
	}
}

// TestDigitalOceanMachine: the create answer has no address; the first GET has the pool address;
// a delete answers 204.
func TestDigitalOceanMachine(t *testing.T) {
	f := newFake(t, 1)
	key, md5 := newPublicKey(t)
	uploaded := f.ok(http.MethodPost, "https://api.digitalocean.com/v2/account/keys", map[string]any{"name": "tfacc", "public_key": key}, http.StatusCreated)
	if get(uploaded, "ssh_key", "fingerprint") != md5 {
		t.Errorf("uploaded %v, want fingerprint %s", uploaded, md5)
	}
	created := f.ok(http.MethodPost, "https://api.digitalocean.com/v2/droplets", map[string]any{
		"name": "tfacc-do", "region": "fra1", "size": "s-1vcpu-1gb", "image": "ubuntu-24-04-x64",
		"ssh_keys": []any{get(uploaded, "ssh_key", "id")}, "ipv6": false, "monitoring": false,
	}, http.StatusAccepted)
	if got := get(created, "droplet", "networks", "v4"); listLen(got) != 0 || get(created, "droplet", "status") != "new" {
		t.Errorf("created droplet %v, want status new without addresses", created)
	}
	url := "https://api.digitalocean.com/v2/droplets/" + idOf(get(created, "droplet", "id"))
	got := f.ok(http.MethodGet, url, nil, 200)
	if get(got, "droplet", "networks", "v4", 0, "ip_address") != f.pool[0].IP || get(got, "droplet", "networks", "v4", 0, "type") != "public" {
		t.Errorf("droplet %v, want the public pool address", got)
	}
	f.clock.add(5 * time.Second)
	if got := get(f.ok(http.MethodGet, url, nil, 200), "droplet", "status"); got != "active" {
		t.Errorf("status %v, want active", got)
	}
	if got := f.authorizedKeys(); got != key+"\n" {
		t.Errorf("authorized_keys = %q, want the key", got)
	}
	f.ok(http.MethodDelete, url, nil, http.StatusNoContent)
	if status, _ := f.call(http.MethodGet, url, fakeapis.DefaultCloudToken, nil); status != http.StatusNotFound {
		t.Errorf("GET of a deleted droplet: %d, want 404", status)
	}
}

// TestVultrMachine: user_data is base64; the create answer has 0.0.0.0, the first GET the pool
// address; the keys are ids of the account's keys.
func TestVultrMachine(t *testing.T) {
	f := newFake(t, 1)
	key, _ := newPublicKey(t)
	uploaded := f.ok(http.MethodPost, "https://api.vultr.com/v2/ssh-keys", map[string]any{"name": "tfacc", "ssh_key": key}, http.StatusCreated)
	created := f.ok(http.MethodPost, "https://api.vultr.com/v2/instances", map[string]any{
		"region": "fra", "plan": "vc2-1c-1gb", "os_id": 2284, "label": "tfacc-vultr", "hostname": "tfacc-vultr",
		"sshkey_id": []any{get(uploaded, "ssh_key", "id")}, "enable_ipv6": false, "disable_public_ipv4": false,
		"user_data": base64.StdEncoding.EncodeToString([]byte("#!/bin/sh\necho one")),
	}, http.StatusAccepted)
	if get(created, "instance", "main_ip") != "0.0.0.0" || get(created, "instance", "status") != "pending" {
		t.Errorf("created instance %v, want pending with 0.0.0.0", created)
	}
	url := "https://api.vultr.com/v2/instances/" + idOf(get(created, "instance", "id"))
	if got := f.ok(http.MethodGet, url, nil, 200); get(got, "instance", "main_ip") != f.pool[0].IP || get(got, "instance", "v6_main_ip") != "::" {
		t.Errorf("instance %v, want the pool address and no IPv6", got)
	}
	f.clock.add(5 * time.Second)
	if got := f.ok(http.MethodGet, url, nil, 200); get(got, "instance", "status") != "active" || get(got, "instance", "power_status") != "running" {
		t.Errorf("instance %v, want active and running", got)
	}
	f.ok(http.MethodDelete, url, nil, http.StatusNoContent)
	if f.authorizedKeys() != "" {
		t.Error("authorized_keys not empty after the delete")
	}
}

// TestHostingerMachine: the purchase takes the key of the setup, attach adds the account's keys;
// the first GET has the address; Hostinger has no delete.
func TestHostingerMachine(t *testing.T) {
	f := newFake(t, 1)
	key, _ := newPublicKey(t)
	if status, out := f.call(http.MethodGet, "https://developers.hostinger.com/api/vps/v1/virtual-machines", fakeapis.DefaultCloudToken, nil); status != 200 || listLen(out) != 0 {
		t.Fatalf("virtual machines before: %d %v, want an empty list", status, out)
	}
	bought := f.ok(http.MethodPost, "https://developers.hostinger.com/api/vps/v1/virtual-machines", map[string]any{
		"item_id": "hostingercom-vps-kvm1-usd-1m",
		"setup":   map[string]any{"data_center_id": 9, "template_id": 1077, "enable_backups": false, "public_key": map[string]any{"name": "tfacc", "key": key}},
	}, http.StatusOK)
	id := idOf(get(bought, "virtual_machine", "id"))
	if get(bought, "virtual_machine", "state") != "installing" || listLen(get(bought, "virtual_machine", "ipv4")) != 0 {
		t.Errorf("bought %v, want installing without an address", bought)
	}
	f.ok(http.MethodPost, "https://developers.hostinger.com/api/vps/v1/public-keys/attach/"+id, map[string]any{"ids": []any{325}}, http.StatusOK)
	if got := f.authorizedKeys(); !strings.Contains(got, key+"\n") || !strings.Contains(got, "ops@laptop") {
		t.Errorf("authorized_keys = %q, want the setup key and key 325", got)
	}
	f.clock.add(5 * time.Second)
	status, vm := f.call(http.MethodGet, "https://developers.hostinger.com/api/vps/v1/virtual-machines/"+id, fakeapis.DefaultCloudToken, nil)
	if status != 200 || get(vm, "state") != "running" || get(vm, "ipv4", 0, "address") != f.pool[0].IP {
		t.Errorf("virtual machine %d %v, want running with the pool address", status, vm)
	}
	if status, _ := f.call(http.MethodPost, "https://developers.hostinger.com/api/vps/v1/public-keys/attach/"+id, fakeapis.DefaultCloudToken,
		map[string]any{"ids": []any{999}}); status != http.StatusUnprocessableEntity {
		t.Errorf("attach of an unknown key: %d, want 422", status)
	}
}

// TestMachineOptions: the admin state shows what Coolify asked each cloud for: Hetzner's backups
// (the action after the create), firewalls and networks, DigitalOcean's monitoring, Hostinger's
// backups and post-install script; a machine without them shows none.
func TestMachineOptions(t *testing.T) {
	f := newFake(t, 0)
	key, _ := newPublicKey(t)
	hetzner := f.ok(http.MethodPost, "https://api.hetzner.cloud/v1/servers", map[string]any{
		"name": "tfacc-hetzner", "server_type": "cx23", "image": 161547269, "location": "nbg1",
		"firewalls": []any{map[string]any{"firewall": 2001}}, "networks": []any{3001},
	}, http.StatusCreated)
	hetznerID := idOf(get(hetzner, "server", "id"))
	f.ok(http.MethodPost, "https://api.hetzner.cloud/v1/servers/"+hetznerID+"/actions/enable_backup", nil, http.StatusCreated)
	f.ok(http.MethodPost, "https://api.hetzner.cloud/v1/servers", map[string]any{
		"name": "tfacc-plain", "server_type": "cx23", "image": 161547269, "location": "nbg1",
	}, http.StatusCreated)
	droplet := f.ok(http.MethodPost, "https://api.digitalocean.com/v2/droplets", map[string]any{
		"name": "tfacc-do", "region": "fra1", "size": "s-1vcpu-1gb", "image": "ubuntu-24-04-x64", "monitoring": true,
	}, http.StatusAccepted)
	vm := f.ok(http.MethodPost, "https://developers.hostinger.com/api/vps/v1/virtual-machines", map[string]any{
		"item_id": "hostingercom-vps-kvm1-usd-1m",
		"setup": map[string]any{"data_center_id": 9, "template_id": 1077, "enable_backups": true, "post_install_script_id": 501,
			"public_key": map[string]any{"name": "tfacc", "key": key}},
	}, http.StatusOK)
	want := []fakeapis.MachineState{
		{Cloud: "hetzner", ID: hetznerID, Name: "tfacc-hetzner", MachineOptions: fakeapis.MachineOptions{Backups: true, Firewalls: []int64{2001}, Networks: []int64{3001}}},
		{Cloud: "hetzner", Name: "tfacc-plain"},
		{Cloud: "digitalocean", ID: idOf(get(droplet, "droplet", "id")), Name: "tfacc-do", MachineOptions: fakeapis.MachineOptions{Monitoring: true}},
		{Cloud: "hostinger", ID: idOf(get(vm, "virtual_machine", "id")), MachineOptions: fakeapis.MachineOptions{Backups: true, PostInstallScript: 501}},
	}
	got := f.s.State().MachineList
	if len(got) == len(want) {
		want[1].ID = got[1].ID
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("machine list\n%+v\nwant\n%+v", got, want)
	}
}

// TestPoolExhausted: without a free pool server a machine gets a documentation address and never
// runs, so Coolify never connects to it.
func TestPoolExhausted(t *testing.T) {
	f := newFake(t, 0)
	created := f.ok(http.MethodPost, "https://api.hetzner.cloud/v1/servers", map[string]any{
		"name": "tfacc", "server_type": "cx23", "image": 161547269, "location": "nbg1", "public_net": map[string]any{"enable_ipv4": true, "enable_ipv6": false},
	}, http.StatusCreated)
	f.clock.add(time.Hour)
	got := f.ok(http.MethodGet, "https://api.hetzner.cloud/v1/servers/"+idOf(get(created, "server", "id")), nil, 200)
	if get(got, "server", "status") != "initializing" || !strings.HasPrefix(strOf(get(got, "server", "public_net", "ipv4", "ip")), "198.51.100.") ||
		get(got, "server", "public_net", "ipv6") != nil {
		t.Errorf("server %v, want initializing at a TEST-NET-2 address without IPv6", got)
	}
	if st := f.s.State(); st.Unplaced != 1 || st.Machines["hetzner"] != 1 {
		t.Errorf("state %+v, want 1 unplaced machine", st)
	}
}

// TestCloudflare: the token check, the zone list and the records as Coolify uses them.
func TestCloudflare(t *testing.T) {
	f := newFake(t, 0)
	base := "https://api.cloudflare.com/client/v4"
	zones := f.ok(http.MethodGet, base+"/zones?per_page=1", nil, 200)
	zoneID, _ := get(zones, "result", 0, "id").(string)
	if zoneID == "" || get(zones, "result", 0, "name") != "example.com" || get(zones, "result_info", "total_pages") != float64(1) ||
		get(zones, "result", 0, "account", "id") == nil {
		t.Fatalf("zones %v, want example.com on one page", zones)
	}
	accountID := strOf(get(zones, "result", 0, "account", "id"))
	f.ok(http.MethodGet, base+"/accounts/"+accountID+"/cfd_tunnel?per_page=1&is_deleted=false", nil, 200)
	records := base + "/zones/" + zoneID + "/dns_records"
	if got := f.ok(http.MethodGet, records+"?per_page=1", nil, 200); listLen(get(got, "result")) != 0 {
		t.Errorf("records at the start: %v, want none", got)
	}
	created := f.ok(http.MethodPost, records, map[string]any{"type": "A", "name": "TFACC-x.example.com", "content": "203.0.113.10", "ttl": 1,
		"proxied": false, "comment": "Managed by Coolify (record abc)"}, 200)
	id, _ := get(created, "result", "id").(string)
	if id == "" || get(created, "result", "name") != "tfacc-x.example.com" || get(created, "success") != true {
		t.Fatalf("created %v, want a record id and the lower-case name", created)
	}
	f.ok(http.MethodPost, records, map[string]any{"type": "AAAA", "name": "tfacc-x.example.com", "content": "2001:db8::10"}, 200)
	for query, want := range map[string]int{
		"?type=A&name=tfacc-x.example.com&per_page=100": 1, "?name=tfacc-x.example.com&per_page=100": 2,
		"?type=CNAME&name=tfacc-x.example.com": 0, "?name=other.example.com": 0, "?name=*.example.com": 0,
	} {
		if got := f.ok(http.MethodGet, records+query, nil, 200); listLen(get(got, "result")) != want {
			t.Errorf("GET records%s: %v, want %d", query, got, want)
		}
	}
	if got := f.ok(http.MethodGet, records+"/"+id, nil, 200); get(got, "result", "comment") != "Managed by Coolify (record abc)" {
		t.Errorf("record %v, want the comment", got)
	}
	if got := f.ok(http.MethodPatch, records+"/"+id, map[string]any{"content": "203.0.113.11"}, 200); get(got, "result", "content") != "203.0.113.11" ||
		get(got, "result", "type") != "A" {
		t.Errorf("patched %v, want the new content", got)
	}
	f.ok(http.MethodDelete, records+"/"+id, nil, 200)
	f.ok(http.MethodGet, records+"/"+id, nil, http.StatusNotFound)
	f.ok(http.MethodDelete, records+"/"+id, nil, http.StatusNotFound)
	f.ok(http.MethodPost, records, map[string]any{"type": "A", "name": "x.other.com", "content": "203.0.113.10"}, http.StatusBadRequest)
	f.ok(http.MethodPost, records, map[string]any{"type": "A", "name": "x.example.com", "content": "2001:db8::1"}, http.StatusBadRequest)
	f.ok(http.MethodPost, records, map[string]any{"type": "MX", "name": "x.example.com", "content": "203.0.113.10"}, http.StatusBadRequest)
	f.ok(http.MethodGet, base+"/zones/0000/dns_records", nil, http.StatusNotFound)
	if st := f.s.State(); st.Records != 1 {
		t.Errorf("state %+v, want 1 record left", st)
	}
}

// TestAdminHandler: GET /state is the State as JSON; nothing else is answered.
func TestAdminHandler(t *testing.T) {
	f := newFake(t, 2)
	w := httptest.NewRecorder()
	f.s.AdminHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://fake:8080/state", nil))
	var st fakeapis.State
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || w.Code != 200 || st.PoolSize != 2 || st.PoolFree != 2 || st.Machines["vultr"] != 0 {
		t.Errorf("GET /state: %d %s (%v)", w.Code, w.Body.String(), err)
	}
	w = httptest.NewRecorder()
	f.s.AdminHandler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "http://fake:8080/state", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("POST /state: %d, want 404", w.Code)
	}
}

// TestWriteCertificates: a client that trusts ca.pem reaches the fakes over TLS at every host name.
func TestWriteCertificates(t *testing.T) {
	dir := t.TempDir()
	if err := fakeapis.WriteCertificates(dir); err != nil {
		t.Fatal(err)
	}
	cert, err := tls.LoadX509KeyPair(filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	caPEM, err := os.ReadFile(filepath.Join(dir, "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		t.Fatal("ca.pem has no certificate")
	}
	srv := httptest.NewUnstartedServer(newFake(t, 0).s.Handler())
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	defer srv.Close()
	for _, host := range fakeapis.Hosts {
		c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: host, MinVersion: tls.VersionTLS12}}}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/", nil)
		req.Host = host
		resp, err := c.Do(req)
		if err != nil {
			t.Errorf("%s: %v", host, err)
			continue
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without a token: %d, want 401", host, resp.StatusCode)
		}
	}
	if st, err := os.Stat(filepath.Join(dir, "key.pem")); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("key.pem mode %v (%v), want 0600", st.Mode().Perm(), err)
	}
}
