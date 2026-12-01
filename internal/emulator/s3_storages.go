package emulator

import (
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// S3 storages copy app/Http/Controllers/Api/S3StoragesController.php and the rules and mutators
// of app/Models/S3Storage.php (v4.7.10). A storage has a type: s3, sftp, ftps or webdav. The
// emulator does not resolve host names: SafeWebhookUrl's DNS check passes for every name, and
// only localhost and private or loopback IP addresses are refused.

type emulatedS3Storage struct {
	UUID, Type, Name, Endpoint, Key, Secret string
	Description, Bucket, Region             *string
	PrivateKeyUUID                          *string // sftp only: log in with this key instead of the password
	UsePathStyleEndpoint, SkipTLS, IsUsable bool
	CreatedAt                               string
}

// s3StorageSchemes copies BackupStorageType::endpointSchemes().
var s3StorageSchemes = map[string][]string{"s3": {"https", "http"}, "webdav": {"https", "http"}, "sftp": {"sftp"}, "ftps": {"ftps"}}

// s3ConnectionFields copies S3StoragesController::connectionFields().
func s3ConnectionFields(storageType string) []string {
	switch storageType {
	case "s3":
		return []string{"endpoint", "bucket", "region", "key", "secret", "use_path_style_endpoint", "skip_tls_verification"}
	case "sftp":
		return []string{"endpoint", "key", "secret", "private_key_uuid"}
	}
	return []string{"endpoint", "key", "secret"}
}

// routeS3Storages handles /s3-storages and /s3-storages/{uuid}. It reports false for other paths.
func (f *Emulator) routeS3Storages(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	if path == "/s3-storages" {
		switch r.Method {
		case http.MethodGet:
			list := []map[string]any{}
			for _, s := range f.s3Storages {
				list = append(list, s3StorageJSON(s))
			}
			writeJSON(w, http.StatusOK, list)
		case http.MethodPost:
			f.createS3Storage(w, r, body)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"message": "Method not allowed."})
		}
		return true
	}
	if uuid, ok := strings.CutPrefix(path, "/s3-storages/"); ok && !strings.Contains(uuid, "/") {
		f.routeItem(w, r, uuid, body, f.getS3Storage, f.updateS3Storage, f.deleteS3Storage)
		return true
	}
	return false
}

func (f *Emulator) createS3Storage(w http.ResponseWriter, r *http.Request, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	// A missing type is s3; an invalid one fails the enum rule and is checked as s3.
	storageType := "s3"
	if raw, sent := input["type"]; sent {
		if s, _ := raw.(string); s3StorageSchemes[s] != nil {
			storageType = s
		}
	}
	errs := validationErrors{}
	if raw, sent := input["type"]; sent {
		if s, _ := raw.(string); s3StorageSchemes[s] == nil {
			errs.add("type", "The selected type is invalid.")
		}
	}
	errs.checkNameDescription(input, true, true)
	f.checkS3Connection(errs, input, storageType, false)
	for _, field := range []string{"use_path_style_endpoint", "skip_tls_verification", "is_usable"} {
		checkBoolean(errs, input, field)
	}
	errs.checkAllowed(input, append([]string{"type", "name", "description", "is_usable"}, s3ConnectionFields(storageType)...)...)
	if errs.reject(w) {
		return
	}

	isS3 := storageType == "s3"
	s := &emulatedS3Storage{
		UUID: emulatorUUID(), Type: storageType, Name: stringOrEmpty(input["name"]), Description: stringOrNil(input["description"]),
		Endpoint: stringOrEmpty(input["endpoint"]), Key: stringOrEmpty(input["key"]), Secret: stringOrEmpty(input["secret"]),
		IsUsable: input["is_usable"] == true, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	if isS3 {
		s.Bucket, s.Region = stringOrNil(input["bucket"]), stringOrNil(input["region"])
		s.UsePathStyleEndpoint = detectPathStyleEndpoint(s.Endpoint)
		if v, sent := input["use_path_style_endpoint"].(bool); sent {
			s.UsePathStyleEndpoint = v
		}
		s.SkipTLS = input["skip_tls_verification"] == true
	} else {
		region := "us-east-1" // a placeholder for the other types
		s.Region, s.UsePathStyleEndpoint = &region, true
	}
	if storageType == "sftp" {
		if sftpLoginRefused(w, s, input) {
			return
		}
		applySftpLogin(s, input)
	}
	f.s3Storages[s.UUID] = s
	f.justCreated = s.UUID
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": s.UUID})
}

func (f *Emulator) getS3Storage(w http.ResponseWriter, uuid string) {
	if f.failingReadBack(w, uuid) {
		return
	}
	s, ok := f.s3Storages[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "S3 storage not found."})
		return
	}
	writeJSON(w, http.StatusOK, s3StorageJSON(s))
}

