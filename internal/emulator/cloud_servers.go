package emulator

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Cloud servers copy createServer and the catalogs of app/Http/Controllers/Api/HetznerController.php,
// DigitalOceanController.php, VultrController.php and HostingerController.php, and the
// delete_from_provider part of ServersController::delete_server (v4.7.10). The clouds are small fixed
// catalogs (below) in the shapes of the clouds' APIs; a machine that a create buys is kept until a
// delete with delete_from_provider removes it (CloudMachines). Validation never runs: a new cloud
// server stays not reachable, as it is until Coolify's background validation ends.

type emulatedCloudServer struct {
	Cloud     string // hetzner, digitalocean, vultr or hostinger
	TokenUUID string
	MachineID any // int64, or string for Vultr
}

// emulatorClouds are the titles that the controllers use in their messages.
var emulatorClouds = map[string]string{"hetzner": "Hetzner", "digitalocean": "DigitalOcean", "vultr": "Vultr", "hostinger": "Hostinger"}

// emulatorMachineIDFields are the server columns with the id of the machine at the cloud.
var emulatorMachineIDFields = map[string]string{
	"hetzner": "hetzner_server_id", "digitalocean": "digitalocean_droplet_id",
	"vultr": "vultr_instance_id", "hostinger": "hostinger_virtual_machine_id",
}

