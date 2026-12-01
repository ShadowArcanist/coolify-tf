package emulator

import (
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Storages copy storages, create_storage, update_storage and delete_storage of the application,
// database and service controllers (app/Http/Controllers/Api/*Controller.php), the path helpers
// of bootstrap/helpers/shared.php (validateFileMountPath, confineFileMountPath,
// validateHostFileMountPath, LocalFileVolume::resolveHostPath) and the deploy checks of
// Concerns/RequiresDeployForOutsideHostPaths.php. Nothing is written on a server. The content of
// a file is never returned (the emulator token has no read:sensitive ability).

type emulatedStorage struct {
	ID                     int
	UUID                   string
	Persistent             bool
	Name, FsPath, Content  *string
	MountPath              string
	IsDirectory            bool
	IsHostFile             bool
	IsPreviewSuffixEnabled bool
	Backup                 map[string]any // the backup schedule as the API answers it, or nil
	ResourceUUID           string         // the container of a service
}

var (
	emulatorStorageRoute       = regexp.MustCompile(`^/(applications|databases|services)/([^/]+)/storages(?:/([^/]+)(/backups)?)?$`)
	emulatorVolumeNamePattern  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`) // ValidationPatterns::VOLUME_NAME_PATTERN
	emulatorConfigurationDirs  = map[string]string{"applications": "/data/coolify/applications", "databases": "/data/coolify/databases", "services": "/data/coolify/services"}
	emulatorShellUnsafeStrings = []string{"`", "$(", "${", "|", "&", ";", "\n", "\r", "\t", ">", "<"} // validateShellSafePath
)

// AllowDeploy gives the emulator token the deploy permission (the CI token does not have it).
func (f *Emulator) AllowDeploy() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deployAbility = true
}

// routeStorage handles the storage routes and reports false for other paths.
func (f *Emulator) routeStorage(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	m := emulatorStorageRoute.FindStringSubmatch(path)
	if m == nil {
		return false
	}
	kind, parent, item, backups := m[1], m[2], m[3], m[4] != ""
	if !f.envParentExists(kind, parent) {
		// storages() of ApplicationsController has no period; the other methods have one.
		names := map[string]string{"applications": "Application not found.", "databases": "Database not found.", "services": "Service not found."}
		message := names[kind]
		if kind == "applications" && r.Method != http.MethodPost && r.Method != http.MethodDelete && !backups {
			message = "Application not found"
		}
		if backups && r.Method == http.MethodDelete {
			message = "Resource not found." // VolumeBackupsController::destroy()
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"message": message})
		return true
	}
	if f.storages == nil {
		f.storages = map[string][]*emulatedStorage{}
	}
	list := kind + "/" + parent
	switch {
	case backups:
		f.storageBackup(w, r, list, item, body)
	case item == "" && r.Method == http.MethodGet:
		if f.failingReadBack(w, "storages/"+list) {
			return true
		}
		out := map[string][]map[string]any{"persistent_storages": {}, "file_storages": {}}
		for _, s := range f.storages[list] {
			key := "file_storages"
			if s.Persistent {
				key = "persistent_storages"
			}
			out[key] = append(out[key], storageJSON(s, kind))
		}
		writeJSON(w, http.StatusOK, out)
	case item == "" && r.Method == http.MethodPost:
		f.createStorage(w, r, kind, parent, body)
	case item == "" && r.Method == http.MethodPatch:
		f.updateStorage(w, r, kind, list, body)
	case item != "" && r.Method == http.MethodDelete:
		for i, s := range f.storages[list] {
			if s.UUID != item {
				continue
			}
			if s.Persistent && kind == "services" {
				writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
					"message": "This storage is read-only (managed by docker-compose or service definition) and cannot be deleted."})
				return true
			}
			if s.Backup != nil { // abortIfScheduledBackupsExist()
				what := map[bool]string{true: "volume backup schedule and its archives before deleting the volume.",
					false: "directory backup schedule and its archives before deleting the directory."}[s.Persistent]
				writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Delete this " + what})
				return true
			}
			f.storages[list] = append(f.storages[list][:i], f.storages[list][i+1:]...)
			writeJSON(w, http.StatusOK, map[string]any{"message": "Storage deleted."})
			return true
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Storage not found."})
	default:
		f.t.Errorf("Coolify emulator: unexpected request %s %s", r.Method, r.URL.Path)
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Not found."})
	}
	return true
}

