package emulator

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// Secret manager sources copy app/Http/Controllers/Api/SecretManagerController.php and
// app/Services/SecretManagers/ResourceSecretManager.php of Coolify v4.7.10. A source links an
// application, service or database to a Doppler, Infisical or Vault integration token. Coolify calls
// the secret manager only for keys, references and import; the emulator answers keys with the keys
// that the test registered for the token's secret (SetSecretManagerKeys). Deleting the parent deletes
// its link (HasSecretManager::bootHasSecretManager); the emulator drops such links on each request
// that reads them. References and import are not emulated: the provider does not use them.

type emulatedSecretManagerLink struct {
	TokenUUID string
	Settings  map[string]any // nil without settings
}

var emulatorSecretManagerRoute = regexp.MustCompile(`^/(applications|services|databases)/([^/]+)/secret-manager(/keys)?$`)

// secretManagerProviders copies IntegrationToken::SECRET_MANAGER_PROVIDERS.
var secretManagerProviders = []string{"doppler", "infisical", "vault"}

// SetSecretManagerKeys makes the secret manager of the secret answer these keys (the values are
// never used). The secret must also be accepted with AcceptIntegrationToken.
func (f *Emulator) SetSecretManagerKeys(secret string, keys ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.secretManagerKeys == nil {
		f.secretManagerKeys = map[string][]string{}
	}
	f.secretManagerKeys[secret] = keys
}

// dropOrphanSecretManagerLinks deletes the links of deleted parents.
func (f *Emulator) dropOrphanSecretManagerLinks() {
	for key := range f.secretManagerLinks {
		kind, uuid, _ := strings.Cut(key, "/")
		if !f.envParentExists(kind, uuid) {
			delete(f.secretManagerLinks, key)
		}
	}
}

// tokenHasSecretManagerLinks copies the first check of IntegrationToken::deletionBlocker().
func (f *Emulator) tokenHasSecretManagerLinks(tokenUUID string) bool {
	f.dropOrphanSecretManagerLinks()
	for _, link := range f.secretManagerLinks {
		if link.TokenUUID == tokenUUID {
			return true
		}
	}
	return false
}

// routeSecretManager handles /{resource_type}/{uuid}/secret-manager and .../keys and reports false
// for other paths.
func (f *Emulator) routeSecretManager(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	m := emulatorSecretManagerRoute.FindStringSubmatch(path)
	if m == nil {
		return false
	}
	kind, uuid, keys := m[1], m[2], m[3] != ""
	if f.secretManagerLinks == nil {
		f.secretManagerLinks = map[string]*emulatedSecretManagerLink{}
	}
	f.dropOrphanSecretManagerLinks()
	// findResource()
	if !f.envParentExists(kind, uuid) {
		names := map[string]string{"applications": "Application", "services": "Service", "databases": "Database"}
		writeJSON(w, http.StatusNotFound, map[string]any{"message": names[kind] + " not found."})
		return true
	}
	key := kind + "/" + uuid
	link := f.secretManagerLinks[key]
	noSource := func() {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "The resource has no secret manager source."})
	}
	switch {
	case keys && r.Method == http.MethodGet:
		if link == nil {
			noSource()
			return true
		}
		token := f.integrationTokens[link.TokenUUID]
		remote, ok := f.secretManagerKeys[token.Secret]
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Could not fetch keys: The secret manager refused the request."})
			return true
		}
		out := slices.Clone(remote)
		slices.Sort(out)
		writeJSON(w, http.StatusOK, map[string]any{"keys": out})
	case keys:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"message": "Method not allowed."})
	case r.Method == http.MethodGet:
		f.secretManagerSource(w, link)
	case r.Method == http.MethodPatch:
		f.setSecretManagerSource(w, r, key, body)
	case r.Method == http.MethodDelete:
		if link == nil {
			noSource()
			return true
		}
		delete(f.secretManagerLinks, key)
		writeJSON(w, http.StatusOK, map[string]any{"message": "Secret manager source removed. Existing {{vault.*}} variables fail the next deployment until they are removed."})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"message": "Method not allowed."})
	}
	return true
}

