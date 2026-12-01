package emulator

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/coollabsio/coolify-terraform/internal/client"
)

// Databases copy create_database (PostgreSQL and Redis), database_by_uuid, update_by_uuid and
// delete_by_uuid of app/Http/Controllers/Api/DatabasesController.php and the create helpers of
// bootstrap/helpers/databases.php. Nothing is started.

var (
	emulatorDatabaseSharedFields = []string{"name", "description", "image", "public_port", "public_port_timeout", "is_public", "instant_deploy",
		"limits_memory", "limits_memory_swap", "limits_memory_swappiness", "limits_memory_reservation", "limits_cpus", "limits_cpuset", "limits_cpu_shares"}
	emulatorDatabaseTypeFields = client.DatabaseTypeFields
	// The defaults of the create helpers (bootstrap/helpers/databases.php) and the columns; every
	// type also gets a random password.
	emulatorDatabaseDefaults = map[string]map[string]any{
		"postgresql": {"image": "postgres:18-alpine", "postgres_user": "postgres", "postgres_db": "postgres", "postgres_initdb_args": nil, "postgres_host_auth_method": nil},
		"redis":      {"image": "redis:7.2"},
		"keydb":      {"image": "eqalpha/keydb:latest"},
		"dragonfly":  {"image": "docker.dragonflydb.io/dragonflydb/dragonfly"},
		"mysql":      {"image": "mysql:8", "mysql_user": "mysql", "mysql_database": "default"},
		"mariadb":    {"image": "mariadb:11", "mariadb_user": "mariadb", "mariadb_database": "default"},
		"mongodb":    {"image": "mongo:7", "mongo_initdb_root_username": "root", "mongo_initdb_database": "default"},
		"clickhouse": {"image": "clickhouse/clickhouse-server:25.11", "clickhouse_admin_user": "default"},
		"sqlite":     {"image": "peakimages/sqlite:3.54.1-v0.2.0", "sqlite_databases": nil},
	}
	// Hidden from tokens without read:sensitive; the conf files are base64 in requests.
	emulatorDatabaseHidden = []string{"postgres_password", "postgres_conf", "redis_password", "redis_conf", "keydb_password", "keydb_conf",
		"dragonfly_password", "mysql_root_password", "mysql_password", "mysql_conf", "mariadb_root_password", "mariadb_password", "mariadb_conf",
		"mongo_initdb_root_password", "mongo_conf", "clickhouse_admin_password"}
)

func (f *Emulator) publicPortUsed(serverUUID string, port any, exceptUUID string) bool {
	for _, d := range f.databases {
		if d.ServerUUID == serverUUID && d.UUID != exceptUUID && d.Fields["is_public"] == true && fmt.Sprint(d.Fields["public_port"]) == fmt.Sprint(port) {
			return true
		}
	}
	return false
}

// storeDatabaseInput copies the sent fields: hidden ones apart, conf files decoded. It writes a
// 422 and reports false for a conf file that is not base64.
func storeDatabaseInput(w http.ResponseWriter, d *emulatedDatabase, input map[string]any) bool {
	for k, v := range input {
		switch {
		case k == "instant_deploy" || k == "project_uuid" || k == "environment_uuid" || k == "environment_name" || k == "server_uuid" || k == "destination_uuid":
		case strings.HasSuffix(k, "_conf"):
			decoded, err := base64.StdEncoding.DecodeString(stringOrEmpty(v))
			if err != nil {
				writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
					"errors": map[string]any{k: "The " + k + " should be base64 encoded."}})
				return false
			}
			d.Hidden[k] = string(decoded)
		case slices.Contains(emulatorDatabaseHidden, k):
			d.Hidden[k] = v
		default:
			d.Fields[k] = v
		}
	}
	return true
}

