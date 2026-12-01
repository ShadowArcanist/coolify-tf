package emulator

import (
	"encoding/base64"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Applications copy create_application (dockerimage and public variants), application_by_uuid,
// update_by_uuid and delete_by_uuid of app/Http/Controllers/Api/ApplicationsController.php and
// the saving hook of app/Models/Application.php, for the fields the provider sends. Nothing is
// deployed. The defaults of the health check and the limits are Coolify's column defaults.

var (
	emulatorApplicationSharedFields = []string{
		"name", "description", "domains", "ports_exposes", "instant_deploy",
		"health_check_enabled", "health_check_path", "health_check_port", "health_check_host", "health_check_method",
		"health_check_return_code", "health_check_scheme", "health_check_interval", "health_check_timeout",
		"health_check_retries", "health_check_start_period",
		"limits_memory", "limits_memory_swap", "limits_memory_swappiness", "limits_memory_reservation",
		"limits_cpus", "limits_cpuset", "limits_cpu_shares",
	}
	emulatorBuildPacks = []string{"nixpacks", "railpack", "static", "dockerfile", "dockercompose"}
)

// normalizeApplicationDomains copies normalizeApplicationDomains and DomainPortOverrides::normalize:
// scheme and host in lower case, the port removed, duplicates removed.
func normalizeApplicationDomains(domains string) any {
	var out []string
	seen := map[string]bool{}
	for _, d := range strings.Split(domains, ",") {
		scheme, host, _, rest, ok := emulatorDomainParts(strings.TrimSpace(d))
		if !ok {
			continue
		}
		normalized := scheme + "://" + host + rest
		if !seen[normalized] {
			seen[normalized] = true
			out = append(out, normalized)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return strings.Join(out, ",")
}

func (f *Emulator) createApplication(w http.ResponseWriter, r *http.Request, variant string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	if deploy, _ := input["instant_deploy"].(bool); deploy && !f.deployAbility {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy"})
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, false)
	for _, field := range []string{"project_uuid", "server_uuid"} {
		if stringOrEmpty(input[field]) == "" {
			errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field is required.")
		}
	}
	errs.checkAllowed(input, emulatorApplicationCreateAllowed...)
	if errs.reject(w) {
		return
	}
	if variant != "public" && (input["git_https_username"] != nil || input["git_https_password"] != nil) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string]any{"git_https_password": "HTTPS credentials can only be used with a public or custom Git host repository (POST /applications/public)."}})
		return
	}
	buildPack := stringOrEmpty(input["build_pack"])
	if variant == "dockerimage" || variant == "dockerfile" {
		buildPack = variant
	}
	if errs := applicationFieldErrors(input, buildPack, nil); errs.reject(w) {
		return
	}
	if f.rejectArgon2id(w, input, stringOrEmpty(input["server_uuid"])) {
		return
	}
	tags, ok := createTags(w, input)
	if !ok {
		return
	}
	envUUID := stringOrEmpty(input["environment_uuid"])
	if envUUID == "" && stringOrEmpty(input["environment_name"]) == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "You need to provide at least one of environment_name or environment_uuid."})
		return
	}
	projectUUID := stringOrEmpty(input["project_uuid"])
	if _, ok := f.projects[projectUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return
	}
	var env *emulatedEnvironment
	for _, e := range f.environments {
		if e.ProjectUUID == projectUUID && (e.Name == stringOrEmpty(input["environment_name"]) || e.UUID == envUUID) {
			env = e
		}
	}
	if env == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Environment not found."})
		return
	}
	srv, ok := f.servers[stringOrEmpty(input["server_uuid"])]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return
	}
	var destinations []*emulatedDestination
	for _, d := range f.destinations {
		if d.ServerUUID == srv.UUID {
			destinations = append(destinations, d)
		}
	}
	destUUID, hasDest := input["destination_uuid"].(string)
	switch {
	case len(destinations) == 0:
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Server has no destinations."})
		return
	case len(destinations) > 1 && !hasDest:
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Server has multiple destinations and you do not set destination_uuid."})
		return
	}
	destination := destinations[0] // with one destination, destination_uuid is ignored
	if len(destinations) > 1 {
		destination = nil
		for _, d := range destinations {
			if d.UUID == destUUID {
				destination = d
			}
		}
		if destination == nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string]any{"destination_uuid": "Provided destination_uuid does not belong to the specified server."}})
			return
		}
	}
	if ports, ok := input["ports_exposes"].(string); ok && !regexp.MustCompile(`^(\d+)(,\d+)*$`).MatchString(ports) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"ports_exposes": {"The ports exposes field format is invalid."}}})
		return
	}

	// validateDataApplications and the docker_compose_domains checks of the git variants.
	if domains := input["domains"]; domains != nil && f.proxyShouldRun(destination.UUID) &&
		f.rejectDomainConflicts(w, input, splitDomains(normalizeApplicationDomains(stringOrEmpty(domains))), "") {
		return
	}
	var composeItems []map[string]any
	if variant != "dockerimage" && variant != "dockerfile" {
		if composeItems, ok = f.checkComposeDomains(w, input, ""); !ok {
			return
		}
	}

	uuid := emulatorUUID()
	app := map[string]any{
		"description": stringOrNil(input["description"]), "ports_exposes": "80", "status": "exited:unhealthy",
		"health_check_enabled": false, "health_check_path": "/", "health_check_port": nil, "health_check_host": "localhost",
		"health_check_method": "GET", "health_check_return_code": 200, "health_check_scheme": "http", "health_check_interval": 5,
		"health_check_timeout": 5, "health_check_retries": 10, "health_check_start_period": 5,
		"limits_memory": "0", "limits_memory_swap": "0", "limits_memory_swappiness": 60, "limits_memory_reservation": "0",
		"limits_cpus": "0", "limits_cpuset": nil, "limits_cpu_shares": 1024,
	}
	maps.Copy(app, emulatorApplicationDefaults())
	switch variant {
	case "dockerfile":
		dockerfile, err := base64.StdEncoding.DecodeString(stringOrEmpty(input["dockerfile"]))
		if err != nil || len(dockerfile) == 0 {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string]any{"dockerfile": "The dockerfile should be base64 encoded."}})
			return
		}
		// get_port_from_dockerfile: the first EXPOSE, else 80; ports_exposes from the request is not used.
		port := "80"
		if m := regexp.MustCompile(`(?m)^\s*EXPOSE\s+(\d+)`).FindSubmatch(dockerfile); m != nil {
			port = string(m[1])
		}
		delete(input, "ports_exposes")
		app["ports_exposes"], app["build_pack"], app["dockerfile"] = port, "dockerfile", string(dockerfile)
		app["git_repository"], app["git_branch"] = "coollabsio/coolify", "main"
		app["docker_registry_image_name"], app["docker_registry_image_tag"] = nil, nil
		app["name"] = "dockerfile-" + uuid
	case "private-deploy-key":
		repository, branch, buildPack := stringOrEmpty(input["git_repository"]), stringOrEmpty(input["git_branch"]), stringOrEmpty(input["build_pack"])
		if repository == "" || branch == "" || !slices.Contains(emulatorBuildPacks, buildPack) || stringOrEmpty(input["private_key_uuid"]) == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string][]string{"git_repository": {"The git repository, git branch, build pack and private key uuid fields are required."}}})
			return
		}
		if _, ok := f.privateKeys[stringOrEmpty(input["private_key_uuid"])]; !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private Key not found."})
			return
		}
		app["build_pack"], app["git_repository"], app["git_branch"] = buildPack, repository, branch
		app["docker_registry_image_name"], app["docker_registry_image_tag"] = nil, nil
		app["private_key_uuid"] = input["private_key_uuid"] // kept for "in use"; hidden in GET
		app["name"] = strings.ReplaceAll(repository, "/", "-") + ":" + branch
	case "private-github-app", "private-gitea-app":
		kind, field := "github", "github_app_uuid"
		if variant == "private-gitea-app" {
			kind, field = "gitea", "gitea_app_uuid"
		}
		repository, branch, buildPack := stringOrEmpty(input["git_repository"]), stringOrEmpty(input["git_branch"]), stringOrEmpty(input["build_pack"])
		if repository == "" || branch == "" || !slices.Contains(emulatorBuildPacks, buildPack) || stringOrEmpty(input[field]) == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string][]string{"git_repository": {"The git repository, git branch, build pack and " + strings.ReplaceAll(field, "_", " ") + " fields are required."}}})
			return
		}
		repository, ok := f.gitAppRepository(w, kind, stringOrEmpty(input[field]), repository)
		if !ok {
			return
		}
		app["build_pack"], app["git_repository"], app["git_branch"] = buildPack, repository, branch
		app["docker_registry_image_name"], app["docker_registry_image_tag"] = nil, nil
		app[field] = input[field] // only source_id in GET; hidden here
		app["name"] = strings.ReplaceAll(repository, "/", "-") + ":" + branch
	case "dockerimage":
		image := stringOrEmpty(input["docker_registry_image_name"])
		if image == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string][]string{"docker_registry_image_name": {"The docker registry image name field is required."}}})
			return
		}
		tag := stringOrEmpty(input["docker_registry_image_tag"])
		if tag == "" {
			tag = "latest" // DockerImageParser
		}
		app["build_pack"], app["docker_registry_image_name"], app["docker_registry_image_tag"] = "dockerimage", image, tag
		app["git_repository"], app["git_branch"] = "coollabsio/coolify", "main"
		app["name"] = "docker-image-" + uuid
	default:
		repository, branch, buildPack := stringOrEmpty(input["git_repository"]), stringOrEmpty(input["git_branch"]), stringOrEmpty(input["build_pack"])
		if repository == "" || branch == "" || !slices.Contains(emulatorBuildPacks, buildPack) {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string][]string{"git_repository": {"The git repository, git branch and build pack fields are required."}}})
			return
		}
		if buildPack == "dockercompose" && input["domains"] != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string]any{"domains": "The domains field cannot be used for dockercompose applications. Use docker_compose_domains instead to set domains for individual services."}})
			return
		}
		// The HTTPS credentials (v4.6): not for github.com, and a username needs a password.
		// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1926-L1939
		u, err := url.Parse(repository)
		githubCom := err == nil && u.Host == "github.com"
		message := ""
		switch password := stringOrEmpty(input["git_https_password"]); {
		case password != "" && githubCom:
			message = "HTTPS credentials are not used for github.com. Use a GitHub App (POST /applications/private-github-app) for a private GitHub repository."
		case password == "" && stringOrEmpty(input["git_https_username"]) != "":
			message = "The git_https_password is required with git_https_username."
		}
		if message != "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": map[string]any{"git_https_password": message}})
			return
		}
		if githubCom {
			segments := strings.Split(strings.Trim(u.Path, "/"), "/")
			repository = segments[0] + "/" + segments[1]
		}
		app["build_pack"], app["git_repository"], app["git_branch"] = buildPack, repository, branch
		app["docker_registry_image_name"], app["docker_registry_image_tag"] = nil, nil
		app["name"] = strings.ReplaceAll(repository, "/", "-") + ":" + branch // generate_application_name
	}
	for _, field := range emulatorApplicationSharedFields {
		if v, sent := input[field]; sent && v != nil && field != "instant_deploy" && field != "domains" {
			app[field] = v
		}
	}
	applyApplicationFields(app, input, true)
	app["fqdn"], app["domain_port_overrides"] = applicationDomains(input["domains"], nil)
	storeComposeDomains(app, composeItems, nil)
	syncNoindexDomains(app, input["noindex_domains"])
	if app["fqdn"] == nil && app["build_pack"] != "dockercompose" && input["autogenerate_domain"] != false {
		app["fqdn"] = "http://" + uuid + ".127.0.0.1.sslip.io" // autogenerate_domain
	}
	f.applications[uuid] = &emulatedApplication{Fields: app, UUID: uuid, EnvironmentUUID: env.UUID, DestinationUUID: destination.UUID}
	f.attachTags(uuid, tags)
	f.justCreated = uuid
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": uuid, "domains": app["fqdn"]})
}