// The catalogs. Coolify answers the cloud's objects as they are (Hetzner without deprecated
// server types and images, DigitalOcean only available regions and sizes and public images,
// Hostinger only KVM plans).
var emulatorCatalogs = map[string][]map[string]any{
	"/hetzner/locations": {
		{"id": 1, "name": "fsn1", "description": "Falkenstein DC Park 1", "country": "DE", "city": "Falkenstein", "latitude": 50.47612, "longitude": 12.370071, "network_zone": "eu-central"},
		{"id": 2, "name": "nbg1", "description": "Nuremberg DC Park 1", "country": "DE", "city": "Nuremberg", "latitude": 49.452102, "longitude": 11.076665, "network_zone": "eu-central"},
		{"id": 4, "name": "ash", "description": "Ashburn, VA", "country": "US", "city": "Ashburn, VA", "latitude": 39.045821, "longitude": -77.487073, "network_zone": "us-east"},
	},
	"/hetzner/server-types": {
		emulatorHetznerServerType(108, "cx23", 2, 4, 40, "x86", "fsn1", "nbg1"),
		emulatorHetznerServerType(45, "cax11", 2, 4, 40, "arm", "fsn1", "nbg1"),
		emulatorHetznerServerType(22, "cpx11", 2, 2, 40, "x86", "ash"),
	},
	"/hetzner/images": {
		{"id": 161547269, "name": "ubuntu-24.04", "description": "Ubuntu 24.04", "type": "system", "os_flavor": "ubuntu", "os_version": "24.04", "architecture": "x86"},
		{"id": 161547270, "name": "ubuntu-24.04", "description": "Ubuntu 24.04", "type": "system", "os_flavor": "ubuntu", "os_version": "24.04", "architecture": "arm"},
		{"id": 114690387, "name": "debian-12", "description": "Debian 12", "type": "system", "os_flavor": "debian", "os_version": "12", "architecture": "x86"},
	},
	"/hetzner/ssh-keys": {
		{"id": 1001, "name": "ops-laptop", "fingerprint": "b7:2f:30:a0:2f:6c:58:6c:21:04:58:61:ba:06:3b:2f", "public_key": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDdoKzbt5x2gd+lsqmF6NCUf3cNUkU5xB7fjEMbNlbCm ops@laptop"},
	},
	"/hetzner/firewalls": {{"id": 2001, "name": "web"}},
	"/hetzner/networks":  {{"id": 3001, "name": "private", "ip_range": "10.0.0.0/16"}},
	"/digitalocean/regions": {
		{"slug": "fra1", "name": "Frankfurt 1", "available": true, "features": []any{"backups", "ipv6", "metadata"}, "sizes": []any{"s-1vcpu-512mb-10gb", "s-1vcpu-1gb"}},
		{"slug": "nyc3", "name": "New York 3", "available": true, "features": []any{"backups", "ipv6", "metadata"}, "sizes": []any{"s-1vcpu-1gb"}},
	},
	"/digitalocean/sizes": {
		{"slug": "s-1vcpu-512mb-10gb", "description": "Basic", "memory": 512, "vcpus": 1, "disk": 10, "transfer": 0.5, "price_monthly": 4, "price_hourly": 0.00595, "available": true, "regions": []any{"fra1"}},
		{"slug": "s-1vcpu-1gb", "description": "Basic", "memory": 1024, "vcpus": 1, "disk": 25, "transfer": 1, "price_monthly": 6, "price_hourly": 0.00893, "available": true, "regions": []any{"fra1", "nyc3"}},
	},
	"/digitalocean/images": {
		{"id": 159651797, "name": "24.04 (LTS) x64", "distribution": "Ubuntu", "slug": "ubuntu-24-04-x64", "public": true, "type": "base", "description": "Ubuntu 24.04 (LTS) x64", "regions": []any{"fra1", "nyc3"}},
		{"id": 147909327, "name": "12 x64", "distribution": "Debian", "slug": "debian-12-x64", "public": true, "type": "base", "description": "Debian 12 x64", "regions": []any{"fra1", "nyc3"}},
	},
	"/digitalocean/ssh-keys": {
		{"id": 4001, "name": "ops-laptop", "fingerprint": "b7:2f:30:a0:2f:6c:58:6c:21:04:58:61:ba:06:3b:2f", "public_key": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDdoKzbt5x2gd+lsqmF6NCUf3cNUkU5xB7fjEMbNlbCm ops@laptop"},
	},
	"/vultr/regions": {
		{"id": "fra", "city": "Frankfurt", "country": "DE", "continent": "Europe", "options": []any{"ddos_protection"}},
		{"id": "ewr", "city": "New Jersey", "country": "US", "continent": "North America", "options": []any{"ddos_protection", "block_storage_high_perf"}},
	},
	"/vultr/plans": {
		{"id": "vc2-1c-1gb", "vcpu_count": 1, "ram": 1024, "disk": 25, "disk_count": 1, "bandwidth": 1024, "monthly_cost": 5, "type": "vc2", "locations": []any{"fra", "ewr"}},
		{"id": "vc2-1c-2gb", "vcpu_count": 1, "ram": 2048, "disk": 55, "disk_count": 1, "bandwidth": 2048, "monthly_cost": 10, "type": "vc2", "locations": []any{"ewr"}},
	},
	"/vultr/os": {
		{"id": 2284, "name": "Ubuntu 24.04 LTS x64", "arch": "x64", "family": "ubuntu"},
		{"id": 2136, "name": "Debian 12 x64 (bookworm)", "arch": "x64", "family": "debian"},
	},
	"/vultr/ssh-keys": {
		{"id": "cb676a46-66fd-4dfb-b839-443f2e6c0b60", "name": "ops-laptop", "date_created": "2026-01-02T10:00:00+00:00", "ssh_key": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDdoKzbt5x2gd+lsqmF6NCUf3cNUkU5xB7fjEMbNlbCm ops@laptop"},
	},
	"/hostinger/data-centers": {
		{"id": 9, "name": "nl-srv-openstack", "location": "nl", "city": "Amsterdam", "continent": "Europe"},
		{"id": 17, "name": "us-bos-openstack", "location": "us", "city": "Boston", "continent": "North America"},
	},
	"/hostinger/catalog": {
		emulatorHostingerItem("kvm1", "KVM 1", 1399, 499),
		emulatorHostingerItem("kvm2", "KVM 2", 1599, 699),
	},
	"/hostinger/templates": {
		{"id": 1077, "name": "Ubuntu 24.04 LTS", "description": "Ubuntu 24.04 LTS", "documentation": nil},
		{"id": 1002, "name": "Debian 12", "description": "Debian 12", "documentation": nil},
	},
	"/hostinger/ssh-keys": {
		{"id": 325, "name": "ops-laptop", "key": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDdoKzbt5x2gd+lsqmF6NCUf3cNUkU5xB7fjEMbNlbCm ops@laptop"},
	},
	"/hostinger/post-install-scripts": {
		{"id": 501, "name": "install-tools", "content": "#!/bin/sh\napt-get install -y htop\n", "created_at": "2026-01-02T10:00:00Z", "updated_at": "2026-01-02T10:00:00Z"},
	},
}

func emulatorHetznerServerType(id int, name string, cores, memory, disk int, arch string, locations ...string) map[string]any {
	var locs, prices []any
	for _, l := range locations {
		locs = append(locs, map[string]any{"id": len(locs) + 1, "name": l, "deprecation": nil, "available": true})
		prices = append(prices, map[string]any{
			"location":      l,
			"price_hourly":  map[string]any{"net": "0.0060000000", "gross": "0.0071400000"},
			"price_monthly": map[string]any{"net": "3.4900000000", "gross": "4.1531000000"},
		})
	}
	return map[string]any{
		"id": id, "name": name, "description": strings.ToUpper(name), "cores": cores, "memory": memory, "disk": disk,
		"architecture": arch, "cpu_type": "shared", "storage_type": "local", "deprecated": false, "prices": prices, "locations": locs,
	}
}

func emulatorHostingerItem(plan, name string, price, firstPrice int) map[string]any {
	id := "hostingercom-vps-" + plan
	return map[string]any{
		"id": id, "name": name, "category": "VPS",
		"prices": []any{
			map[string]any{"id": id + "-usd-1m", "name": name + " (billed every month)", "currency": "USD", "price": price, "first_period_price": firstPrice, "period": 1, "period_unit": "month"},
			map[string]any{"id": id + "-usd-12m", "name": name + " (billed every year)", "currency": "USD", "price": price * 12, "first_period_price": firstPrice * 12, "period": 12, "period_unit": "month"},
		},
	}
}

// CloudMachines returns how many machines the emulated cloud (hetzner, digitalocean, vultr or
// hostinger) still has: the creates buy them, a delete with delete_from_provider removes them.
func (f *Emulator) CloudMachines(cloud string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.cloudMachines[cloud])
}

// routeCloudServer handles the catalogs, the cloud server creates, and the routes of /servers/{uuid}
// and /cloud-tokens/{uuid} that differ for a cloud server. It reports false for other paths.
func (f *Emulator) routeCloudServer(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	if f.cloudServers == nil {
		f.cloudServers, f.cloudMachines = map[string]*emulatedCloudServer{}, map[string][]any{}
	}
	if items, ok := emulatorCatalogs[path]; ok && r.Method == http.MethodGet {
		cloud, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
		if f.findCloudToken(w, r, cloud, nil) == nil {
			return true
		}
		if location := r.URL.Query().Get("location"); path == "/hetzner/server-types" && location != "" {
			items = slices.DeleteFunc(slices.Clone(items), func(t map[string]any) bool { return !emulatorHetznerTypeIn(t, location) })
		}
		writeJSON(w, http.StatusOK, items)
		return true
	}
	if cloud, ok := strings.CutPrefix(path, "/servers/"); ok && emulatorClouds[cloud] != "" && r.Method == http.MethodPost {
		f.createCloudServer(w, r, cloud, body)
		return true
	}
	if uuid, ok := strings.CutPrefix(path, "/servers/"); ok && f.cloudServers[uuid] != nil {
		switch r.Method {
		case http.MethodGet:
			f.getCloudServer(w, uuid)
			return true
		case http.MethodDelete:
			f.deleteCloudServer(w, r, uuid)
			return true
		}
		return false // PATCH: a cloud server is a normal server
	}
	if uuid, ok := strings.CutPrefix(path, "/cloud-tokens/"); ok && r.Method == http.MethodDelete {
		// CloudProviderTokensController::destroy: 400 while servers use the token.
		for _, s := range f.cloudServers {
			if s.TokenUUID == uuid {
				writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Cannot delete token that is used by servers."})
				return true
			}
		}
	}
	return false
}

func anyList(v any) []any {
	list, _ := v.([]any)
	return list
}

func anyMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func emulatorHetznerTypeIn(serverType map[string]any, location string) bool {
	for _, l := range anyList(serverType["locations"]) {
		if anyMap(l)["name"] == location {
			return true
		}
	}
	return false
}

// findCloudToken copies the token lookup of the controllers: 422 without a token uuid, 404 for a
// token that the team does not have or that is of another cloud. input is the body of a create, or
// nil for the query of a catalog.
func (f *Emulator) findCloudToken(w http.ResponseWriter, r *http.Request, cloud string, input map[string]any) *emulatedCloudToken {
	var tokenUUID string
	if input != nil {
		tokenUUID = stringOrEmpty(input["cloud_provider_token_uuid"])
		if tokenUUID == "" {
			tokenUUID = stringOrEmpty(input["cloud_provider_token_id"])
		}
	} else {
		q := r.URL.Query()
		tokenUUID = strings.TrimSpace(q.Get("cloud_provider_token_uuid"))
		if tokenUUID == "" {
			tokenUUID = strings.TrimSpace(q.Get("cloud_provider_token_id"))
		}
		if tokenUUID == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": map[string][]string{
				"cloud_provider_token_uuid": {"The cloud provider token uuid field is required when cloud provider token id is not present."},
				"cloud_provider_token_id":   {"The cloud provider token id field is required when cloud provider token uuid is not present."},
			}})
			return nil
		}
	}
	if k := f.cloudTokens[tokenUUID]; k != nil && k.Provider == cloud {
		return k
	}
	writeJSON(w, http.StatusNotFound, map[string]any{"message": emulatorClouds[cloud] + " cloud provider token not found."})
	return nil
}

