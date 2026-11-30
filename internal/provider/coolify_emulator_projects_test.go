package provider

import (
	"net/http"
	"sort"
	"strings"
	"time"
)

// validateProject copies the validator and the allowed-fields check of
// create_project and update_project. It writes the 422 answer and returns
// false when the input is invalid.
func validateProject(w http.ResponseWriter, input map[string]any, nameRequired bool) bool {
	errs := validationErrors{}
	errs.checkNameDescription(input, nameRequired, true)
	errs.checkAllowed(input, "name", "description")
	return !errs.reject(w)
}

func (f *coolifyEmulator) createProject(w http.ResponseWriter, r *http.Request, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok || !validateProject(w, input, true) {
		return
	}
	f.nextID++
	p := &emulatedProject{
		ID:   f.nextID,
		UUID: emulatorUUID(),
		Name: stringOrEmpty(input["name"]),
		// The model mutator keeps null as null (v4.7; strip_tags only runs on a string).
		Description: stringOrNil(input["description"]),
		CreatedAt:   time.Now().UTC().Format(time.RFC3339Nano),
	}
	f.projects[p.UUID] = p
	// Project::booted() creates a "production" environment for every project.
	f.nextID++
	production := &emulatedEnvironment{ID: f.nextID, UUID: emulatorUUID(), ProjectUUID: p.UUID, Name: "production", CreatedAt: p.CreatedAt}
	f.environments[production.UUID] = production
	f.justCreated = p.UUID
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": p.UUID})
}

func (f *coolifyEmulator) getProject(w http.ResponseWriter, uuid string) {
	if f.failingReadBack(w, uuid) {
		return
	}
	p, ok := f.projects[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":           p.ID,
		"uuid":         p.UUID,
		"name":         p.Name,
		"description":  p.Description,
		"team_id":      0,
		"created_at":   p.CreatedAt,
		"updated_at":   p.CreatedAt,
		"environments": f.projectEnvironments(p.UUID),
	})
}

// listProjects copies ProjectController::projects(): id, name, description, uuid.
func (f *coolifyEmulator) listProjects(w http.ResponseWriter) {
	list := []map[string]any{}
	for _, p := range f.projects {
		list = append(list, map[string]any{"id": p.ID, "uuid": p.UUID, "name": p.Name, "description": p.Description})
	}
	writeJSON(w, http.StatusOK, list)
}

func (f *coolifyEmulator) updateProject(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok || !validateProject(w, input, false) {
		return
	}
	p, ok := f.projects[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return
	}
	// $project->update($request->only(['name', 'description'])) only touches sent keys.
	if v, ok := input["name"]; ok {
		p.Name = stringOrEmpty(v)
	}
	if v, ok := input["description"]; ok {
		p.Description = stringOrNil(v)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": p.UUID, "name": p.Name, "description": p.Description})
}

func (f *coolifyEmulator) deleteProject(w http.ResponseWriter, uuid string) {
	if _, ok := f.projects[uuid]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return
	}
	delete(f.projects, uuid)
	// The project's deleting hook deletes its environments.
	for envUUID, e := range f.environments {
		if e.ProjectUUID == uuid {
			delete(f.environments, envUUID)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "Project deleted."})
}

// Environments copy the environment functions of app/Http/Controllers/Api/ProjectController.php
// (create_environment, environment_details, update_environment, delete_environment) and
// Environment::customizeName(). An emulated environment never has resources, so delete never
// answers 400.

// routeEnvironment handles /projects/{uuid}/environments (POST), /projects/{uuid}/{env} (GET)
// and /projects/{uuid}/environments/{env} (PATCH, DELETE). It reports false for other paths.
func (f *coolifyEmulator) routeEnvironment(w http.ResponseWriter, r *http.Request, parts []string, body []byte) bool {
	switch {
	case len(parts) == 2 && parts[1] == "environments" && r.Method == http.MethodPost:
		f.createEnvironment(w, r, parts[0], body)
	case len(parts) == 2 && parts[1] != "environments" && r.Method == http.MethodGet:
		f.getEnvironment(w, parts[0], parts[1])
	case len(parts) == 3 && parts[1] == "environments" && r.Method == http.MethodPatch:
		f.updateEnvironment(w, r, parts[0], parts[2], body)
	case len(parts) == 3 && parts[1] == "environments" && r.Method == http.MethodDelete:
		f.deleteEnvironment(w, parts[0], parts[2])
	default:
		return false
	}
	return true
}

