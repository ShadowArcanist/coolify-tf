package fakeapis

import (
	"net/http"
	"slices"
)

// DigitalOcean API (https://docs.digitalocean.com/reference/api/), base
// https://api.digitalocean.com/v2: the calls of Coolify's app/Services/DigitalOceanService.php.
// Lists are one page (empty links). A new droplet has no address in the create answer; the first
// GET shows it (Coolify's waitForPublicIp).

func doError(w http.ResponseWriter, status int, id, message string) {
	writeJSON(w, status, map[string]any{"id": id, "message": message})
}

func doList(w http.ResponseWriter, key string, items any) {
	writeJSON(w, http.StatusOK, map[string]any{key: items, "links": map[string]any{}, "meta": map[string]any{"total": length(items)}})
}

func (s *Server) digitalOcean(w http.ResponseWriter, r *http.Request) {
	parts, ok := pathParts(r.URL.Path, "/v2")
	if !ok || len(parts) == 0 {
		doError(w, http.StatusNotFound, "not_found", "The resource you were accessing could not be found.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	route := r.Method + " " + parts[0]
	switch {
	case len(parts) == 1 && route == "GET account":
		writeJSON(w, http.StatusOK, map[string]any{"account": map[string]any{
			"droplet_limit": 25, "email": "fake@example.com", "uuid": "b6fr89dbf6d9156cace5f3c78dc9851d957381ef", "email_verified": true, "status": "active",
		}})
	case len(parts) == 1 && r.Method == http.MethodGet && (parts[0] == "regions" || parts[0] == "sizes" || parts[0] == "images"):
		doList(w, parts[0], Catalogs["/digitalocean/"+parts[0]])
	case len(parts) == 2 && parts[0] == "account" && parts[1] == "keys" && r.Method == http.MethodGet:
		doList(w, "ssh_keys", s.keys["digitalocean"])
	case len(parts) == 2 && parts[0] == "account" && parts[1] == "keys" && r.Method == http.MethodPost:
		s.doUploadKey(w, r)
	case len(parts) == 1 && route == "GET droplets":
		droplets := []any{}
		for _, m := range s.machines {
			if m.cloud == "digitalocean" {
				droplets = append(droplets, s.doDroplet(m))
			}
		}
		doList(w, "droplets", droplets)
	case len(parts) == 1 && route == "POST droplets":
		s.doCreate(w, r)
	case len(parts) == 2 && parts[0] == "droplets":
		m := s.findMachine("digitalocean", parts[1])
		if m == nil {
			doError(w, http.StatusNotFound, "not_found", "The resource you were accessing could not be found.")
			return
		}
		switch r.Method {
		case http.MethodGet:
			m.gets++
			writeJSON(w, http.StatusOK, map[string]any{"droplet": s.doDroplet(m)})
		case http.MethodDelete:
			if err := s.deleteMachine(m); err != nil {
				doError(w, http.StatusInternalServerError, "server_error", err.Error())
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			doError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
	default:
		doError(w, http.StatusNotFound, "not_found", "The resource you were accessing could not be found.")
	}
}

// doUploadKey: POST /account/keys {name, public_key}. A key that the account has is refused (422).
func (s *Server) doUploadKey(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if err != nil {
		doError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	name, key := str(body["name"]), str(body["public_key"])
	fingerprint, err := parsePublicKey(key)
	if name == "" || err != nil {
		doError(w, http.StatusUnprocessableEntity, "unprocessable_entity", "Key invalid, key should be of the format `type key [comment]`")
		return
	}
	for _, k := range s.keys["digitalocean"] {
		if k["fingerprint"] == fingerprint {
			doError(w, http.StatusUnprocessableEntity, "unprocessable_entity", "SSH Key is already in use on your account")
			return
		}
	}
	s.nextID++
	k := map[string]any{"id": s.nextID, "fingerprint": fingerprint, "public_key": key, "name": name}
	s.keys["digitalocean"] = append(s.keys["digitalocean"], k)
	writeJSON(w, http.StatusCreated, map[string]any{"ssh_key": k})
}

// doCreate: POST /droplets {name, region, size, image, ssh_keys, ipv6, monitoring, user_data}. The
// SSH keys are ids or fingerprints of the account's keys.
func (s *Server) doCreate(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if err != nil {
		doError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	region := catalogItem("/digitalocean/regions", "slug", body["region"])
	var keys []string
	unknownKey := false
	for _, id := range list(body["ssh_keys"]) {
		k := s.cloudKey("digitalocean", id)
		if k == nil {
			for _, o := range s.keys["digitalocean"] {
				if o["fingerprint"] == id {
					k = o
				}
			}
		}
		if k == nil {
			unknownKey = true
			break
		}
		keys = append(keys, publicKeyOf("digitalocean", k))
	}
	var message string
	switch {
	case str(body["name"]) == "":
		message = "Name is required."
	case region == nil:
		message = "Region is not available."
	case !slices.Contains(list(region["sizes"]), body["size"]):
		message = "Size is not available in this region."
	case !catalogHas("/digitalocean/images", "slug", body["image"]) && !catalogHas("/digitalocean/images", "id", body["image"]):
		message = "You specified an invalid image for Droplet creation."
	case unknownKey:
		message = "You specified invalid ssh key ids for Droplet creation."
	}
	if message != "" {
		doError(w, http.StatusUnprocessableEntity, "unprocessable_entity", message)
		return
	}
	m, err := s.newMachine("digitalocean", str(body["name"]), keys, true, boolOr(body["ipv6"], false), body)
	if err != nil {
		doError(w, http.StatusInternalServerError, "server_error", err.Error())
		return
	}
	m.userData = str(body["user_data"])
	writeJSON(w, http.StatusAccepted, map[string]any{"droplet": s.doDroplet(m), "links": map[string]any{"actions": []any{}}})
}

// doDroplet is the droplet object; the addresses show from the first GET.
func (s *Server) doDroplet(m *machine) map[string]any {
	v4, v6 := []any{}, []any{}
	if m.gets > 0 && m.ipv4 != "" {
		v4 = append(v4, map[string]any{"ip_address": m.ipv4, "netmask": "255.255.0.0", "gateway": "", "type": "public"})
	}
	if m.gets > 0 && m.ipv6 != "" {
		v6 = append(v6, map[string]any{"ip_address": m.ipv6, "netmask": 64, "gateway": "", "type": "public"})
	}
	return map[string]any{
		"id": m.id, "name": m.name, "status": m.status(s.cfg.Now(), s.cfg.Boot), "locked": false,
		"created_at": m.created.UTC().Format("2006-01-02T15:04:05Z"),
		"networks":   map[string]any{"v4": v4, "v6": v6},
		"region":     map[string]any{"slug": m.fields["region"]}, "size_slug": m.fields["size"],
	}
}