func storageJSON(s *emulatedStorage, kind string) map[string]any {
	out := map[string]any{"id": s.ID, "uuid": s.UUID, "mount_path": s.MountPath, "is_preview_suffix_enabled": s.IsPreviewSuffixEnabled}
	if s.Persistent {
		out["name"], out["host_path"] = s.Name, nil
	} else {
		out["fs_path"], out["is_directory"], out["is_host_file"], out["is_based_on_git"] = s.FsPath, s.IsDirectory, s.IsHostFile, false
		out["is_binary"], out["is_too_large"] = false, false
	}
	if kind == "services" {
		out["resource_uuid"] = s.ResourceUUID
	}
	return out
}

// serviceContainer returns the uuid of the application or database of the service, or "".
func (f *Emulator) serviceContainer(serviceUUID, uuid string) string {
	s := f.services[serviceUUID]
	for name := range s.Applications {
		if s.UUID+"-"+name == uuid {
			return uuid
		}
	}
	for _, name := range s.Databases {
		if s.UUID+"-"+name == uuid {
			return uuid
		}
	}
	return ""
}

func (f *Emulator) createStorage(w http.ResponseWriter, r *http.Request, kind, parent string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	allowed := []string{"type", "name", "mount_path", "content", "is_directory", "is_host_file", "fs_path"}
	if kind == "services" {
		allowed = append(allowed, "resource_uuid")
		if _, ok := input["resource_uuid"].(string); !ok {
			errs.add("resource_uuid", "The resource uuid field is required.")
		}
	}
	checkStorageInput(errs, input)
	if _, ok := input["mount_path"].(string); !ok {
		errs.add("mount_path", "The mount path field is required.")
	}
	errs.checkAllowed(input, allowed...)
	if errs.reject(w) {
		return
	}
	owner := parent // the uuid in the volume name: the application, database or service container
	if kind == "services" {
		if owner = f.serviceContainer(parent, stringOrEmpty(input["resource_uuid"])); owner == "" {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Service resource not found."})
			return
		}
	}
	f.nextID++
	s := &emulatedStorage{ID: f.nextID, UUID: emulatorUUID(), IsPreviewSuffixEnabled: true}
	if kind == "services" {
		s.ResourceUUID = owner
	}
	mountPath := stringOrEmpty(input["mount_path"])
	if input["type"] == "persistent" {
		if phpEmpty(input["name"]) { // `if (! $request->name)`: also "" and "0"
			rejectField(w, "name", "The name field is required for persistent storages.")
			return
		}
		if rejectTypeFields(w, input, "persistent", "content", "is_directory", "is_host_file", "fs_path") {
			return
		}
		name := owner + "-" + stringOrEmpty(input["name"])
		if f.volumeNameTaken(kind+"/"+parent, name, "") {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"message": "Server Error"})
			return
		}
		s.Persistent, s.Name, s.MountPath = true, &name, "/"+strings.TrimPrefix(mountPath, "/") // LocalPersistentVolume::mountPath()
		f.addStorage(w, kind, parent, s)
		return
	}
	if rejectTypeFields(w, input, "file", "name", "host_path") {
		return
	}
	isDirectory, _ := input["is_directory"].(bool)
	isHostFile, _ := input["is_host_file"].(bool)
	fsPath := stringOrEmpty(input["fs_path"])
	resourceDir := emulatorConfigurationDirs[kind] + "/" + parent
	switch {
	case isDirectory && isHostFile:
		rejectField(w, "is_host_file", "Host file mounts cannot also be directory mounts.")
		return
	case isDirectory || isHostFile:
		if fsPath == "" {
			what := map[bool]string{true: "directory mounts", false: "host file mounts"}[isDirectory]
			rejectField(w, "fs_path", "The fs_path field is required for "+what+".")
			return
		}
	}
	mount, problem := validateFileMountPath(mountPath)
	if problem != "" {
		rejectField(w, "mount_path", problem)
		return
	}
	s.MountPath, s.IsDirectory, s.IsHostFile = mount, isDirectory, isHostFile
	switch {
	case isHostFile:
		if input["content"] != nil {
			rejectField(w, "content", "Content is not valid for host file mounts.")
			return
		}
		if strings.Contains(fsPath, "//") || !strings.HasPrefix(fsPath, "/") || strings.HasSuffix(fsPath, "/") {
			rejectField(w, "mount_path", "Invalid host file source path: must be an absolute path.")
			return
		}
		s.FsPath = &fsPath
	case fsPath != "":
		resolved, problem := resolveHostPath(resourceDir, fsPath)
		if problem != "" {
			rejectField(w, "fs_path", problem)
			return
		}
		if resolved != resourceDir && !strings.HasPrefix(resolved, resourceDir+"/") && !f.deployAbility {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"message": "Missing required permissions: deploy. A mount outside the resource directory needs a token with the deploy permission."})
			return
		}
		s.FsPath = &resolved
	default:
		resolved := path.Clean(resourceDir + "/" + mount) // confineFileMountPath
		s.FsPath = &resolved
	}
	if !isDirectory && !isHostFile {
		if input["content"] != nil && !f.deployAbility {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"message": "Missing required permissions: deploy. Coolify writes the file content on the server immediately, so it needs a token with the deploy permission."})
			return
		}
		s.Content = stringOrNil(input["content"])
	}
	f.addStorage(w, kind, parent, s)
}

