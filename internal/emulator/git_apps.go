package emulator

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Git apps copy app/Http/Controllers/Api/GithubController.php, GitlabController.php and
// GiteaController.php and the deleting hook of app/Models/GithubApp.php (v4.7.10). The
// emulator holds the public sources that a fresh Coolify has (ProductionSeeder: "Public GitHub"
// and "Public GitLab", id 0). Gitea apps cannot be created through the API: tests add them with
// AddGiteaApp. URLs are not resolved (SafeExternalUrl resolves the host in DNS).

type emulatedGitApp struct {
	ID             int64
	UUID           string
	Fields         map[string]any // the list answer, without secrets
	Secrets        map[string]any // client_secret, webhook_secret, webhook_token: hidden in the list
	PrivateKeyUUID string         // GitHub apps
}

// gitAppKinds are the path segments and the names in messages.
var gitAppKinds = map[string]string{"github": "GitHub", "gitlab": "GitLab", "gitea": "Gitea"}

// initGitApps creates the maps and the public sources on first use.
func (f *Emulator) initGitApps() {
	if f.gitApps != nil {
		return
	}
	f.gitApps = map[string]map[int64]*emulatedGitApp{"github": {}, "gitlab": {}, "gitea": {}}
	f.gitAppIDs = map[string]int64{}
	public := func(name, apiURL, htmlURL string) *emulatedGitApp {
		uuid := emulatorUUID()
		return &emulatedGitApp{UUID: uuid, Fields: map[string]any{
			"id": int64(0), "uuid": uuid, "name": name, "api_url": apiURL, "html_url": htmlURL,
			"custom_user": "git", "custom_port": int64(22), "is_public": true, "is_system_wide": false, "team_id": 0,
		}}
	}
	gh := public("Public GitHub", "https://api.github.com", "https://github.com")
	gh.Fields["type"] = "github"
	f.gitApps["github"][0] = gh
	f.gitApps["gitlab"][0] = public("Public GitLab", "https://gitlab.com/api/v4", "https://gitlab.com")
}

// AddGiteaApp adds a Gitea app (the API has no create) and returns its id and uuid.
func (f *Emulator) AddGiteaApp(name string) (int64, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initGitApps()
	app := f.newGitApp("gitea", map[string]any{
		"name": name, "organization": nil, "api_url": "https://gitea.example.com/api/v1", "html_url": "https://gitea.example.com",
		"custom_user": "git", "custom_port": int64(22), "client_id": nil, "is_public": false, "is_system_wide": false,
	})
	return app.ID, app.UUID
}

func (f *Emulator) newGitApp(kind string, fields map[string]any) *emulatedGitApp {
	f.gitAppIDs[kind]++
	app := &emulatedGitApp{ID: f.gitAppIDs[kind], UUID: emulatorUUID(), Fields: fields, Secrets: map[string]any{}}
	fields["id"], fields["uuid"], fields["team_id"] = app.ID, app.UUID, 0
	f.gitApps[kind][app.ID] = app
	f.justCreated = app.UUID
	return app
}

// countGitApps counts the apps of the kind that are not public.
func (f *Emulator) countGitApps(kind string) int {
	f.initGitApps()
	n := 0
	for _, app := range f.gitApps[kind] {
		if app.Fields["is_public"] != true {
			n++
		}
	}
	return n
}

// routeGitApps handles /github-apps, /gitlab-apps, /gitea-apps and their items. It reports
// false for other paths.
func (f *Emulator) routeGitApps(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	segment, rest, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	kind, ok := strings.CutSuffix(segment, "-apps")
	if _, known := gitAppKinds[kind]; !ok || !known || strings.Contains(rest, "/") {
		return false
	}
	f.initGitApps()
	switch {
	case rest == "" && r.Method == http.MethodGet:
		f.listGitApps(w, kind)
	case rest == "" && r.Method == http.MethodPost && kind == "github":
		f.createGithubApp(w, r, body)
	case rest == "" && r.Method == http.MethodPost && kind == "gitlab":
		f.createGitlabApp(w, r, body)
	case rest != "" && kind != "gitea" && (r.Method == http.MethodPatch || r.Method == http.MethodDelete):
		id, err := strconv.ParseInt(rest, 10, 64)
		app := f.gitApps[kind][id]
		if err != nil || app == nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": gitAppKinds[kind] + " app not found"})
			return true
		}
		switch {
		case r.Method == http.MethodDelete:
			f.deleteGitApp(w, kind, app)
		case kind == "github":
			f.updateGithubApp(w, r, app, body)
		default:
			f.updateGitlabApp(w, r, app, body)
		}
	default:
		return false
	}
	return true
}

