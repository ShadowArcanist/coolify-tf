package provider

import (
	"crypto/dsa" //nolint:staticcheck // Coolify refuses DSA keys; the emulator must detect them.
	"crypto/rsa"
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Private keys copy app/Http/Controllers/Api/SecurityController.php and the saving hook and
// validationError() of app/Models/PrivateKey.php. Go's ssh package parses fewer formats than
// phpseclib (no PuTTY), so the emulator refuses those as invalid keys.

// emulatedKeyCheck copies PrivateKey::validationError() for the key formats Go can parse,
// and returns the public key (OpenSSH, empty comment) and the fingerprint (sha256, base64
// without padding) as phpseclib computes them.
func emulatedKeyCheck(privateKey string) (publicKey, fingerprint, problem string) {
	raw, err := ssh.ParseRawPrivateKey([]byte(privateKey))
	if err != nil {
		return "", "", "The private key is invalid. Paste an unencrypted private key, not a public key or a certificate."
	}
	switch k := raw.(type) {
	case *dsa.PrivateKey:
		return "", "", "DSA keys are not supported. Use an Ed25519 or RSA key."
	case *rsa.PrivateKey:
		if k.N.BitLen() < 2048 {
			return "", "", "RSA keys must have at least 2048 bits."
		}
	}
	signer, err := ssh.NewSignerFromKey(raw)
	if err != nil {
		return "", "", "This key type is not supported. Use an Ed25519, ECDSA (nistp256, nistp384, or nistp521), or RSA key."
	}
	pub := signer.PublicKey()
	// phpseclib writes "<type> <base64> <comment>", so an empty comment leaves a trailing space.
	publicKey = strings.TrimSuffix(string(ssh.MarshalAuthorizedKey(pub)), "\n") + " "
	return publicKey, strings.TrimPrefix(ssh.FingerprintSHA256(pub), "SHA256:"), ""
}

// formatPrivateKey copies the helper of the same name in bootstrap/helpers/shared.php.
func formatPrivateKey(key string) string {
	return strings.TrimSpace(key) + "\n"
}

func (f *coolifyEmulator) fingerprintExists(fingerprint, exceptUUID string) bool {
	for _, k := range f.privateKeys {
		if k.Fingerprint == fingerprint && k.UUID != exceptUUID {
			return true
		}
	}
	return false
}

func (f *coolifyEmulator) createPrivateKey(w http.ResponseWriter, r *http.Request, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, false)
	switch input["private_key"].(type) {
	case nil:
		errs.add("private_key", "The private key field is required.")
	case string:
	default:
		errs.add("private_key", "The private key field must be a string.")
	}
	if errs.reject(w) { // create_key has no allowed-fields check.
		return
	}

	name := stringOrEmpty(input["name"])
	if name == "" {
		name = "emulated-" + emulatorUUID()[:8] // generate_random_name()
	}
	description := stringOrNil(input["description"])
	if description == nil {
		d := "Created by Coolify via API"
		description = &d
	}
	privateKey := stringOrEmpty(input["private_key"])
	if !strings.HasPrefix(privateKey, "-----BEGIN") {
		if decoded, err := base64.StdEncoding.DecodeString(privateKey); err == nil {
			privateKey = string(decoded)
		}
	}
	privateKey = formatPrivateKey(privateKey)
	publicKey, fingerprint, problem := emulatedKeyCheck(privateKey)
	if problem != "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": problem})
		return
	}
	if f.fingerprintExists(fingerprint, "") {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Private key already exists."})
		return
	}

	f.nextID++
	k := &emulatedPrivateKey{
		ID: f.nextID, UUID: emulatorUUID(), Name: name, Description: description,
		PrivateKey: privateKey, PublicKey: publicKey, Fingerprint: fingerprint,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	f.privateKeys[k.UUID] = k
	f.justCreated = k.UUID
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": k.UUID})
}

func (f *coolifyEmulator) getPrivateKey(w http.ResponseWriter, uuid string) {
	if f.failingReadBack(w, uuid) {
		return
	}
	k, ok := f.privateKeys[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private Key not found."})
		return
	}
	writeJSON(w, http.StatusOK, privateKeyJSON(k))
}

func (f *coolifyEmulator) listPrivateKeys(w http.ResponseWriter) {
	list := []map[string]any{}
	for _, k := range f.privateKeys {
		list = append(list, privateKeyJSON(k))
	}
	writeJSON(w, http.StatusOK, list)
}

// privateKeyJSON hides private_key: the emulator token has no read:sensitive ability.
func privateKeyJSON(k *emulatedPrivateKey) map[string]any {
	return map[string]any{
		"id":             k.ID,
		"uuid":           k.UUID,
		"name":           k.Name,
		"description":    k.Description,
		"public_key":     k.PublicKey,
		"fingerprint":    k.Fingerprint,
		"is_git_related": false,
		"team_id":        0,
		"created_at":     k.CreatedAt,
		"updated_at":     k.CreatedAt,
	}
}

func (f *coolifyEmulator) updatePrivateKey(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, false)
	if v, sent := input["private_key"]; sent {
		if _, isString := v.(string); !isString {
			errs.add("private_key", "The private key field must be a string.")
		}
	}
	errs.checkAllowed(input, "name", "description", "private_key")
	if errs.reject(w) {
		return
	}
	k, ok := f.privateKeys[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private Key not found."})
		return
	}

	// $foundKey->update($request->only(...)) only touches sent keys. The saving hook checks
	// a changed key and throws a ValidationException, which the controller answers with 422.
	privateKey, publicKey, fingerprint := k.PrivateKey, k.PublicKey, k.Fingerprint
	if v, sent := input["private_key"]; sent {
		privateKey = formatPrivateKey(stringOrEmpty(v))
		if privateKey != k.PrivateKey {
			var problem string
			publicKey, fingerprint, problem = emulatedKeyCheck(privateKey)
			if problem != "" {
				writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": problem, "errors": map[string][]string{"private_key": {problem}}})
				return
			}
			if f.fingerprintExists(fingerprint, k.UUID) {
				msg := "This private key already exists."
				writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": msg, "errors": map[string][]string{"private_key": {msg}}})
				return
			}
		}
	}
	k.PrivateKey, k.PublicKey, k.Fingerprint = privateKey, publicKey, fingerprint
	if v, sent := input["name"]; sent {
		k.Name = stringOrEmpty(v)
	}
	if v, sent := input["description"]; sent {
		k.Description = stringOrNil(v)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": k.UUID})
}

func (f *coolifyEmulator) deletePrivateKey(w http.ResponseWriter, uuid string) {
	if _, ok := f.privateKeys[uuid]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private Key not found."})
		return
	}
	// PrivateKey::isInUse(): servers and applications (the emulator has no git apps).
	inUse := false
	for _, a := range f.applications {
		inUse = inUse || a.Fields["private_key_uuid"] == uuid
	}
	if inUse {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"message": "Private Key is in use and cannot be deleted.",
			"details": "This private key is currently being used by servers, applications, or Git integrations.",
		})
		return
	}
	for _, srv := range f.servers {
		if srv.PrivateKeyUUID == uuid {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"message": "Private Key is in use and cannot be deleted.",
				"details": "This private key is currently being used by servers, applications, or Git integrations.",
			})
			return
		}
	}
	delete(f.privateKeys, uuid)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Private Key deleted."})
}
