package emulator

import (
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// DNS records copy app/Http/Controllers/Api/DnsController.php and the services it calls
// (app/Services/Dns/ResourceDnsRecords.php, CloudflareDnsProvider.php,
// ManagedDnsRecordCleanup.php) of Coolify v4.7.10. Cloudflare is emulated too: its records by
// hostname, with Coolify's ownership comment on the records that Coolify created. Every server has
// the public addresses of SetPublicAddresses (none by default). Coolify releases the records of a
// removed domain or a deleted resource in the background; the emulator does it before each DNS or
// integration token request (releaseStaleDNSRecords).

type emulatedDNSRecord struct {
	UUID, Hostname, Type, Content, TokenUUID, Zone, ProviderID string
	Owned                                                      bool
	Refs                                                       []string // parents that use it, e.g. "applications/<uuid>"
}

type emulatedCloudflareRecord struct {
	ID, Type, Content, Comment string
}

const noPublicAddressMessage = "The server has no public IP address; add the DNS record manually."

// SetPublicAddresses sets the public IP addresses of every server (IPv4 first), which DNS records
// point to. Without them, creating a record fails as on a server without a public IP.
func (f *Emulator) SetPublicAddresses(addresses ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.publicAddresses = addresses
}

// AddCloudflareRecord adds a record at Cloudflare that Coolify did not create (e.g. an old server's).
func (f *Emulator) AddCloudflareRecord(hostname, content string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cloudflareRecord(hostname, content, "")
}

// CloudflareRecords returns the values of the records of the hostname at Cloudflare.
func (f *Emulator) CloudflareRecords(hostname string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, rec := range f.cloudflareRecords[hostname] {
		out = append(out, rec.Content)
	}
	return out
}

func (f *Emulator) cloudflareRecord(hostname, content, comment string) *emulatedCloudflareRecord {
	if f.cloudflareRecords == nil {
		f.cloudflareRecords = map[string][]*emulatedCloudflareRecord{}
	}
	rec := &emulatedCloudflareRecord{ID: emulatorUUID(), Type: dnsRecordType(content), Content: content, Comment: comment}
	f.cloudflareRecords[hostname] = append(f.cloudflareRecords[hostname], rec)
	return rec
}

// ownershipComment is the comment that marks a record that Coolify created (ManagedDnsRecord::ownershipComment()).
func ownershipComment(uuid string) string { return "Managed by Coolify emulator/" + uuid }

func dnsRecordType(content string) string {
	if addr, err := netip.ParseAddr(content); err == nil && addr.Is6() {
		return "AAAA"
	}
	return "A"
}

// sameAddress copies DnsRecordHints::sameAddress(): IP addresses compare in binary form.
func sameAddress(a, b string) bool {
	x, errA := netip.ParseAddr(strings.TrimSpace(a))
	y, errB := netip.ParseAddr(strings.TrimSpace(b))
	if errA == nil && errB == nil {
		return x == y
	}
	return a == b
}

func normalizeHostname(hostname string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(hostname), "."))
}

// dnsHostnames copies ResourceDnsRecords::hostnameUsers(): the hosts of the application's domains,
// or of the URLs of the service's containers. ok is false when the parent does not exist.
func (f *Emulator) dnsHostnames(kind, uuid string) (hostnames []string, ok bool) {
	var urls []string
	switch kind {
	case "applications":
		a, found := f.applications[uuid]
		if !found {
			return nil, false
		}
		urls = append(urls, stringOrEmpty(a.Fields["fqdn"]))
	default:
		s, found := f.services[uuid]
		if !found {
			return nil, false
		}
		for _, fqdn := range s.Applications {
			if fqdn != nil {
				urls = append(urls, *fqdn)
			}
		}
	}
	for _, list := range urls {
		for raw := range strings.SplitSeq(list, ",") {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			if !strings.Contains(raw, "://") {
				raw = "http://" + raw
			}
			if u, err := url.Parse(raw); err == nil && u.Hostname() != "" && !slices.Contains(hostnames, normalizeHostname(u.Hostname())) {
				hostnames = append(hostnames, normalizeHostname(u.Hostname()))
			}
		}
	}
	slices.Sort(hostnames)
	return hostnames, true
}