func (f *Emulator) getApplication(w http.ResponseWriter, uuid string) {
	if f.failingReadBack(w, uuid) {
		return
	}
	a, ok := f.applications[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Application not found."})
		return
	}
	writeJSON(w, http.StatusOK, a.answerWith(true, f.readSensitiveAbility))
}

// listApplications copies applications(): every application of the team, each as GET answers it
// (the same removeSensitiveData, without the settings).
func (f *Emulator) listApplications(w http.ResponseWriter) {
	out := []map[string]any{}
	for _, uuid := range sortedKeys(f.applications) {
		out = append(out, f.applications[uuid].answerWith(false, f.readSensitiveAbility))
	}
	writeJSON(w, http.StatusOK, out)
}

// answerWith is the answer with or without the settings; the provider's own markers (the key and
// the app of the source) are left out too. A token with read:sensitive also gets the fields that
// removeSensitiveData makes visible (never git_https_password).
// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L130-L152
func (a *emulatedApplication) answerWith(settings, readSensitive bool) map[string]any {
	out := applicationAnswer(a.Fields, settings)
	if readSensitive {
		for _, k := range emulatorApplicationHidden {
			if v, ok := a.Fields[k]; ok && !slices.Contains([]string{"git_https_password", "domain_dns_statuses", "domain_port_overrides"}, k) {
				out[k] = v
			}
		}
	}
	for _, k := range []string{"private_key_uuid", "github_app_uuid", "gitea_app_uuid"} {
		delete(out, k)
	}
	out["uuid"], out["environment_id"], out["destination_id"], out["destination_type"] = a.UUID, 1, 1, "App\\Models\\StandaloneDocker"
	return out
}

