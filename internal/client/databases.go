package client

import (
	"context"
	"net/http"
	"net/url"
)

// Database is the answer of GET /databases/{uuid} for the database types the provider supports.
// Coolify returns more fields; only what the provider uses is decoded. Passwords, the
// configuration files and the connection URLs are hidden from tokens without read:sensitive.
type Database struct {
	UUID        string  `json:"uuid"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Image       string  `json:"image"`
	IsPublic    bool    `json:"is_public"`
	PublicPort  *int64  `json:"public_port"`
	Limits

	// PostgreSQL
	PostgresUser           *string `json:"postgres_user"`
	PostgresDB             *string `json:"postgres_db"`
	PostgresInitdbArgs     *string `json:"postgres_initdb_args"`
	PostgresHostAuthMethod *string `json:"postgres_host_auth_method"`
}

// DatabaseFields are the fields that every database type accepts on create and update. Nil
// pointers are not sent: Coolify keeps its value (on create, its default).
type DatabaseFields struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Image       *string `json:"image,omitempty"`
	// IsPublic needs the deploy permission on update when it changes (Coolify starts or stops a proxy).
	IsPublic   *bool  `json:"is_public,omitempty"`
	PublicPort *int64 `json:"public_port,omitempty"`
	LimitsFields
}

// PostgresqlFields are the PostgreSQL fields of create and update. PostgresConf is base64 encoded.
type PostgresqlFields struct {
	PostgresUser           *string `json:"postgres_user,omitempty"`
	PostgresPassword       *string `json:"postgres_password,omitempty"`
	PostgresDB             *string `json:"postgres_db,omitempty"`
	PostgresInitdbArgs     *string `json:"postgres_initdb_args,omitempty"`
	PostgresHostAuthMethod *string `json:"postgres_host_auth_method,omitempty"`
	PostgresConf           *string `json:"postgres_conf,omitempty"`
}

// RedisFields are the Redis fields of create and update. RedisConf is base64 encoded. Coolify keeps
// the password in the env var REDIS_PASSWORD of the database.
type RedisFields struct {
	RedisPassword *string `json:"redis_password,omitempty"`
	RedisConf     *string `json:"redis_conf,omitempty"`
}

// CreatePostgresqlRequest is the body of POST /databases/postgresql (operationId
// create-database-postgresql). Without a password Coolify sets a random one.
type CreatePostgresqlRequest struct {
	Placement
	DatabaseFields
	PostgresqlFields
}

// CreateRedisRequest is the body of POST /databases/redis (operationId create-database-redis).
// Without a password Coolify sets a random one.
type CreateRedisRequest struct {
	Placement
	DatabaseFields
	RedisFields
}

// UpdatePostgresqlRequest is the body of PATCH /databases/{uuid} (operationId
// update-database-by-uuid) for a PostgreSQL database.
type UpdatePostgresqlRequest struct {
	DatabaseFields
	PostgresqlFields
}

// UpdateRedisRequest is the body of PATCH /databases/{uuid} for a Redis database.
type UpdateRedisRequest struct {
	DatabaseFields
	RedisFields
}

// CreatePostgresql creates a PostgreSQL database, without starting it, and returns its uuid.
func (c *Client) CreatePostgresql(ctx context.Context, req CreatePostgresqlRequest) (string, error) {
	return c.createDatabase(ctx, "/databases/postgresql", req)
}

// CreateRedis creates a Redis database, without starting it, and returns its uuid.
func (c *Client) CreateRedis(ctx context.Context, req CreateRedisRequest) (string, error) {
	return c.createDatabase(ctx, "/databases/redis", req)
}

func (c *Client) createDatabase(ctx context.Context, path string, req any) (string, error) {
	var out struct {
		UUID string `json:"uuid"`
	}
	if err := c.do(ctx, http.MethodPost, path, req, &out); err != nil {
		return "", err
	}
	return out.UUID, nil
}

// GetDatabase returns the database. A missing database is an *APIError with status 404.
func (c *Client) GetDatabase(ctx context.Context, uuid string) (*Database, error) {
	var out Database
	if err := c.do(ctx, http.MethodGet, "/databases/"+url.PathEscape(uuid), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateDatabase changes the database; req is an Update*Request of its type. It does not restart it.
func (c *Client) UpdateDatabase(ctx context.Context, uuid string, req any) error {
	return c.do(ctx, http.MethodPatch, "/databases/"+url.PathEscape(uuid), req, nil)
}

// DeleteDatabase deletes the database. Coolify answers at once and removes the container, volumes
// and configuration in the background (its defaults for the delete options).
func (c *Client) DeleteDatabase(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, "/databases/"+url.PathEscape(uuid), nil, nil)
}