func (f *Emulator) listGitApps(w http.ResponseWriter, kind string) {
	ids := make([]int64, 0, len(f.gitApps[kind]))
	for id, app := range f.gitApps[kind] {
		if app.UUID == f.justCreated && f.failingReadBack(w, app.UUID) {
			return
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	list := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		item := map[string]any{}
		for k, v := range f.gitApps[kind][id].Fields {
			item[k] = v
		}
		if kind == "gitea" {
			item["is_connected"] = false // no access token
		}
		list = append(list, item)
	}
	writeJSON(w, http.StatusOK, list)
}

// gitRule is a Laravel rule set of one field.
type gitRule struct {
	field              string
	required, nullable bool
	kind               string // string, integer, boolean, url
	max                int    // characters of a string; 0: no limit
	minInt, maxInt     int64  // integer range; both 0: no range
	pattern            *regexp.Regexp
}

// checkRules copies the Laravel rules for the input. Without required, a missing field passes; with
// nullable, a null passes.
func (e validationErrors) checkRules(input map[string]any, rules []gitRule) {
	for _, rule := range rules {
		v, sent := input[rule.field]
		attribute := strings.ReplaceAll(rule.field, "_", " ")
		if v == nil {
			switch {
			case rule.required:
				e.add(rule.field, fmt.Sprintf("The %s field is required.", attribute))
			case sent && !rule.nullable && rule.kind != "boolean":
				e.add(rule.field, fmt.Sprintf("The %s field must be a string.", attribute))
			}
			continue
		}
		switch rule.kind {
		case "integer":
			n, ok := emulatorInteger(v)
			if !ok {
				e.add(rule.field, fmt.Sprintf("The %s field must be an integer.", attribute))
			} else if rule.minInt != 0 || rule.maxInt != 0 {
				if n < rule.minInt {
					e.add(rule.field, fmt.Sprintf("The %s field must be at least %d.", attribute, rule.minInt))
				} else if n > rule.maxInt {
					e.add(rule.field, fmt.Sprintf("The %s field must not be greater than %d.", attribute, rule.maxInt))
				}
			}
		case "boolean":
			if _, ok := v.(bool); !ok {
				e.add(rule.field, fmt.Sprintf("The %s field must be true or false.", attribute))
			}
		default:
			s, ok := v.(string)
			switch {
			case !ok:
				e.add(rule.field, fmt.Sprintf("The %s field must be a string.", attribute))
			case rule.max > 0 && utf8.RuneCountInString(s) > rule.max:
				e.add(rule.field, fmt.Sprintf("The %s field must not be greater than %d characters.", attribute, rule.max))
			case rule.kind == "url" && !emulatorURL(s):
				e.add(rule.field, fmt.Sprintf("The %s field must be a valid URL.", attribute))
			case rule.pattern != nil && !rule.pattern.MatchString(s):
				e.add(rule.field, fmt.Sprintf("The %s field format is invalid.", attribute))
			}
		}
	}
}

// emulatorInteger copies Laravel's integer rule for JSON numbers.
func emulatorInteger(v any) (int64, bool) {
	n, ok := v.(float64)
	if !ok || n != math.Trunc(n) {
		return 0, false
	}
	return int64(n), true
}

// emulatorURL copies FILTER_VALIDATE_URL and the scheme check of SafeExternalUrl roughly.
func emulatorURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// presentRules keeps the rules of the fields that are set (the update's isset() checks).
func presentRules(input map[string]any, rules []gitRule) []gitRule {
	var out []gitRule
	for _, rule := range rules {
		if input[rule.field] != nil {
			rule.required = true
			out = append(out, rule)
		}
	}
	return out
}

// githubOrganizationPattern is the regex of organization in create and update.
var githubOrganizationPattern = regexp.MustCompile(`^[^\s/?#]+$`)

// normalizeGithubOrganization copies the helper: trim slashes and whitespace, blank is null.
func normalizeGithubOrganization(v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	if s = strings.Trim(s, "/ \t\n\r\x00\x0B"); s == "" {
		return nil
	}
	return s
}

// githubAPIURL copies githubApiUrlFromHtmlUrl.
func githubAPIURL(htmlURL string) string {
	u, err := url.Parse(htmlURL)
	if err != nil {
		return htmlURL
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case host == "github.com":
		return "https://api.github.com"
	case strings.HasSuffix(host, ".ghe.com") && !strings.HasPrefix(host, "api."):
		return "https://api." + host
	}
	origin := u.Scheme + "://" + host
	if u.Port() != "" {
		origin += ":" + u.Port()
	}
	return origin + "/api/v3"
}

func githubRules() []gitRule {
	return []gitRule{
		{field: "name", required: true, max: 255},
		{field: "organization", nullable: true, max: 255, pattern: githubOrganizationPattern},
		{field: "api_url", nullable: true, kind: "url"},
		{field: "html_url", required: true, kind: "url"},
		{field: "custom_user", nullable: true, max: 255},
		{field: "custom_port", nullable: true, kind: "integer", minInt: 1, maxInt: 65535},
		{field: "app_id", required: true, kind: "integer"},
		{field: "installation_id", required: true, kind: "integer"},
		{field: "client_id", required: true, max: 255},
		{field: "client_secret", required: true},
		{field: "webhook_secret", required: true},
		{field: "private_key_uuid", required: true},
		{field: "is_system_wide", kind: "boolean"},
	}
}

var githubAllowed = []string{"name", "organization", "api_url", "html_url", "custom_user", "custom_port", "app_id",
	"installation_id", "client_id", "client_secret", "webhook_secret", "private_key_uuid", "is_system_wide"}

// githubAppSecrets are hidden in the list (removeSensitiveData and the model's $hidden).
var githubAppSecrets = []string{"client_secret", "webhook_secret"}

func (f *Emulator) createGithubApp(w http.ResponseWriter, r *http.Request, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	if _, sent := input["organization"]; sent {
		input["organization"] = normalizeGithubOrganization(input["organization"])
	}
	errs := validationErrors{}
	errs.checkRules(input, githubRules())
	errs.checkAllowed(input, githubAllowed...)
	if errs.reject(w) {
		return
	}
	key := f.privateKeys[stringOrEmpty(input["private_key_uuid"])]
	if key == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private key not found or does not belong to your team."})
		return
	}
	apiURL := input["api_url"]
	if apiURL == nil {
		apiURL = githubAPIURL(stringOrEmpty(input["html_url"]))
	}
	fields := map[string]any{
		"name": input["name"], "organization": input["organization"], "api_url": apiURL, "html_url": input["html_url"],
		"custom_user": "git", "custom_port": int64(22), "client_id": input["client_id"], "private_key_id": key.ID,
		"is_public": false, "is_system_wide": input["is_system_wide"] == true, "type": "github",
	}
	for _, name := range []string{"app_id", "installation_id"} {
		fields[name], _ = emulatorInteger(input[name])
	}
	if v, sent := input["custom_user"]; sent {
		fields["custom_user"] = v
	}
	if v, sent := input["custom_port"]; sent {
		fields["custom_port"], _ = emulatorInteger(v)
	}
	app := f.newGitApp("github", fields)
	app.PrivateKeyUUID = key.UUID
	for _, name := range githubAppSecrets {
		app.Secrets[name] = input[name]
	}
	writeJSON(w, http.StatusCreated, app.Fields)
}

