package emulator

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/common"
)

// Database backups copy the backup methods of DatabasesController of Coolify v4.7.10
// (app/Http/Controllers/Api/DatabasesController.php): list (database_backup_details_uuid, #L453),
// create_backup (#L1105), update_backup (#L1365) and delete_backup_by_uuid (#L3069). No backup
// ever runs, so every backup has no executions, and delete_s3 deletes nothing: the emulator only
// keeps the value (DatabaseBackupDeleteS3). Deleting an S3 storage does not detach it from
// the backups here (S3Storage::detachFromBackups); the tests never do that.

type emulatedDatabaseBackup struct {
	UUID   string
	Fields map[string]any // the columns as the list returns them
	S3     []string       // uuids of the S3 destinations, primary first
}

// emulatorBackupFields is $backupConfigFields of create_backup and update_backup.
var emulatorBackupFields = []string{"save_s3", "enabled", "dump_all", "frequency", "databases_to_backup",
	"database_backup_retention_amount_locally", "database_backup_retention_days_locally", "database_backup_retention_max_storage_locally",
	"database_backup_retention_amount_s3", "database_backup_retention_days_s3", "database_backup_retention_max_storage_s3",
	"s3_storage_uuid", "s3_storage_uuids", "timeout", "missing_backup_notification_days", "disable_local_backup"}

// emulatorBackupTypes are the types whose isBackupSolutionAvailable() is true; Redis, KeyDB and
// Dragonfly answer false.
var emulatorBackupTypes = []string{"postgresql", "mysql", "mariadb", "mongodb", "clickhouse", "sqlite"}

// emulatorDefaultDatabaseToBackup is the column create_backup takes when databases_to_backup is empty.
var emulatorDefaultDatabaseToBackup = map[string]string{"postgresql": "postgres_db", "mysql": "mysql_database",
	"mariadb": "mariadb_database", "clickhouse": "clickhouse_db"}

var emulatorDatabaseBackupRoute = regexp.MustCompile(`^/databases/([^/]+)/backups(?:/([^/]+))?$`)

// routeDatabaseBackup handles the backup routes and reports false for other paths.
func (f *Emulator) routeDatabaseBackup(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	m := emulatorDatabaseBackupRoute.FindStringSubmatch(path)
	if m == nil {
		return false
	}
	if f.databaseBackups == nil {
		f.databaseBackups = map[string][]*emulatedDatabaseBackup{}
	}
	switch {
	case m[2] == "" && r.Method == http.MethodGet:
		f.listDatabaseBackups(w, m[1])
	case m[2] == "" && r.Method == http.MethodPost:
		f.createDatabaseBackup(w, r, m[1], body)
	case m[2] != "" && r.Method == http.MethodPatch:
		f.updateDatabaseBackup(w, r, m[1], m[2], body)
	case m[2] != "" && r.Method == http.MethodDelete:
		f.deleteDatabaseBackup(w, m[1], m[2], queryBoolean(r, "delete_s3", false))
	default:
		f.t.Errorf("Coolify emulator: unexpected request %s %s", r.Method, r.URL.Path)
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Not found."})
	}
	return true
}

func (f *Emulator) listDatabaseBackups(w http.ResponseWriter, databaseUUID string) {
	if _, ok := f.databases[databaseUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Database not found."})
		return
	}
	out := []map[string]any{}
	for _, b := range f.databaseBackups[databaseUUID] {
		if f.failingReadBack(w, b.UUID) {
			return
		}
		out = append(out, b.answer())
	}
	writeJSON(w, http.StatusOK, out)
}

// answer is the backup as the list returns it (withBackupS3StorageUuids, #L201-L213).
func (b *emulatedDatabaseBackup) answer() map[string]any {
	out := map[string]any{"uuid": b.UUID, "s3_storage_uuid": nil, "s3_storage_uuids": slices.Clone(b.S3), "executions": []any{}}
	if len(b.S3) > 0 {
		out["s3_storage_uuid"] = b.S3[0]
	}
	for k, v := range b.Fields {
		out[k] = v
	}
	return out
}

