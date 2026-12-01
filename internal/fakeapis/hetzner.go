package fakeapis

import (
	"fmt"
	"net/http"
	"slices"
	"time"
)

// Hetzner Cloud API (https://docs.hetzner.cloud), base https://api.hetzner.cloud/v1: the calls of
// Coolify's app/Services/HetznerService.php. Lists are one page (meta.pagination.next_page null).

func hetznerError(w http.ResponseWriter, status int, code, message string, fields []string) {
	e := map[string]any{"code": code, "message": message, "details": nil}
	if len(fields) > 0 {
		var fs []any
		for _, f := range fields {
			fs = append(fs, map[string]any{"name": f, "messages": []string{"invalid value"}})
		}
		e["details"] = map[string]any{"fields": fs}
	}
	writeJSON(w, status, map[string]any{"error": e})
}

func hetznerList(w http.ResponseWriter, key string, items any) {
	writeJSON(w, http.StatusOK, map[string]any{
		key:    items,
		"meta": map[string]any{"pagination": map[string]any{"page": 1, "per_page": 50, "previous_page": nil, "next_page": nil, "last_page": 1, "total_entries": length(items)}},
	})
}

func length(v any) int {
	switch v := v.(type) {
	case []map[string]any:
		return len(v)
	case []any:
		return len(v)
	}
	return 0
}

func hetznerAction(command string) map[string]any {
	return map[string]any{"id": 1, "command": command, "status": "success", "progress": 100, "error": nil}
}

