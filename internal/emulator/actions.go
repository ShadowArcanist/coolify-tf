package emulator

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// The operations that the provider's actions run: deploy (DeployController.php), start, stop and
// restart (ApplicationsController, ServicesController, DatabasesController action_*, and of one
// container of a service ServiceApplicationsController action_*, ServiceDatabasesController
// start, restart, stop), and the
// validations of servers, S3 storages and cloud tokens. The emulator runs nothing: a deployment
// moves from queued to in_progress to finished (or failed, see FailDeployments) with each GET, and services and
// databases only remember whether they run.

type emulatedDeployment struct {
	UUID, ApplicationUUID, ApplicationName, Status string
	Force, RestartOnly                             bool
}

var (
	emulatorResourceOperationRoute = regexp.MustCompile(`^/(applications|services|databases)/([^/]+)/(start|stop|restart)$`)
	emulatorContainerOperation     = regexp.MustCompile(`^/services/([^/]+)/(applications|databases)/([^/]+)/(start|stop|restart)$`)
	emulatorValidateRoute          = regexp.MustCompile(`^/(servers|s3-storages|cloud-tokens)/([^/]+)/validate$`)
	emulatorExecuteTaskRoute       = regexp.MustCompile(`^/(applications|services)/([^/]+)/scheduled-tasks/([^/]+)/execute$`)
	emulatorStorageBackupRunRoute  = regexp.MustCompile(`^/(applications|services|databases)/([^/]+)/storages/([^/]+)/backups/run$`)
	emulatorServerRunRoute         = regexp.MustCompile(`^/servers/([^/]+)/(docker-cleanup/run|proxy/restart)$`)
	emulatorSyncZonesRoute         = regexp.MustCompile(`^/security/integration-tokens/([^/]+)/sync-zones$`)
	emulatorSecretImportRoute      = regexp.MustCompile(`^/(applications|services|databases)/([^/]+)/secret-manager/import$`)
)

// emulatorParentNotFound are the 404 messages of a missing application, service or database.
var emulatorParentNotFound = map[string]string{"applications": "Application not found.", "services": "Service not found.", "databases": "Database not found."}

// Operations returns what the actions did, in order: "deploy applications/<uuid>", "start
// services/<uuid>", "validate servers/<uuid>", ... ("force" and other options follow the uuid).
func (f *Emulator) Operations() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.operations)
}

// DeploymentStatus returns the status of the last deployment of the application ("" without one).
func (f *Emulator) DeploymentStatus(applicationUUID string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.deploymentOrder) - 1; i >= 0; i-- {
		if d := f.deployments[f.deploymentOrder[i]]; d.ApplicationUUID == applicationUUID {
			return d.Status
		}
	}
	return ""
}

// FailDeployments makes every deployment end with the status failed.
func (f *Emulator) FailDeployments() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deploymentEnd = "failed"
}

// StallDeployments keeps every deployment in_progress, so it never ends.
func (f *Emulator) StallDeployments() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deploymentEnd = "in_progress"
}

// AcceptS3Key makes the validation of S3 storages with this access key succeed; the validation of
// others fails, as Coolify's does for a key that the storage does not know.
func (f *Emulator) AcceptS3Key(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.acceptedS3Keys = append(f.acceptedS3Keys, key)
}