func (f *Emulator) updateApplication(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, true)
	errs.checkAllowed(input, emulatorApplicationUpdateAllowed...)
	if errs.reject(w) {
		return
	}
	a, ok := f.applications[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Application not found."})
		return
	}
	buildPack := stringOrEmpty(a.Fields["build_pack"])
	if v, sent := input["build_pack"]; sent {
		buildPack = stringOrEmpty(v)
	}
	if errs := applicationFieldErrors(input, buildPack, a.Fields); errs.reject(w) {
		return
	}
	if d, ok := f.destinations[a.DestinationUUID]; ok && f.rejectArgon2id(w, input, d.ServerUUID) {
		return
	}
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L3822-L3827
	if stringOrEmpty(input["git_https_username"]) != "" && stringOrEmpty(input["git_https_password"]) == "" && stringOrEmpty(a.Fields["git_https_password"]) == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string]any{"git_https_password": "The git_https_password is required with git_https_username."}})
		return
	}
	if enabled, _ := input["is_http_basic_auth_enabled"].(bool); enabled && (a.Fields["http_basic_auth_username"] == nil || a.Fields["http_basic_auth_password"] == nil) {
		errs := validationErrors{}
		if stringOrEmpty(input["http_basic_auth_username"]) == "" {
			errs["http_basic_auth_username"] = []string{"The http_basic_auth_username is required."}
		}
		if stringOrEmpty(input["http_basic_auth_password"]) == "" {
			errs["http_basic_auth_password"] = []string{"The http_basic_auth_password is required."}
		}
		if errs.reject(w) {
			return
		}
	}
	if v, sent := input["dockerfile"]; sent {
		dockerfile, err := base64.StdEncoding.DecodeString(stringOrEmpty(v))
		if a.Fields["dockerfile"] == nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string]any{"dockerfile": "The dockerfile can only be updated for applications created from a Dockerfile."}})
			return
		}
		if err != nil || len(dockerfile) == 0 {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string]any{"dockerfile": "The dockerfile should be base64 encoded."}})
			return
		}
		input["dockerfile"] = string(dockerfile)
	}
	if input["github_app_uuid"] != nil && input["gitea_app_uuid"] != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string]any{"gitea_app_uuid": "Send only one of github_app_uuid or gitea_app_uuid."}})
		return
	}
	for kind, field := range map[string]string{"github": "github_app_uuid", "gitea": "gitea_app_uuid"} {
		if _, sent := input[field]; !sent {
			continue
		}
		if a.Fields["build_pack"] == "dockerimage" || a.Fields["dockerfile"] != nil || a.Fields["private_key_uuid"] != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string]any{field: "The " + field + " can only be changed for applications deployed from a Git source or public repository."}})
			return
		}
		app := f.gitAppByUUID(kind, stringOrEmpty(input[field]))
		if app == nil || (kind == "github" && app.Fields["is_public"] != true && app.Fields["app_id"] == nil) {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": map[string]string{"github": "Github App not found.", "gitea": "Gitea App not found."}[kind]})
			return
		}
		if kind == "gitea" {
			repository := stringOrEmpty(input["git_repository"])
			if repository == "" {
				repository = stringOrEmpty(a.Fields["git_repository"])
			}
			stored, ok := f.gitAppRepository(w, kind, app.UUID, repository)
			if !ok {
				return
			}
			input["git_repository"] = stored
		}
	}
	if _, sent := input["domains"]; sent && a.Fields["build_pack"] == "dockercompose" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string]any{"domains": "The domains field cannot be used for dockercompose applications. Use docker_compose_domains instead to set domains for individual services."}})
		return
	}
	if domains, sent := input["domains"]; sent && f.proxyShouldRun(a.DestinationUUID) &&
		f.rejectDomainConflicts(w, input, splitDomains(normalizeApplicationDomains(stringOrEmpty(domains))), a.UUID) {
		return
	}
	if !f.updateComposeDomains(w, a, input) {
		return
	}
	if pack, sent := input["build_pack"]; sent && pack != a.Fields["build_pack"] && a.Fields["build_pack"] == "dockercompose" {
		a.Fields["docker_compose_domains"], a.Fields["docker_compose_raw"] = nil, nil // the saving hook of Application
	}
	applyApplicationFields(a.Fields, input, false)
	// Unlike create, update stores a github.com URL as sent.
	for k, v := range input {
		switch {
		case k == "domains":
			overrides, _ := a.Fields["domain_port_overrides"].(map[string]any)
			a.Fields["fqdn"], a.Fields["domain_port_overrides"] = applicationDomains(v, overrides)
			if _, sent := input["noindex_domains"]; !sent && a.Fields["noindex_domains"] != nil {
				syncNoindexDomains(a.Fields, a.Fields["noindex_domains"])
			}
		case slices.Contains(emulatorApplicationSharedFields, k) && k != "instant_deploy",
			slices.Contains([]string{"git_repository", "git_branch", "build_pack", "docker_registry_image_name", "docker_registry_image_tag",
				"dockerfile", "github_app_uuid", "gitea_app_uuid"}, k):
			a.Fields[k] = v
		}
	}
	if v, sent := input["noindex_domains"]; sent {
		syncNoindexDomains(a.Fields, v) // after the domains
		if v == nil {
			a.Fields["noindex_domains"] = []any{}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"uuid": a.UUID})
}