// cloudServerFields are the create fields of each cloud and their rules ($allowedFields and the
// validator of createServer), without the shared ones.
var cloudServerFields = map[string]map[string]string{
	"hetzner": {
		"location": "required|string", "server_type": "required|string", "image": "required|integer",
		"enable_ipv4": "boolean", "enable_ipv6": "boolean", "enable_backups": "boolean",
		"hetzner_ssh_key_ids": "array|integer", "hetzner_firewall_ids": "array|integer", "hetzner_network_ids": "array|integer",
		"cloud_init_script": "cloud-init",
	},
	"digitalocean": {
		"region": "required|string", "size": "required|string", "image": "required",
		"enable_ipv6": "boolean", "monitoring": "boolean", "digitalocean_ssh_key_ids": "array|integer", "cloud_init_script": "cloud-init",
	},
	"vultr": {
		"region": "required|string", "plan": "required|string", "os_id": "required|integer",
		"enable_ipv6": "boolean", "disable_public_ipv4": "boolean", "vultr_ssh_key_ids": "array|string", "cloud_init_script": "cloud-init",
	},
	"hostinger": {
		"item_id": "required|string", "data_center_id": "required|integer", "template_id": "required|integer",
		"enable_backups": "boolean", "public_key_ids": "array|integer", "post_install_script_id": "integer",
	},
}