// routeActions handles the operations and reports false for other paths.
func (f *Emulator) routeActions(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	if f.deployments == nil {
		f.deployments, f.running = map[string]*emulatedDeployment{}, map[string]bool{}
	}
	if m := emulatorResourceOperationRoute.FindStringSubmatch(path); m != nil && r.Method == http.MethodPost {
		if f.deployForbidden(w) {
			return true
		}
		f.resourceOperation(w, r, m[1], m[2], m[3])
		return true
	}
	if m := emulatorContainerOperation.FindStringSubmatch(path); m != nil && r.Method == http.MethodPost {
		// routes/api.php#L465-L467 and #L476-L478: api.ability:deploy.
		if f.deployForbidden(w) {
			return true
		}
		f.containerOperation(w, r, m[1], m[2], m[3], m[4])
		return true
	}
	if m := emulatorValidateRoute.FindStringSubmatch(path); m != nil && r.Method == http.MethodPost {
		f.validate(w, m[1], m[2], body)
		return true
	}
	if r.Method == http.MethodPost && f.routeRunNow(w, path, body) {
		return true
	}
	switch {
	case path == "/deploy" && r.Method == http.MethodPost:
		// routes/api.php#L162: api.ability:deploy.
		if !f.deployForbidden(w) {
			f.deploy(w, r)
		}
	case strings.HasPrefix(path, "/deployments/") && r.Method == http.MethodGet:
		f.getDeployment(w, strings.TrimPrefix(path, "/deployments/"))
	default:
		return false
	}
	return true
}

// deployForbidden copies the api.ability:deploy middleware (ApiAbility.php).
func (f *Emulator) deployForbidden(w http.ResponseWriter) bool {
	if f.deployAbility {
		return false
	}
	writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy"})
	return true
}

// queueDeployment copies queue_application_deployment(): a new deployment in the queue.
func (f *Emulator) queueDeployment(appUUID string, force, restartOnly bool) *emulatedDeployment {
	d := &emulatedDeployment{
		UUID: emulatorUUID(), ApplicationUUID: appUUID, Status: "queued", Force: force, RestartOnly: restartOnly,
		ApplicationName: stringOrEmpty(f.applications[appUUID].Fields["name"]),
	}
	f.deployments[d.UUID] = d
	f.deploymentOrder = append(f.deploymentOrder, d.UUID)
	return d
}

// operation records what an action did, for Operations.
func (f *Emulator) operation(name, kind, uuid string, options ...string) {
	f.operations = append(f.operations, strings.Join(append([]string{name, kind + "/" + uuid}, options...), " "))
}

// deploy copies DeployController::deploy (#L381), by_uuids (#L427), by_tags (#L488) and
// deploy_resource (#L540). Coolify reads uuid, tag, force and cancel_previous from the query or the
// body; the provider sends the query. cancel_previous (none, queued or building; trimmed, lower
// case, default none: #L395-L398) goes only to the deployments of applications (#L567): services
// and databases ignore it. The emulator records it and cancels nothing.
func (f *Emulator) deploy(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	uuids, tags, force := q.Get("uuid"), q.Get("tag"), q.Get("force") == "true"
	cancelPrevious := "none"
	if q.Has("cancel_previous") {
		cancelPrevious = strings.ToLower(laravelTrim(q.Get("cancel_previous")))
	}
	switch {
	case !slices.Contains([]string{"none", "queued", "building"}, cancelPrevious):
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "cancel_previous must be one of: none, queued, building."})
	case uuids != "" && tags != "":
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "You can only use uuid or tag, not both."})
	case tags != "":
		f.deployByTags(w, strings.Split(tags, ","), force, cancelPrevious)
	case uuids != "":
		f.deployByUUIDs(w, strings.Split(uuids, ","), force, cancelPrevious)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "You must provide uuid or tag."})
	}
}

func (f *Emulator) deployByUUIDs(w http.ResponseWriter, uuids []string, force bool, cancelPrevious string) {
	deployments := []map[string]any{}
	for _, uuid := range uuids {
		if uuid == "" {
			continue
		}
		if result := f.deployResource(uuid, force, cancelPrevious); result != nil {
			deployments = append(deployments, result)
		}
	}
	if len(deployments) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "No resources found."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deployments": deployments})
}

