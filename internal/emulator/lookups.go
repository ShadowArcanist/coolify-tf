package emulator

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Lookups copy the read-only routes of the lookup data sources (v4.7.10):
// TeamController::current_team_members, DestinationsController::index,
// ServersController::domains_by_server and resources_by_server, ResourcesController::resources and
// GithubController::load_repositories and load_branches. The emulator does not know on which
// server a service runs, so the server lookups leave services out; the localhost server has no
// public IP in the instance settings, so its domains point to host.docker.internal.

var (
	emulatorServerLookupRoute = regexp.MustCompile(`^/servers/([^/]+)/(domains|resources)$`)
	emulatorGithubLookupRoute = regexp.MustCompile(`^/github-apps/([^/]+)/repositories(?:/([^/]+)/([^/]+)/branches)?$`)
	// load_branches: owner and repo must match this and must not be "." or "..".
	emulatorGithubNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

// AddGithubApp adds a GitHub app of the team whose installation can access the repositories (full
// name: its branches, the first is the default branch), as if GitHub had it. It returns the id.
func (f *Emulator) AddGithubApp(name string, repositories map[string][]string) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initGitApps()
	app := f.newGitApp("github", map[string]any{
		"name": name, "organization": nil, "api_url": "https://api.github.com", "html_url": "https://github.com",
		"custom_user": "git", "custom_port": int64(22), "app_id": int64(123456), "installation_id": int64(7891011),
		"client_id": "Iv1.emulator", "is_public": false, "is_system_wide": false, "type": "github",
	})
	if f.githubInstallations == nil {
		f.githubInstallations = map[int64]map[string][]string{}
	}
	f.githubInstallations[app.ID] = repositories
	return app.ID
}

// routeLookups handles the lookup routes. It reports false for other paths.
func (f *Emulator) routeLookups(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	if r.Method != http.MethodGet {
		return false
	}
	switch path {
	case "/team/members":
		f.listTeamMembers(w)
		return true
	case "/destinations":
		f.listDestinations(w)
		return true
	case "/resources":
		f.listResources(w)
		return true
	}
	if m := emulatorServerLookupRoute.FindStringSubmatch(path); m != nil {
		srv, ok := f.servers[m[1]]
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
			return true
		}
		if m[2] == "domains" {
			f.listServerDomains(w, srv)
		} else {
			f.listServerResources(w, srv)
		}
		return true
	}
	if m := emulatorGithubLookupRoute.FindStringSubmatch(path); m != nil {
		f.githubLookup(w, m[1], m[2], m[3])
		return true
	}
	return false
}

// listTeamMembers answers the root user of the emulator's team; Coolify hides the pivot (role),
// the password, the two-factor secrets and the email change code.
func (f *Emulator) listTeamMembers(w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, []map[string]any{{
		"id": 0, "name": "Root User", "email": "root@example.com", "email_verified_at": "2026-01-01T00:00:00.000000Z",
		"force_password_reset": false, "marketing_emails": true, "two_factor_confirmed_at": nil, "pending_email": nil,
		"current_team_id": 0, "created_at": "2026-01-01T00:00:00.000000Z", "updated_at": "2026-01-01T00:00:00.000000Z",
	}})
}

// listDestinations answers every destination (all are standalone in the emulator).
func (f *Emulator) listDestinations(w http.ResponseWriter) {
	list := []map[string]any{}
	for _, uuid := range sortedKeys(f.destinations) {
		list = append(list, destinationJSON(f.destinations[uuid]))
	}
	writeJSON(w, http.StatusOK, list)
}

// resourceJSON is an item of the resource lists: what the provider reads, plus id and timestamps
// as in resources_by_server.
func resourceJSON(uuid, typ string, fields map[string]any) map[string]any {
	return map[string]any{
		"id": 1, "uuid": uuid, "name": fields["name"], "type": typ, "status": fields["status"],
		"created_at": "2026-01-01T00:00:00.000000Z", "updated_at": "2026-01-01T00:00:00.000000Z",
	}
}

// listResources answers the applications, the services and the databases.
func (f *Emulator) listResources(w http.ResponseWriter) {
	list := []map[string]any{}
	for _, uuid := range sortedKeys(f.applications) {
		list = append(list, resourceJSON(uuid, "application", f.applications[uuid].Fields))
	}
	for _, uuid := range sortedKeys(f.services) {
		list = append(list, resourceJSON(uuid, "service", f.services[uuid].answer()))
	}
	for _, uuid := range sortedKeys(f.databases) {
		d := f.databases[uuid]
		list = append(list, resourceJSON(uuid, "standalone-"+d.Type, d.Fields))
	}
	writeJSON(w, http.StatusOK, list)
}

