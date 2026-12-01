package fakeapis

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"time"
)

// Vultr API v2 (https://www.vultr.com/api/), base https://api.vultr.com/v2: the calls of Coolify's
// app/Services/VultrService.php. Lists are one page (meta.links.next empty). A new instance has the
// addresses 0.0.0.0 and :: in the create answer; the first GET shows the real ones.

func vultrError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"error": message, "status": status})
}

func vultrList(w http.ResponseWriter, key string, items any) {
	writeJSON(w, http.StatusOK, map[string]any{key: items, "meta": map[string]any{"total": length(items), "links": map[string]any{"next": "", "prev": ""}}})
}

func (s *Server) vultr(w http.ResponseWriter, r *http.Request) {
	parts, ok := pathParts(r.URL.Path, "/v2")
	if !ok || len(parts) == 0 {
		vultrError(w, http.StatusNotFound, "Not found.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	route := r.Method + " " + parts[0]
	switch {
	case len(parts) == 1 && route == "GET account":
		writeJSON(w, http.StatusOK, map[string]any{"account": map[string]any{
			"name": "Fake account", "email": "fake@example.com", "acls": []any{"manage_users", "subscriptions"}, "balance": 0, "pending_charges": 0,
		}})
	case len(parts) == 1 && r.Method == http.MethodGet && (parts[0] == "regions" || parts[0] == "plans" || parts[0] == "os"):
		vultrList(w, parts[0], Catalogs["/vultr/"+parts[0]])
	case len(parts) == 1 && route == "GET ssh-keys":
		vultrList(w, "ssh_keys", s.keys["vultr"])
	case len(parts) == 1 && route == "POST ssh-keys":
		s.vultrUploadKey(w, r)
	case len(parts) == 1 && route == "GET instances":
		instances := []any{}
		for _, m := range s.machines {
			if m.cloud == "vultr" {
				instances = append(instances, s.vultrInstance(m))
			}
		}
		vultrList(w, "instances", instances)
	case len(parts) == 1 && route == "POST instances":
		s.vultrCreate(w, r)
	case len(parts) == 2 && parts[0] == "instances":
		m := s.findMachine("vultr", parts[1])
		if m == nil {
			vultrError(w, http.StatusNotFound, "Invalid instance-id.")
			return
		}
		switch r.Method {
		case http.MethodGet:
			m.gets++
			writeJSON(w, http.StatusOK, map[string]any{"instance": s.vultrInstance(m)})
		case http.MethodDelete:
			if err := s.deleteMachine(m); err != nil {
				vultrError(w, http.StatusInternalServerError, err.Error())
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			vultrError(w, http.StatusMethodNotAllowed, "Method not allowed.")
		}
	default:
		vultrError(w, http.StatusNotFound, "Not found.")
	}
}

// vultrUploadKey: POST /ssh-keys {name, ssh_key}.
func (s *Server) vultrUploadKey(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if err != nil {
		vultrError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, key := str(body["name"]), str(body["ssh_key"])
	if _, err := parsePublicKey(key); name == "" || err != nil {
		vultrError(w, http.StatusBadRequest, "Invalid SSH key.")
		return
	}
	s.nextID++
	k := map[string]any{
		"id":   fmt.Sprintf("5d1a3b2c-0000-4000-8000-%012d", s.nextID),
		"name": name, "ssh_key": key, "date_created": s.cfg.Now().UTC().Format(time.RFC3339),
	}
	s.keys["vultr"] = append(s.keys["vultr"], k)
	writeJSON(w, http.StatusCreated, map[string]any{"ssh_key": k})
}

// vultrCreate: POST /instances {region, plan, os_id, label, hostname, sshkey_id, enable_ipv6,
// disable_public_ipv4, user_data (base64)}.
func (s *Server) vultrCreate(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if err != nil {
		vultrError(w, http.StatusBadRequest, err.Error())
		return
	}
	plan := catalogItem("/vultr/plans", "id", body["plan"])
	keys, unknown := s.keysOf("vultr", list(body["sshkey_id"]))
	userData, decodeErr := base64.StdEncoding.DecodeString(str(body["user_data"]))
	var message string
	switch {
	case !catalogHas("/vultr/regions", "id", body["region"]):
		message = "Invalid region."
	case plan == nil || !slices.Contains(list(plan["locations"]), body["region"]):
		message = "Plan is not available in the selected region."
	case !catalogHas("/vultr/os", "id", body["os_id"]):
		message = "Invalid operating system."
	case unknown != nil:
		message = "Invalid SSH key id."
	case decodeErr != nil:
		message = "user_data must be base64 encoded."
	}
	if message != "" {
		vultrError(w, http.StatusBadRequest, message)
		return
	}
	name := str(body["label"])
	m, err := s.newMachine("vultr", name, keys, !boolOr(body["disable_public_ipv4"], false), boolOr(body["enable_ipv6"], false), body)
	if err != nil {
		vultrError(w, http.StatusInternalServerError, err.Error())
		return
	}
	m.userData = string(userData)
	writeJSON(w, http.StatusAccepted, map[string]any{"instance": s.vultrInstance(m)})
}

// vultrInstance is the instance object; the addresses show from the first GET.
func (s *Server) vultrInstance(m *machine) map[string]any {
	ipv4, ipv6 := "0.0.0.0", "::"
	if m.gets > 0 && m.ipv4 != "" {
		ipv4 = m.ipv4
	}
	if m.gets > 0 && m.ipv6 != "" {
		ipv6 = m.ipv6
	}
	return map[string]any{
		"id": m.id, "label": m.name, "hostname": m.fields["hostname"], "region": m.fields["region"], "plan": m.fields["plan"],
		"os_id": m.fields["os_id"], "date_created": m.created.UTC().Format(time.RFC3339),
		"status": m.status(s.cfg.Now(), s.cfg.Boot), "power_status": "running", "server_status": "none",
		"main_ip": ipv4, "v6_main_ip": ipv6,
	}
}