func (s *Server) hetzner(w http.ResponseWriter, r *http.Request) {
	parts, ok := pathParts(r.URL.Path, "/v1")
	if !ok || len(parts) == 0 {
		hetznerError(w, http.StatusNotFound, "not_found", "not found", nil)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	route := r.Method + " " + parts[0]
	switch {
	case len(parts) == 1 && r.Method == http.MethodGet && parts[0] != "servers" && parts[0] != "ssh_keys":
		catalog := map[string]string{"locations": "/hetzner/locations", "server_types": "/hetzner/server-types", "images": "/hetzner/images",
			"firewalls": "/hetzner/firewalls", "networks": "/hetzner/networks"}[parts[0]]
		items, found := Catalogs[catalog]
		if !found {
			hetznerError(w, http.StatusNotFound, "not_found", "not found", nil)
			return
		}
		if t := r.URL.Query().Get("type"); parts[0] == "images" && t != "" {
			items = slices.DeleteFunc(slices.Clone(items), func(i map[string]any) bool { return i["type"] != t })
		}
		hetznerList(w, parts[0], items)
	case len(parts) == 1 && route == "GET ssh_keys":
		hetznerList(w, "ssh_keys", s.keys["hetzner"])
	case len(parts) == 1 && route == "POST ssh_keys":
		s.hetznerUploadKey(w, r)
	case len(parts) == 1 && route == "GET servers":
		var servers []any
		for _, m := range s.machines {
			if m.cloud == "hetzner" {
				servers = append(servers, s.hetznerServer(m))
			}
		}
		if servers == nil {
			servers = []any{}
		}
		hetznerList(w, "servers", servers)
	case len(parts) == 1 && route == "POST servers":
		s.hetznerCreate(w, r)
	case parts[0] == "servers" && len(parts) >= 2:
		m := s.findMachine("hetzner", parts[1])
		if m == nil {
			hetznerError(w, http.StatusNotFound, "not_found", fmt.Sprintf("server with ID '%s' not found", parts[1]), nil)
			return
		}
		switch {
		case len(parts) == 2 && r.Method == http.MethodGet:
			m.gets++
			writeJSON(w, http.StatusOK, map[string]any{"server": s.hetznerServer(m)})
		case len(parts) == 2 && r.Method == http.MethodDelete:
			if err := s.deleteMachine(m); err != nil {
				hetznerError(w, http.StatusInternalServerError, "server_error", err.Error(), nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"action": hetznerAction("delete_server")})
		case len(parts) == 4 && r.Method == http.MethodPost && parts[2] == "actions" && parts[3] == "enable_backup":
			m.backups = true
			writeJSON(w, http.StatusCreated, map[string]any{"action": hetznerAction("enable_backup")})
		default:
			hetznerError(w, http.StatusNotFound, "not_found", "not found", nil)
		}
	default:
		hetznerError(w, http.StatusNotFound, "not_found", "not found", nil)
	}
}

// hetznerUploadKey: POST /ssh_keys {name, public_key}. Hetzner refuses a key that the project
// already has (409 uniqueness_error): Coolify looks for it by its MD5 fingerprint first.
func (s *Server) hetznerUploadKey(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if err != nil {
		hetznerError(w, http.StatusBadRequest, "json_error", err.Error(), nil)
		return
	}
	name, key := str(body["name"]), str(body["public_key"])
	fingerprint, err := parsePublicKey(key)
	if name == "" || err != nil {
		hetznerError(w, http.StatusUnprocessableEntity, "invalid_input", "invalid input", []string{"public_key"})
		return
	}
	for _, k := range s.keys["hetzner"] {
		if k["fingerprint"] == fingerprint {
			hetznerError(w, http.StatusConflict, "uniqueness_error", "SSH key with the same fingerprint already exists", []string{"public_key"})
			return
		}
	}
	s.nextID++
	k := map[string]any{"id": s.nextID, "name": name, "fingerprint": fingerprint, "public_key": key, "labels": map[string]any{},
		"created": s.cfg.Now().UTC().Format(time.RFC3339)}
	s.keys["hetzner"] = append(s.keys["hetzner"], k)
	writeJSON(w, http.StatusCreated, map[string]any{"ssh_key": k})
}

// hetznerCreate: POST /servers. It refuses what the catalogs do not have (422 invalid_input with
// the field names, which Coolify shows) and answers the server with its addresses at once.
func (s *Server) hetznerCreate(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if err != nil {
		hetznerError(w, http.StatusBadRequest, "json_error", err.Error(), nil)
		return
	}
	location := str(body["location"])
	serverType := catalogItem("/hetzner/server-types", "name", body["server_type"])
	inLocation := serverType != nil && slices.ContainsFunc(list(serverType["locations"]), func(l any) bool { return object(l)["name"] == location })
	var refused []string
	switch {
	case str(body["name"]) == "":
		refused = []string{"name"}
	case !catalogHas("/hetzner/locations", "name", location):
		refused = []string{"location"}
	case !inLocation:
		refused = []string{"server_type"}
	case !catalogHas("/hetzner/images", "id", body["image"]) && !catalogHas("/hetzner/images", "name", body["image"]):
		refused = []string{"image"}
	}
	keys, unknown := s.keysOf("hetzner", list(body["ssh_keys"]))
	if refused == nil && unknown != nil {
		refused = []string{"ssh_keys"}
	}
	for _, f := range list(body["firewalls"]) {
		if refused == nil && !catalogHas("/hetzner/firewalls", "id", object(f)["firewall"]) {
			refused = []string{"firewalls"}
		}
	}
	for _, n := range list(body["networks"]) {
		if refused == nil && !catalogHas("/hetzner/networks", "id", n) {
			refused = []string{"networks"}
		}
	}
	if refused != nil {
		hetznerError(w, http.StatusUnprocessableEntity, "invalid_input", "invalid input in field '"+refused[0]+"'", refused)
		return
	}
	publicNet := object(body["public_net"])
	m, err := s.newMachine("hetzner", str(body["name"]), keys, boolOr(publicNet["enable_ipv4"], true), boolOr(publicNet["enable_ipv6"], true), body)
	if err != nil {
		hetznerError(w, http.StatusInternalServerError, "server_error", err.Error(), nil)
		return
	}
	m.userData = str(body["user_data"])
	writeJSON(w, http.StatusCreated, map[string]any{"server": s.hetznerServer(m), "action": hetznerAction("create_server"), "next_actions": []any{}, "root_password": nil})
}

// hetznerServer is the server object; ipv6 is the machine's /64 network, as Hetzner shows it.
func (s *Server) hetznerServer(m *machine) map[string]any {
	var ipv4, ipv6 any
	if m.ipv4 != "" {
		ipv4 = map[string]any{"ip": m.ipv4, "blocked": false, "dns_ptr": m.name}
	}
	if m.ipv6 != "" {
		ipv6 = map[string]any{"ip": m.ipv6[:len(m.ipv6)-1] + "/64", "blocked": false, "dns_ptr": []any{}}
	}
	return map[string]any{
		"id": m.id, "name": m.name, "status": m.status(s.cfg.Now(), s.cfg.Boot),
		"created":     m.created.UTC().Format(time.RFC3339),
		"public_net":  map[string]any{"ipv4": ipv4, "ipv6": ipv6, "floating_ips": []any{}, "firewalls": []any{}},
		"server_type": map[string]any{"name": m.fields["server_type"]},
		"location":    map[string]any{"name": m.fields["location"]},
		"labels":      map[string]any{},
	}
}
