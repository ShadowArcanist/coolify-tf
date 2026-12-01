package emulator

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Cloud tokens and cloud-init scripts copy app/Http/Controllers/Api/CloudProviderTokensController.php,
// CloudInitScriptsController.php and app/Rules/ValidCloudInitYaml.php (v4.7.10).

// InvalidCloudToken is the one cloud token that the emulator's clouds refuse: Coolify checks
// every new token with the cloud's API (validateProviderToken).
const InvalidCloudToken = "invalid-cloud-token"

type emulatedCloudToken struct {
	UUID, Name, Provider, Token string
	CreatedAt                   string
}

type emulatedCloudInitScript struct {
	UUID, Name, Script string
	CreatedAt          string
}

// routeCloud handles /cloud-tokens and /cloud-init-scripts. It reports false for other paths.
func (f *Emulator) routeCloud(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	if f.cloudTokens == nil {
		f.cloudTokens, f.cloudInitScripts = map[string]*emulatedCloudToken{}, map[string]*emulatedCloudInitScript{}
	}
	switch {
	case path == "/cloud-tokens" && r.Method == http.MethodGet:
		list := []map[string]any{}
		for _, k := range f.cloudTokens {
			list = append(list, cloudTokenJSON(k))
		}
		writeJSON(w, http.StatusOK, list)
	case path == "/cloud-tokens" && r.Method == http.MethodPost:
		f.createCloudToken(w, r, body)
	case strings.HasPrefix(path, "/cloud-tokens/") && !strings.Contains(strings.TrimPrefix(path, "/cloud-tokens/"), "/"):
		f.routeItem(w, r, strings.TrimPrefix(path, "/cloud-tokens/"), body, f.getCloudToken, f.updateCloudToken, f.deleteCloudToken)
	case path == "/cloud-init-scripts" && r.Method == http.MethodGet:
		list := []map[string]any{}
		for _, s := range f.cloudInitScripts {
			list = append(list, cloudInitScriptJSON(s))
		}
		writeJSON(w, http.StatusOK, list)
	case path == "/cloud-init-scripts" && r.Method == http.MethodPost:
		f.createCloudInitScript(w, r, body)
	case strings.HasPrefix(path, "/cloud-init-scripts/") && !strings.Contains(strings.TrimPrefix(path, "/cloud-init-scripts/"), "/"):
		f.routeItem(w, r, strings.TrimPrefix(path, "/cloud-init-scripts/"), body, f.getCloudInitScript, f.updateCloudInitScript, f.deleteCloudInitScript)
	default:
		return false
	}
	return true
}

// checkCloudName copies the name rule of both controllers: `string|max:255` (required on create
// and on a cloud token update).
func (e validationErrors) checkCloudName(input map[string]any, required bool) {
	name, sent := input["name"]
	switch name := name.(type) {
	case nil:
		if required {
			e.add("name", "The name field is required.")
		} else if sent {
			e.add("name", "The name field must be a string.")
		}
	case string:
		if utf8.RuneCountInString(name) > 255 {
			e.add("name", "The name field must not be greater than 255 characters.")
		}
	default:
		e.add("name", "The name field must be a string.")
	}
}

// createCloudToken copies CloudProviderTokensController::store: validation, then the allowed
// fields, then the check with the cloud's API (400), then 201 {uuid}.
func (f *Emulator) createCloudToken(w http.ResponseWriter, r *http.Request, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	switch provider := input["provider"].(type) {
	case nil:
		errs.add("provider", "The provider field is required.")
	case string:
		if !slices.Contains([]string{"hetzner", "digitalocean", "vultr", "hostinger"}, provider) {
			errs.add("provider", "The selected provider is invalid.")
		}
	default:
		errs.add("provider", "The provider field must be a string.")
	}
	switch input["token"].(type) {
	case nil:
		errs.add("token", "The token field is required.")
	case string:
	default:
		errs.add("token", "The token field must be a string.")
	}
	errs.checkCloudName(input, true)
	errs.checkAllowed(input, "provider", "token", "name")
	if errs.reject(w) {
		return
	}
	provider, token := stringOrEmpty(input["provider"]), stringOrEmpty(input["token"])
	if token == InvalidCloudToken {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": fmt.Sprintf("Invalid %s token. Please check your API token.", provider)})
		return
	}
	k := &emulatedCloudToken{
		UUID: emulatorUUID(), Name: stringOrEmpty(input["name"]), Provider: provider, Token: token,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	f.cloudTokens[k.UUID] = k
	f.justCreated = k.UUID
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": k.UUID})
}

func (f *Emulator) getCloudToken(w http.ResponseWriter, uuid string) {
	if f.failingReadBack(w, uuid) {
		return
	}
	k, ok := f.cloudTokens[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Cloud provider token not found."})
		return
	}
	writeJSON(w, http.StatusOK, cloudTokenJSON(k))
}

// cloudTokenJSON hides the token: the emulator token has no read:sensitive ability.
func cloudTokenJSON(k *emulatedCloudToken) map[string]any {
	return map[string]any{
		"uuid":          k.UUID,
		"name":          k.Name,
		"provider":      k.Provider,
		"description":   nil,
		"team_id":       0,
		"servers_count": 0,
		"created_at":    k.CreatedAt,
		"updated_at":    k.CreatedAt,
	}
}

// updateCloudToken copies CloudProviderTokensController::update: only a required name, checked
// before the token is looked up; the answer is {uuid}.
func (f *Emulator) updateCloudToken(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	errs.checkCloudName(input, true)
	errs.checkAllowed(input, "name")
	if errs.reject(w) {
		return
	}
	k, ok := f.cloudTokens[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Cloud provider token not found."})
		return
	}
	k.Name = stringOrEmpty(input["name"])
	writeJSON(w, http.StatusOK, map[string]any{"uuid": k.UUID})
}

// deleteCloudToken copies CloudProviderTokensController::destroy. The 400 "Cannot delete token
// that is used by servers." comes from routeCloudServer, which sees the DELETE first.
func (f *Emulator) deleteCloudToken(w http.ResponseWriter, uuid string) {
	if _, ok := f.cloudTokens[uuid]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Cloud provider token not found."})
		return
	}
	delete(f.cloudTokens, uuid)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Cloud provider token deleted."})
}