func (f *Emulator) updateS3Storage(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	s, ok := f.s3Storages[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "S3 storage not found."})
		return
	}
	allowed := append([]string{"name", "description", "is_usable"}, s3ConnectionFields(s.Type)...)
	errs := validationErrors{}
	errs.checkNameDescription(input, false, true)
	f.checkS3Connection(errs, input, s.Type, true)
	for _, field := range []string{"use_path_style_endpoint", "skip_tls_verification", "is_usable"} {
		checkBoolean(errs, input, field)
	}
	errs.checkAllowed(input, allowed...)
	if errs.reject(w) {
		return
	}
	if s.Type == "sftp" && sftpLoginRefused(w, s, input) {
		return
	}

	// $storage->update() with the sent allowed fields, in the order of the body (endpoint before
	// is_usable); private_key_uuid went through sftpLogin, a blank sftp secret is not saved.
	for _, field := range allowed {
		v, sent := input[field]
		if !sent {
			continue
		}
		switch field {
		case "name":
			s.Name = stringOrEmpty(v)
		case "description":
			s.Description = stringOrNil(v)
		case "endpoint":
			s.Endpoint = stringOrEmpty(v)
		case "bucket":
			s.Bucket = stringOrNil(v)
		case "region":
			s.Region = stringOrNil(v)
		case "key":
			s.Key = stringOrEmpty(v)
		case "secret":
			if s.Type != "sftp" || v != nil {
				s.Secret = stringOrEmpty(v)
			}
		case "use_path_style_endpoint":
			s.UsePathStyleEndpoint = v == true
		case "skip_tls_verification":
			s.SkipTLS = v == true
		case "is_usable":
			s.IsUsable = v == true
		}
	}
	if s.Type == "sftp" {
		applySftpLogin(s, input)
	}
	writeJSON(w, http.StatusOK, map[string]any{"uuid": s.UUID})
}

func (f *Emulator) deleteS3Storage(w http.ResponseWriter, uuid string) {
	if _, ok := f.s3Storages[uuid]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "S3 storage not found."})
		return
	}
	// The deleting hook removes the storage from backup schedules (detachFromBackups); it never refuses.
	delete(f.s3Storages, uuid)
	writeJSON(w, http.StatusOK, map[string]any{"message": "S3 storage deleted."})
}

// sftpLoginRefused copies the error of sftpLoginAttributes(): private_key_uuid null without a
// password to fall back to. It answers 422 and reports true then.
func sftpLoginRefused(w http.ResponseWriter, s *emulatedS3Storage, input map[string]any) bool {
	keyUUID, keySent := input["private_key_uuid"]
	if !keySent || keyUUID != nil || input["secret"] != nil || s.Secret != "" {
		return false
	}
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
		"errors": map[string][]string{"secret": {"Send a password (secret) to log in without a private key."}}})
	return true
}

// applySftpLogin copies the login columns of sftpLoginAttributes(), which win over the other
// fields: a private key logs in with the key (and empties the password), a password switches to
// the password, a null private_key_uuid switches to the saved password.
func applySftpLogin(s *emulatedS3Storage, input map[string]any) {
	keyUUID, keySent := input["private_key_uuid"]
	switch {
	case keyUUID != nil:
		k := stringOrEmpty(keyUUID)
		s.PrivateKeyUUID, s.Secret = &k, ""
	case input["secret"] != nil:
		s.PrivateKeyUUID, s.Secret = nil, stringOrEmpty(input["secret"])
	case keySent:
		s.PrivateKeyUUID = nil
	}
}