// volumeNameTaken reports whether another persistent volume of the parent has the name. Coolify has
// a unique index on (name, resource_id, resource_type) and no check before the insert or update,
// so a second volume with a name answers 500 (2023_04_03_111012_create_local_persistent_volumes_table.php#L23,
// ApplicationsController.php#L5950-L5959 creates and #L5803-L5818 renames without a check, at v4.7.10).
func (f *Emulator) volumeNameTaken(list, name, exceptUUID string) bool {
	for _, other := range f.storages[list] {
		if other.Persistent && other.UUID != exceptUUID && other.Name != nil && *other.Name == name {
			return true
		}
	}
	return false
}

func (f *Emulator) addStorage(w http.ResponseWriter, kind, parent string, s *emulatedStorage) {
	list := kind + "/" + parent
	f.storages[list] = append(f.storages[list], s)
	f.justCreated = "storages/" + list
	writeJSON(w, http.StatusCreated, storageJSON(s, kind))
}

func (f *Emulator) updateStorage(w http.ResponseWriter, r *http.Request, kind, list string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	checkStorageInput(errs, input)
	if m, sent := input["mount_path"]; sent {
		if _, ok := m.(string); !ok {
			errs.add("mount_path", "The mount path field must be a string.")
		}
	}
	errs.checkAllowed(input, "uuid", "id", "type", "is_preview_suffix_enabled", "name", "mount_path", "content")
	if errs.reject(w) {
		return
	}
	uuid := stringOrEmpty(input["uuid"])
	if uuid == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": map[string]any{"uuid": "Either uuid or id is required."}})
		return
	}
	var s *emulatedStorage
	for _, candidate := range f.storages[list] {
		if candidate.UUID == uuid && candidate.Persistent == (input["type"] == "persistent") {
			s = candidate
		}
	}
	if s == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Storage not found."})
		return
	}
	if s.Persistent && kind == "services" { // LocalPersistentVolume::shouldBeReadOnlyInUI()
		var fields []string
		for _, field := range []string{"name", "mount_path", "content"} {
			if _, sent := input[field]; sent {
				fields = append(fields, field)
			}
		}
		if len(fields) > 0 {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"message":          "This storage is read-only (managed by docker-compose or service definition). Only is_preview_suffix_enabled can be updated.",
				"read_only_fields": fields})
			return
		}
	} else {
		invalid := []string{"name", "host_path"}
		if s.Persistent {
			invalid = []string{"content"}
		}
		if rejectTypeFields(w, input, stringOrEmpty(input["type"]), invalid...) {
			return
		}
	}
	if content, sent := input["content"]; sent && !s.Persistent && !s.IsDirectory && !s.IsHostFile && !f.deployAbility &&
		stringOrEmpty(content) != stringOrEmpty(contentOrNil(s.Content)) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"message": "Missing required permissions: deploy. Coolify writes the file content on the server immediately, so it needs a token with the deploy permission."})
		return
	}
	if v, sent := input["is_preview_suffix_enabled"].(bool); sent {
		s.IsPreviewSuffixEnabled = v
	}
	if !s.Persistent || kind != "services" {
		if v, sent := input["mount_path"]; sent {
			if s.Persistent {
				s.MountPath = "/" + strings.TrimPrefix(stringOrEmpty(v), "/")
			} else {
				s.MountPath = stringOrEmpty(v) // update stores the path as sent
			}
		}
		if v, sent := input["name"]; sent && s.Persistent {
			if name := stringOrEmpty(v); f.volumeNameTaken(list, name, s.UUID) {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"message": "Server Error"})
				return
			}
			s.Name = stringOrNil(v) // as sent: update does not add the uuid
		}
		if v, sent := input["content"]; sent && !s.Persistent {
			s.Content = stringOrNil(v)
		}
	}
	writeJSON(w, http.StatusOK, storageJSON(s, kind))
}

