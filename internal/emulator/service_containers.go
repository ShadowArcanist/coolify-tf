package emulator

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// The containers of services copy index, show and update of
// app/Http/Controllers/Api/ServiceApplicationsController.php (with
// app/Actions/Service/UpdateServiceApplicationFromApi.php) and ServiceDatabasesController.php. The
// settings of a container start with Coolify's column defaults; its image is the one of the Compose
// file, and a new image is written into it. Emulated servers have no log drain.

var (
	emulatorServiceContainerRoute = regexp.MustCompile(`^/services/([^/]+)/(applications|databases)(?:/([^/]+))?$`)
	emulatorComposeImage          = regexp.MustCompile(`(?m)^\s+image:\s*['"]?([^'"\s]+)['"]?\s*$`)
)

// composeImages returns the image of each container of a Compose file.
func composeImages(compose string) map[string]string {
	images := map[string]string{}
	blocks := emulatorComposeService.FindAllStringSubmatchIndex(compose, -1)
	for i, m := range blocks {
		end := len(compose)
		if i+1 < len(blocks) {
			end = blocks[i+1][0]
		}
		if image := emulatorComposeImage.FindStringSubmatch(compose[m[1]:end]); image != nil {
			images[compose[m[2]:m[3]]] = image[1]
		}
	}
	return images
}

// routeServiceContainers handles the container routes of services and reports false for other paths.
func (f *Emulator) routeServiceContainers(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	m := emulatorServiceContainerRoute.FindStringSubmatch(path)
	if m == nil {
		return false
	}
	serviceUUID, kind, uuid := m[1], m[2], m[3]
	s, ok := f.services[serviceUUID]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Service not found."})
		return true
	}
	if uuid == "" {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"message": "Method not allowed."})
			return true
		}
		out := []map[string]any{}
		for _, name := range f.containerNames(s, kind) {
			out = append(out, f.serviceContainerJSON(s, kind, name))
		}
		writeJSON(w, http.StatusOK, out)
		return true
	}
	name, found := "", false
	for _, n := range f.containerNames(s, kind) {
		if s.UUID+"-"+n == uuid {
			name, found = n, true
		}
	}
	if !found {
		message := map[string]string{"applications": "Service application not found.", "databases": "Service database not found."}[kind]
		writeJSON(w, http.StatusNotFound, map[string]any{"message": message})
		return true
	}
	switch {
	case r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, f.serviceContainerJSON(s, kind, name))
	case r.Method == http.MethodPatch && kind == "applications":
		f.updateServiceApplication(w, r, s, name, body)
	case r.Method == http.MethodPatch:
		f.updateServiceDatabase(w, r, s, name, body)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"message": "Method not allowed."})
	}
	return true
}

// containerNames returns the names of the application or database containers of the service, sorted.
func (f *Emulator) containerNames(s *emulatedService, kind string) []string {
	if kind == "databases" {
		return slices.Sorted(slices.Values(s.Databases))
	}
	return sortedKeys(s.Applications)
}

// containerSettings returns the settings of the container, with the column defaults on first use.
func (f *Emulator) containerSettings(s *emulatedService, kind, name string) map[string]any {
	uuid := s.UUID + "-" + name
	if f.serviceContainers == nil {
		f.serviceContainers = map[string]map[string]any{}
	}
	if settings, ok := f.serviceContainers[uuid]; ok {
		return settings
	}
	settings := map[string]any{"human_name": nil, "description": nil, "exclude_from_status": false, "is_log_drain_enabled": false, "status": "exited"}
	if kind == "databases" {
		settings["is_public"], settings["public_port"], settings["public_port_timeout"] = false, nil, 3600
	} else {
		settings["is_gzip_enabled"], settings["is_stripprefix_enabled"], settings["is_force_https_enabled"] = true, true, true
		settings["is_permanent_redirect_enabled"], settings["redirect"], settings["traefik_certificate_resolver"] = false, "both", nil
		settings["max_restart_count"], settings["noindex_domains"] = 0, nil
	}
	f.serviceContainers[uuid] = settings
	return settings
}

// serviceContainerJSON is the container as the API answers it (removeSensitiveData).
func (f *Emulator) serviceContainerJSON(s *emulatedService, kind, name string) map[string]any {
	out := map[string]any{"uuid": s.UUID + "-" + name, "name": name}
	var image any
	if v, ok := s.Images[name]; ok {
		image = v
	}
	out["image"] = image
	for k, v := range f.containerSettings(s, kind, name) {
		out[k] = v
	}
	if kind == "applications" {
		out["fqdn"], out["url"] = s.Applications[name], s.Applications[name]
	}
	return out
}