// deployResource deploys an application, service or database, and returns nil when there is none
// with the uuid. The operation of an application shows cancel_previous when it is not none.
func (f *Emulator) deployResource(uuid string, force bool, cancelPrevious string) map[string]any {
	options := []string{}
	if force {
		options = append(options, "force")
	}
	if a, ok := f.applications[uuid]; ok {
		d := f.queueDeployment(uuid, force, false)
		if cancelPrevious != "none" {
			options = append(options, "cancel_previous="+cancelPrevious)
		}
		f.operation("deploy", "applications", uuid, options...)
		return map[string]any{"message": fmt.Sprintf("Application %s deployment queued.", a.Fields["name"]), "resource_uuid": uuid, "deployment_uuid": d.UUID}
	}
	if s, ok := f.services[uuid]; ok {
		f.running[uuid] = true
		f.operation("deploy", "services", uuid, options...)
		return map[string]any{"message": fmt.Sprintf("Service %s started. It could take a while, be patient.", s.Name), "resource_uuid": uuid}
	}
	if d, ok := f.databases[uuid]; ok {
		f.running[uuid] = true
		f.operation("deploy", "databases", uuid, options...)
		return map[string]any{"message": fmt.Sprintf("Database %s started.", d.Fields["name"]), "resource_uuid": uuid}
	}
	return nil
}

// deployByTags deploys the applications and services with each tag; databases are not deployed by
// tag, and a tag that does not exist is skipped.
func (f *Emulator) deployByTags(w http.ResponseWriter, tags []string, force bool, cancelPrevious string) {
	messages, details := []string{}, []map[string]any{}
	for _, name := range tags {
		var tagUUID string
		for _, t := range f.tags {
			if t.Name == name {
				tagUUID = t.UUID
			}
		}
		if name == "" || tagUUID == "" {
			continue
		}
		found := false
		for _, uuid := range sortedKeys(f.taggings) {
			_, isApp := f.applications[uuid]
			_, isService := f.services[uuid]
			if !slices.Contains(f.taggings[uuid], tagUUID) || (!isApp && !isService) {
				continue
			}
			found = true
			result := f.deployResource(uuid, force, cancelPrevious)
			messages = append(messages, stringOrEmpty(result["message"]))
			if d, ok := result["deployment_uuid"]; ok {
				details = append(details, map[string]any{"resource_uuid": uuid, "deployment_uuid": d})
			}
		}
		if !found {
			messages = append(messages, fmt.Sprintf("No resources found for tag %s.", name))
		}
	}
	if len(messages) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "No resources found with this tag."})
		return
	}
	answer := map[string]any{"message": messages}
	if len(details) > 0 {
		answer["details"] = details
	}
	writeJSON(w, http.StatusOK, answer)
}

// getDeployment copies DeployController::deployment_by_uuid (#L132), then moves the deployment
// on: queued, in_progress, then finished (or failed).
func (f *Emulator) getDeployment(w http.ResponseWriter, uuid string) {
	d, ok := f.deployments[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Deployment not found."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deployment_uuid": d.UUID, "status": d.Status, "application_name": d.ApplicationName,
		"force_rebuild": d.Force, "restart_only": d.RestartOnly, "is_api": true,
	})
	switch d.Status {
	case "queued":
		d.Status = "in_progress"
	case "in_progress":
		d.Status = "finished"
		if f.deploymentEnd != "" {
			d.Status = f.deploymentEnd
		}
	}
}