func contentOrNil(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

// checkStorageInput copies the validator rules that create and update share.
func checkStorageInput(errs validationErrors, input map[string]any) {
	switch t := input["type"].(type) {
	case nil:
		errs.add("type", "The type field is required.")
	case string:
		if t != "persistent" && t != "file" {
			errs.add("type", "The selected type is invalid.")
		}
	default:
		errs.add("type", "The type field must be a string.")
	}
	if name, sent := input["name"]; sent {
		if s, ok := name.(string); !ok || !emulatorVolumeNamePattern.MatchString(s) {
			errs.add("name", "The name field format is invalid.")
		}
	}
	for _, field := range []string{"is_directory", "is_host_file", "is_preview_suffix_enabled"} {
		if v, sent := input[field]; sent {
			if _, ok := v.(bool); !ok {
				errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field must be true or false.")
			}
		}
	}
}

func rejectField(w http.ResponseWriter, field, message string) {
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": map[string]any{field: message}})
}

// rejectTypeFields answers 422 when a field of the other type is sent.
func rejectTypeFields(w http.ResponseWriter, input map[string]any, storageType string, fields ...string) bool {
	errs := map[string]any{}
	for _, field := range fields {
		if _, sent := input[field]; sent {
			errs[field] = "Field '" + field + "' is not valid for type '" + storageType + "'."
		}
	}
	if len(errs) == 0 {
		return false
	}
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": errs})
	return true
}

// validateFileMountPath copies validateFileMountPath(): shell-safe, a leading "/", "//" collapsed,
// no "." or ".." segments.
func validateFileMountPath(input string) (string, string) {
	if problem := shellUnsafe(input, "file storage path"); problem != "" {
		return "", problem
	}
	if strings.Contains(input, "\\") {
		return "", "Invalid file storage path: backslash directory separators are not allowed."
	}
	p := "/" + strings.TrimPrefix(strings.TrimSpace(input), "/")
	p = regexp.MustCompile(`/+`).ReplaceAllString(p, "/")
	for _, segment := range strings.Split(strings.Trim(p, "/"), "/") {
		if segment == "." || segment == ".." {
			return "", "Invalid file storage path: relative path segments ('.' or '..') are not allowed."
		}
	}
	return p, ""
}

// resolveHostPath copies LocalFileVolume::resolveHostPath(): a relative path is inside the
// resource directory, an absolute path can be anywhere but "/".
func resolveHostPath(resourceDir, p string) (string, string) {
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, "~") {
		return "", "Invalid storage source path: use an absolute path instead of ~."
	}
	if problem := shellUnsafe(p, "storage source path"); problem != "" {
		return "", problem
	}
	absolute := strings.HasPrefix(p, "/")
	resolved := path.Clean(p)
	if !absolute {
		resolved = path.Clean(resourceDir + "/" + p)
	}
	if resolved == resourceDir || strings.HasPrefix(resolved, resourceDir+"/") {
		return resolved, ""
	}
	if !absolute {
		return "", "Invalid storage source path: a relative path must stay inside the resource directory."
	}
	for _, segment := range strings.Split(p, "/") {
		if segment == "." || segment == ".." {
			return "", "Invalid storage source path: '.' and '..' segments are not allowed."
		}
	}
	if resolved == "/" {
		return "", "Invalid storage source path: the root directory cannot be mounted."
	}
	return resolved, ""
}

func shellUnsafe(input, context string) string {
	for _, s := range emulatorShellUnsafeStrings {
		if strings.Contains(input, s) {
			return "Invalid " + context + ": contains forbidden character '" + s + "'. Shell metacharacters are not allowed for security reasons."
		}
	}
	return ""
}

// Storage backup schedules copy upsert and destroy of
// app/Http/Controllers/Api/VolumeBackupsController.php. The emulator has no S3 storages, so
// save_s3 always fails, like a team without a usable one. Backups never run.

var emulatorCronPattern = regexp.MustCompile(`^(\S+\s+){4}\S+$`)