// checkS3Connection copies connectionRules() of the controller and the model: required on create
// (sometimes on update), the endpoint scheme of the type, the bucket name, the length limits,
// the username characters of the other types and the private key of the team for sftp.
func (f *Emulator) checkS3Connection(errs validationErrors, input map[string]any, storageType string, partial bool) {
	check := func(field string, required, nullable bool, rules ...func(string) string) {
		v, sent := input[field]
		if !sent && (partial || !required) {
			return
		}
		s, isString := v.(string)
		switch {
		case v == nil && required:
			errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field is required.")
			return
		case v == nil && nullable:
			return
		case !isString:
			errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field must be a string.")
			return
		}
		for _, rule := range rules {
			if msg := rule(s); msg != "" {
				errs.add(field, msg)
			}
		}
	}
	maxLength := func(field string) func(string) string {
		return func(s string) string {
			if utf8.RuneCountInString(s) > 255 {
				return "The " + field + " field must not be greater than 255 characters."
			}
			return ""
		}
	}
	check("endpoint", !partial, false, maxLength("endpoint"), func(s string) string { return emulatedEndpointProblem(s, s3StorageSchemes[storageType]) })
	if storageType == "s3" {
		check("bucket", !partial, false, func(s string) string {
			if !emulatedS3BucketName(s) {
				return "The bucket must be a valid S3 bucket name: 3-63 letters, numbers, dots, or hyphens; start and end with a letter or number; no consecutive dots, dot-hyphen pairs, or IP address format."
			}
			return ""
		})
		check("region", !partial, false, maxLength("region"))
	}
	username := func(s string) string {
		// rclone reads the user of the other types from a config line.
		if storageType != "s3" && (strings.ContainsAny(s, "\"\x7f") || strings.IndexFunc(s, func(r rune) bool { return r < 0x20 }) >= 0) {
			return "The key field format is invalid."
		}
		return ""
	}
	check("key", !partial, false, maxLength("key"), username)
	if storageType != "sftp" {
		check("secret", !partial, false, maxLength("secret"))
		return
	}
	// sftp: the secret is nullable and required without private_key_uuid (create only), which
	// must be a key of the team.
	check("secret", !partial && input["private_key_uuid"] == nil, true, maxLength("secret"))
	check("private_key_uuid", false, true, func(s string) string {
		if _, ok := f.privateKeys[s]; !ok {
			return "The selected private key uuid is invalid."
		}
		return ""
	})
}

func checkBoolean(errs validationErrors, input map[string]any, field string) {
	if v, sent := input[field]; sent {
		if _, ok := v.(bool); !ok {
			errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field must be true or false.")
		}
	}
}

// emulatedEndpointProblem copies the endpoint closure of connectionRules() and the parts of
// SafeWebhookUrl that need no DNS: a URL, a scheme of the type, a host, no username or password,
// not localhost or a private or loopback IP address.
func emulatedEndpointProblem(endpoint string, schemes []string) string {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return "The endpoint must be a valid URL."
	}
	if u.User != nil {
		return "The endpoint must not contain a username or password. Enter the credentials in their own fields."
	}
	if !slices.Contains(schemes, strings.ToLower(u.Scheme)) {
		return "The endpoint must use the " + strings.Join(schemes, " or ") + " scheme."
	}
	host := strings.ToLower(u.Hostname())
	if strings.HasSuffix(host, ".") {
		return "The endpoint host must not end with a trailing dot."
	}
	addr, err := netip.ParseAddr(host)
	if host == "localhost" || (err == nil && (addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsUnspecified())) {
		return "The endpoint points to a local or private address that is not allowed."
	}
	return ""
}

var emulatorS3BucketPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*[A-Za-z0-9]$`)

// emulatedS3BucketName copies ValidationPatterns::isValidS3BucketName().
func emulatedS3BucketName(name string) bool {
	if len(name) < 3 || len(name) > 63 || !emulatorS3BucketPattern.MatchString(name) ||
		strings.Contains(name, "..") || strings.Contains(name, ".-") || strings.Contains(name, "-.") {
		return false
	}
	addr, err := netip.ParseAddr(name)
	return err != nil || !addr.Is4()
}

// detectPathStyleEndpoint copies S3Storage::detectPathStyleEndpoint(): virtual-hosted style for
// Alibaba Cloud OSS, Tencent Cloud COS and Volcengine / BytePlus TOS.
func detectPathStyleEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil {
		return true
	}
	host := strings.ToLower(u.Hostname())
	for _, suffix := range []string{"aliyuncs.com", "myqcloud.com", "volces.com", "bytepluses.com"} {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return false
		}
	}
	return true
}

// s3StorageJSON hides key and secret (the emulator token has no read:sensitive) and adds
// private_key_uuid for sftp, as removeSensitiveData() does.
func s3StorageJSON(s *emulatedS3Storage) map[string]any {
	out := map[string]any{
		"uuid":                    s.UUID,
		"type":                    s.Type,
		"name":                    s.Name,
		"description":             s.Description,
		"endpoint":                s.Endpoint,
		"bucket":                  s.Bucket,
		"region":                  s.Region,
		"use_path_style_endpoint": s.UsePathStyleEndpoint,
		"skip_tls_verification":   s.SkipTLS,
		"sftp_host_key":           nil,
		"is_usable":               s.IsUsable,
		"unusable_email_sent":     false,
		"team_id":                 0,
		"created_at":              s.CreatedAt,
		"updated_at":              s.CreatedAt,
	}
	if s.Type == "sftp" {
		out["private_key_uuid"] = s.PrivateKeyUUID
	}
	return out
}

// S3StorageCredentials returns the key and the secret that the emulator stores for the storage,
// which the API hides, so a test can check what the provider sent.
func (f *Emulator) S3StorageCredentials(uuid string) (key, secret string, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.s3Storages[uuid]
	if !ok {
		return "", "", false
	}
	return s.Key, s.Secret, true
}
