package emulator

import (
	"net/http"
	"regexp"
	"strings"
)

// Moves and deletes of databases and services: move_by_uuid of DatabasesController.php and
// ServicesController.php with moveResourceToEnvironment() of bootstrap/helpers/api.php, and the
// query options of their delete_by_uuid ($request->boolean('delete_volumes', true), ...).

var emulatorMoveOrDelete = regexp.MustCompile(`^/(databases|services)/([^/]+)(/move)?$`)

// emulatorDeleteDefaults are the defaults of the delete options (DeleteResourceJob::dispatch).
var emulatorDeleteDefaults = map[string]bool{"delete_configurations": true, "delete_volumes": true, "docker_cleanup": true,
	"delete_connected_networks": true, "delete_backups": false}

// Environment returns the environment uuid of a database or service.
func (f *Emulator) Environment(uuid string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.resourceEnvironments[uuid]
}

// DeleteOptions returns the delete options of the last DELETE of a database or service, as Coolify
// read them (defaults for missing ones); nil when it was not deleted.
func (f *Emulator) DeleteOptions(uuid string) map[string]bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.deleteOptions[uuid]
}

// queryBoolean copies Laravel's $request->boolean(name, def) for a query option: def when it is
// missing, else "1", "true", "on" and "yes" are true.
func queryBoolean(r *http.Request, name string, def bool) bool {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def
	}
	return v == "1" || v == "true" || v == "on" || v == "yes"
}

func (f *Emulator) routeMoveAndDelete(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	m := emulatorMoveOrDelete.FindStringSubmatch(path)
	if m == nil {
		return false
	}
	kind, uuid, move := m[1], m[2], m[3] != ""
	switch {
	case move && r.Method == http.MethodPost:
		f.moveResource(w, r, kind, uuid, body)
	case !move && r.Method == http.MethodDelete:
		options := map[string]bool{}
		for name, def := range emulatorDeleteDefaults {
			options[name] = queryBoolean(r, name, def)
		}
		if f.deleteOptions == nil {
			f.deleteOptions = map[string]map[string]bool{}
		}
		if kind == "databases" {
			if _, ok := f.databases[uuid]; ok {
				f.deleteOptions[uuid] = options
			}
			f.deleteDatabase(w, uuid)
		} else {
			if _, ok := f.services[uuid]; ok {
				f.deleteOptions[uuid] = options
			}
			f.deleteService(w, uuid)
		}
	default:
		return false
	}
	return true
}

func (f *Emulator) moveResource(w http.ResponseWriter, r *http.Request, kind, uuid string, body []byte) {
	title := "Database"
	_, exists := f.databases[uuid]
	if kind == "services" {
		title = "Service"
		_, exists = f.services[uuid]
	}
	if !exists {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": title + " not found."})
		return
	}
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	target := stringOrEmpty(input["environment_uuid"])
	if strings.TrimSpace(target) == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string]any{"environment_uuid": []string{"The environment uuid field is required."}}})
		return
	}
	extra := map[string]any{}
	for k := range input {
		if k != "environment_uuid" {
			extra[k] = "This field is not allowed."
		}
	}
	if len(extra) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": extra})
		return
	}
	env, ok := f.environments[target]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Target environment not found or not owned by your team."})
		return
	}
	if f.resourceEnvironments[uuid] == env.UUID {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": title + " is already in this environment."})
		return
	}
	f.setEnvironment(uuid, env.UUID)
	writeJSON(w, http.StatusOK, map[string]any{"message": title + " moved successfully.", "uuid": uuid,
		"project_uuid": env.ProjectUUID, "environment_uuid": env.UUID})
}

// setEnvironment records the environment of a new database or service.
func (f *Emulator) setEnvironment(uuid, environmentUUID string) {
	if f.resourceEnvironments == nil {
		f.resourceEnvironments = map[string]string{}
	}
	f.resourceEnvironments[uuid] = environmentUUID
}