func (f *Emulator) createDatabaseBackup(w http.ResponseWriter, r *http.Request, databaseUUID string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok || !validateDatabaseBackupInput(w, input, true) {
		return
	}
	d, ok := f.databases[databaseUUID]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Database not found."})
		return
	}
	if !f.backupNowAllowed(w, input) {
		return
	}
	if !slices.Contains(emulatorBackupTypes, d.Type) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Scheduled backups are not supported for this database type."})
		return
	}
	if !validBackupFrequency(w, input) {
		return
	}
	storages, selected, ok := f.requestedBackupS3Storages(w, input)
	if !ok {
		return
	}
	saveS3 := input["save_s3"] == true
	if saveS3 && len(storages) == 0 {
		rejectS3StorageRequired(w)
		return
	}
	if input["disable_local_backup"] == true && !saveS3 {
		rejectDisableLocalBackup(w)
		return
	}
	if rejectExtraBackupFields(w, input) {
		return
	}
	// Defaults: the columns (migrations) and the values create_backup sets (#L1225-L1268).
	b := &emulatedDatabaseBackup{UUID: emulatorUUID(), Fields: map[string]any{
		"enabled": true, "save_s3": false, "disable_local_backup": false, "databases_to_backup": nil, "dump_all": false,
		"database_backup_retention_amount_locally": 0, "database_backup_retention_days_locally": 0, "database_backup_retention_max_storage_locally": 0.0,
		"database_backup_retention_amount_s3": 0, "database_backup_retention_days_s3": 0, "database_backup_retention_max_storage_s3": 0.0,
		"timeout": 3600, "missing_backup_notification_days": 0,
	}}
	if input["databases_to_backup"] == nil {
		if column, ok := emulatorDefaultDatabaseToBackup[d.Type]; ok {
			input["databases_to_backup"] = d.Fields[column]
		}
	}
	if !validDatabasesToBackup(w, input) {
		return
	}
	backupColumns(b, input)
	if selected {
		b.S3 = storages
	}
	f.databaseBackups[databaseUUID] = append(f.databaseBackups[databaseUUID], b)
	f.justCreated = b.UUID
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": b.UUID, "message": "Backup configuration created successfully."})
}

func (f *Emulator) updateDatabaseBackup(w http.ResponseWriter, r *http.Request, databaseUUID, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok || !validateDatabaseBackupInput(w, input, false) {
		return
	}
	if _, ok := f.databases[databaseUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Database not found."})
		return
	}
	if !f.backupNowAllowed(w, input) || (input["frequency"] != nil && !validBackupFrequency(w, input)) {
		return
	}
	storages, selected, ok := f.requestedBackupS3Storages(w, input)
	if !ok {
		return
	}
	i := slices.IndexFunc(f.databaseBackups[databaseUUID], func(b *emulatedDatabaseBackup) bool { return b.UUID == uuid })
	if i < 0 {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Backup config not found."})
		return
	}
	b := f.databaseBackups[databaseUUID][i]
	saveS3 := b.Fields["save_s3"] == true
	if v, sent := input["save_s3"]; sent {
		saveS3 = v == true
	}
	if (input["save_s3"] == true && !selected) || (saveS3 && selected && len(storages) == 0) {
		rejectS3StorageRequired(w)
		return
	}
	if rejectExtraBackupFields(w, input) {
		return
	}
	if input["disable_local_backup"] == true && !saveS3 {
		rejectDisableLocalBackup(w)
		return
	}
	if !saveS3 { // Without S3 the backup must stay on the server (#L1481-L1484).
		input["disable_local_backup"] = false
	}
	if input["databases_to_backup"] != nil && !validDatabasesToBackup(w, input) {
		return
	}
	// Only s3_storage_uuid of a storage that is already a destination keeps the others and makes
	// it the primary one (#L1498-L1504).
	if _, list := input["s3_storage_uuids"]; selected && !list && slices.Contains(b.S3, storages[0]) {
		storages = append([]string{storages[0]}, slices.DeleteFunc(slices.Clone(b.S3), func(s string) bool { return s == storages[0] })...)
	}
	backupColumns(b, input)
	if selected {
		b.S3 = storages
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "Database backup configuration updated"})
}