// routeApplications handles the application routes that route() does not know: the GitHub and
// Gitea app variants of create.
func (f *Emulator) routeApplications(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	rest, ok := strings.CutPrefix(path, "/applications/")
	if !ok {
		return false
	}
	uuid, action, _ := strings.Cut(rest, "/")
	switch {
	case r.Method == http.MethodPost && (rest == "private-github-app" || rest == "private-gitea-app"):
		f.createApplication(w, r, rest, body)
	case r.Method == http.MethodPost && action == "move":
		f.moveApplication(w, r, uuid, body)
	case r.Method == http.MethodDelete && action == "" && r.URL.RawQuery != "":
		if f.applicationDeletes == nil {
			f.applicationDeletes = map[string]url.Values{}
		}
		if _, ok := f.applications[uuid]; ok {
			f.applicationDeletes[uuid] = r.URL.Query()
		}
		f.deleteApplication(w, uuid)
	default:
		return false
	}
	return true
}

// moveApplication copies move_by_uuid and moveResourceToEnvironment (bootstrap/helpers/api.php):
// any environment of the team; the uuid stays.
func (f *Emulator) moveApplication(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	a, ok := f.applications[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Application not found."})
		return
	}
	errs := validationErrors{}
	if stringOrEmpty(input["environment_uuid"]) == "" {
		errs.add("environment_uuid", "The environment uuid field is required.")
	}
	if errs.reject(w) {
		return
	}
	for field := range input {
		if field != "environment_uuid" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": map[string]any{field: "This field is not allowed."}})
			return
		}
	}
	env, ok := f.environments[stringOrEmpty(input["environment_uuid"])]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Target environment not found or not owned by your team."})
		return
	}
	if env.UUID == a.EnvironmentUUID {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Application is already in this environment."})
		return
	}
	a.EnvironmentUUID = env.UUID
	writeJSON(w, http.StatusOK, map[string]any{"message": "Application moved successfully.", "uuid": a.UUID,
		"project_uuid": env.ProjectUUID, "environment_uuid": env.UUID})
}