// emulatorCloudInitYAMLError is checkCloudInitScript of the cloud-init scripts for the
// cloud_init_script field (ValidCloudInitYaml with the attribute "cloud init script").
func emulatorCloudInitYAMLError(script string) string {
	switch {
	case strings.HasPrefix(script, "#!"):
	case strings.HasPrefix(script, "#cloud-config"):
		if emulatorTabIndent.MatchString(emulatorCloudConfigHeader.ReplaceAllString(script, "")) {
			return "The cloud init script must be valid YAML format. Error: A YAML file cannot contain tabs as indentation."
		}
	case emulatorTabIndent.MatchString(script):
		return "The cloud init script must be either a valid bash script (starting with #!) or valid cloud-config YAML. YAML parse error: A YAML file cannot contain tabs as indentation."
	}
	return ""
}

// emulatorCloudHostnameLabel is a label of ValidHostname (after strtolower).
var emulatorCloudHostnameLabel = regexp.MustCompile(`^[a-z0-9-]{1,63}$`)

// validCloudServerName copies App\Rules\ValidHostname (with max:253).
func validCloudServerName(name string) string {
	if len(name) > 253 {
		return "The name field must not be greater than 253 characters."
	}
	for _, label := range strings.Split(strings.ToLower(name), ".") {
		if !emulatorCloudHostnameLabel.MatchString(label) || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "The name contains invalid characters. Only letters (a-z, A-Z), numbers (0-9), hyphens (-), and dots (.) are allowed."
		}
	}
	return ""
}