// publicDNSAddresses copies ServerDnsAddresses::publicAddresses(): private, loopback, link-local,
// CGNAT and multicast addresses are never published.
func (f *Emulator) publicDNSAddresses() []string {
	var out []string
	cgnat := netip.MustParsePrefix("100.64.0.0/10")
	for _, a := range f.publicAddresses {
		addr, err := netip.ParseAddr(a)
		if err != nil || addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsMulticast() ||
			addr.IsUnspecified() || cgnat.Contains(addr) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// dnsZones copies CloudflareDnsProvider::findZones(): the zones of the team's Cloudflare tokens that
// contain the hostname, only the longest ones.
func (f *Emulator) dnsZones(hostname string) (tokens []*emulatedIntegrationToken, zones []string) {
	longest := 0
	for _, uuid := range sortedKeys(f.integrationTokens) {
		t := f.integrationTokens[uuid]
		if t.Provider != "cloudflare" {
			continue
		}
		for _, z := range t.Zones {
			if hostname != z && !strings.HasSuffix(hostname, "."+z) {
				continue
			}
			if len(z) > longest {
				longest, tokens, zones = len(z), nil, nil
			}
			if len(z) == longest {
				tokens, zones = append(tokens, t), append(zones, z)
			}
		}
	}
	return tokens, zones
}

func dnsRecordJSON(rec *emulatedDNSRecord) map[string]any {
	return map[string]any{"uuid": rec.UUID, "hostname": rec.Hostname, "type": rec.Type, "address": rec.Content,
		"owned": rec.Owned, "integration_token_uuid": rec.TokenUUID}
}

var emulatorDNSRoute = regexp.MustCompile(`^/(applications|services)/([^/]+)/dns(?:/([^/]+))?$`)

// routeDNS handles /dns/zones and the DNS routes of applications and services. It reports false
// for other paths.
func (f *Emulator) routeDNS(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	if path == "/dns/zones" && r.Method == http.MethodGet {
		f.releaseStaleDNSRecords()
		f.listDNSZones(w)
		return true
	}
	m := emulatorDNSRoute.FindStringSubmatch(path)
	if m == nil {
		return false
	}
	f.releaseStaleDNSRecords()
	kind, uuid, item := m[1], m[2], m[3]
	hostnames, ok := f.dnsHostnames(kind, uuid)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": map[string]string{"applications": "Application", "services": "Service"}[kind] + " not found."})
		return true
	}
	switch {
	case item == "" && r.Method == http.MethodGet:
		f.dnsStatus(w, hostnames)
	case item == "" && r.Method == http.MethodPost:
		f.changeDNSRecord(w, r, kind+"/"+uuid, hostnames, body, false)
	case item == "replace" && r.Method == http.MethodPost:
		f.changeDNSRecord(w, r, kind+"/"+uuid, hostnames, body, true)
	case item != "" && r.Method == http.MethodDelete:
		f.releaseDNSRecord(w, kind+"/"+uuid, hostnames, item)
	default:
		f.t.Errorf("Coolify emulator: unexpected request %s %s", r.Method, r.URL.Path)
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Not found."})
	}
	return true
}

// dnsStatus copies ResourceDnsRecords::status().
func (f *Emulator) dnsStatus(w http.ResponseWriter, hostnames []string) {
	addresses := f.publicDNSAddresses()
	var defaultAddress any
	if len(addresses) > 0 {
		defaultAddress = addresses[0]
	}
	entries := []map[string]any{}
	for _, h := range hostnames {
		providers := []map[string]any{}
		tokens, zones := f.dnsZones(h)
		for i, t := range tokens {
			providers = append(providers, map[string]any{"integration_token_uuid": t.UUID, "integration_token_name": t.Name, "zone": zones[i],
				"automatic_dns": t.Metadata["automatic_dns"] != false, "proxied_dns": t.Metadata["proxied_dns"] == true})
		}
		records := []map[string]any{}
		for _, uuid := range sortedKeys(f.dnsRecords) {
			if rec := f.dnsRecords[uuid]; rec.Hostname == h {
				records = append(records, dnsRecordJSON(rec))
			}
		}
		entries = append(entries, map[string]any{"hostname": h, "providers": providers, "records": records})
	}
	if addresses == nil {
		addresses = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"default_address": defaultAddress, "public_addresses": addresses, "hostnames": entries})
}