// resourceOperation copies action_deploy, action_stop and action_restart of
// ApplicationsController (#L4949, #L5064, #L5151), ServicesController (#L2190, #L2285, #L2383)
// and DatabasesController (#L3575, #L3679, #L3777).
func (f *Emulator) resourceOperation(w http.ResponseWriter, r *http.Request, kind, uuid, operation string) {
	if !f.envParentExists(kind, uuid) {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": emulatorParentNotFound[kind]})
		return
	}
	q := r.URL.Query()
	options := []string{}
	for _, name := range []string{"force", "docker_cleanup", "latest"} {
		if v := q.Get(name); v != "" {
			options = append(options, name+"="+v)
		}
	}
	if kind == "applications" {
		f.operation(operation, kind, uuid, options...)
		switch operation {
		case "start":
			d := f.queueDeployment(uuid, q.Get("force") == "true", false)
			writeJSON(w, http.StatusOK, map[string]any{"message": "Deployment request queued.", "deployment_uuid": d.UUID})
		case "restart":
			d := f.queueDeployment(uuid, false, true)
			writeJSON(w, http.StatusOK, map[string]any{"message": "Restart request queued.", "deployment_uuid": d.UUID})
		default:
			writeJSON(w, http.StatusOK, map[string]any{"message": "Application stopping request queued."})
		}
		return
	}
	name := map[string]string{"services": "Service", "databases": "Database"}[kind]
	switch {
	case operation == "start" && f.running[uuid]:
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": name + " is already running."})
		return
	case operation == "stop" && !f.running[uuid]:
		// A new service or database has the status exited.
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": name + " is already stopped."})
		return
	}
	f.running[uuid] = operation != "stop"
	f.operation(operation, kind, uuid, options...)
	words := map[string]string{"start": "starting", "stop": "stopping", "restart": "restarting"}
	writeJSON(w, http.StatusOK, map[string]any{"message": name + " " + words[operation] + " request queued."})
}

// containerOperation copies ServiceApplicationsController::action_start, action_restart and
// action_stop (#L581, #L647, #L710) and ServiceDatabasesController::start, restart and stop
// (#L443, #L479, #L511 with resolveDatabaseRequest #L524). Coolify queues the job and answers at
// once; the emulator sets the status at once: StopServiceApplication writes exited, the status
// check of the server writes running:unknown (ContainerStatusAggregator::containerStatus, a
// container without a health check) after a start or restart.
func (f *Emulator) containerOperation(w http.ResponseWriter, r *http.Request, serviceUUID, kind, uuid, operation string) {
	s, ok := f.services[serviceUUID]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Service not found."})
		return
	}
	name := map[string]string{"applications": "Service application", "databases": "Service database"}[kind]
	names := f.containerNames(s, kind)
	i := slices.IndexFunc(names, func(n string) bool { return s.UUID+"-"+n == uuid })
	if i < 0 {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": name + " not found."})
		return
	}
	options := []string{}
	if operation == "start" { // only start reads options: latest and force
		q := r.URL.Query()
		for _, option := range []string{"force", "latest"} {
			if v := q.Get(option); v != "" {
				options = append(options, option+"="+v)
			}
		}
	}
	f.operation(operation, "services/"+serviceUUID+"/"+kind, uuid, options...)
	status := "running:unknown"
	if operation == "stop" {
		status = "exited"
	}
	f.containerSettings(s, kind, names[i])["status"] = status
	words := map[string]string{"start": "deploy", "stop": "stop", "restart": "restart"}
	writeJSON(w, http.StatusOK, map[string]any{"message": name + " " + words[operation] + " request queued."})
}