// validateCloudServer copies the validator and the allowed-fields check of createServer.
func validateCloudServer(w http.ResponseWriter, cloud string, input map[string]any) bool {
	errs := validationErrors{}
	if input["cloud_provider_token_uuid"] == nil && input["cloud_provider_token_id"] == nil {
		errs.add("cloud_provider_token_uuid", "The cloud provider token uuid field is required when cloud provider token id is not present.")
		errs.add("cloud_provider_token_id", "The cloud provider token id field is required when cloud provider token uuid is not present.")
	}
	if key, ok := input["private_key_uuid"].(string); !ok || key == "" {
		errs.add("private_key_uuid", "The private key uuid field is required.")
	}
	switch name := input["name"].(type) {
	case nil:
	case string:
		if msg := validCloudServerName(name); msg != "" {
			errs.add("name", msg)
		}
	default:
		errs.add("name", "The name field must be a string.")
	}
	rules := map[string]string{"instant_validate": "boolean"}
	for field, rule := range cloudServerFields[cloud] {
		rules[field] = rule
	}
	for _, field := range sortedKeys(rules) {
		v, rule, label := input[field], rules[field], strings.ReplaceAll(field, "_", " ")
		switch {
		case v == nil:
			if strings.HasPrefix(rule, "required") {
				errs.add(field, "The "+label+" field is required.")
			}
		case strings.HasSuffix(rule, "string") && !strings.HasPrefix(rule, "array"):
			if _, ok := v.(string); !ok {
				errs.add(field, "The "+label+" field must be a string.")
			}
		case strings.HasSuffix(rule, "integer") && !strings.HasPrefix(rule, "array"):
			if n, ok := v.(float64); !ok || n != float64(int64(n)) {
				errs.add(field, "The "+label+" field must be an integer.")
			}
		case rule == "boolean":
			if _, ok := v.(bool); !ok {
				errs.add(field, "The "+label+" field must be true or false.")
			}
		case strings.HasPrefix(rule, "array"):
			list, ok := v.([]any)
			if !ok {
				errs.add(field, "The "+label+" field must be an array.")
				continue
			}
			for i, item := range list {
				n, isNumber := item.(float64)
				_, isString := item.(string)
				if (rule == "array|integer" && (!isNumber || n != float64(int64(n)))) || (rule == "array|string" && !isString) {
					errs.add(fmt.Sprintf("%s.%d", field, i), fmt.Sprintf("The %s.%d field must be %s.", field, i, map[string]string{"array|integer": "an integer", "array|string": "a string"}[rule]))
				}
			}
		case rule == "cloud-init":
			if s, ok := v.(string); !ok {
				errs.add(field, "The "+label+" field must be a string.")
			} else if msg := emulatorCloudInitYAMLError(s); msg != "" {
				errs.add(field, msg)
			}
		}
	}
	allowed := []string{"cloud_provider_token_uuid", "cloud_provider_token_id", "name", "private_key_uuid", "instant_validate"}
	for field := range cloudServerFields[cloud] {
		allowed = append(allowed, field)
	}
	errs.checkAllowed(input, allowed...)
	return !errs.reject(w)
}

// emulatorCatalogHas reports whether a catalog has an item whose key is value.
func emulatorCatalogHas(path, key string, value any) bool {
	if n, ok := value.(float64); ok {
		value = int(n)
	}
	for _, item := range emulatorCatalogs[path] {
		if item[key] == value {
			return true
		}
	}
	return false
}

// emulatorCatalogItem returns the catalog item whose key is value, or nil.
func emulatorCatalogItem(path, key string, value any) map[string]any {
	for _, item := range emulatorCatalogs[path] {
		if item[key] == value {
			return item
		}
	}
	return nil
}