// changeDNSRecord copies create() and replace() of DnsController with ResourceDnsRecords::prepare()
// and CloudflareDnsProvider::createRecordLocked() / replaceRecordLocked().
func (f *Emulator) changeDNSRecord(w http.ResponseWriter, r *http.Request, parent string, hostnames []string, body []byte, replacing bool) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	required := []string{"hostname"}
	allowed := []string{"hostname", "integration_token_uuid", "address"}
	if replacing {
		required = append(required, "record_id", "current")
		allowed = append(allowed, "record_id", "current")
	}
	for _, field := range allowed {
		v, sent := input[field]
		switch {
		case v == nil && slices.Contains(required, field):
			errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field is required.")
		case !sent || v == nil:
		default:
			if s, ok := v.(string); !ok {
				errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field must be a string.")
			} else if field == "hostname" && len([]rune(s)) > 255 {
				errs.add(field, "The hostname field must not be greater than 255 characters.")
			}
		}
	}
	errs.checkAllowed(input, allowed...)
	if errs.reject(w) {
		return
	}

	// prepare()
	fail := func(field, message string) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": map[string][]string{field: {message}}})
	}
	hostname := normalizeHostname(stringOrEmpty(input["hostname"]))
	if !slices.Contains(hostnames, hostname) {
		fail("hostname", hostname+" is not a domain of this resource.")
		return
	}
	addresses := f.publicDNSAddresses()
	if len(addresses) == 0 {
		fail("address", noPublicAddressMessage)
		return
	}
	content := addresses[0]
	if requested, ok := input["address"].(string); ok {
		content = ""
		for _, a := range addresses {
			if sameAddress(a, requested) {
				content = a
				break
			}
		}
		if content == "" {
			fail("address", "The address must be a public address of the server: "+strings.Join(addresses, ", ")+".")
			return
		}
	}
	tokens, zones := f.dnsZones(hostname)
	if tokenUUID, ok := input["integration_token_uuid"].(string); ok {
		var keptTokens []*emulatedIntegrationToken
		var keptZones []string
		for i, t := range tokens {
			if t.UUID == tokenUUID {
				keptTokens, keptZones = append(keptTokens, t), append(keptZones, zones[i])
			}
		}
		tokens, zones = keptTokens, keptZones
	}
	switch {
	case len(tokens) == 0:
		fail("integration_token_uuid", "No connected DNS provider of the team manages "+hostname+".")
		return
	case len(tokens) > 1:
		uuids := make([]string, len(tokens))
		for i, t := range tokens {
			uuids[i] = t.UUID
		}
		fail("integration_token_uuid", "Several DNS providers manage "+hostname+". Set integration_token_uuid to one of: "+strings.Join(uuids, ", ")+".")
		return
	}
	token, zone, recordType := tokens[0], zones[0], dnsRecordType(content)

	var conflicting []*emulatedCloudflareRecord
	for _, rec := range f.cloudflareRecords[hostname] {
		if rec.Type == recordType {
			conflicting = append(conflicting, rec)
		}
	}
	if len(conflicting) > 1 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Several DNS records already exist for " + hostname + ". Update them in Cloudflare."})
		return
	}
	if replacing {
		if len(conflicting) == 0 || conflicting[0].ID != input["record_id"] || !sameAddress(conflicting[0].Content, stringOrEmpty(input["current"])) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"message": "The DNS conflict is no longer available. Check the record again."})
			return
		}
		conflicting[0].Content = content
		writeJSON(w, http.StatusOK, map[string]any{"record": dnsRecordJSON(f.trackDNSRecord(token, zone, conflicting[0], hostname, content, parent))})
		return
	}
	if len(conflicting) == 1 {
		if remote := conflicting[0]; sameAddress(remote.Content, content) {
			writeJSON(w, http.StatusCreated, map[string]any{"record": dnsRecordJSON(f.trackDNSRecord(token, zone, remote, hostname, content, parent))})
		} else {
			writeJSON(w, http.StatusConflict, map[string]any{"message": "DNS record already points to " + remote.Content + ".",
				"conflict": map[string]any{"record_id": remote.ID, "current": remote.Content, "proposed": content}})
		}
		return
	}
	if f.dnsRecords == nil {
		f.dnsRecords = map[string]*emulatedDNSRecord{}
	}
	uuid := emulatorUUID()
	remote := f.cloudflareRecord(hostname, content, ownershipComment(uuid))
	rec := &emulatedDNSRecord{UUID: uuid, Hostname: hostname, Type: recordType, Content: content, TokenUUID: token.UUID, Zone: zone,
		ProviderID: remote.ID, Owned: true, Refs: []string{parent}}
	f.dnsRecords[uuid] = rec
	writeJSON(w, http.StatusCreated, map[string]any{"record": dnsRecordJSON(rec)})
}