// validate copies ServersController::validate_server (#L1224), S3StoragesController::validateStorage
// (#L644) and CloudProviderTokensController::validateToken (#L579).
func (f *Emulator) validate(w http.ResponseWriter, kind, uuid string, body []byte) {
	switch kind {
	case "servers":
		if _, ok := f.servers[uuid]; !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
			return
		}
		var input map[string]any
		if len(body) > 0 && json.Unmarshal(body, &input) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Invalid request.", "error": "Invalid JSON."})
			return
		}
		install, isBool := input["install"].(bool)
		if _, sent := input["install"]; sent && !isBool {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": map[string][]string{"install": {"The install field must be true or false."}}})
			return
		}
		if install && !f.deployAbility {
			writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy. " +
				"Installing the server runs commands on it and starts the proxy, so it needs a token with the deploy permission."})
			return
		}
		if install {
			f.operation("validate", kind, uuid, "install")
			f.validateServer(f.servers[uuid])
			writeJSON(w, http.StatusCreated, map[string]any{"message": "Validation and installation started."})
			return
		}
		f.operation("validate", kind, uuid)
		f.validateServer(f.servers[uuid])
		writeJSON(w, http.StatusCreated, map[string]any{"message": "Validation started."})
	case "s3-storages":
		s, ok := f.s3Storages[uuid]
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "S3 storage not found."})
			return
		}
		f.operation("validate", kind, uuid)
		// testConnection() saves is_usable.
		s.IsUsable = slices.Contains(f.acceptedS3Keys, s.Key)
		if !s.IsUsable {
			writeJSON(w, http.StatusOK, map[string]any{"valid": false, "message": "The AWS Access Key Id you provided does not exist in our records."})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"valid": true, "message": "S3 storage connection is valid."})
	default:
		k, ok := f.cloudTokens[uuid]
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Cloud provider token not found."})
			return
		}
		f.operation("validate", kind, uuid)
		if k.Token == InvalidCloudToken {
			writeJSON(w, http.StatusOK, map[string]any{"valid": false, "message": fmt.Sprintf("Invalid %s token. Please check your API token.", k.Provider)})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"valid": true, "message": "Token is valid."})
	}
}

// routeRunNow handles the run-now operations (POST) and reports false for other paths.
func (f *Emulator) routeRunNow(w http.ResponseWriter, path string, body []byte) bool {
	switch m := emulatorExecuteTaskRoute.FindStringSubmatch(path); {
	case m != nil:
		// routes/api.php#L485 and #L492: api.ability:deploy; ScheduledTasksController::executeTask (#L273).
		if f.deployForbidden(w) {
			return true
		}
		if !f.envParentExists(m[1], m[2]) {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": emulatorParentNotFound[m[1]]})
			return true
		}
		if !slices.ContainsFunc(f.scheduledTasks[m[1]+"/"+m[2]], func(t *emulatedScheduledTask) bool { return t.UUID == m[3] }) {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Scheduled task not found."})
			return true
		}
		f.operation("run", "scheduled-tasks", m[3])
		writeJSON(w, http.StatusOK, map[string]any{"message": "Scheduled task execution queued."})
		return true
	}
	if m := emulatorStorageBackupRunRoute.FindStringSubmatch(path); m != nil {
		// routes/api.php#L304: api.ability:write and deploy; VolumeBackupsController::run (#L545).
		if f.deployForbidden(w) {
			return true
		}
		f.runStorageBackup(w, m[1], m[2], m[3])
		return true
	}
	if m := emulatorServerRunRoute.FindStringSubmatch(path); m != nil {
		// routes/api.php#L180 (write and deploy) and #L217 (deploy).
		if f.deployForbidden(w) {
			return true
		}
		srv, ok := f.servers[m[1]]
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
			return true
		}
		if m[2] == "proxy/restart" {
			f.restartProxy(w, srv)
		} else {
			f.runDockerCleanup(w, srv, body)
		}
		return true
	}
	if m := emulatorSyncZonesRoute.FindStringSubmatch(path); m != nil {
		f.syncDNSZones(w, m[1])
		return true
	}
	if m := emulatorSecretImportRoute.FindStringSubmatch(path); m != nil {
		f.importSecretManagerKeys(w, m[1], m[2])
		return true
	}
	return false
}

// runStorageBackup copies VolumeBackupsController::run (#L545).
func (f *Emulator) runStorageBackup(w http.ResponseWriter, kind, uuid, storageUUID string) {
	if !f.envParentExists(kind, uuid) {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": emulatorParentNotFound[kind]})
		return
	}
	i := slices.IndexFunc(f.storages[kind+"/"+uuid], func(s *emulatedStorage) bool { return s.UUID == storageUUID })
	if i < 0 {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Storage not found."})
		return
	}
	backup := f.storages[kind+"/"+uuid][i].Backup
	if backup == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Storage backup schedule not found."})
		return
	}
	f.operation("run", "storage-backups", storageUUID)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Storage backup queued.", "uuid": backup["uuid"]})
}

