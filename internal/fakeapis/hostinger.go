package fakeapis

import (
	"net/http"
	"slices"
	"time"
)

// Hostinger API (https://developers.hostinger.com), base https://developers.hostinger.com: the
// calls of Coolify's app/Services/HostingerService.php. Data centers, templates, the catalog and the
// virtual machines are bare JSON arrays; public keys and post-install scripts are {data: [...]}. A
// new virtual machine has no address in the purchase answer; the first GET shows it. Coolify never
// cancels a Hostinger VPS, so its machines stay until the fake stops.

func hostingerError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"message": message, "correlation_id": "fake"})
}

func (s *Server) hostinger(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := r.URL.Path
	if parts, ok := pathParts(path, "/api/vps/v1/virtual-machines"); ok {
		s.hostingerVirtualMachines(w, r, parts)
		return
	}
	if parts, ok := pathParts(path, "/api/vps/v1/public-keys/attach"); ok && len(parts) == 1 && r.Method == http.MethodPost {
		s.hostingerAttach(w, r, parts[0])
		return
	}
	if r.Method != http.MethodGet {
		hostingerError(w, http.StatusNotFound, "Not found.")
		return
	}
	switch path {
	case "/api/vps/v1/data-centers":
		writeJSON(w, http.StatusOK, Catalogs["/hostinger/data-centers"])
	case "/api/vps/v1/templates":
		writeJSON(w, http.StatusOK, Catalogs["/hostinger/templates"])
	case "/api/billing/v1/catalog":
		items := Catalogs["/hostinger/catalog"]
		if c := r.URL.Query().Get("category"); c != "" {
			items = slices.DeleteFunc(slices.Clone(items), func(i map[string]any) bool { return i["category"] != c })
		}
		writeJSON(w, http.StatusOK, items)
	case "/api/vps/v1/public-keys":
		writeJSON(w, http.StatusOK, map[string]any{"data": s.keys["hostinger"],
			"meta": map[string]any{"current_page": 1, "per_page": 50, "total": len(s.keys["hostinger"])}})
	case "/api/vps/v1/post-install-scripts":
		items := Catalogs["/hostinger/post-install-scripts"]
		writeJSON(w, http.StatusOK, map[string]any{"data": items, "meta": map[string]any{"current_page": 1, "per_page": 50, "total": len(items)}})
	default:
		hostingerError(w, http.StatusNotFound, "Not found.")
	}
}

func (s *Server) hostingerVirtualMachines(w http.ResponseWriter, r *http.Request, parts []string) {
	switch {
	case len(parts) == 0 && r.Method == http.MethodGet:
		vms := []any{}
		for _, m := range s.machines {
			if m.cloud == "hostinger" {
				vms = append(vms, s.hostingerVM(m))
			}
		}
		writeJSON(w, http.StatusOK, vms)
	case len(parts) == 0 && r.Method == http.MethodPost:
		s.hostingerPurchase(w, r)
	case len(parts) == 1 && r.Method == http.MethodGet:
		m := s.findMachine("hostinger", parts[0])
		if m == nil {
			hostingerError(w, http.StatusNotFound, "Virtual machine not found.")
			return
		}
		m.gets++
		writeJSON(w, http.StatusOK, s.hostingerVM(m))
	default:
		hostingerError(w, http.StatusNotFound, "Not found.")
	}
}

// hostingerPurchase: POST /api/vps/v1/virtual-machines {item_id, setup: {data_center_id,
// template_id, hostname?, enable_backups, public_key: {name, key}, post_install_script_id?}}.
// item_id is the id of a price of a catalog item.
func (s *Server) hostingerPurchase(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if err != nil {
		hostingerError(w, http.StatusBadRequest, err.Error())
		return
	}
	setup := object(body["setup"])
	priceFound := false
	for _, item := range Catalogs["/hostinger/catalog"] {
		for _, p := range list(item["prices"]) {
			priceFound = priceFound || object(p)["id"] == body["item_id"]
		}
	}
	key := str(object(setup["public_key"])["key"])
	_, keyErr := parsePublicKey(key)
	errs := map[string][]string{}
	switch {
	case !priceFound:
		errs["item_id"] = []string{"The selected item id is invalid."}
	case !catalogHas("/hostinger/data-centers", "id", setup["data_center_id"]):
		errs["setup.data_center_id"] = []string{"The selected data center id is invalid."}
	case !catalogHas("/hostinger/templates", "id", setup["template_id"]):
		errs["setup.template_id"] = []string{"The selected template id is invalid."}
	case setup["post_install_script_id"] != nil && !catalogHas("/hostinger/post-install-scripts", "id", setup["post_install_script_id"]):
		errs["setup.post_install_script_id"] = []string{"The selected post install script id is invalid."}
	case keyErr != nil:
		errs["setup.public_key.key"] = []string{"The public key is invalid."}
	}
	if len(errs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "The given data was invalid.", "errors": errs, "correlation_id": "fake"})
		return
	}
	m, err := s.newMachine("hostinger", str(setup["hostname"]), []string{key}, true, true, setup)
	if err != nil {
		hostingerError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"order":           map[string]any{"id": m.id, "subscription_id": "fake-subscription", "status": "completed"},
		"virtual_machine": s.hostingerVM(m),
	})
}

// hostingerAttach: POST /api/vps/v1/public-keys/attach/{id} {ids: [key ids]}.
func (s *Server) hostingerAttach(w http.ResponseWriter, r *http.Request, id string) {
	m := s.findMachine("hostinger", id)
	if m == nil {
		hostingerError(w, http.StatusNotFound, "Virtual machine not found.")
		return
	}
	body, err := readBody(r)
	if err != nil {
		hostingerError(w, http.StatusBadRequest, err.Error())
		return
	}
	keys, unknown := s.keysOf("hostinger", list(body["ids"]))
	if unknown != nil || len(keys) == 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "The given data was invalid.",
			"errors": map[string][]string{"ids": {"The selected ids is invalid."}}, "correlation_id": "fake"})
		return
	}
	if err := s.addKeys(m, keys); err != nil {
		hostingerError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": 1, "name": "ssh_key_attach", "state": "success",
		"created_at": s.cfg.Now().UTC().Format(time.RFC3339)})
}

// hostingerVM is the virtual machine object; the addresses show from the first GET.
func (s *Server) hostingerVM(m *machine) map[string]any {
	ipv4, ipv6 := []any{}, []any{}
	if m.gets > 0 && m.ipv4 != "" {
		ipv4 = append(ipv4, map[string]any{"id": 1, "address": m.ipv4, "ptr": nil})
	}
	if m.gets > 0 && m.ipv6 != "" {
		ipv6 = append(ipv6, map[string]any{"id": 2, "address": m.ipv6, "ptr": nil})
	}
	hostname := m.name
	if hostname == "" {
		hostname = "srv" + idString(m.id) + ".hstgr.cloud"
	}
	return map[string]any{
		"id": m.id, "subscription_id": "fake-subscription", "hostname": hostname, "state": m.status(s.cfg.Now(), s.cfg.Boot),
		"actions_lock": "unlocked", "ipv4": ipv4, "ipv6": ipv6, "data_center_id": m.fields["data_center_id"],
		"created_at": m.created.UTC().Format(time.RFC3339),
	}
}
