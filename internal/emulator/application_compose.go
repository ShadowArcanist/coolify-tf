package emulator

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// Docker Compose applications and domain conflicts of ApplicationsController.php (v4.7.10).
//
// Create stores docker_compose_domains as sent (#L1844-L1917); then LoadComposeFile reads the compose
// file from the repository (Application::loadComposeFile) and drops the domains of services that the
// file does not have (reconcileDockerComposeDomains). The emulator knows the compose files of
// emulatorComposeFiles; it "runs" the job when an update of docker_compose_domains finds no compose
// file (the provider then waits and sends the update again). Update keeps only services of the
// compose file and changes nothing when none is left (#L3925-L3990, #L4060-L4068).
//
// checkIfDomainIsAlreadyUsedViaAPI (bootstrap/helpers/domains.php#L273) finds the domains of other
// applications (fqdn and the compose domains) and service applications; without
// force_domain_override the request gets 409.

// emulatorComposeFiles are compose files by repository and path (base_directory + docker_compose_location).
var emulatorComposeFiles = map[string]string{
	"coollabsio/coolify-examples/internal/double-mount/docker-compose.yaml": "services:\n  web1:\n    image: 'nginx:alpine'\n  web2:\n    image: 'nginx:alpine'\n",
}

var emulatorDomainConflictKey = regexp.MustCompile(`^([^/:\[]+|\[[^\]]+\]):\d+`)

// domainConflictKey copies domainConflictKey(): without the scheme, a final "/" and the port.
func domainConflictKey(domain string) string {
	domain = strings.TrimSuffix(domain, "/")
	domain = regexp.MustCompile(`(?i)^https?://`).ReplaceAllString(domain, "")
	return emulatorDomainConflictKey.ReplaceAllString(domain, "$1")
}

// splitDomains copies applicationDomainList(): the comma separated URLs, trimmed, without empty ones.
func splitDomains(v any) []string {
	var out []string
	for _, d := range strings.Split(stringOrEmpty(v), ",") {
		if d = strings.TrimSpace(d); d != "" {
			out = append(out, d)
		}
	}
	return out
}

// composeDomains returns the stored docker_compose_domains of an application.
func composeDomains(app map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	_ = json.Unmarshal([]byte(stringOrEmpty(app["docker_compose_domains"])), &out)
	return out
}

// domainConflicts copies checkIfDomainIsAlreadyUsedViaAPI for the applications and services of
// the emulator; except is the uuid of the application that is updated.
func (f *Emulator) domainConflicts(urls []string, except string) []map[string]any {
	wanted := map[string]bool{}
	for _, u := range urls {
		wanted[domainConflictKey(u)] = true
	}
	var conflicts []map[string]any
	add := func(domain, name, uuid, kind, message string) {
		conflicts = append(conflicts, map[string]any{"domain": domain, "resource_name": name, "resource_uuid": uuid, "resource_type": kind, "message": message})
	}
	for _, uuid := range sortedKeys(f.applications) {
		a := f.applications[uuid]
		if uuid == except {
			continue
		}
		name := stringOrEmpty(a.Fields["name"])
		for _, d := range splitDomains(a.Fields["fqdn"]) {
			if wanted[domainConflictKey(d)] {
				add(d, name, uuid, "application", "Domain "+d+" is already in use by application '"+name+"'")
			}
		}
		if a.Fields["build_pack"] != "dockercompose" {
			continue
		}
		services := composeDomains(a.Fields)
		for _, service := range sortedKeys(services) {
			for _, d := range splitDomains(services[service]["domain"]) {
				if wanted[domainConflictKey(d)] {
					add(d, name, uuid, "application", "Domain "+d+" is already in use by application '"+name+"' (service: "+service+")")
				}
			}
		}
	}
	for _, uuid := range sortedKeys(f.services) {
		s := f.services[uuid]
		for _, app := range sortedKeys(s.Applications) {
			if s.Applications[app] == nil {
				continue
			}
			for _, d := range splitDomains(*s.Applications[app]) {
				if wanted[domainConflictKey(d)] {
					add(d, s.Name, uuid, "service", "Domain "+d+" is already in use by service '"+s.Name+"'")
				}
			}
		}
	}
	return conflicts
}

// rejectDomainConflicts answers 409 when the URLs are in use and force_domain_override is not set.
func (f *Emulator) rejectDomainConflicts(w http.ResponseWriter, input map[string]any, urls []string, except string) bool {
	if force, _ := input["force_domain_override"].(bool); force || len(urls) == 0 {
		return false
	}
	conflicts := f.domainConflicts(urls, except)
	if len(conflicts) == 0 {
		return false
	}
	writeJSON(w, http.StatusConflict, map[string]any{
		"message":   "Domain conflicts detected. Use force_domain_override=true to proceed.",
		"conflicts": conflicts,
		"warning":   "Using the same domain for multiple resources can cause routing conflicts and unpredictable behavior.",
	})
	return true
}

// proxyShouldRun copies Server::isProxyShouldRun for the server of the destination.
func (f *Emulator) proxyShouldRun(destinationUUID string) bool {
	d, ok := f.destinations[destinationUUID]
	if !ok {
		return false
	}
	srv, ok := f.servers[d.ServerUUID]
	return ok && srv.ProxyType != "NONE" && srv.ServerRole != "build"
}