// serverApplications are the applications whose primary destination is on the server, with
// additional also those with an additional destination there (Server::applications).
func (f *Emulator) serverApplications(srv *emulatedServer, additional bool) []*emulatedApplication {
	var out []*emulatedApplication
	for _, uuid := range sortedKeys(f.applications) {
		a := f.applications[uuid]
		destinations := []string{a.DestinationUUID}
		if additional {
			destinations = append(destinations, f.applicationDestinations[uuid]...)
		}
		if slices.ContainsFunc(destinations, func(d string) bool {
			return f.destinations[d] != nil && f.destinations[d].ServerUUID == srv.UUID
		}) {
			out = append(out, a)
		}
	}
	return out
}

func (f *Emulator) listServerResources(w http.ResponseWriter, srv *emulatedServer) {
	list := []map[string]any{}
	for _, a := range f.serverApplications(srv, true) {
		list = append(list, resourceJSON(a.UUID, "application", a.Fields))
	}
	for _, uuid := range sortedKeys(f.databases) {
		if d := f.databases[uuid]; d.ServerUUID == srv.UUID {
			list = append(list, resourceJSON(uuid, "standalone-"+d.Type, d.Fields))
		}
	}
	writeJSON(w, http.StatusOK, list)
}

// listServerDomains answers the hosts of the URLs of the applications whose primary destination
// is on the server (domainHostWithoutPort: no scheme, path or port; an IPv6 host keeps its
// brackets), grouped by IP: every emulated server has one.
func (f *Emulator) listServerDomains(w http.ResponseWriter, srv *emulatedServer) {
	apps := f.serverApplications(srv, false)
	if len(apps) == 0 {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	domains := []string{}
	for _, a := range apps {
		for fqdn := range strings.SplitSeq(stringOrEmpty(a.Fields["fqdn"]), ",") {
			authority, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(fqdn, "http://"), "https://"), "/")
			host, _, _ := strings.Cut(authority, ":")
			if end := strings.Index(authority, "]"); strings.HasPrefix(authority, "[") && end > 0 {
				host = authority[:end+1]
			}
			if host != "" {
				domains = append(domains, host)
			}
		}
	}
	writeJSON(w, http.StatusOK, []map[string]any{{"domains": domains, "ip": srv.IP}})
}

// githubLookup answers the repositories or, with owner and repo, the branches of the app's
// installation. An app without an installation (any app the API created: its ids are made up)
// fails like Coolify when GitHub refuses the installation token: handleError throws, Laravel answers 500.
func (f *Emulator) githubLookup(w http.ResponseWriter, idText, owner, repo string) {
	if repo != "" {
		owner, _ = url.PathUnescape(owner)
		repo, _ = url.PathUnescape(repo)
		errs := validationErrors{}
		for field, value := range map[string]string{"owner": owner, "repo": repo} {
			if !emulatorGithubNamePattern.MatchString(value) || value == "." || value == ".." {
				errs[field] = []string{"The " + field + " is invalid."}
			}
		}
		if errs.reject(w) {
			return
		}
	}
	f.initGitApps()
	id, err := strconv.ParseInt(idText, 10, 64)
	app := f.gitApps["github"][id]
	// GithubApp::where('id', ...)->where('team_id', $teamId): the emulator token's team is 0.
	if err != nil || app == nil || app.Fields["team_id"] != 0 {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "GitHub app not found"})
		return
	}
	installation, ok := f.githubInstallations[id]
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"message": "Server Error"})
		return
	}
	if repo == "" {
		names := make([]string, 0, len(installation))
		for fullName := range installation {
			names = append(names, fullName)
		}
		// Coolify sorts by name (sortBy('name')); equal names stay in full-name order.
		sort.Strings(names)
		sort.SliceStable(names, func(i, j int) bool { return repoName(names[i]) < repoName(names[j]) })
		repositories := []map[string]any{}
		for i, fullName := range names {
			login, name, _ := strings.Cut(fullName, "/")
			repositories = append(repositories, map[string]any{
				"id": 1000 + i, "name": name, "full_name": fullName, "owner": map[string]any{"login": login, "type": "User"},
				"private": false, "archived": false, "default_branch": installation[fullName][0],
				"html_url": "https://github.com/" + fullName, "clone_url": "https://github.com/" + fullName + ".git",
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{"repositories": repositories})
		return
	}
	branches, ok := installation[owner+"/"+repo]
	if !ok {
		// load_branches passes GitHub's status on.
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Error loading branches from GitHub.", "error": "Not Found"})
		return
	}
	list := []map[string]any{}
	for i, name := range branches {
		list = append(list, map[string]any{
			"name": name, "commit": map[string]any{"sha": strings.Repeat(strconv.Itoa(i%10), 40), "url": "https://api.github.com/"}, "protected": i == 0,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"branches": list})
}

func repoName(fullName string) string {
	_, name, _ := strings.Cut(fullName, "/")
	return name
}