func (f *Emulator) updateGithubApp(w http.ResponseWriter, r *http.Request, app *emulatedGitApp, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	payload := map[string]any{} // $request->only($allowedFields): other fields are ignored
	for _, name := range githubAllowed {
		if v, sent := input[name]; sent {
			payload[name] = v
		}
	}
	if _, sent := payload["organization"]; sent {
		payload["organization"] = normalizeGithubOrganization(payload["organization"])
	}
	errs := validationErrors{}
	errs.checkRules(payload, presentRules(payload, githubRules()))
	if len(errs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation error", "errors": map[string][]string(errs)})
		return
	}
	if payload["html_url"] != nil && payload["api_url"] == nil {
		payload["api_url"] = githubAPIURL(stringOrEmpty(payload["html_url"]))
	}
	if v := payload["private_key_uuid"]; v != nil {
		key := f.privateKeys[stringOrEmpty(v)]
		if key == nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private key not found or does not belong to your team"})
			return
		}
		app.PrivateKeyUUID, app.Fields["private_key_id"] = key.UUID, key.ID
		delete(payload, "private_key_uuid")
	}
	setGitAppFields(app, payload, githubAppSecrets)
	writeJSON(w, http.StatusOK, map[string]any{"message": "GitHub app updated successfully", "data": app.Fields})
}

// setGitAppFields copies $app->update($payload): every sent field, null too.
func setGitAppFields(app *emulatedGitApp, payload map[string]any, secrets []string) {
	for name, v := range payload {
		if n, ok := emulatorInteger(v); ok {
			v = n
		}
		if slices.Contains(secrets, name) {
			app.Secrets[name] = v
		} else {
			app.Fields[name] = v
		}
	}
}