// checkContainerField copies the shared rules of both update validators.
func checkContainerField(errs validationErrors, input map[string]any, field, rule string) {
	value, sent := input[field]
	if !sent {
		return
	}
	switch rule {
	case "nullable-string", "string":
		s, isString := value.(string)
		switch {
		case value == nil && rule == "nullable-string":
		case !isString:
			errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field must be a string.")
		case field == "human_name" && utf8.RuneCountInString(s) > 255:
			errs.add(field, "The human name field must not be greater than 255 characters.")
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field must be true or false.")
		}
	case "integer":
		if value == nil {
			return
		}
		if n, ok := value.(float64); !ok || n != float64(int64(n)) {
			errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field must be an integer.")
		}
	}
}

func (f *Emulator) updateServiceApplication(w http.ResponseWriter, r *http.Request, s *emulatedService, name string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	for field, rule := range map[string]string{"human_name": "nullable-string", "description": "nullable-string", "image": "nullable-string",
		"exclude_from_status": "boolean", "is_log_drain_enabled": "boolean", "is_gzip_enabled": "boolean", "is_stripprefix_enabled": "boolean",
		"is_force_https_enabled": "boolean", "is_permanent_redirect_enabled": "boolean", "max_restart_count": "integer"} {
		checkContainerField(errs, input, field, rule)
	}
	if n, ok := input["max_restart_count"].(float64); ok && n < 0 {
		errs.add("max_restart_count", "The max restart count field must be at least 0.")
	}
	if v, sent := input["traefik_certificate_resolver"]; sent && v != nil {
		if resolver, ok := v.(string); !ok || utf8.RuneCountInString(resolver) > 255 || !emulatorCertificateResolver.MatchString(resolver) {
			errs.add("traefik_certificate_resolver", "The traefik certificate resolver field format is invalid.")
		}
	}
	if v, sent := input["redirect"]; sent && !slices.Contains([]any{"both", "www", "non-www"}, v) {
		errs.add("redirect", "The selected redirect is invalid.")
	}
	// 'noindex_domains' => 'sometimes|array|nullable', 'noindex_domains.*' => 'string'
	// (ServiceApplicationsController.php#L351-L352 at v4.7.10).
	if v, sent := input["noindex_domains"]; sent && v != nil {
		if items, ok := v.([]any); !ok {
			errs.add("noindex_domains", "The noindex domains field must be an array.")
		} else {
			for i, item := range items {
				if _, ok := item.(string); !ok {
					errs.add(fmt.Sprintf("noindex_domains.%d", i), fmt.Sprintf("The noindex domains.%d field must be a string.", i))
				}
			}
		}
	}
	errs.checkAllowed(input, "url", "noindex_domains", "human_name", "description", "image", "exclude_from_status", "is_log_drain_enabled",
		"is_gzip_enabled", "traefik_certificate_resolver", "is_stripprefix_enabled", "is_force_https_enabled", "is_permanent_redirect_enabled",
		"redirect", "max_restart_count")
	if errs.reject(w) {
		return
	}
	fqdn := s.Applications[name]
	if v, sent := input["url"]; sent {
		fqdn = nil
		if normalized, ok := normalizeApplicationDomains(stringOrEmpty(v)).(string); ok {
			fqdn = &normalized
		}
	}
	settings := f.containerSettings(s, "applications", name)
	if redirect, sent := input["redirect"]; sent && redirect != "both" && !hasWwwAndNonWwwDomains(fqdn) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"redirect": {"The www and non-www redirects need both a www and a non-www domain in url."}}})
		return
	}
	if enabled, _ := input["is_log_drain_enabled"].(bool); enabled {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"is_log_drain_enabled": {"Log drain is not enabled on the server for this service."}}})
		return
	}
	// Coolify saves nothing before the checks above pass (save(), UpdateServiceApplicationFromApi.php#L137).
	if _, sent := input["url"]; sent {
		s.Applications[name] = fqdn
		f.syncServiceNoindex(s, name, nil)
	}
	if v, sent := input["noindex_domains"]; sent { // after the URLs; null clears them
		if v == nil {
			v = []any{}
		}
		f.syncServiceNoindex(s, name, v)
	}
	for field, v := range input {
		switch field {
		case "url", "noindex_domains":
		case "image":
			if image, ok := v.(string); ok { // updateCompose(): a new image goes into the Compose file
				s.Images[name] = image
			} else {
				delete(s.Images, name)
			}
		case "max_restart_count":
			n, _ := v.(float64) // validated as an integer
			settings[field] = int64(n)
		default:
			settings[field] = v
		}
	}
	writeJSON(w, http.StatusOK, f.serviceContainerJSON(s, "applications", name))
}

