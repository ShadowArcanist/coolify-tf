package emulator

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Environment variables copy create_env, envs, update_env_by_uuid and delete_env_by_uuid of the
// application, database and service controllers, and SharedEnvironmentVariablesController (team,
// project, environment, server). Values are never returned (the emulator token has no
// read:sensitive ability). The routes come before the environment routes, as in routes/api.php.

type emulatedEnv struct {
	ID                                             int
	UUID, Key                                      string
	Value, Comment                                 *string
	IsPreview, IsLiteral, IsMultiline, IsShownOnce bool
	IsRuntime, IsBuildtime                         bool
}

var (
	emulatorResourceEnvRoute = regexp.MustCompile(`^/(applications|databases|services)/([^/]+)/envs(?:/([^/]+))?$`)
	emulatorSharedEnvRoute   = regexp.MustCompile(`^(/team|/projects/[^/]+|/projects/[^/]+/environments/[^/]+|/servers/[^/]+)/envs(?:/([^/]+))?$`)
	emulatorEnvKeyPattern    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)
)

// routeEnv handles the variable routes and reports false for other paths.
func (f *Emulator) routeEnv(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	if m := emulatorResourceEnvRoute.FindStringSubmatch(path); m != nil {
		if !f.envParentExists(m[1], m[2]) {
			names := map[string]string{"applications": "Application not found", "databases": "Database not found.", "services": "Service not found."}
			writeJSON(w, http.StatusNotFound, map[string]any{"message": names[m[1]]})
			return true
		}
		f.handleEnv(w, r, m[1]+"/"+m[2], m[3], m[1], body)
		return true
	}
	if m := emulatorSharedEnvRoute.FindStringSubmatch(path); m != nil {
		if !f.sharedEnvScopeExists(m[1]) {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Not found."})
			return true
		}
		f.handleEnv(w, r, m[1], m[2], "shared", body)
		return true
	}
	return false
}

func (f *Emulator) envParentExists(kind, uuid string) bool {
	switch kind {
	case "applications":
		_, ok := f.applications[uuid]
		return ok
	case "databases":
		_, ok := f.databases[uuid]
		return ok
	default:
		_, ok := f.services[uuid]
		return ok
	}
}

func (f *Emulator) sharedEnvScopeExists(scope string) bool {
	parts := strings.Split(strings.TrimPrefix(scope, "/"), "/")
	switch {
	case parts[0] == "team":
		return true
	case parts[0] == "servers":
		_, ok := f.servers[parts[1]]
		return ok
	case len(parts) == 2:
		_, ok := f.projects[parts[1]]
		return ok
	default:
		for _, e := range f.environments {
			if e.ProjectUUID == parts[1] && (e.UUID == parts[3] || e.Name == parts[3]) {
				return true
			}
		}
		return false
	}
}

func envJSON(e *emulatedEnv, kind string) map[string]any {
	out := map[string]any{"key": e.Key, "comment": e.Comment, "is_literal": e.IsLiteral, "is_multiline": e.IsMultiline, "is_shown_once": e.IsShownOnce}
	if kind == "shared" {
		out["id"] = e.ID
	} else {
		out["uuid"], out["is_preview"], out["is_runtime"], out["is_buildtime"] = e.UUID, e.IsPreview, e.IsRuntime, e.IsBuildtime
	}
	return out
}

// envFields applies the sent fields to e; the key only when withKey.
func envFields(e *emulatedEnv, input map[string]any, withKey bool) {
	if v, sent := input["key"]; sent && withKey {
		e.Key = stringOrEmpty(v)
	}
	if v, sent := input["value"]; sent {
		e.Value = stringOrNil(v)
		if e.Value != nil {
			*e.Value = withoutEdgeLineBreaks(*e.Value)
		}
	}
	if v, sent := input["comment"]; sent {
		e.Comment = stringOrNil(v)
	}
	for field, target := range map[string]*bool{"is_preview": &e.IsPreview, "is_literal": &e.IsLiteral, "is_multiline": &e.IsMultiline,
		"is_shown_once": &e.IsShownOnce, "is_runtime": &e.IsRuntime, "is_buildtime": &e.IsBuildtime} {
		if v, sent := input[field].(bool); sent {
			*target = v
		}
	}
}

// withoutEdgeLineBreaks copies EnvironmentVariable::withoutEdgeLineBreaks(): a single-line value
// loses the line breaks at its edges (not spaces or tabs); a value with a line break inside stays
// as it is. The TrimStrings middleware leaves values alone.
// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/EnvironmentVariable.php#L907-L921
func withoutEdgeLineBreaks(value string) string {
	if trimmed := strings.Trim(value, "\r\n"); !strings.Contains(trimmed, "\n") {
		return trimmed
	}
	return value
}

// EnvValue returns the stored value of the variable with the uuid (an application, service or
// database variable), as Coolify keeps it. By uuid, not by key: Coolify's preview copy has the key
// of the normal variable and keeps its first value.
func (f *Emulator) EnvValue(uuid string) (value *string, found bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, envs := range f.envs {
		for _, e := range envs {
			if e.UUID == uuid {
				return e.Value, true
			}
		}
	}
	return nil, false
}

