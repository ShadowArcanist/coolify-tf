package emulator

import (
	"net/http"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Server registry logins copy index, login and logout of
// app/Http/Controllers/Api/ServerDockerRegistriesController.php and normalizeRegistry of
// app/Services/DockerRegistryLogins.php. The emulator keeps the Docker config of each server as
// registry => username; docker login accepts any password.

var (
	emulatorRegistryPattern = regexp.MustCompile(`^(?:[a-z0-9]([a-z0-9.-]*[a-z0-9])?|\[[0-9a-f:.]+\])(:[0-9]{1,5})?$`)
	emulatorRegistryScheme  = regexp.MustCompile(`^[a-z][a-z0-9+.-]*://`)
	emulatorRegistryRoute   = regexp.MustCompile(`^/servers/([^/]+)/registries(?:/([^/]+))?$`)
)

// AllowReadSensitive gives the emulator token the read:sensitive permission. Only the registry
// routes, the database GET, the application GET and list, the server proxy (its configuration) and
// the validation logs of a server check it: the other areas answer as to a token without it.
func (f *Emulator) AllowReadSensitive() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readSensitiveAbility = true
}

// RegistryLogin returns the username of the login of the server for the registry.
func (f *Emulator) RegistryLogin(serverUUID, registry string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	username, ok := f.registryLogins[serverUUID][registry]
	return username, ok
}

// normalizeRegistry copies DockerRegistryLogins::normalizeRegistry().
func normalizeRegistry(key string) string {
	host := strings.ToLower(strings.TrimSpace(key))
	host = emulatorRegistryScheme.ReplaceAllString(host, "")
	host, _, _ = strings.Cut(host, "/")
	switch host {
	case "index.docker.io", "registry-1.docker.io", "registry.hub.docker.com", "docker.io":
		return "docker.io"
	}
	return host
}

// routeServerRegistries handles the registry routes and reports false for other paths. The
// abilities come from routes/api.php: index read:sensitive, login write and deploy, logout delete.
func (f *Emulator) routeServerRegistries(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	m := emulatorRegistryRoute.FindStringSubmatch(path)
	if m == nil {
		return false
	}
	serverUUID, registry := m[1], m[2]
	switch {
	case registry == "" && r.Method == http.MethodGet:
		if !f.readSensitiveAbility {
			writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: read:sensitive"})
			return true
		}
		f.listServerRegistries(w, serverUUID)
	case registry == "" && r.Method == http.MethodPost:
		if !f.deployAbility {
			writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy"})
			return true
		}
		f.loginServerRegistry(w, r, serverUUID, body)
	case registry != "" && r.Method == http.MethodDelete:
		f.logoutServerRegistry(w, serverUUID, registry)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"message": "Method not allowed."})
	}
	return true
}

func (f *Emulator) listServerRegistries(w http.ResponseWriter, serverUUID string) {
	srv, ok := f.servers[serverUUID]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return
	}
	rows := []map[string]any{}
	var errorMessage any
	if !srv.IsReachable || !srv.IsUsable {
		errorMessage = "The server is not reachable. Validate the server to read its registry logins."
	} else {
		logins := f.registryLogins[serverUUID]
		registries := make([]string, 0, len(logins))
		for registry := range logins {
			registries = append(registries, registry)
		}
		sort.Strings(registries)
		for _, registry := range registries {
			rows = append(rows, map[string]any{"registry": registry, "logged_in": true, "source": "auths",
				"username": logins[registry], "used_by": []any{}})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"registries": rows, "error": errorMessage})
}

func (f *Emulator) loginServerRegistry(w http.ResponseWriter, r *http.Request, serverUUID string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	if registry, ok := input["registry"].(string); ok {
		input["registry"] = normalizeRegistry(registry)
	}
	errs := validationErrors{}
	for _, field := range []string{"registry", "username", "password"} {
		value, isString := input[field].(string)
		switch {
		case input[field] == nil:
			errs.add(field, "The "+field+" field is required.")
		case !isString:
			errs.add(field, "The "+field+" field must be a string.")
		case field == "password" && utf8.RuneCountInString(value) > 20000:
			errs.add(field, "The password field must not be greater than 20000 characters.")
		case field != "password" && utf8.RuneCountInString(value) > 255:
			errs.add(field, "The "+field+" field must not be greater than 255 characters.")
		case field == "registry" && !emulatorRegistryPattern.MatchString(value):
			errs.add(field, "Enter a registry host, for example ghcr.io or registry.example.com:5000.")
		case field == "username" && strings.ContainsAny(value, " \t\n\r\f\v"):
			errs.add(field, "The username must not contain spaces.")
		}
	}
	errs.checkAllowed(input, "registry", "username", "password")
	if errs.reject(w) {
		return
	}
	srv, ok := f.servers[serverUUID]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return
	}
	if !srv.IsReachable || !srv.IsUsable {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "The server is not reachable. Validate the server first."})
		return
	}
	if f.registryLogins == nil {
		f.registryLogins = map[string]map[string]string{}
	}
	if f.registryLogins[serverUUID] == nil {
		f.registryLogins[serverUUID] = map[string]string{}
	}
	registry := stringOrEmpty(input["registry"])
	f.registryLogins[serverUUID][registry] = stringOrEmpty(input["username"])
	writeJSON(w, http.StatusOK, map[string]any{"message": "Logged in to " + registry + "."})
}

func (f *Emulator) logoutServerRegistry(w http.ResponseWriter, serverUUID, registry string) {
	registry = normalizeRegistry(registry)
	if len(registry) > 255 || !emulatorRegistryPattern.MatchString(registry) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"registry": {"Enter a registry host, for example ghcr.io or registry.example.com:5000."}}})
		return
	}
	srv, ok := f.servers[serverUUID]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return
	}
	if !srv.IsReachable || !srv.IsUsable {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "The server is not reachable. Validate the server first."})
		return
	}
	// docker logout of a registry without a login only prints "Not logged in" and succeeds.
	delete(f.registryLogins[serverUUID], registry)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Logged out from " + registry + "."})
}