// restartProxy copies ServerProxyController::restart (#L447): only a functional server.
func (f *Emulator) restartProxy(w http.ResponseWriter, srv *emulatedServer) {
	if !srv.IsReachable || !srv.IsUsable {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Server is not functional."})
		return
	}
	f.operation("restart", "proxies", srv.UUID)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Proxy restart queued."})
}

// runDockerCleanup copies ServerDockerCleanupController::run (#L249): two optional booleans, no
// other fields.
func (f *Emulator) runDockerCleanup(w http.ResponseWriter, srv *emulatedServer, body []byte) {
	input := map[string]any{}
	if len(body) > 0 && json.Unmarshal(body, &input) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Invalid request.", "error": "Invalid JSON."})
		return
	}
	errs := validationErrors{}
	options := []string{}
	for _, field := range []string{"delete_unused_volumes", "delete_unused_networks"} {
		if v, sent := input[field]; sent {
			if _, ok := v.(bool); !ok {
				errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field must be true or false.")
			}
			options = append(options, fmt.Sprintf("%s=%v", field, v))
		}
	}
	errs.checkAllowed(input, "delete_unused_volumes", "delete_unused_networks")
	if errs.reject(w) {
		return
	}
	f.operation("run", "docker-cleanup", srv.UUID, options...)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Manual cleanup job started. Depending on the amount of data, this might take a while."})
}

// syncDNSZones copies IntegrationTokensController::syncZones (#L350).
func (f *Emulator) syncDNSZones(w http.ResponseWriter, uuid string) {
	t, ok := f.integrationTokens[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Integration token not found."})
		return
	}
	if t.Provider != "cloudflare" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Only Cloudflare tokens have DNS zones."})
		return
	}
	f.syncZones(t)
	f.operation("sync", "integration-tokens", uuid)
	writeJSON(w, http.StatusOK, map[string]any{"zones_count": len(t.Zones)})
}

// importSecretManagerKeys copies SecretManagerController::import (#L298) and
// SecretManagerLink::importMissingReferences (SecretManagerLink.php#L93-L123): an environment
// variable KEY={{vault.KEY}} for every remote key without a normal (not preview) one; keys that are
// no variable names are skipped. An application also gets the preview copy of the model's created
// hook.
func (f *Emulator) importSecretManagerKeys(w http.ResponseWriter, kind, uuid string) {
	if !f.envParentExists(kind, uuid) {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": emulatorParentNotFound[kind]})
		return
	}
	link := f.secretManagerLinks[kind+"/"+uuid]
	if link == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "The resource has no secret manager source."})
		return
	}
	remote, ok := f.secretManagerKeys[f.integrationTokens[link.TokenUUID].Secret]
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Could not fetch keys: The secret manager refused the request."})
		return
	}
	keys := slices.Sorted(slices.Values(remote))
	if f.envs == nil {
		f.envs = map[string][]*emulatedEnv{}
	}
	list := kind + "/" + uuid
	imported, skipped := []string{}, []string{}
	for _, key := range keys {
		if !emulatorEnvKeyPattern.MatchString(key) {
			skipped = append(skipped, key)
			continue
		}
		if slices.ContainsFunc(f.envs[list], func(e *emulatedEnv) bool { return e.Key == key && !e.IsPreview }) {
			continue
		}
		f.nextID++
		value := "{{vault." + key + "}}"
		e := &emulatedEnv{ID: f.nextID, UUID: emulatorUUID(), Key: key, Value: &value, IsRuntime: true, IsBuildtime: true}
		f.envs[list] = append(f.envs[list], e)
		if kind == "applications" {
			f.addPreviewCopy(list, e)
		}
		imported = append(imported, key)
	}
	f.operation("import", "secret-manager", uuid, imported...)
	writeJSON(w, http.StatusOK, map[string]any{"imported": imported, "skipped": skipped})
}