func (f *Emulator) createDatabase(w http.ResponseWriter, r *http.Request, dbType string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	if deploy, _ := input["instant_deploy"].(bool); deploy && !f.deployAbility {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy"})
		return
	}
	if stringOrEmpty(input["environment_uuid"]) == "" && stringOrEmpty(input["environment_name"]) == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "You need to provide at least one of environment_name or environment_uuid."})
		return
	}
	if public, _ := input["is_public"].(bool); public && input["public_port"] == nil {
		input["is_public"] = false
	}
	projectUUID := stringOrEmpty(input["project_uuid"])
	if _, ok := f.projects[projectUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return
	}
	var env *emulatedEnvironment
	for _, e := range f.environments {
		if e.ProjectUUID == projectUUID && (e.Name == stringOrEmpty(input["environment_name"]) || e.UUID == stringOrEmpty(input["environment_uuid"])) {
			env = e
		}
	}
	if env == nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "You need to provide a valid environment_name or environment_uuid."})
		return
	}
	srv, ok := f.servers[stringOrEmpty(input["server_uuid"])]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return
	}
	var destinations int
	for _, d := range f.destinations {
		if d.ServerUUID == srv.UUID {
			destinations++
		}
	}
	if _, has := input["destination_uuid"]; destinations > 1 && !has {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Server has multiple destinations and you do not set destination_uuid."})
		return
	}
	if public, _ := input["is_public"].(bool); public && f.publicPortUsed(srv.UUID, input["public_port"], "") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Public port already used by another database."})
		return
	}
	if port, ok := input["public_port"].(float64); ok && (port < 1024 || port > 65535) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string]any{"public_port": "The public port should be between 1024 and 65535."}})
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, false)
	shared := emulatorDatabaseSharedFields
	if dbType == "sqlite" { // no public port
		shared = slices.DeleteFunc(slices.Clone(shared), func(f string) bool { return strings.HasPrefix(f, "public_port") || f == "is_public" })
	}
	errs.checkAllowed(input, append(append([]string{"project_uuid", "environment_name", "environment_uuid", "server_uuid", "destination_uuid", "tags"},
		shared...), emulatorDatabaseTypeFields[dbType]...)...)
	if errs.reject(w) {
		return
	}
	tags, ok := createTags(w, input)
	if !ok {
		return
	}

	uuid := emulatorUUID()
	d := &emulatedDatabase{UUID: uuid, Type: dbType, ServerUUID: srv.UUID, Hidden: map[string]any{}, Fields: map[string]any{
		"description": nil, "is_public": false, "public_port": nil, "status": "exited:unhealthy",
		"limits_memory": "0", "limits_memory_swap": "0", "limits_memory_swappiness": 60, "limits_memory_reservation": "0",
		"limits_cpus": "0", "limits_cpuset": nil, "limits_cpu_shares": 1024,
	}}
	d.Fields["name"] = dbType + "-database-" + uuid
	for k, v := range emulatorDatabaseDefaults[dbType] {
		d.Fields[k] = v
	}
	if dbType == "sqlite" {
		delete(d.Fields, "is_public")
		delete(d.Fields, "public_port")
	}
	for _, field := range emulatorDatabaseTypeFields[dbType] {
		if slices.Contains(emulatorDatabaseHidden, field) && !strings.HasSuffix(field, "_conf") {
			d.Hidden[field] = "random"
		}
	}
	if !storeDatabaseInput(w, d, input) {
		return
	}
	f.databases[uuid] = d
	f.attachTags(uuid, tags)
	f.justCreated = uuid
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": uuid})
}

func (f *Emulator) getDatabase(w http.ResponseWriter, uuid string) {
	if f.failingReadBack(w, uuid) {
		return
	}
	d, ok := f.databases[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Database not found."})
		return
	}
	writeJSON(w, http.StatusOK, d.answer())
}

// listDatabases copies databases(): the databases of every type in the team, each as GET answers
// it plus its backup configurations (the emulator has none).
func (f *Emulator) listDatabases(w http.ResponseWriter) {
	out := []map[string]any{}
	for _, uuid := range sortedKeys(f.databases) {
		d := f.databases[uuid].answer()
		d["backup_configs"] = []any{}
		out = append(out, d)
	}
	writeJSON(w, http.StatusOK, out)
}

// answer is the database as the API returns it to a token without read:sensitive.
func (d *emulatedDatabase) answer() map[string]any {
	out := map[string]any{"uuid": d.UUID, "database_type": "standalone-" + d.Type, "environment_id": 1, "destination_id": 1}
	for k, v := range d.Fields {
		out[k] = v
	}
	return out
}

func (f *Emulator) updateDatabase(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	d, ok := f.databases[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Database not found."})
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, true)
	errs.checkAllowed(input, append(append([]string{"health_check_enabled", "health_check_interval", "health_check_timeout",
		"health_check_retries", "health_check_start_period"}, emulatorDatabaseSharedFields...), emulatorDatabaseTypeFields[d.Type]...)...)
	if errs.reject(w) {
		return
	}
	if public, sent := input["is_public"].(bool); sent && public != d.Fields["is_public"] && !f.deployAbility {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy. Making a database public or private " +
			"starts or stops its proxy on the server, so it needs a token with the deploy permission."})
		return
	}
	if public, _ := input["is_public"].(bool); public && input["public_port"] != nil && f.publicPortUsed(d.ServerUUID, input["public_port"], d.UUID) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Public port already used by another database."})
		return
	}
	if storeDatabaseInput(w, d, input) {
		writeJSON(w, http.StatusOK, map[string]any{"message": "Database updated."})
	}
}

func (f *Emulator) deleteDatabase(w http.ResponseWriter, uuid string) {
	if _, ok := f.databases[uuid]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Database not found."})
		return
	}
	delete(f.databases, uuid)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Database deletion request queued."})
}
