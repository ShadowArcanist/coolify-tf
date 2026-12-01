package emulator

import (
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Integration tokens copy app/Http/Controllers/Api/IntegrationTokensController.php,
// app/Actions/IntegrationToken/CreateIntegrationToken.php and UpdateIntegrationToken.php of
// Coolify v4.7.10. Coolify checks every token with its provider (Cloudflare, Doppler, Infisical,
// Vault) before it stores it; the emulator accepts only the secrets that the test registered with
// AcceptIntegrationToken and answers the provider's error message for all others. A Cloudflare
// token gets the zones of its secret. The emulator does not resolve base_url (SafeExternalUrl).

type emulatedIntegrationToken struct {
	UUID, Provider, Name, Secret string
	Capabilities                 []string
	Metadata                     map[string]any // base_url, client_id, namespace, timeout; automatic_dns, proxied_dns, zones_synced_at
	Zones                        []string
}

// integrationProviderNames copies IntegrationToken::PROVIDER_NAMES.
var integrationProviderNames = map[string]string{"cloudflare": "Cloudflare", "doppler": "Doppler", "infisical": "Infisical", "vault": "HashiCorp Vault"}

// integrationErrorMessages copies IntegrationTokenValidator::errorMessage().
var integrationErrorMessages = map[string]string{
	"cloudflare": "The token could not access the selected Cloudflare capabilities. Check its permissions and zone resources.",
	"doppler":    "The Doppler token could not be verified. Check the token and its access.",
	"infisical":  "Infisical login failed. Check the base URL, the client ID, and the client secret.",
	"vault":      "The Vault token could not be verified. Check the base URL, the namespace, and the token.",
}

var emulatorDopplerToken = regexp.MustCompile(`^dp\.(st|sa)\.`)

// AcceptIntegrationToken makes the provider accept the secret. A Cloudflare token with this secret
// can access the zones (e.g. "example.com").
func (f *Emulator) AcceptIntegrationToken(secret string, zones ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.integrationSecrets == nil {
		f.integrationSecrets = map[string][]string{}
	}
	f.integrationSecrets[secret] = zones
}

// AddVaultNamespaces gives the Vault server these namespaces. VaultService sends the namespace of a
// token as X-Vault-Namespace, and Vault refuses a namespace that it does not have, so a Vault token
// with another namespace fails the check.
func (f *Emulator) AddVaultNamespaces(names ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vaultNamespaces = append(f.vaultNamespaces, names...)
}

// IntegrationTokenSecret returns the secret that Coolify stored for the token (the API never shows it).
func (f *Emulator) IntegrationTokenSecret(uuid string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.integrationTokens[uuid]; ok {
		return t.Secret
	}
	return ""
}

// routeIntegrationTokens handles /security/integration-tokens and /security/integration-tokens/{uuid}.
// It reports false for other paths.
func (f *Emulator) routeIntegrationTokens(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	if f.integrationTokens == nil {
		f.integrationTokens = map[string]*emulatedIntegrationToken{}
	}
	if path == "/security/integration-tokens" {
		switch r.Method {
		case http.MethodGet:
			list := []map[string]any{}
			for _, uuid := range sortedKeys(f.integrationTokens) {
				list = append(list, f.integrationTokenJSON(f.integrationTokens[uuid]))
			}
			writeJSON(w, http.StatusOK, list)
		case http.MethodPost:
			f.createIntegrationToken(w, r, body)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"message": "Method not allowed."})
		}
		return true
	}
	uuid, ok := strings.CutPrefix(path, "/security/integration-tokens/")
	if !ok || strings.Contains(uuid, "/") {
		return false
	}
	token, found := f.integrationTokens[uuid]
	notFound := func() { writeJSON(w, http.StatusNotFound, map[string]any{"message": "Integration token not found."}) }
	switch r.Method {
	case http.MethodGet:
		switch {
		case f.failingReadBack(w, uuid):
		case !found:
			notFound()
		default:
			writeJSON(w, http.StatusOK, f.integrationTokenJSON(token))
		}
	case http.MethodPatch:
		if !found {
			notFound()
			return true
		}
		f.updateIntegrationToken(w, r, token, body)
	case http.MethodDelete:
		if !found {
			notFound()
			return true
		}
		// deletionBlocker(): a token that a secret manager source uses or that manages DNS records
		// cannot be deleted.
		if f.tokenHasSecretManagerLinks(uuid) {
			writeJSON(w, http.StatusConflict, map[string]any{"message": "This token is used by one or more resources as a secret manager source. Remove those links first."})
			return true
		}
		f.releaseStaleDNSRecords()
		for _, rec := range f.dnsRecords {
			if rec.TokenUUID == uuid {
				writeJSON(w, http.StatusConflict, map[string]any{"message": "This token manages DNS records. Remove those domains or records first."})
				return true
			}
		}
		delete(f.integrationTokens, uuid)
		writeJSON(w, http.StatusOK, map[string]any{"message": "Integration token deleted."})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"message": "Method not allowed."})
	}
	return true
}

