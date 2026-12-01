package fakeapis

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// The host names that Coolify calls. One certificate covers all of them.
const (
	HostHetzner      = "api.hetzner.cloud"
	HostDigitalOcean = "api.digitalocean.com"
	HostVultr        = "api.vultr.com"
	HostHostinger    = "developers.hostinger.com"
	HostCloudflare   = "api.cloudflare.com"
)

// Hosts are the host names of the fakes, for the certificate and the compose extra_hosts.
var Hosts = []string{HostHetzner, HostDigitalOcean, HostVultr, HostHostinger, HostCloudflare}

// The default tokens. They are not secret: the fakes run only next to a throwaway Coolify.
const (
	DefaultCloudToken      = "fake-cloud-token"
	DefaultCloudflareToken = "fake-cloudflare-token"
	DefaultZone            = "example.com"
)

// Clouds are the clouds that the fake answers, as Coolify names them.
var Clouds = []string{"hetzner", "digitalocean", "vultr", "hostinger"}

// PoolServer is a real server that a new machine can become: a container on the coolify network with
// sshd and the Docker CLI. Dir is the directory that the container has as /root/.ssh.
type PoolServer struct {
	IP  string
	Dir string
}

// Config configures a Server. Empty values take the defaults above.
type Config struct {
	CloudToken      string // the token of every cloud
	CloudflareToken string
	Zone            string // the only Cloudflare zone
	Pool            []PoolServer
	// Boot is how long a new machine stays in the cloud's starting state before it runs.
	Boot time.Duration
	// Now is the clock (tests).
	Now func() time.Time
}

// Server is the state of all fakes. It is safe for concurrent use.
type Server struct {
	cfg Config

	mu       sync.Mutex
	keys     map[string][]map[string]any // SSH keys of each cloud, in the cloud's form
	machines []*machine
	free     []*PoolServer
	nextID   int64
	records  []map[string]any // Cloudflare DNS records
	unplaced int              // machines that got no pool server
}

// machine is a server that a cloud sold.
type machine struct {
	cloud    string
	id       any // int64, or string for Vultr
	name     string
	created  time.Time
	keys     []string // public keys in authorized_keys form
	pool     *PoolServer
	ipv4     string // "" when the machine has no IPv4
	ipv6     string // "" when the machine has no IPv6
	userData string
	gets     int // GETs of this machine; the IP shows from the first one (DigitalOcean, Vultr, Hostinger)
	fields   map[string]any
	backups  bool // Hetzner: Coolify called the enable_backup action
}

// New returns the fakes with the catalogs of Catalogs and the pool servers of cfg.
func New(cfg Config) *Server {
	if cfg.CloudToken == "" {
		cfg.CloudToken = DefaultCloudToken
	}
	if cfg.CloudflareToken == "" {
		cfg.CloudflareToken = DefaultCloudflareToken
	}
	if cfg.Zone == "" {
		cfg.Zone = DefaultZone
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	s := &Server{cfg: cfg, keys: map[string][]map[string]any{}, nextID: 9_000_000}
	for _, cloud := range Clouds {
		for _, k := range Catalogs["/"+cloud+"/ssh-keys"] {
			s.keys[cloud] = append(s.keys[cloud], copyMap(k))
		}
	}
	for i := range cfg.Pool {
		s.free = append(s.free, &cfg.Pool[i])
	}
	return s
}

// Handler answers the fake APIs, chosen by the Host of the request.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch host {
		case HostHetzner:
			if token != s.cfg.CloudToken {
				hetznerError(w, http.StatusUnauthorized, "unauthorized", "unable to authenticate", nil)
				return
			}
			s.hetzner(w, r)
		case HostDigitalOcean:
			if token != s.cfg.CloudToken {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"id": "Unauthorized", "message": "Unable to authenticate you"})
				return
			}
			s.digitalOcean(w, r)
		case HostVultr:
			if token != s.cfg.CloudToken {
				vultrError(w, http.StatusUnauthorized, "Invalid API token.")
				return
			}
			s.vultr(w, r)
		case HostHostinger:
			if token != s.cfg.CloudToken {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "Unauthenticated."})
				return
			}
			s.hostinger(w, r)
		case HostCloudflare:
			if token != s.cfg.CloudflareToken {
				cloudflareError(w, http.StatusUnauthorized, 1000, "Invalid API Token")
				return
			}
			s.cloudflare(w, r)
		default:
			http.Error(w, "unknown host "+host, http.StatusMisdirectedRequest)
		}
	})
}

// State is what the admin endpoint answers: what is left at the fakes.
type State struct {
	// Machines counts the machines of each cloud that were not deleted.
	Machines map[string]int `json:"machines"`
	// Records counts the Cloudflare DNS records.
	Records int `json:"records"`
	// PoolSize and PoolFree count the pool servers; Unplaced counts the machines that got none.
	PoolSize int `json:"pool_size"`
	PoolFree int `json:"pool_free"`
	Unplaced int `json:"unplaced"`
	// Details lists every machine and record, for the CI log.
	Details []string `json:"details"`
	// MachineList lists every machine with what Coolify asked the cloud for, so that a test can
	// check that a create field reached the cloud.
	MachineList []MachineState `json:"machine_list"`
}