// trackDNSRecord copies trackExistingRecord(): a new row for a remote record is never owned; an
// existing row stays owned only while the remote record has its ownership comment.
func (f *Emulator) trackDNSRecord(token *emulatedIntegrationToken, zone string, remote *emulatedCloudflareRecord, hostname, content, parent string) *emulatedDNSRecord {
	if f.dnsRecords == nil {
		f.dnsRecords = map[string]*emulatedDNSRecord{}
	}
	var rec *emulatedDNSRecord
	for _, r := range f.dnsRecords {
		if r.ProviderID == remote.ID {
			rec = r
		}
	}
	if rec == nil {
		rec = &emulatedDNSRecord{UUID: emulatorUUID(), ProviderID: remote.ID}
		f.dnsRecords[rec.UUID] = rec
	} else if remote.Comment != ownershipComment(rec.UUID) {
		rec.Owned = false
	}
	rec.Hostname, rec.Type, rec.Content, rec.TokenUUID, rec.Zone = hostname, dnsRecordType(content), content, token.UUID, zone
	if !slices.Contains(rec.Refs, parent) {
		rec.Refs = append(rec.Refs, parent)
	}
	return rec
}

// releaseDNSRecord copies DnsController::release() and ResourceDnsRecords::release().
func (f *Emulator) releaseDNSRecord(w http.ResponseWriter, parent string, hostnames []string, hostname string) {
	hostname = normalizeHostname(hostname)
	if slices.Contains(hostnames, hostname) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": map[string][]string{
			"hostname": {"The resource still uses " + hostname + ". Remove the domain first; its DNS record is then released."}}})
		return
	}
	var result string
	found := false
	for _, uuid := range sortedKeys(f.dnsRecords) {
		rec := f.dnsRecords[uuid]
		if rec.Hostname != hostname || !slices.Contains(rec.Refs, parent) {
			continue
		}
		found = true
		if r := f.releaseDNSReference(rec, parent); r != "" {
			result = r
		}
	}
	if !found {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "No managed DNS record of this resource for " + hostname + "."})
		return
	}
	messages := map[string]string{
		"deleted":            "The DNS record was deleted.",
		"already_gone":       "The DNS record no longer existed.",
		"not_owned":          "Coolify did not create the DNS record, so it was kept.",
		"changed_externally": "The DNS record changed outside Coolify, so it was kept.",
	}
	if result == "" {
		result = "kept"
	}
	message, ok := messages[result]
	if !ok {
		message = "The DNS record was kept: another resource uses the hostname, or delete_record was false."
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result, "message": message})
}

// releaseDNSReference copies ManagedDnsRecordCleanup::releaseLocked() without the hostname users of
// other resources: the parent's reference goes; the last reference deletes the row, and the remote
// record too when Coolify owns it and it did not change.
func (f *Emulator) releaseDNSReference(rec *emulatedDNSRecord, parent string) string {
	rec.Refs = slices.DeleteFunc(rec.Refs, func(r string) bool { return r == parent })
	if len(rec.Refs) > 0 {
		return ""
	}
	delete(f.dnsRecords, rec.UUID)
	if !rec.Owned {
		return "not_owned"
	}
	remotes := f.cloudflareRecords[rec.Hostname]
	i := slices.IndexFunc(remotes, func(r *emulatedCloudflareRecord) bool { return r.ID == rec.ProviderID })
	switch {
	case i < 0:
		return "already_gone"
	case !sameAddress(remotes[i].Content, rec.Content) || remotes[i].Comment != ownershipComment(rec.UUID):
		return "changed_externally"
	}
	f.cloudflareRecords[rec.Hostname] = slices.Delete(remotes, i, i+1)
	return "deleted"
}

// releaseStaleDNSRecords releases the references of deleted parents and of hostnames that a parent
// no longer uses, as Coolify does in the background after a delete or a domain change.
func (f *Emulator) releaseStaleDNSRecords() {
	for _, uuid := range sortedKeys(f.dnsRecords) {
		rec := f.dnsRecords[uuid]
		for _, parent := range slices.Clone(rec.Refs) {
			kind, parentUUID, _ := strings.Cut(parent, "/")
			if hostnames, ok := f.dnsHostnames(kind, parentUUID); !ok || !slices.Contains(hostnames, rec.Hostname) {
				f.releaseDNSReference(rec, parent)
			}
		}
	}
}