// integrationTokenJSON copies tokenData(): the secret and the provider settings are left out.
func (f *Emulator) integrationTokenJSON(t *emulatedIntegrationToken) map[string]any {
	out := map[string]any{"uuid": t.UUID, "name": t.Name, "provider": t.Provider, "capabilities": t.Capabilities,
		"created_at": "2026-12-01T00:00:00.000000Z", "updated_at": "2026-12-01T00:00:00.000000Z"}
	if t.Provider == "cloudflare" {
		out["automatic_dns"] = t.Metadata["automatic_dns"] != false
		out["proxied_dns"] = t.Metadata["proxied_dns"] == true
		out["dns_zones_count"] = len(t.Zones)
		out["zones_synced_at"] = t.Metadata["zones_synced_at"]
	}
	return out
}

// integrationTokenRules copies CreateIntegrationToken::rules() (create) and
// UpdateIntegrationToken::rules() (update: the token is nullable) for the merged input.
func integrationTokenRules(errs validationErrors, provider string, input map[string]any, creating bool) {
	if creating {
		if p, ok := input["provider"].(string); !ok {
			errs.add("provider", "The provider field is required.")
		} else if _, known := integrationProviderNames[p]; !known {
			errs.add("provider", "The selected provider is invalid.")
		}
	}
	switch name := input["name"].(type) {
	case nil:
		errs.add("name", "The name field is required.")
	case string:
		if utf8.RuneCountInString(name) > 255 {
			errs.add("name", "The name field must not be greater than 255 characters.")
		}
	default:
		errs.add("name", "The name field must be a string.")
	}
	switch token := input["token"].(type) {
	case nil:
		if creating {
			errs.add("token", "The token field is required.")
		}
	case string:
		if provider == "doppler" && !emulatorDopplerToken.MatchString(token) {
			errs.add("token", "The token field format is invalid.")
		}
	default:
		errs.add("token", "The token field must be a string.")
	}
	capabilities, ok := input["capabilities"].([]any)
	switch {
	case !ok && input["capabilities"] == nil:
		errs.add("capabilities", "The capabilities field is required.")
	case !ok:
		errs.add("capabilities", "The capabilities field must be an array.")
	case len(capabilities) == 0:
		errs.add("capabilities", "The capabilities field is required.")
	default:
		allowed := []string{"secrets"}
		if provider == "cloudflare" {
			allowed = []string{"dns", "tunnel"}
		}
		if slices.Contains(capabilities, any("tunnel")) && !slices.Contains(capabilities, any("dns")) {
			errs.add("capabilities", "Cloudflare Tunnel also needs the DNS capability.")
		}
		for i, c := range capabilities {
			if s, _ := c.(string); !slices.Contains(allowed, s) {
				errs.add("capabilities."+strconv.Itoa(i), "The selected capabilities."+strconv.Itoa(i)+" is invalid.")
			}
		}
	}
	if provider != "infisical" && provider != "vault" {
		return
	}
	metadata, _ := input["metadata"].(map[string]any)
	switch base := metadata["base_url"].(type) {
	case nil:
		errs.add("metadata.base_url", "The metadata.base url field is required.")
	case string:
		if u, err := url.Parse(base); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs.add("metadata.base_url", "The metadata.base url field must be a valid URL.")
		}
	default:
		errs.add("metadata.base_url", "The metadata.base url field must be a valid URL.")
	}
	if provider == "infisical" {
		if _, ok := metadata["client_id"].(string); !ok {
			errs.add("metadata.client_id", "The metadata.client id field is required.")
		}
	} else if v, sent := metadata["namespace"]; sent && v != nil {
		if _, ok := v.(string); !ok {
			errs.add("metadata.namespace", "The metadata.namespace field must be a string.")
		}
	}
	if v, sent := metadata["timeout"]; sent && v != nil {
		n, ok := v.(float64)
		switch {
		case !ok || n != float64(int64(n)):
			errs.add("metadata.timeout", "The metadata.timeout field must be an integer.")
		case n < 1:
			errs.add("metadata.timeout", "The metadata.timeout field must be at least 1.")
		case n > 300:
			errs.add("metadata.timeout", "The metadata.timeout field must not be greater than 300.")
		}
	}
}