// emulatorTabIndent finds a line that starts with a tab: Symfony's YAML parser refuses it ("A
// YAML file cannot contain tabs as indentation"). The emulator has no YAML parser, so this is the
// only YAML error it knows.
var emulatorTabIndent = regexp.MustCompile(`(?m)^\t`)

// emulatorCloudConfigHeader is the header that ValidCloudInitYaml removes before it parses the YAML.
var emulatorCloudConfigHeader = regexp.MustCompile(`^#cloud-config\s*`)

// checkCloudInitScript copies ValidCloudInitYaml for the script (already trimmed by TrimStrings).
func (e validationErrors) checkCloudInitScript(input map[string]any, required bool) {
	script, sent := input["script"]
	switch script := script.(type) {
	case nil:
		if required {
			e.add("script", "The script field is required.")
		} else if sent {
			e.add("script", "The script field must be a string.")
		}
	case string:
		switch {
		case strings.HasPrefix(script, "#!"):
		case strings.HasPrefix(script, "#cloud-config"):
			yaml := emulatorCloudConfigHeader.ReplaceAllString(script, "")
			if emulatorTabIndent.MatchString(yaml) {
				e.add("script", "The script must be valid YAML format. Error: A YAML file cannot contain tabs as indentation.")
			}
		case emulatorTabIndent.MatchString(script):
			e.add("script", "The script must be either a valid bash script (starting with #!) or valid cloud-config YAML. YAML parse error: A YAML file cannot contain tabs as indentation.")
		}
	default:
		e.add("script", "The script field must be a string.")
	}
}

// createCloudInitScript copies CloudInitScriptsController::store: 201 with the script (without
// the script itself: the emulator token has no read:sensitive ability).
func (f *Emulator) createCloudInitScript(w http.ResponseWriter, r *http.Request, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	errs.checkCloudName(input, true)
	errs.checkCloudInitScript(input, true)
	errs.checkAllowed(input, "name", "script")
	if errs.reject(w) {
		return
	}
	s := &emulatedCloudInitScript{
		UUID: emulatorUUID(), Name: stringOrEmpty(input["name"]), Script: stringOrEmpty(input["script"]),
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	f.cloudInitScripts[s.UUID] = s
	f.justCreated = s.UUID
	writeJSON(w, http.StatusCreated, cloudInitScriptJSON(s))
}

func (f *Emulator) getCloudInitScript(w http.ResponseWriter, uuid string) {
	if f.failingReadBack(w, uuid) {
		return
	}
	s, ok := f.cloudInitScripts[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Cloud-init script not found."})
		return
	}
	writeJSON(w, http.StatusOK, cloudInitScriptJSON(s))
}

// cloudInitScriptJSON copies removeSensitiveData(): no id, team_id or script.
func cloudInitScriptJSON(s *emulatedCloudInitScript) map[string]any {
	return map[string]any{
		"uuid":       s.UUID,
		"name":       s.Name,
		"created_at": s.CreatedAt,
		"updated_at": s.CreatedAt,
	}
}

// updateCloudInitScript copies CloudInitScriptsController::update: the script is looked up
// before the validation, and update() touches only the sent fields.
func (f *Emulator) updateCloudInitScript(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	s, ok := f.cloudInitScripts[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Cloud-init script not found."})
		return
	}
	errs := validationErrors{}
	errs.checkCloudName(input, false)
	errs.checkCloudInitScript(input, false)
	errs.checkAllowed(input, "name", "script")
	if errs.reject(w) {
		return
	}
	if v, sent := input["name"]; sent {
		s.Name = stringOrEmpty(v)
	}
	if v, sent := input["script"]; sent {
		s.Script = stringOrEmpty(v)
	}
	writeJSON(w, http.StatusOK, cloudInitScriptJSON(s))
}

func (f *Emulator) deleteCloudInitScript(w http.ResponseWriter, uuid string) {
	if _, ok := f.cloudInitScripts[uuid]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Cloud-init script not found."})
		return
	}
	delete(f.cloudInitScripts, uuid)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Cloud-init script deleted."})
}