// secretManagerTokens copies ResourceSecretManager::availableTokens() for a team admin: the secret
// manager tokens of the team with the secrets capability.
func (f *Emulator) secretManagerTokens() []*emulatedIntegrationToken {
	var out []*emulatedIntegrationToken
	for _, uuid := range sortedKeys(f.integrationTokens) {
		t := f.integrationTokens[uuid]
		if slices.Contains(secretManagerProviders, t.Provider) && slices.Contains(t.Capabilities, "secrets") {
			out = append(out, t)
		}
	}
	return out
}

// secretManagerSource copies sourceData().
func (f *Emulator) secretManagerSource(w http.ResponseWriter, link *emulatedSecretManagerLink) {
	available := []map[string]any{}
	for _, t := range f.secretManagerTokens() {
		available = append(available, map[string]any{"uuid": t.UUID, "name": t.Name, "provider": t.Provider})
	}
	out := map[string]any{"linked": link != nil, "integration_token_uuid": nil, "provider": nil, "settings": nil, "available_tokens": available}
	if link != nil {
		out["integration_token_uuid"] = link.TokenUUID
		out["provider"] = f.integrationTokens[link.TokenUUID].Provider
		out["settings"] = link.Settings
	}
	writeJSON(w, http.StatusOK, out)
}

// secretManagerSettingsRules copies ResourceSecretManager::settingsRules(): the settings of the token's
// provider and whether each is required (else nullable). A Doppler service token (dp.st.) has none.
func secretManagerSettingsRules(t *emulatedIntegrationToken) map[string]bool {
	switch t.Provider {
	case "doppler":
		if strings.HasPrefix(t.Secret, "dp.sa.") {
			return map[string]bool{"project": true, "config": true}
		}
		return map[string]bool{}
	case "infisical":
		return map[string]bool{"project_id": true, "environment": true, "secret_path": false}
	case "vault":
		return map[string]bool{"mount": true, "path": true}
	}
	return map[string]bool{}
}

// setSecretManagerSource copies update() and ResourceSecretManager::link().
func (f *Emulator) setSecretManagerSource(w http.ResponseWriter, r *http.Request, key string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	// findToken() comes before the validation: a missing or unknown uuid is 404.
	var token *emulatedIntegrationToken
	if uuid, ok := input["integration_token_uuid"].(string); ok {
		for _, t := range f.secretManagerTokens() {
			if t.UUID == uuid {
				token = t
			}
		}
	}
	if token == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Secret manager integration token not found."})
		return
	}
	errs := validationErrors{}
	settings, isMap := input["settings"].(map[string]any)
	if v, sent := input["settings"]; sent && !isMap {
		if _, isList := v.([]any); !isList { // Laravel's array rule takes JSON lists too
			errs.add("settings", "The settings field must be an array.")
		}
	}
	// TrimStrings and ConvertEmptyStringsToNull also run on nested input.
	trimmed := map[string]any{}
	for k, v := range settings {
		if s, ok := v.(string); ok {
			if s = strings.TrimSpace(s); s == "" {
				v = nil
			} else {
				v = s
			}
		}
		trimmed[k] = v
	}
	rules := secretManagerSettingsRules(token)
	for _, field := range sortedKeys(rules) {
		label := "settings." + strings.ReplaceAll(field, "_", " ")
		switch trimmed[field].(type) {
		case nil:
			if rules[field] {
				errs.add("settings."+field, "The "+label+" field is required.")
			}
		case string:
		default:
			errs.add("settings."+field, "The "+label+" field must be a string.")
		}
	}
	errs.checkAllowed(input, "integration_token_uuid", "settings")
	if errs.reject(w) {
		return
	}
	// Arr::only() on the provider's settings, then array_filter() with filled().
	var stored map[string]any
	for field := range rules {
		if v := trimmed[field]; v != nil {
			if stored == nil {
				stored = map[string]any{}
			}
			stored[field] = v
		}
	}
	f.secretManagerLinks[key] = &emulatedSecretManagerLink{TokenUUID: token.UUID, Settings: stored}
	writeJSON(w, http.StatusOK, map[string]any{"integration_token_uuid": token.UUID, "provider": token.Provider, "settings": stored})
}
