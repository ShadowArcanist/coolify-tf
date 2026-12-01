package fakeapis

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// Cloudflare API v4 (https://developers.cloudflare.com/api/), base
// https://api.cloudflare.com/client/v4: the calls of Coolify's CloudflareTokenValidator and
// app/Services/Dns/CloudflareDnsProvider.php. One zone (Config.Zone) in one account; lists are one
// page. Records are filtered by name (exact, lower case) and type, as Coolify asks.

// The fixed ids of the zone and its account.
const (
	cloudflareZoneID    = "023e105f4ecef8ad9ca31a8372d0c353"
	cloudflareAccountID = "f037e56e89293a057740de681ac9abbe"
)

func cloudflareError(w http.ResponseWriter, status, code int, message string) {
	writeJSON(w, status, map[string]any{"success": false, "errors": []any{map[string]any{"code": code, "message": message}}, "messages": []any{}, "result": nil})
}

func cloudflareResult(w http.ResponseWriter, result any) {
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "errors": []any{}, "messages": []any{}, "result": result})
}

func cloudflareList(w http.ResponseWriter, items []any) {
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "errors": []any{}, "messages": []any{}, "result": items,
		"result_info": map[string]any{"page": 1, "per_page": 100, "count": len(items), "total_count": len(items), "total_pages": 1}})
}

func (s *Server) cloudflareZone() map[string]any {
	return map[string]any{"id": cloudflareZoneID, "name": s.cfg.Zone, "status": "active", "paused": false, "type": "full",
		"account": map[string]any{"id": cloudflareAccountID, "name": "Fake account"}}
}

func (s *Server) cloudflare(w http.ResponseWriter, r *http.Request) {
	parts, ok := pathParts(r.URL.Path, "/client/v4")
	if !ok || len(parts) == 0 {
		cloudflareError(w, http.StatusNotFound, 7000, "No route for that URI")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case len(parts) == 3 && parts[0] == "user" && parts[1] == "tokens" && parts[2] == "verify" && r.Method == http.MethodGet:
		cloudflareResult(w, map[string]any{"id": "fake-token", "status": "active"})
	case len(parts) == 1 && parts[0] == "zones" && r.Method == http.MethodGet:
		zones := []any{}
		if name := r.URL.Query().Get("name"); name == "" || name == s.cfg.Zone {
			zones = append(zones, s.cloudflareZone())
		}
		cloudflareList(w, zones)
	case len(parts) == 3 && parts[0] == "accounts" && parts[2] == "cfd_tunnel" && r.Method == http.MethodGet:
		if parts[1] != cloudflareAccountID {
			cloudflareError(w, http.StatusForbidden, 9109, "Unauthorized to access requested resource")
			return
		}
		cloudflareList(w, []any{})
	case len(parts) >= 3 && parts[0] == "zones" && parts[2] == "dns_records":
		if parts[1] != cloudflareZoneID {
			cloudflareError(w, http.StatusNotFound, 7003, "Could not route to /zones/"+parts[1]+"/dns_records, perhaps your object identifier is invalid?")
			return
		}
		if len(parts) == 3 {
			s.cloudflareRecords(w, r)
		} else if len(parts) == 4 {
			s.cloudflareRecord(w, r, parts[3])
		} else {
			cloudflareError(w, http.StatusNotFound, 7000, "No route for that URI")
		}
	default:
		cloudflareError(w, http.StatusNotFound, 7000, "No route for that URI")
	}
}