// DatabaseBackupDeleteS3 returns delete_s3 of the DELETE of the backup as Coolify reads it
// ($request->boolean('delete_s3', false), #L3097); deleted is false when it was not deleted.
func (f *Emulator) DatabaseBackupDeleteS3(uuid string) (deleteS3, deleted bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	deleteS3, deleted = f.backupDeletes[uuid]
	return deleteS3, deleted
}

func (f *Emulator) deleteDatabaseBackup(w http.ResponseWriter, databaseUUID, uuid string, deleteS3 bool) {
	if _, ok := f.databases[databaseUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Database not found."})
		return
	}
	backups := f.databaseBackups[databaseUUID]
	i := slices.IndexFunc(backups, func(b *emulatedDatabaseBackup) bool { return b.UUID == uuid })
	if i < 0 {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Backup configuration not found."})
		return
	}
	f.databaseBackups[databaseUUID] = slices.Delete(backups, i, i+1)
	if f.backupDeletes == nil {
		f.backupDeletes = map[string]bool{}
	}
	f.backupDeletes[uuid] = deleteS3
	writeJSON(w, http.StatusOK, map[string]any{"message": "Backup configuration and all executions deleted."})
}

// backupColumns stores the sent columns ($request->only($backupConfigFields) without the storages).
func backupColumns(b *emulatedDatabaseBackup, input map[string]any) {
	for field, v := range input {
		if field != "s3_storage_uuid" && field != "s3_storage_uuids" && slices.Contains(emulatorBackupFields, field) {
			if n, ok := v.(float64); ok && !strings.Contains(field, "max_storage") {
				v = int64(n)
			}
			b.Fields[field] = v
		}
	}
}

// backupNowAllowed copies the backup_now check: running a backup now needs the deploy ability.
func (f *Emulator) backupNowAllowed(w http.ResponseWriter, input map[string]any) bool {
	if input["backup_now"] != true || f.deployAbility {
		return true
	}
	writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy. " +
		"A backup that runs now copies the database on the server, so it needs a token with the deploy permission."})
	return false
}

// requestedBackupS3Storages copies the method of the same name (#L169-L199): the destinations,
// primary first, and whether the request selects destinations at all.
func (f *Emulator) requestedBackupS3Storages(w http.ResponseWriter, input map[string]any) ([]string, bool, bool) {
	list, hasList := input["s3_storage_uuids"].([]any)
	primary, _ := input["s3_storage_uuid"].(string)
	if !hasList && primary == "" {
		return nil, false, true
	}
	var uuids []string
	if hasList {
		for _, v := range list {
			if s, _ := v.(string); !slices.Contains(uuids, s) {
				uuids = append(uuids, s)
			}
		}
	} else {
		uuids = []string{primary}
	}
	if primary == "" && len(uuids) > 0 {
		primary = uuids[0]
	}
	if primary != "" && !slices.Contains(uuids, primary) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"s3_storage_uuid": {"The s3_storage_uuid must be one of the s3_storage_uuids."}}})
		return nil, false, false
	}
	errorField := "s3_storage_uuid"
	if hasList {
		errorField = "s3_storage_uuids"
	}
	for _, uuid := range uuids {
		if _, ok := f.s3Storages[uuid]; !ok {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string][]string{errorField: {"The selected S3 storage is invalid for this team."}}})
			return nil, false, false
		}
	}
	out := []string{}
	if primary != "" {
		out = append(out, primary)
	}
	for _, uuid := range uuids {
		if uuid != primary {
			out = append(out, uuid)
		}
	}
	return out, true, true
}

func rejectS3StorageRequired(w http.ResponseWriter) {
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
		"errors": map[string][]string{"s3_storage_uuid": {"The s3_storage_uuid or s3_storage_uuids field is required when save_s3 is true."}}})
}

// rejectDisableLocalBackup copies disableLocalBackupWithoutS3Response (#L1013-L1019).
func rejectDisableLocalBackup(w http.ResponseWriter) {
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
		"errors": map[string][]string{"disable_local_backup": {"Local backups can only be disabled when save_s3 is true."}}})
}

func rejectExtraBackupFields(w http.ResponseWriter, input map[string]any) bool {
	errs := validationErrors{}
	errs.checkAllowed(input, append(slices.Clone(emulatorBackupFields), "backup_now")...)
	return errs.reject(w)
}