// cloudRefusal is the field of the create that the emulated cloud refuses, or "". The clouds refuse
// what their catalogs do not have; Coolify then answers 502 (500 for Hostinger).
func cloudRefusal(cloud string, input map[string]any) string {
	ids := func(field string) []any { list, _ := input[field].([]any); return list }
	allIn := func(field, path string) bool {
		for _, id := range ids(field) {
			if !emulatorCatalogHas(path, "id", id) {
				return false
			}
		}
		return true
	}
	switch cloud {
	case "hetzner":
		location := stringOrEmpty(input["location"])
		serverType := emulatorCatalogItem("/hetzner/server-types", "name", input["server_type"])
		switch {
		case !emulatorCatalogHas("/hetzner/locations", "name", location):
			return "location"
		case serverType == nil || !emulatorHetznerTypeIn(serverType, location):
			return "server_type"
		case !emulatorCatalogHas("/hetzner/images", "id", input["image"]):
			return "image"
		case !allIn("hetzner_ssh_key_ids", "/hetzner/ssh-keys"):
			return "ssh_keys"
		case !allIn("hetzner_firewall_ids", "/hetzner/firewalls"):
			return "firewalls"
		case !allIn("hetzner_network_ids", "/hetzner/networks"):
			return "networks"
		}
	case "digitalocean":
		region := emulatorCatalogItem("/digitalocean/regions", "slug", input["region"])
		image := input["image"]
		if n, ok := image.(float64); ok {
			image = int(n)
		}
		switch {
		case region == nil:
			return "region"
		case !slices.Contains(anyList(region["sizes"]), input["size"]):
			return "size"
		case emulatorCatalogItem("/digitalocean/images", "slug", image) == nil && emulatorCatalogItem("/digitalocean/images", "id", image) == nil:
			return "image"
		case !allIn("digitalocean_ssh_key_ids", "/digitalocean/ssh-keys"):
			return "ssh_keys"
		}
	case "vultr":
		plan := emulatorCatalogItem("/vultr/plans", "id", input["plan"])
		switch {
		case !emulatorCatalogHas("/vultr/regions", "id", input["region"]):
			return "region"
		case plan == nil || !slices.Contains(anyList(plan["locations"]), input["region"]):
			return "plan"
		case !emulatorCatalogHas("/vultr/os", "id", input["os_id"]):
			return "os_id"
		case !allIn("vultr_ssh_key_ids", "/vultr/ssh-keys"):
			return "sshkey_id"
		}
	case "hostinger":
		found := false
		for _, item := range emulatorCatalogs["/hostinger/catalog"] {
			for _, price := range anyList(item["prices"]) {
				found = found || anyMap(price)["id"] == input["item_id"]
			}
		}
		switch {
		case !found:
			return "item_id"
		case !emulatorCatalogHas("/hostinger/data-centers", "id", input["data_center_id"]):
			return "data_center_id"
		case !emulatorCatalogHas("/hostinger/templates", "id", input["template_id"]):
			return "template_id"
		case input["post_install_script_id"] != nil && !emulatorCatalogHas("/hostinger/post-install-scripts", "id", input["post_install_script_id"]):
			return "post_install_script_id"
		case !allIn("public_key_ids", "/hostinger/ssh-keys"):
			return "public_key_ids"
		}
	}
	return ""
}