// integrationTokenFlags copies the rules of metadata, automatic_dns and proxied_dns: metadata only
// for secret managers, the two flags only for Cloudflare.
func integrationTokenFlags(errs validationErrors, provider string, input map[string]any) {
	isCloudflare := provider == "cloudflare"
	if v, sent := input["metadata"]; sent {
		if _, ok := v.(map[string]any); isCloudflare {
			errs.add("metadata", "The metadata field is prohibited.")
		} else if !ok {
			errs.add("metadata", "The metadata field must be an array.")
		}
	}
	for _, field := range []string{"automatic_dns", "proxied_dns"} {
		if v, sent := input[field]; sent {
			if _, ok := v.(bool); !isCloudflare {
				errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field is prohibited.")
			} else if !ok {
				errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field must be true or false.")
			}
		}
	}
}

// filledMetadata drops empty values (array_filter with filled()) and trims strings like Laravel's
// TrimStrings, which also runs on nested input.
func filledMetadata(metadata map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range metadata {
		if s, ok := v.(string); ok {
			v = strings.TrimSpace(s)
		}
		if v != nil && v != "" {
			out[k] = v
		}
	}
	return out
}

// integrationSecretValid is the provider's check of the token (IntegrationTokenValidator): the
// secret, and for Vault the namespace (AddVaultNamespaces).
func (f *Emulator) integrationSecretValid(provider, secret string, metadata map[string]any) bool {
	_, ok := f.integrationSecrets[secret]
	if ns := stringOrEmpty(metadata["namespace"]); provider == "vault" && ns != "" && !slices.Contains(f.vaultNamespaces, ns) {
		return false
	}
	return ok
}