func (f *coolifyEmulator) projectEnvironments(projectUUID string) []map[string]any {
	var list []*emulatedEnvironment
	for _, e := range f.environments {
		if e.ProjectUUID == projectUUID {
			list = append(list, e)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	out := []map[string]any{}
	for _, e := range list {
		out = append(out, environmentJSON(e))
	}
	return out
}

func environmentJSON(e *emulatedEnvironment) map[string]any {
	return map[string]any{
		"id": e.ID, "uuid": e.UUID, "name": e.Name, "description": e.Description,
		"created_at": e.CreatedAt, "updated_at": e.CreatedAt,
	}
}

// customizeEnvironmentName copies Environment::customizeName().
func customizeEnvironmentName(name string) string {
	return strings.ReplaceAll(strings.TrimSpace(strings.ToLower(name)), "/", "-")
}

// findEnvironment looks for the project, then for the environment by name and then by uuid,
// as every environment route does. It writes the 404 and returns nil when one is missing.
func (f *coolifyEmulator) findEnvironment(w http.ResponseWriter, projectUUID, nameOrUUID string) *emulatedEnvironment {
	if _, ok := f.projects[projectUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return nil
	}
	var byUUID *emulatedEnvironment
	for _, e := range f.environments {
		if e.ProjectUUID != projectUUID {
			continue
		}
		if e.Name == nameOrUUID {
			return e
		}
		if e.UUID == nameOrUUID {
			byUUID = e
		}
	}
	if byUUID == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Environment not found."})
	}
	return byUUID
}

// environmentNamed returns another environment of the project with exactly this name.
func (f *coolifyEmulator) environmentNamed(projectUUID, name, exceptUUID string) bool {
	for _, e := range f.environments {
		if e.ProjectUUID == projectUUID && e.Name == name && e.UUID != exceptUUID {
			return true
		}
	}
	return false
}

func (f *coolifyEmulator) createEnvironment(w http.ResponseWriter, r *http.Request, projectUUID string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(map[string]any{"name": input["name"]}, true, true) // only the name has rules
	errs.checkAllowed(input, "name")
	if errs.reject(w) {
		return
	}
	if _, ok := f.projects[projectUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return
	}
	// The check uses the name as sent, before customizeName() changes it.
	name := stringOrEmpty(input["name"])
	if f.environmentNamed(projectUUID, name, "") {
		writeJSON(w, http.StatusConflict, map[string]any{"message": "Environment with this name already exists."})
		return
	}
	f.nextID++
	e := &emulatedEnvironment{
		ID: f.nextID, UUID: emulatorUUID(), ProjectUUID: projectUUID, Name: customizeEnvironmentName(name),
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	f.environments[e.UUID] = e
	f.justCreated = e.UUID
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": e.UUID})
}

func (f *coolifyEmulator) getEnvironment(w http.ResponseWriter, projectUUID, nameOrUUID string) {
	if f.failingReadBack(w, nameOrUUID) {
		return
	}
	e := f.findEnvironment(w, projectUUID, nameOrUUID)
	if e == nil {
		return
	}
	out := environmentJSON(e)
	out["project_id"] = f.projects[projectUUID].ID
	for _, relation := range []string{"applications", "postgresqls", "redis", "mongodbs", "mysqls", "mariadbs", "services"} {
		out[relation] = []any{}
	}
	writeJSON(w, http.StatusOK, out)
}

func (f *coolifyEmulator) updateEnvironment(w http.ResponseWriter, r *http.Request, projectUUID, nameOrUUID string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, true)
	errs.checkAllowed(input, "name", "description")
	if errs.reject(w) {
		return
	}
	e := f.findEnvironment(w, projectUUID, nameOrUUID)
	if e == nil {
		return
	}
	if name := stringOrEmpty(input["name"]); name != "" && name != e.Name && f.environmentNamed(projectUUID, name, e.UUID) {
		writeJSON(w, http.StatusConflict, map[string]any{"message": "Environment with this name already exists."})
		return
	}
	// $environment->update($request->only(['name', 'description'])) only touches sent keys.
	if v, sent := input["name"]; sent {
		e.Name = customizeEnvironmentName(stringOrEmpty(v))
	}
	if v, sent := input["description"]; sent {
		e.Description = stringOrNil(v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"uuid": e.UUID, "name": e.Name, "description": e.Description})
}

func (f *coolifyEmulator) deleteEnvironment(w http.ResponseWriter, projectUUID, nameOrUUID string) {
	e := f.findEnvironment(w, projectUUID, nameOrUUID)
	if e == nil {
		return
	}
	delete(f.environments, e.UUID)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Environment deleted."})
}