// ApplicationEnvironment returns the environment uuid of the application.
func (f *Emulator) ApplicationEnvironment(uuid string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if a, ok := f.applications[uuid]; ok {
		return a.EnvironmentUUID
	}
	return ""
}

// ApplicationDeleteOptions returns the query options of the DELETE of the application.
func (f *Emulator) ApplicationDeleteOptions(uuid string) url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.applicationDeletes[uuid]
}

func (f *Emulator) gitAppByUUID(kind, uuid string) *emulatedGitApp {
	f.initGitApps()
	for _, app := range f.gitApps[kind] {
		if app.UUID == uuid {
			return app
		}
	}
	return nil
}

// gitAppRepository copies githubAppRepository and giteaAppRepository: the app must exist and get a
// token (the public GitHub app has no key), and the repository is stored as owner/name
// (gitRepositorySlug, giteaRepositoryPath). Every repository is readable here.
func (f *Emulator) gitAppRepository(w http.ResponseWriter, kind, appUUID, repository string) (string, bool) {
	app := f.gitAppByUUID(kind, appUUID)
	if app == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": map[string]string{"github": "Github App not found.", "gitea": "Gitea App not found."}[kind]})
		return "", false
	}
	if kind == "github" && app.Fields["is_public"] == true {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Failed to generate Github App token."})
		return "", false
	}
	if u, err := url.Parse(repository); err == nil && u.Host != "" {
		if host, _ := url.Parse(stringOrEmpty(app.Fields["html_url"])); kind == "gitea" && !strings.EqualFold(u.Host, host.Host) {
			repository = ""
		} else {
			repository = u.Path
		}
	}
	repository = strings.TrimSuffix(strings.Trim(repository, "/"), ".git")
	if !regexp.MustCompile(`^[\w.-]+/[\w.-]+$`).MatchString(repository) {
		if kind == "gitea" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string]any{"git_repository": "The git_repository must be owner/name or a repository URL on the Gitea instance of the source."}})
		} else {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Repository not found or not accessible by the GitHub App."})
		}
		return "", false
	}
	return repository, true
}

func (f *Emulator) deleteApplication(w http.ResponseWriter, uuid string) {
	if _, ok := f.applications[uuid]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Application not found."})
		return
	}
	delete(f.applications, uuid)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Application deletion request queued."})
}

// ApplicationPortOverrides returns the ports by domain of the application (domain_port_overrides,
// which the API never returns).
func (f *Emulator) ApplicationPortOverrides(uuid string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	if a, ok := f.applications[uuid]; ok {
		overrides, _ := a.Fields["domain_port_overrides"].(map[string]any)
		return overrides
	}
	return nil
}