// cloudflareRecords: GET (filters type and name) and POST of /zones/{zone}/dns_records.
func (s *Server) cloudflareRecords(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		q := r.URL.Query()
		items := []any{}
		for _, rec := range s.records {
			if (q.Get("type") == "" || rec["type"] == q.Get("type")) && (q.Get("name") == "" || rec["name"] == strings.ToLower(q.Get("name"))) {
				items = append(items, rec)
			}
		}
		cloudflareList(w, items)
	case http.MethodPost:
		body, err := readBody(r)
		if err != nil {
			cloudflareError(w, http.StatusBadRequest, 9207, "Request body is invalid.")
			return
		}
		rec := map[string]any{
			"id": randomHex(16), "zone_id": cloudflareZoneID, "zone_name": s.cfg.Zone, "proxiable": true, "locked": false,
			"ttl": 1, "proxied": false, "comment": nil, "tags": []any{},
			"created_on": s.cfg.Now().UTC().Format(time.RFC3339), "modified_on": s.cfg.Now().UTC().Format(time.RFC3339),
		}
		if !s.setRecordFields(w, rec, body, true) {
			return
		}
		s.records = append(s.records, rec)
		cloudflareResult(w, rec)
	default:
		cloudflareError(w, http.StatusMethodNotAllowed, 10000, "Method not allowed")
	}
}

// cloudflareRecord: GET, PATCH and DELETE of /zones/{zone}/dns_records/{id}.
func (s *Server) cloudflareRecord(w http.ResponseWriter, r *http.Request, id string) {
	i := slices.IndexFunc(s.records, func(rec map[string]any) bool { return rec["id"] == id })
	if i < 0 {
		cloudflareError(w, http.StatusNotFound, 81044, "Record does not exist.")
		return
	}
	rec := s.records[i]
	switch r.Method {
	case http.MethodGet:
		cloudflareResult(w, rec)
	case http.MethodPatch:
		body, err := readBody(r)
		if err != nil {
			cloudflareError(w, http.StatusBadRequest, 9207, "Request body is invalid.")
			return
		}
		changed := copyMap(rec)
		if !s.setRecordFields(w, changed, body, false) {
			return
		}
		changed["modified_on"] = s.cfg.Now().UTC().Format(time.RFC3339)
		s.records[i] = changed
		cloudflareResult(w, changed)
	case http.MethodDelete:
		s.records = slices.Delete(s.records, i, i+1)
		cloudflareResult(w, map[string]any{"id": id})
	default:
		cloudflareError(w, http.StatusMethodNotAllowed, 10000, "Method not allowed")
	}
}

// setRecordFields sets the fields of body on rec after Cloudflare's checks: the type is A, AAAA or
// CNAME, the name is in the zone, an A or AAAA content is an address of that family. A create needs
// type, name and content. It answers 400 itself and reports false on a refusal.
func (s *Server) setRecordFields(w http.ResponseWriter, rec, body map[string]any, create bool) bool {
	for _, field := range []string{"type", "name", "content", "comment"} {
		if v, ok := body[field]; ok {
			if _, isString := v.(string); !isString && v != nil {
				cloudflareError(w, http.StatusBadRequest, 9000, "DNS record "+field+" is invalid.")
				return false
			}
			rec[field] = v
		} else if create && field != "comment" {
			cloudflareError(w, http.StatusBadRequest, 9000, "DNS record "+field+" is required.")
			return false
		}
	}
	for _, field := range []string{"proxied", "ttl"} {
		if v, ok := body[field]; ok {
			rec[field] = v
		}
	}
	name := strings.ToLower(strings.TrimSuffix(str(rec["name"]), "."))
	rec["name"] = name
	if name != s.cfg.Zone && !strings.HasSuffix(name, "."+s.cfg.Zone) {
		cloudflareError(w, http.StatusBadRequest, 1004, "DNS Validation Error: the name must be in the zone "+s.cfg.Zone+".")
		return false
	}
	addr, err := netip.ParseAddr(str(rec["content"]))
	switch rec["type"] {
	case "A":
		if err != nil || !addr.Is4() {
			cloudflareError(w, http.StatusBadRequest, 9005, "Content for A record must be a valid IPv4 address.")
			return false
		}
	case "AAAA":
		if err != nil || !addr.Is6() {
			cloudflareError(w, http.StatusBadRequest, 9006, "Content for AAAA record must be a valid IPv6 address.")
			return false
		}
	case "CNAME":
	default:
		cloudflareError(w, http.StatusBadRequest, 9004, "DNS record type is invalid.")
		return false
	}
	return true
}
