package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Database is the answer of GET /databases/{uuid}. The shared fields are decoded; the fields of
// the type (e.g. postgres_user) are in Extra. Passwords, the configuration files and the connection
// URLs are hidden from tokens without read:sensitive.
type Database struct {
	UUID         string  `json:"uuid"`
	Name         string  `json:"name"`
	Description  *string `json:"description"`
	DatabaseType string  `json:"database_type"` // e.g. "standalone-postgresql"
	Image        string  `json:"image"`
	IsPublic     bool    `json:"is_public"`
	PublicPort   *int64  `json:"public_port"`
	Status       string  `json:"status"` // "<state>:<health>", e.g. "exited:unhealthy"
	Limits
	PublicPortTimeout *int64 `json:"public_port_timeout"` // not for SQLite
	DatabaseSettings
	// The connection URLs contain the password: only tokens with read:sensitive get them. SQLite
	// has none; ExternalDBURL is null while the database is not public.
	InternalDBURL *string `json:"internal_db_url"`
	ExternalDBURL *string `json:"external_db_url"`

	Extra map[string]any `json:"-"`
}

// DatabaseTypeFields are the fields of each database type that create and update accept, besides
// the shared ones (DatabaseTypeFields["postgresql"] for POST /databases/postgresql). The
// configuration files (*_conf) are base64 encoded.
var DatabaseTypeFields = map[string][]string{
	"postgresql": {"postgres_user", "postgres_password", "postgres_db", "postgres_initdb_args", "postgres_host_auth_method", "postgres_conf"},
	"redis":      {"redis_password", "redis_conf"},
	"mysql":      {"mysql_root_password", "mysql_password", "mysql_user", "mysql_database", "mysql_conf"},
	"mariadb":    {"mariadb_root_password", "mariadb_password", "mariadb_user", "mariadb_database", "mariadb_conf"},
	"mongodb":    {"mongo_initdb_root_username", "mongo_initdb_root_password", "mongo_initdb_database", "mongo_conf"},
	"keydb":      {"keydb_password", "keydb_conf"},
	"dragonfly":  {"dragonfly_password"},
	"clickhouse": {"clickhouse_admin_user", "clickhouse_admin_password"},
	"sqlite":     {"sqlite_databases"},
}

// DatabaseFields are the fields that every database type accepts on create and update (SQLite
// has no public port). Nil pointers are not sent: Coolify keeps its value (on create, its default).
type DatabaseFields struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Image       *string `json:"image,omitempty"`
	// IsPublic needs the deploy permission on update when it changes (Coolify starts or stops a proxy).
	IsPublic   *bool  `json:"is_public,omitempty"`
	PublicPort *int64 `json:"public_port,omitempty"`
	// PublicPortTimeout is the proxy timeout of the public port in seconds (not for SQLite).
	PublicPortTimeout *int64 `json:"public_port_timeout,omitempty"`
	LimitsFields
}

// DatabaseSettings are fields that only the update accepts (every type), and GET returns. Nil
// pointers are not sent. RedactAllEnvValuesInLogs and IncludeCoolifyDefaultVariables need a team
// admin; IsLogDrainEnabled = true answers 422 while the server has no log drain.
type DatabaseSettings struct {
	HealthCheckEnabled             *bool  `json:"health_check_enabled,omitempty"`
	HealthCheckInterval            *int64 `json:"health_check_interval,omitempty"`
	HealthCheckTimeout             *int64 `json:"health_check_timeout,omitempty"`
	HealthCheckRetries             *int64 `json:"health_check_retries,omitempty"`
	HealthCheckStartPeriod         *int64 `json:"health_check_start_period,omitempty"`
	RedactAllEnvValuesInLogs       *bool  `json:"redact_all_env_values_in_logs,omitempty"`
	IncludeCoolifyDefaultVariables *bool  `json:"include_coolify_default_variables,omitempty"`
	IsLogDrainEnabled              *bool  `json:"is_log_drain_enabled,omitempty"`
}

// CreateDatabaseRequest is the body of POST /databases/{type} (operationId create-database-{type}).
// TypeFields are fields of DatabaseTypeFields[type].
type CreateDatabaseRequest struct {
	Placement
	DatabaseFields
	TypeFields map[string]any `json:"-"`
}

// UpdateDatabaseRequest is the body of PATCH /databases/{uuid} (operationId update-database-by-uuid).
type UpdateDatabaseRequest struct {
	DatabaseFields
	DatabaseSettings
	TypeFields map[string]any `json:"-"`
}

// MarshalJSON sends the type fields next to the shared ones.
func (r CreateDatabaseRequest) MarshalJSON() ([]byte, error) {
	type shared CreateDatabaseRequest
	return withFields(shared(r), r.TypeFields)
}

// MarshalJSON sends the type fields next to the shared ones.
func (r UpdateDatabaseRequest) MarshalJSON() ([]byte, error) {
	type shared UpdateDatabaseRequest
	return withFields(shared(r), r.TypeFields)
}

func withFields(v any, extra map[string]any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil || len(extra) == 0 {
		return b, err
	}
	var all map[string]any
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, err
	}
	for k, value := range extra {
		all[k] = value
	}
	return json.Marshal(all)
}

// CreateDatabase creates a database of the type (e.g. "postgresql"), without starting it, and
// returns its uuid.
func (c *Client) CreateDatabase(ctx context.Context, dbType string, req CreateDatabaseRequest) (string, error) {
	var out struct {
		UUID string `json:"uuid"`
	}
	if err := c.do(ctx, http.MethodPost, "/databases/"+url.PathEscape(dbType), req, &out); err != nil {
		return "", err
	}
	return out.UUID, nil
}

// ListDatabases returns the databases of every type in the team, with the shared fields of
// GetDatabase (Extra is empty).
func (c *Client) ListDatabases(ctx context.Context) ([]Database, error) {
	var out []Database
	if err := c.do(ctx, http.MethodGet, "/databases", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetDatabase returns the database. A missing database is an *APIError with status 404.
func (c *Client) GetDatabase(ctx context.Context, uuid string) (*Database, error) {
	var raw json.RawMessage
	if err := c.do(ctx, http.MethodGet, "/databases/"+url.PathEscape(uuid), nil, &raw); err != nil {
		return nil, err
	}
	var out Database
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("GET /databases/%s: decoding response: %w", uuid, err)
	}
	if err := json.Unmarshal(raw, &out.Extra); err != nil {
		return nil, fmt.Errorf("GET /databases/%s: decoding response: %w", uuid, err)
	}
	return &out, nil
}

// UpdateDatabase changes the database. It does not restart it.
func (c *Client) UpdateDatabase(ctx context.Context, uuid string, req UpdateDatabaseRequest) error {
	return c.do(ctx, http.MethodPatch, "/databases/"+url.PathEscape(uuid), req, nil)
}

// DeleteDatabase deletes the database. Coolify answers at once and removes the container and,
// as the options say, the volumes, configuration and backups in the background.
func (c *Client) DeleteDatabase(ctx context.Context, uuid string, options DeleteOptions) error {
	return c.do(ctx, http.MethodDelete, "/databases/"+url.PathEscape(uuid)+"?"+options.query(), nil, nil)
}

// MoveDatabase moves the database to another environment (also of another project); the uuid stays.
func (c *Client) MoveDatabase(ctx context.Context, uuid, environmentUUID string) (*Moved, error) {
	return c.move(ctx, "/databases/"+url.PathEscape(uuid), environmentUUID)
}