func (f *Emulator) handleEnv(w http.ResponseWriter, r *http.Request, list, item, kind string, body []byte) {
	if f.envs == nil {
		f.envs = map[string][]*emulatedEnv{}
	}
	envs := f.envs[list]
	findItem := func() int {
		for i, e := range envs {
			if (kind == "shared" && strconv.Itoa(e.ID) == item) || (kind != "shared" && e.UUID == item) {
				return i
			}
		}
		return -1
	}
	switch {
	case item == "" && r.Method == http.MethodGet:
		// Applications list the normal variables first, then the preview ones
		// (ApplicationsController.php#L4220 at v4.7.10).
		out := []map[string]any{}
		for _, preview := range []bool{false, true} {
			for _, e := range envs {
				if e.IsPreview == preview {
					out = append(out, envJSON(e, kind))
				}
			}
		}
		writeJSON(w, http.StatusOK, out)
	case item == "" && r.Method == http.MethodPost:
		input, ok := readInput(w, r, body)
		if !ok || !validateEnvInput(w, input, kind, true) {
			return
		}
		key, preview := strings.TrimSpace(stringOrEmpty(input["key"])), input["is_preview"] == true
		for _, e := range envs {
			if e.Key == key && (kind == "shared" || e.IsPreview == preview) {
				writeJSON(w, http.StatusConflict, map[string]any{"message": "Environment variable already exists. Use PATCH request to update it."})
				return
			}
		}
		if kind == "shared" && input["value"] == nil {
			// The value column of shared variables is not nullable: Coolify answers 500.
			writeJSON(w, http.StatusInternalServerError, map[string]any{"message": "Server Error"})
			return
		}
		f.nextID++
		e := &emulatedEnv{ID: f.nextID, UUID: emulatorUUID(), IsRuntime: true, IsBuildtime: true}
		envFields(e, input, true)
		f.envs[list] = append(envs, e)
		if kind == "applications" && !preview {
			f.addPreviewCopy(list, e)
		}
		if kind == "shared" {
			writeJSON(w, http.StatusCreated, map[string]any{"id": e.ID})
		} else {
			writeJSON(w, http.StatusCreated, map[string]any{"uuid": e.UUID})
		}
	case item == "" && r.Method == http.MethodPatch && kind != "shared":
		input, ok := readInput(w, r, body)
		if !ok || !validateEnvInput(w, input, kind, true) {
			return
		}
		key, preview := strings.TrimSpace(stringOrEmpty(input["key"])), input["is_preview"] == true
		for _, e := range envs {
			if e.Key == key && e.IsPreview == preview {
				envFields(e, input, false)
				writeJSON(w, http.StatusCreated, envJSON(e, kind))
				return
			}
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Environment variable not found."})
	case item != "" && r.Method == http.MethodPatch && kind == "shared":
		i := findItem()
		if i < 0 {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Environment variable not found."})
			return
		}
		input, ok := readInput(w, r, body)
		if !ok || !validateEnvInput(w, input, kind, false) {
			return
		}
		if key := stringOrEmpty(input["key"]); key != "" && key != envs[i].Key {
			for _, e := range envs {
				if e.Key == key {
					writeJSON(w, http.StatusConflict, map[string]any{"message": "Environment variable already exists with this key."})
					return
				}
			}
		}
		envFields(envs[i], input, true)
		writeJSON(w, http.StatusOK, envJSON(envs[i], kind))
	case item != "" && r.Method == http.MethodDelete:
		i := findItem()
		if i < 0 {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Environment variable not found."})
			return
		}
		f.envs[list] = append(envs[:i], envs[i+1:]...)
		writeJSON(w, http.StatusOK, map[string]any{"message": "Environment variable deleted."})
	default:
		f.t.Errorf("Coolify emulator: unexpected request %s %s", r.Method, r.URL.Path)
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Not found."})
	}
}

// validateEnvInput copies the validators: the key rule, comment up to 256, and the allowed
// fields of applications and shared variables (databases and services have no such check).
func validateEnvInput(w http.ResponseWriter, input map[string]any, kind string, requireKey bool) bool {
	errs := validationErrors{}
	switch key := input["key"].(type) {
	case nil:
		if requireKey {
			errs.add("key", "The key field is required.")
		}
	case string:
		if !emulatorEnvKeyPattern.MatchString(strings.TrimSpace(key)) {
			errs.add("key", "The key field format is invalid.")
		}
	}
	if c, ok := input["comment"].(string); ok && utf8.RuneCountInString(c) > 256 {
		errs.add("comment", "The comment field must not be greater than 256 characters.")
	}
	switch kind {
	case "applications":
		errs.checkAllowed(input, "key", "value", "is_preview", "is_literal", "is_multiline", "is_shown_once", "is_runtime", "is_buildtime", "comment")
	case "shared":
		errs.checkAllowed(input, "key", "value", "is_literal", "is_multiline", "is_shown_once", "comment")
	}
	return !errs.reject(w)
}

// addPreviewCopy copies a new normal variable of an application to a preview variable with the
// same key, unless the application has one: the created hook of the model, in every supported
// version (EnvironmentVariable.php#L149-L180 at v4.7.10, #L137 at v4.5.3). So a preview variable
// with the key of a normal one that exists already answers 409.
func (f *Emulator) addPreviewCopy(list string, e *emulatedEnv) {
	for _, other := range f.envs[list] {
		if other.IsPreview && other.Key == e.Key {
			return
		}
	}
	f.nextID++
	preview := *e
	preview.ID, preview.UUID, preview.IsPreview = f.nextID, emulatorUUID(), true
	f.envs[list] = append(f.envs[list], &preview)
}