// createCloudServer copies createServer of the cloud's controller, in its order: validation, the
// deploy permission for scripts and extra keys, the defaults and instant_validate, the network
// rule, the cloud token, the private key, then the cloud (which refuses what it does not have).
func (f *Emulator) createCloudServer(w http.ResponseWriter, r *http.Request, cloud string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok || !validateCloudServer(w, cloud, input) {
		return
	}
	forbidden := func(reason string) {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy. " + reason})
	}
	extraKeys := map[string]string{"hetzner": "hetzner_ssh_key_ids", "digitalocean": "digitalocean_ssh_key_ids", "vultr": "vultr_ssh_key_ids", "hostinger": "public_key_ids"}[cloud]
	keys, _ := input[extraKeys].([]any)
	if !f.deployAbility {
		switch {
		case cloud == "hostinger" && (input["post_install_script_id"] != nil || len(keys) > 0):
			forbidden("A post-install script or extra SSH keys run as root on the new server, so it needs a token with the deploy permission.")
			return
		case cloud != "hostinger" && (input["cloud_init_script"] != nil || len(keys) > 0):
			forbidden("A cloud-init script or extra SSH keys run as root on the new server, so it needs a token with the deploy permission.")
			return
		}
	}
	validate := f.deployAbility
	if v, ok := input["instant_validate"].(bool); ok {
		validate = v
	}
	if validate && !f.deployAbility {
		forbidden("Instant validation installs Docker and starts the proxy on the new server, so it needs a token with the deploy permission.")
		return
	}
	enabled := func(field string, def bool) bool {
		if v, ok := input[field].(bool); ok {
			return v
		}
		return def
	}
	switch {
	case cloud == "hetzner" && !enabled("enable_ipv4", true) && !enabled("enable_ipv6", true):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": map[string][]string{
			"enable_ipv4": {"Enable at least one public IP protocol."}, "enable_ipv6": {"Enable at least one public IP protocol."}}})
		return
	case cloud == "vultr" && enabled("disable_public_ipv4", false) && !enabled("enable_ipv6", true):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": map[string][]string{
			"enable_ipv6": {"Enable IPv6 when disabling public IPv4."}}})
		return
	}
	token := f.findCloudToken(w, r, cloud, input)
	if token == nil {
		return
	}
	keyUUID := stringOrEmpty(input["private_key_uuid"])
	if _, ok := f.privateKeys[keyUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private key not found."})
		return
	}
	if field := cloudRefusal(cloud, input); field != "" {
		title := emulatorClouds[cloud]
		if cloud == "hostinger" {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"message": "Failed to create Hostinger server."})
			return
		}
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"message": fmt.Sprintf("Failed to create %s server. %s rejected the request as invalid. Check the selected values and your account limits. Invalid fields: %s.",
				title, title, field),
			"provider_status": 422, "provider_error_code": "invalid_input",
		})
		return
	}

	name := strings.ToLower(stringOrEmpty(input["name"]))
	if name == "" {
		name = "emulated-" + emulatorUUID()[:8] // generate_random_name()
	}
	f.nextID++
	var machineID any = int64(9_000_000 + f.nextID)
	if cloud == "vultr" {
		machineID = fmt.Sprintf("2a3b4c5d-0000-4000-8000-%012d", f.nextID)
	}
	srv := &emulatedServer{
		ID: f.nextID, UUID: emulatorUUID(), Name: name, IP: fmt.Sprintf("203.0.113.%d", f.nextID%250+1), Port: 22, User: "root",
		PrivateKeyUUID: keyUUID, ProxyType: "TRAEFIK", ServerRole: "both",
	}
	f.servers[srv.UUID] = srv
	f.cloudServers[srv.UUID] = &emulatedCloudServer{Cloud: cloud, TokenUUID: token.UUID, MachineID: machineID}
	f.cloudMachines[cloud] = append(f.cloudMachines[cloud], machineID)
	f.justCreated = srv.UUID
	answer := map[string]any{"uuid": srv.UUID, emulatorMachineIDFields[cloud]: machineID, "ip": srv.IP}
	if cloud == "hostinger" {
		answer["provisioning"] = false
	}
	writeJSON(w, http.StatusCreated, answer)
}

// getCloudServer copies server_by_uuid: the server with the cloud token id and the id of the
// machine at its cloud (null for the other clouds).
func (f *Emulator) getCloudServer(w http.ResponseWriter, uuid string) {
	if f.failingReadBack(w, uuid) {
		return
	}
	out := f.serverJSON(f.servers[uuid])
	for _, field := range emulatorMachineIDFields {
		out[field] = nil
	}
	cs := f.cloudServers[uuid]
	out[emulatorMachineIDFields[cs.Cloud]] = cs.MachineID
	out["cloud_provider_token_id"] = 1
	writeJSON(w, http.StatusOK, out)
}

// deleteCloudServer copies delete_server for a cloud server: delete_from_provider must be a
// boolean, works only for Hetzner, DigitalOcean and Vultr, needs a token of that cloud in the team
// and the deploy permission. The machine is deleted with the server (Coolify does it in a job).
func (f *Emulator) deleteCloudServer(w http.ResponseWriter, r *http.Request, uuid string) {
	fromProvider := false
	if v, sent := r.URL.Query()["delete_from_provider"]; sent {
		b, err := strconv.ParseBool(v[0])
		if err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "delete_from_provider must be a boolean."})
			return
		}
		fromProvider = b
	}
	cs := f.cloudServers[uuid]
	if fromProvider {
		if cs.Cloud == "hostinger" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Server is not linked to a cloud provider."})
			return
		}
		hasToken := false
		for _, k := range f.cloudTokens {
			hasToken = hasToken || k.Provider == cs.Cloud
		}
		if !hasToken {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "No " + cs.Cloud + " token found for this team. Add one before deleting the server from the cloud provider."})
			return
		}
		if !f.deployAbility {
			writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy. Deleting the resources or the cloud server needs a token with the deploy permission."})
			return
		}
		f.cloudMachines[cs.Cloud] = slices.DeleteFunc(f.cloudMachines[cs.Cloud], func(id any) bool { return id == cs.MachineID })
	}
	delete(f.cloudServers, uuid)
	delete(f.servers, uuid)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Server deleted."})
}