func uniqueStrings(values []any) []string {
	out := []string{}
	for _, v := range values {
		if s, _ := v.(string); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func (f *Emulator) createIntegrationToken(w http.ResponseWriter, r *http.Request, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	provider, _ := input["provider"].(string)
	if _, sent := input["capabilities"]; !sent || input["capabilities"] == nil {
		if provider == "cloudflare" {
			input["capabilities"] = []any{"dns"}
		} else {
			input["capabilities"] = []any{"secrets"}
		}
	}
	errs := validationErrors{}
	integrationTokenRules(errs, provider, input, true)
	integrationTokenFlags(errs, provider, input)
	errs.checkAllowed(input, "provider", "name", "token", "capabilities", "automatic_dns", "proxied_dns", "metadata")
	if errs.reject(w) {
		return
	}
	metadata := map[string]any{}
	if m, ok := input["metadata"].(map[string]any); ok {
		metadata = filledMetadata(m)
	}
	if provider == "cloudflare" {
		if input["automatic_dns"] == false {
			metadata["automatic_dns"] = false
		}
		if input["proxied_dns"] == true {
			metadata["proxied_dns"] = true
		}
	}
	secret := stringOrEmpty(input["token"])
	sentCapabilities, _ := input["capabilities"].([]any)
	if !f.integrationSecretValid(provider, secret, metadata) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": integrationErrorMessages[provider]})
		return
	}
	t := &emulatedIntegrationToken{UUID: emulatorUUID(), Provider: provider, Name: stringOrEmpty(input["name"]), Secret: secret,
		Capabilities: uniqueStrings(sentCapabilities), Metadata: metadata}
	if provider == "cloudflare" {
		f.syncZones(t)
	}
	f.integrationTokens[t.UUID] = t
	f.justCreated = t.UUID
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": t.UUID})
}

// syncZones copies CloudflareDnsProvider::syncZones(): the zones that the secret can access.
func (f *Emulator) syncZones(t *emulatedIntegrationToken) {
	t.Zones = slices.Clone(f.integrationSecrets[t.Secret])
	sort.Strings(t.Zones)
	t.Metadata["zones_synced_at"] = "2026-12-01T00:00:00+00:00"
}

// integrationConnectionFields copies UpdateIntegrationToken::connectionFields(): settings that need
// the secret again when they change.
var integrationConnectionFields = map[string][]string{"vault": {"base_url", "namespace"}, "infisical": {"base_url", "client_id"}}

// integrationReenterMessages copies UpdateIntegrationToken::reenterSecretMessage().
var integrationReenterMessages = map[string]string{
	"infisical": "Enter the client secret again when you change the base URL or the client ID.",
	"vault":     "Enter the token again when you change the base URL or the namespace.",
}

func (f *Emulator) updateIntegrationToken(w http.ResponseWriter, r *http.Request, t *emulatedIntegrationToken, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	isCloudflare := t.Provider == "cloudflare"
	merged := map[string]any{"name": t.Name, "token": input["token"], "metadata": maps.Clone(t.Metadata)}
	if v := input["name"]; v != nil {
		merged["name"] = v
	}
	capabilities := make([]any, len(t.Capabilities))
	for i, c := range t.Capabilities {
		capabilities[i] = c
	}
	merged["capabilities"] = capabilities
	if v := input["capabilities"]; v != nil {
		merged["capabilities"] = v
	}
	if m, ok := input["metadata"].(map[string]any); ok {
		meta := maps.Clone(t.Metadata)
		maps.Copy(meta, m)
		merged["metadata"] = meta
	}
	errs := validationErrors{}
	integrationTokenRules(errs, t.Provider, merged, false)
	integrationTokenFlags(errs, t.Provider, input)
	errs.checkAllowed(input, "name", "token", "capabilities", "automatic_dns", "proxied_dns", "metadata")
	if errs.reject(w) {
		return
	}

	newSecret, _ := merged["token"].(string)
	mergedCapabilities, _ := merged["capabilities"].([]any)
	mergedMetadata, _ := merged["metadata"].(map[string]any)
	newCapabilities := uniqueStrings(mergedCapabilities)
	metadata := filledMetadata(mergedMetadata)
	if isCloudflare {
		// Cloudflare has no user settings in metadata; keep system keys such as zones_synced_at.
		metadata = maps.Clone(t.Metadata)
		delete(metadata, "automatic_dns")
		delete(metadata, "proxied_dns")
		automatic := t.Metadata["automatic_dns"] != false
		if v, ok := input["automatic_dns"].(bool); ok {
			automatic = v
		}
		proxied := t.Metadata["proxied_dns"] == true
		if v, ok := input["proxied_dns"].(bool); ok {
			proxied = v
		}
		if !automatic {
			metadata["automatic_dns"] = false
		}
		if proxied {
			metadata["proxied_dns"] = true
		}
	}
	for _, field := range integrationConnectionFields[t.Provider] {
		if stringOrEmpty(t.Metadata[field]) != stringOrEmpty(metadata[field]) && newSecret == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string][]string{"token": {integrationReenterMessages[t.Provider]}}})
			return
		}
	}
	sortedNew, sortedOld := slices.Sorted(slices.Values(newCapabilities)), slices.Sorted(slices.Values(t.Capabilities))
	capabilitiesChanged := !slices.Equal(sortedNew, sortedOld)
	secret := t.Secret
	if newSecret != "" {
		secret = newSecret
	}
	if (newSecret != "" || capabilitiesChanged || !maps.Equal(metadataStrings(metadata), metadataStrings(t.Metadata))) && !f.integrationSecretValid(t.Provider, secret, metadata) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": integrationErrorMessages[t.Provider]})
		return
	}
	t.Name, t.Capabilities, t.Metadata, t.Secret = stringOrEmpty(merged["name"]), newCapabilities, metadata, secret
	if isCloudflare && (newSecret != "" || capabilitiesChanged) {
		f.syncZones(t)
	}
	writeJSON(w, http.StatusOK, f.integrationTokenJSON(t))
}

// metadataStrings makes metadata comparable (PHP's loose != compares 30 and "30" as equal).
func metadataStrings(m map[string]any) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		switch v := v.(type) {
		case string:
			out[k] = v
		case float64:
			out[k] = strconv.Itoa(int(v))
		case bool:
			out[k] = map[bool]string{true: "1", false: ""}[v]
		}
	}
	return out
}

// listDNSZones copies DnsController::zones(): the zones of the Cloudflare tokens of the team.
func (f *Emulator) listDNSZones(w http.ResponseWriter) {
	type zone struct {
		name string
		t    *emulatedIntegrationToken
	}
	var zones []zone
	for _, t := range f.integrationTokens {
		if t.Provider != "cloudflare" {
			continue
		}
		for _, z := range t.Zones {
			zones = append(zones, zone{z, t})
		}
	}
	sort.SliceStable(zones, func(i, j int) bool {
		if zones[i].name != zones[j].name {
			return zones[i].name < zones[j].name
		}
		return zones[i].t.UUID < zones[j].t.UUID
	})
	out := []map[string]any{}
	for _, z := range zones {
		count := 0
		for _, rec := range f.dnsRecords {
			if rec.TokenUUID == z.t.UUID && rec.Zone == z.name {
				count++
			}
		}
		out = append(out, map[string]any{"zone": z.name, "account_name": "Emulated account", "integration_token_uuid": z.t.UUID,
			"integration_token_name": z.t.Name, "managed_records_count": count})
	}
	writeJSON(w, http.StatusOK, out)
}