func gitlabRules() []gitRule {
	return []gitRule{
		{field: "name", required: true, max: 255},
		{field: "html_url", required: true, kind: "url"},
		{field: "api_url", nullable: true, kind: "url"},
		{field: "custom_user", nullable: true, max: 255},
		{field: "custom_port", nullable: true, kind: "integer", minInt: 1, maxInt: 65535},
		{field: "group_name", nullable: true, max: 255},
		{field: "client_id", nullable: true, max: 255},
		{field: "client_secret", nullable: true},
		{field: "webhook_token", nullable: true},
		{field: "redirect_uri", nullable: true, kind: "url"},
		{field: "is_system_wide", kind: "boolean"},
	}
}

var gitlabAllowed = []string{"name", "html_url", "api_url", "custom_user", "custom_port", "group_name", "client_id",
	"client_secret", "webhook_token", "redirect_uri", "is_system_wide"}

// gitlabAppSecrets are hidden in the list (removeSensitiveData and the model's $hidden).
var gitlabAppSecrets = []string{"client_secret", "webhook_token"}

func (f *Emulator) createGitlabApp(w http.ResponseWriter, r *http.Request, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	errs.checkRules(input, gitlabRules())
	errs.checkAllowed(input, gitlabAllowed...)
	if errs.reject(w) {
		return
	}
	htmlURL := strings.TrimRight(stringOrEmpty(input["html_url"]), "/")
	apiURL := htmlURL + "/api/v4"
	if v := stringOrEmpty(input["api_url"]); v != "" {
		apiURL = strings.TrimRight(v, "/")
	}
	fields := map[string]any{
		"name": input["name"], "html_url": htmlURL, "api_url": apiURL, "custom_user": "git", "custom_port": int64(22),
		"group_name": input["group_name"], "client_id": input["client_id"], "redirect_uri": input["redirect_uri"],
		"is_public": false, "is_system_wide": input["is_system_wide"] == true,
	}
	if v, sent := input["custom_user"]; sent {
		fields["custom_user"] = v
	}
	if v, sent := input["custom_port"]; sent {
		fields["custom_port"], _ = emulatorInteger(v)
	}
	app := f.newGitApp("gitlab", fields)
	app.Secrets["client_secret"] = input["client_secret"]
	app.Secrets["webhook_token"] = input["webhook_token"]
	if app.Secrets["webhook_token"] == nil {
		app.Secrets["webhook_token"] = (emulatorUUID() + emulatorUUID())[:32] // Str::random(32)
	}
	writeJSON(w, http.StatusCreated, app.Fields)
}

func (f *Emulator) updateGitlabApp(w http.ResponseWriter, r *http.Request, app *emulatedGitApp, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	payload := map[string]any{}
	for _, name := range gitlabAllowed {
		if v, sent := input[name]; sent {
			payload[name] = v
		}
	}
	// The rules apply to the fields that are set (isset()); null passes the nullable ones
	// (array_key_exists()) and clears them.
	errs := validationErrors{}
	errs.checkRules(payload, presentRules(payload, gitlabRules()))
	if len(errs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation error", "errors": map[string][]string(errs)})
		return
	}
	if v := payload["html_url"]; v != nil {
		payload["html_url"] = strings.TrimRight(stringOrEmpty(v), "/")
		if payload["api_url"] == nil {
			payload["api_url"] = stringOrEmpty(payload["html_url"]) + "/api/v4"
		}
	}
	if v := payload["api_url"]; v != nil {
		payload["api_url"] = strings.TrimRight(stringOrEmpty(v), "/")
	}
	setGitAppFields(app, payload, gitlabAppSecrets)
	writeJSON(w, http.StatusOK, map[string]any{"message": "GitLab app updated successfully", "data": app.Fields})
}

func (f *Emulator) deleteGitApp(w http.ResponseWriter, kind string, app *emulatedGitApp) {
	delete(f.gitApps[kind], app.ID)
	// GithubApp's deleting hook deletes the private key when nothing else uses it.
	if keyUUID := app.PrivateKeyUUID; kind == "github" && keyUUID != "" && !f.privateKeyInUse(keyUUID) {
		delete(f.privateKeys, keyUUID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": gitAppKinds[kind] + " app deleted successfully"})
}

// githubAppUsesKey reports whether a GitHub app uses the private key (PrivateKey::isInUse).
func (f *Emulator) githubAppUsesKey(uuid string) bool {
	if f.gitApps == nil {
		return false
	}
	for _, app := range f.gitApps["github"] {
		if app.PrivateKeyUUID == uuid {
			return true
		}
	}
	return false
}