func (f *Emulator) storageBackup(w http.ResponseWriter, r *http.Request, list, item string, body []byte) {
	var s *emulatedStorage
	for _, candidate := range f.storages[list] {
		if candidate.UUID == item {
			s = candidate
		}
	}
	switch r.Method {
	case http.MethodPut:
		input, ok := readInput(w, r, body)
		if !ok {
			return
		}
		if stop, _ := input["stop_during_backup"].(bool); stop && !f.deployAbility {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"message": "Missing required permissions: deploy. A backup that stops the containers needs a token with the deploy permission."})
			return
		}
		if s == nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Storage not found."})
			return
		}
		errs := validationErrors{}
		errs.checkAllowed(input, "frequency", "enabled", "save_s3", "disable_local_backup", "stop_during_backup", "s3_storage_uuid",
			"s3_storage_uuids", "retention_amount_locally", "retention_days_locally", "retention_max_storage_locally", "retention_amount_s3",
			"retention_days_s3", "retention_max_storage_s3", "timeout", "missing_backup_notification_days")
		frequency, _ := input["frequency"].(string)
		switch {
		case frequency == "":
			errs.add("frequency", "The frequency field is required.")
		case !emulatorCronPattern.MatchString(frequency) &&
			!slices.Contains([]string{"every_minute", "hourly", "daily", "weekly", "monthly", "yearly"}, frequency):
			errs.add("frequency", "The frequency must be a valid cron or human expression.")
		}
		for field, limits := range map[string][2]float64{"retention_amount_locally": {0, 10000}, "retention_days_locally": {0, 2147483647},
			"retention_max_storage_locally": {0, 9999999999}, "retention_amount_s3": {0, 10000}, "retention_days_s3": {0, 2147483647},
			"retention_max_storage_s3": {0, 9999999999}, "timeout": {60, 36000}, "missing_backup_notification_days": {0, 365}} {
			if v, sent := input[field].(float64); sent && (v < limits[0] || v > limits[1]) {
				errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field is out of range.")
			}
		}
		saveS3, _ := input["save_s3"].(bool)
		if disable, _ := input["disable_local_backup"].(bool); disable && !saveS3 {
			errs.add("disable_local_backup", "Local backups can only be disabled when S3 backups are enabled.")
		}
		if saveS3 {
			field := "s3_storage_uuid"
			if _, sent := input["s3_storage_uuids"]; sent {
				field = "s3_storage_uuids"
			}
			errs.add(field, "Select a usable S3 storage owned by your team.")
		}
		if !s.Persistent && (!s.IsDirectory || s.IsHostFile) {
			errs.add("storage_uuid", "Only directory file storages can be backed up.")
		}
		if errs.reject(w) {
			return
		}
		status, message, uuid := http.StatusOK, "Storage backup schedule updated.", ""
		if s.Backup == nil {
			status, message, uuid = http.StatusCreated, "Storage backup schedule created.", emulatorUUID()
		} else {
			uuid = stringOrEmpty(s.Backup["uuid"])
		}
		number := func(field string, def float64) float64 {
			if v, ok := input[field].(float64); ok {
				return v
			}
			return def
		}
		enabled, sent := input["enabled"].(bool)
		if !sent {
			enabled = true
		}
		stop, _ := input["stop_during_backup"].(bool)
		storageType := "directory"
		if s.Persistent {
			storageType = "persistent"
		}
		timeout := number("timeout", 36000)
		notify := number("missing_backup_notification_days", 0)
		if s.Backup != nil { // a missing timeout or notification setting keeps the old one
			oldTimeout, _ := s.Backup["timeout"].(float64)
			oldNotify, _ := s.Backup["missing_backup_notification_days"].(float64)
			timeout = number("timeout", oldTimeout)
			notify = number("missing_backup_notification_days", oldNotify)
		}
		s.Backup = map[string]any{"uuid": uuid, "message": message, "storage_uuid": s.UUID, "storage_type": storageType,
			"frequency": frequency, "enabled": enabled, "save_s3": false, "disable_local_backup": false, "stop_during_backup": stop,
			"s3_storage_uuid": nil, "s3_storage_uuids": []string{},
			"retention_amount_locally": number("retention_amount_locally", 7), "retention_days_locally": number("retention_days_locally", 0),
			"retention_max_storage_locally": number("retention_max_storage_locally", 0), "retention_amount_s3": number("retention_amount_s3", 7),
			"retention_days_s3": number("retention_days_s3", 0), "retention_max_storage_s3": number("retention_max_storage_s3", 0),
			"timeout": timeout, "missing_backup_notification_days": notify}
		writeJSON(w, status, s.Backup)
	case http.MethodDelete:
		switch {
		case s == nil:
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Storage not found."})
		case s.Backup == nil:
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Storage backup schedule not found."})
		default:
			s.Backup = nil
			writeJSON(w, http.StatusOK, map[string]any{"message": "Storage backup schedule and archives deleted."})
		}
	default:
		f.t.Errorf("Coolify emulator: unexpected request %s %s", r.Method, r.URL.Path)
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Not found."})
	}
}

// StorageBackup returns the backup schedule of the storage as the API answered it, or nil.
func (f *Emulator) StorageBackup(storageUUID string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, list := range f.storages {
		for _, s := range list {
			if s.UUID == storageUUID {
				return s.Backup
			}
		}
	}
	return nil
}