// syncServiceNoindex copies HasNoindexDomains (v4.7.10, the same at v4.5.3 and v4.6.0): the update
// sets the sent noindex domains that are URLs of the container (setNoindexDomains,
// UpdateServiceApplicationFromApi.php#L67-L70), and the saving hook of ServiceApplication drops the
// flags of URLs that the container no longer has (syncNoindexDomains, ServiceApplication.php#L83-L91).
// A nil noindex is the saving hook: it changes nothing when there are no flags.
func (f *Emulator) syncServiceNoindex(s *emulatedService, name string, noindex any) {
	settings := f.containerSettings(s, "applications", name)
	if noindex == nil {
		if items, _ := settings["noindex_domains"].([]any); len(items) == 0 {
			return
		}
		noindex = settings["noindex_domains"]
	}
	app := map[string]any{"fqdn": nil}
	if fqdn := s.Applications[name]; fqdn != nil {
		app["fqdn"] = *fqdn
	}
	syncNoindexDomains(app, noindex)
	settings["noindex_domains"] = app["noindex_domains"]
}

// hasWwwAndNonWwwDomains copies UpdateServiceApplicationFromApi::hasWwwAndNonWwwDomains().
func hasWwwAndNonWwwDomains(fqdn *string) bool {
	if fqdn == nil {
		return false
	}
	www, nonWww := false, false
	for _, d := range strings.Split(*fqdn, ",") {
		u, err := url.Parse(strings.TrimSpace(d))
		if err != nil || u.Hostname() == "" {
			continue
		}
		host := strings.ToLower(u.Hostname())
		www, nonWww = www || strings.HasPrefix(host, "www."), nonWww || !strings.HasPrefix(host, "www.")
	}
	return www && nonWww
}

func (f *Emulator) updateServiceDatabase(w http.ResponseWriter, r *http.Request, s *emulatedService, name string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	for field, rule := range map[string]string{"human_name": "nullable-string", "description": "nullable-string", "image": "string",
		"exclude_from_status": "boolean", "is_log_drain_enabled": "boolean", "is_public": "boolean",
		"public_port": "integer", "public_port_timeout": "integer"} {
		checkContainerField(errs, input, field, rule)
	}
	if n, ok := input["public_port"].(float64); ok && (n < 1 || n > 65535) {
		errs.add("public_port", "The public port field must be between 1 and 65535.")
	}
	if n, ok := input["public_port_timeout"].(float64); ok && n < 1 {
		errs.add("public_port_timeout", "The public port timeout field must be at least 1.")
	}
	errs.checkAllowed(input, "human_name", "description", "image", "exclude_from_status", "is_log_drain_enabled", "is_public",
		"public_port", "public_port_timeout")
	if errs.reject(w) {
		return
	}
	settings := f.containerSettings(s, "databases", name)
	if public, sent := input["is_public"].(bool); sent && public != settings["is_public"] && !f.deployAbility {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy. Making a database public or private " +
			"starts or stops its proxy on the server, so it needs a token with the deploy permission."})
		return
	}
	if enabled, _ := input["is_log_drain_enabled"].(bool); enabled {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"is_log_drain_enabled": {"Log drain is not enabled on the server for this service."}}})
		return
	}
	isPublic, _ := settings["is_public"].(bool)
	if v, ok := input["is_public"].(bool); ok {
		isPublic = v
	}
	port := settings["public_port"]
	if v, ok := input["public_port"]; ok && v != nil {
		port = v
	}
	if isPublic && port == nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"public_port": {"A public port is required when the database is public."}}})
		return
	}
	for field, v := range input {
		switch field {
		case "image":
			s.Images[name] = stringOrEmpty(v)
		case "public_port", "public_port_timeout":
			if n, ok := v.(float64); ok {
				settings[field] = int64(n)
			} else {
				settings[field] = nil
			}
		default:
			settings[field] = v
		}
	}
	writeJSON(w, http.StatusOK, f.serviceContainerJSON(s, "databases", name))
}