// checkComposeDomains copies the validation of docker_compose_domains and the duplicate, conflict
// checks; it returns the items, or false after an answer.
func (f *Emulator) checkComposeDomains(w http.ResponseWriter, input map[string]any, except string) ([]map[string]any, bool) {
	list, ok := input["docker_compose_domains"].([]any)
	if !ok && input["docker_compose_domains"] != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"docker_compose_domains": {"The docker compose domains field must be an array."}}})
		return nil, false
	}
	var items []map[string]any
	var urls []string
	for _, item := range list {
		entry, _ := item.(map[string]any)
		for k := range entry {
			if !slices.Contains([]string{"name", "domain", "redirect"}, k) {
				entry = nil
			}
		}
		if entry == nil || stringOrEmpty(entry["name"]) == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string][]string{"docker_compose_domains": {"An item in the docker_compose_domains array has invalid fields. Only name, domain, and redirect fields are supported."}}})
			return nil, false
		}
		if r, sent := entry["redirect"]; sent && r != nil && !slices.Contains([]any{"www", "non-www", "both"}, r) {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string][]string{"docker_compose_domains.0.redirect": {"The selected docker_compose_domains.0.redirect is invalid."}}})
			return nil, false
		}
		items = append(items, entry)
		urls = append(urls, splitDomains(entry["domain"])...)
	}
	seen := map[string]bool{}
	for _, u := range urls {
		if force, _ := input["force_domain_override"].(bool); seen[u] && !force {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string][]string{"docker_compose_domains": {"The current request contains conflicting URLs: " + u + " Use force_domain_override=true to proceed."}}})
			return nil, false
		}
		seen[u] = true
	}
	if f.rejectDomainConflicts(w, input, urls, except) {
		return nil, false
	}
	return items, true
}

// storeComposeDomains copies normalizeDockerComposeDomainPorts: the domains without their ports,
// the ports of all compose domains in domain_port_overrides. Nothing changes without items.
func storeComposeDomains(app map[string]any, items []map[string]any, existing map[string]any) {
	if len(items) == 0 {
		return
	}
	stored := map[string]map[string]any{}
	var all []string
	for _, item := range items {
		entry := map[string]any{"domain": ""}
		if portless, _ := applicationDomains(item["domain"], nil); portless != nil {
			entry["domain"] = portless
		}
		if r, _ := item["redirect"].(string); r != "" {
			entry["redirect"] = r
		}
		stored[stringOrEmpty(item["name"])] = entry
		all = append(all, splitDomains(item["domain"])...)
	}
	b, _ := json.Marshal(stored)
	app["docker_compose_domains"] = string(b)
	_, app["domain_port_overrides"] = applicationDomains(strings.Join(all, ","), existing)
}

// loadCompose copies LoadComposeFile: the compose file of the repository, and only the domains of
// its services; false when the emulator does not know the file (the job fails).
func loadCompose(app map[string]any) bool {
	compose, ok := emulatorComposeFiles[stringOrEmpty(app["git_repository"])+strings.TrimSuffix(stringOrEmpty(app["base_directory"]), "/")+
		stringOrEmpty(app["docker_compose_location"])]
	if !ok {
		return false
	}
	app["docker_compose_raw"] = compose
	apps, dbs := parseCompose(compose)
	domains := composeDomains(app)
	for name := range domains {
		if !slices.Contains(apps, name) && !slices.Contains(dbs, name) {
			delete(domains, name)
		}
	}
	app["docker_compose_domains"] = nil
	if len(domains) > 0 {
		b, _ := json.Marshal(domains)
		app["docker_compose_domains"] = string(b)
	}
	return true
}

// updateComposeDomains copies the docker_compose_domains part of update_by_uuid; it returns false
// after an answer.
func (f *Emulator) updateComposeDomains(w http.ResponseWriter, a *emulatedApplication, input map[string]any) bool {
	if _, sent := input["docker_compose_domains"]; !sent {
		return true
	}
	if a.Fields["docker_compose_raw"] == nil {
		// The provider sends the update again: the job has run in the meantime.
		if a.Fields["build_pack"] == "dockercompose" {
			loadCompose(a.Fields)
		}
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string]any{"docker_compose_domains": "Cannot set docker_compose_domains without docker_compose_raw. Reload the compose file from the git repository first."}})
		return false
	}
	items, ok := f.checkComposeDomains(w, input, a.UUID)
	if !ok {
		return false
	}
	apps, dbs := parseCompose(stringOrEmpty(a.Fields["docker_compose_raw"]))
	existing := composeDomains(a.Fields)
	var kept []map[string]any
	for _, item := range items {
		name := stringOrEmpty(item["name"])
		if !slices.Contains(apps, name) && !slices.Contains(dbs, name) {
			continue
		}
		if _, sent := item["redirect"]; !sent {
			item["redirect"] = existing[name]["redirect"]
		}
		kept = append(kept, item)
	}
	overrides, _ := a.Fields["domain_port_overrides"].(map[string]any)
	storeComposeDomains(a.Fields, kept, overrides)
	return true
}