func validBackupFrequency(w http.ResponseWriter, input map[string]any) bool {
	if frequency, _ := input["frequency"].(string); common.ValidFrequency(frequency) {
		return true
	}
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
		"errors": map[string][]string{"frequency": {"Invalid cron expression or frequency format."}}})
	return false
}

// validDatabasesToBackup copies validateDatabasesBackupInput (bootstrap/helpers/shared.php#L503)
// and validateShellSafePath (#L163).
func validDatabasesToBackup(w http.ResponseWriter, input map[string]any) bool {
	value, _ := input["databases_to_backup"].(string)
	if kind, forbidden := common.UnsafeDatabasesToBackup(value); forbidden != "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": map[string][]string{
			"databases_to_backup": {fmt.Sprintf("Invalid %s: contains forbidden character '%s'. "+
				"Shell metacharacters are not allowed for security reasons.", kind, forbidden)}}})
		return false
	}
	return true
}

// validateDatabaseBackupInput copies the validator of create_backup and update_backup
// (#L1146-L1165, #L1394-L1413).
func validateDatabaseBackupInput(w http.ResponseWriter, input map[string]any, creating bool) bool {
	errs := validationErrors{}
	switch v, sent := input["frequency"]; {
	case !sent || v == nil:
		if creating {
			errs.add("frequency", "The frequency field is required.")
		} else if sent {
			errs.add("frequency", "The frequency field must be a string.")
		}
	default:
		if _, ok := v.(string); !ok {
			errs.add("frequency", "The frequency field must be a string.")
		}
	}
	for _, field := range []string{"enabled", "save_s3", "disable_local_backup", "dump_all"} {
		checkBoolean(errs, input, field)
	}
	if input["backup_now"] != nil { // boolean|nullable
		checkBoolean(errs, input, "backup_now")
	}
	for _, field := range []string{"s3_storage_uuid", "databases_to_backup"} {
		if _, ok := input[field].(string); !ok && input[field] != nil {
			errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field must be a string.")
		}
	}
	if v, sent := input["s3_storage_uuids"]; sent {
		list, ok := v.([]any)
		if !ok {
			errs.add("s3_storage_uuids", "The s3 storage uuids field must be an array.")
		}
		for i, item := range list {
			if _, ok := item.(string); !ok {
				errs.add(fmt.Sprintf("s3_storage_uuids.%d", i), fmt.Sprintf("The s3_storage_uuids.%d field must be a string.", i))
			} else if slices.Index(list, item) != i {
				errs.add(fmt.Sprintf("s3_storage_uuids.%d", i), fmt.Sprintf("The s3_storage_uuids.%d field has a duplicate value.", i))
			}
		}
	}
	for _, field := range []string{"database_backup_retention_amount_locally", "database_backup_retention_days_locally",
		"database_backup_retention_amount_s3", "database_backup_retention_days_s3"} {
		checkBackupNumber(errs, input, field, true, 0, -1)
	}
	checkBackupNumber(errs, input, "database_backup_retention_max_storage_locally", false, 0, -1)
	checkBackupNumber(errs, input, "database_backup_retention_max_storage_s3", false, 0, -1)
	checkBackupNumber(errs, input, "timeout", true, 60, 36000)
	checkBackupNumber(errs, input, "missing_backup_notification_days", true, 0, 365)
	return !errs.reject(w)
}

// checkBackupNumber copies Laravel's integer or numeric rule with min and max (max < 0: none).
func checkBackupNumber(errs validationErrors, input map[string]any, field string, integer bool, minimum, maximum float64) {
	v, sent := input[field]
	if !sent {
		return
	}
	label := strings.ReplaceAll(field, "_", " ")
	n, ok := v.(float64)
	switch {
	case !ok && integer, ok && integer && n != float64(int64(n)):
		errs.add(field, "The "+label+" field must be an integer.")
	case !ok:
		errs.add(field, "The "+label+" field must be a number.")
	case n < minimum:
		errs.add(field, fmt.Sprintf("The %s field must be at least %g.", label, minimum))
	case maximum >= 0 && n > maximum:
		errs.add(field, fmt.Sprintf("The %s field must not be greater than %g.", label, maximum))
	}
}