// MachineState is a machine at a fake cloud. ID is the cloud's id as text.
type MachineState struct {
	Cloud string `json:"cloud"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	MachineOptions
}

// MachineOptions are the settings that Coolify asked the cloud for, besides the place, the image and
// the keys. Each is the zero value at the clouds that do not have it.
type MachineOptions struct {
	// Backups: Hetzner's enable_backup action after the create, Hostinger's setup.enable_backups.
	Backups bool `json:"backups"`
	// Monitoring: DigitalOcean's monitoring agent.
	Monitoring bool `json:"monitoring"`
	// Firewalls and Networks: the Hetzner firewall and network ids of the create.
	Firewalls []int64 `json:"firewalls,omitempty"`
	Networks  []int64 `json:"networks,omitempty"`
	// PostInstallScript: Hostinger's setup.post_install_script_id, 0 for none.
	PostInstallScript int64 `json:"post_install_script,omitempty"`
}

// options returns what Coolify asked the cloud for at the create of the machine.
func (m *machine) options() MachineOptions {
	var o MachineOptions
	switch m.cloud {
	case "hetzner":
		o.Backups = m.backups
		for _, f := range list(m.fields["firewalls"]) {
			o.Firewalls = append(o.Firewalls, int64Of(object(f)["firewall"]))
		}
		for _, n := range list(m.fields["networks"]) {
			o.Networks = append(o.Networks, int64Of(n))
		}
	case "digitalocean":
		o.Monitoring = boolOr(m.fields["monitoring"], false)
	case "hostinger":
		o.Backups = boolOr(m.fields["enable_backups"], false)
		o.PostInstallScript = int64Of(m.fields["post_install_script_id"])
	}
	return o
}

// State returns what is left at the fakes.
func (s *Server) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := State{Machines: map[string]int{}, Records: len(s.records), PoolSize: len(s.cfg.Pool), PoolFree: len(s.free), Unplaced: s.unplaced,
		Details: []string{}, MachineList: []MachineState{}}
	for _, cloud := range Clouds {
		st.Machines[cloud] = 0
	}
	for _, m := range s.machines {
		st.Machines[m.cloud]++
		server := "no pool server"
		if m.pool != nil {
			server = "pool server " + m.pool.IP
		}
		st.Details = append(st.Details, fmt.Sprintf("%s machine %v %q (%s, %s, %d keys)", m.cloud, m.id, m.name, m.status(s.cfg.Now(), s.cfg.Boot), server, len(m.keys)))
		st.MachineList = append(st.MachineList, MachineState{Cloud: m.cloud, ID: idString(m.id), Name: m.name, MachineOptions: m.options()})
	}
	for _, r := range s.records {
		st.Details = append(st.Details, fmt.Sprintf("cloudflare record %v %v %v", r["type"], r["name"], r["content"]))
	}
	return st
}

// AdminHandler answers GET /state with State as JSON. It is for CI only (not on the TLS port).
func (s *Server) AdminHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/state" {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, s.State())
	})
}

// running reports whether the machine runs: it has a pool server and its start is over.
func (m *machine) running(now time.Time, boot time.Duration) bool {
	return m.pool != nil && now.Sub(m.created) >= boot
}

// status is the machine's status in the cloud's words.
func (m *machine) status(now time.Time, boot time.Duration) string {
	running := m.running(now, boot)
	switch m.cloud {
	case "hetzner":
		return map[bool]string{false: "initializing", true: "running"}[running]
	case "digitalocean":
		return map[bool]string{false: "new", true: "active"}[running]
	case "vultr":
		return map[bool]string{false: "pending", true: "active"}[running]
	default:
		return map[bool]string{false: "installing", true: "running"}[running]
	}
}

// newMachine buys a machine with the public keys, takes a free pool server for it (with IPv4 only:
// the pool servers have no public IPv6) and writes the keys there. The caller holds s.mu.
func (s *Server) newMachine(cloud, name string, keys []string, ipv4, ipv6 bool, fields map[string]any) (*machine, error) {
	s.nextID++
	n := s.nextID
	m := &machine{cloud: cloud, id: n, name: name, created: s.cfg.Now(), keys: keys, fields: fields}
	if cloud == "vultr" {
		m.id = fmt.Sprintf("2a3b4c5d-0000-4000-8000-%012d", n)
	}
	if ipv4 && len(s.free) > 0 {
		m.pool = s.free[0]
		if err := writeAuthorizedKeys(m.pool.Dir, keys); err != nil {
			return nil, err
		}
		s.free = s.free[1:]
		m.ipv4 = m.pool.IP
	} else {
		s.unplaced++
		if ipv4 {
			// A documentation address (TEST-NET-2): the machine never runs, so Coolify never connects.
			m.ipv4 = fmt.Sprintf("198.51.100.%d", n%250+1)
		}
	}
	if ipv6 {
		m.ipv6 = fmt.Sprintf("2001:db8:%x::1", n%0xffff)
	}
	s.machines = append(s.machines, m)
	return m, nil
}

// addKeys adds public keys to a machine (Hostinger attaches them after the purchase). The caller
// holds s.mu.
func (s *Server) addKeys(m *machine, keys []string) error {
	for _, k := range keys {
		if !slices.Contains(m.keys, k) {
			m.keys = append(m.keys, k)
		}
	}
	if m.pool == nil {
		return nil
	}
	return writeAuthorizedKeys(m.pool.Dir, m.keys)
}

// findMachine returns the machine of the cloud with the id (the id of the URL), or nil.
func (s *Server) findMachine(cloud, id string) *machine {
	for _, m := range s.machines {
		if m.cloud == cloud && idString(m.id) == id {
			return m
		}
	}
	return nil
}

// deleteMachine removes the machine and gives its pool server back with an empty authorized_keys.
// The caller holds s.mu.
func (s *Server) deleteMachine(m *machine) error {
	s.machines = slices.DeleteFunc(s.machines, func(o *machine) bool { return o == m })
	if m.pool == nil {
		return nil
	}
	if err := writeAuthorizedKeys(m.pool.Dir, nil); err != nil {
		return err
	}
	s.free = append(s.free, m.pool)
	m.pool = nil
	return nil
}

// writeAuthorizedKeys replaces dir/authorized_keys (mode 0600, as sshd wants it for root).
func writeAuthorizedKeys(dir string, keys []string) error {
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('\n')
	}
	tmp, err := os.CreateTemp(dir, ".authorized_keys-")
	if err != nil {
		return err
	}
	_, err = tmp.WriteString(b.String())
	err = errors.Join(err, tmp.Chmod(0o600), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, "authorized_keys"))
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("writing the authorized_keys of the pool server: %w", err)
	}
	return nil
}

// cloudKey returns the SSH key of the cloud with the id, or nil.
func (s *Server) cloudKey(cloud string, id any) map[string]any {
	for _, k := range s.keys[cloud] {
		if idString(k["id"]) == idString(id) {
			return k
		}
	}
	return nil
}

// publicKeyOf returns the public key of a cloud's SSH key object.
func publicKeyOf(cloud string, key map[string]any) string {
	field := map[string]string{"hetzner": "public_key", "digitalocean": "public_key", "vultr": "ssh_key", "hostinger": "key"}[cloud]
	s, _ := key[field].(string)
	return strings.TrimSpace(s)
}

// keysOf returns the public keys of the cloud's SSH key ids, or the first id that the cloud does
// not have.
func (s *Server) keysOf(cloud string, ids []any) (keys []string, unknown any) {
	for _, id := range ids {
		k := s.cloudKey(cloud, id)
		if k == nil {
			return nil, id
		}
		keys = append(keys, publicKeyOf(cloud, k))
	}
	return keys, nil
}

// parsePublicKey parses an OpenSSH public key and returns its MD5 fingerprint ("aa:bb:...", as
// Hetzner and DigitalOcean show it and Coolify compares it).
func parsePublicKey(key string) (fingerprint string, err error) {
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(key))
	if err != nil {
		return "", err
	}
	return ssh.FingerprintLegacyMD5(pub), nil
}

// catalogHas reports whether a catalog (a key of Catalogs) has an item whose field is value.
func catalogHas(catalog, field string, value any) bool {
	return catalogItem(catalog, field, value) != nil
}

// catalogItem returns the item of a catalog whose field is value, or nil.
func catalogItem(catalog, field string, value any) map[string]any {
	if value == nil {
		return nil
	}
	for _, item := range Catalogs[catalog] {
		if idString(item[field]) == idString(value) {
			return item
		}
	}
	return nil
}

// idString is an id of a JSON body or a catalog as text: 1001, 1001.0 and "1001" are the same.
func idString(v any) string {
	switch v := v.(type) {
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case string:
		return v
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

// readBody decodes a JSON object body.
func readBody(r *http.Request) (map[string]any, error) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("invalid JSON body: %w", err)
	}
	if body == nil {
		return nil, errors.New("the body must be a JSON object")
	}
	return body, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func copyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

func object(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// int64Of returns the number v of a JSON body, or 0.
func int64Of(v any) int64 {
	switch v := v.(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	}
	return 0
}

// boolOr returns the boolean v, or def when v is not a boolean.
func boolOr(v any, def bool) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}

// randomHex returns n random bytes as hex (Cloudflare ids).
func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// pathParts splits the path after prefix into its parts; ok is false without the prefix.
func pathParts(path, prefix string) ([]string, bool) {
	rest, ok := strings.CutPrefix(path, prefix)
	if !ok {
		return nil, false
	}
	rest = strings.Trim(rest, "/")
	if rest == "" {
		return []string{}, true
	}
	return strings.Split(rest, "/"), true
}
