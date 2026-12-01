package client

import (
	"context"
	"net/http"
	"net/url"
)

// ServerRegistry is one row of GET /servers/{uuid}/registries: a registry that the Docker config of
// the server has a login for, or that a resource of the server pulls from. Coolify never returns
// the password.
type ServerRegistry struct {
	Registry string  `json:"registry"`
	LoggedIn bool    `json:"logged_in"`
	Source   *string `json:"source"`   // auths or credHelpers; null without a login
	Username *string `json:"username"` // null for credential helpers
}

// ServerRegistries is the answer of GET /servers/{uuid}/registries. Error is set when Coolify
// could not read the Docker config of the server (not reachable): the list then has no logins.
type ServerRegistries struct {
	Registries []ServerRegistry `json:"registries"`
	Error      *string          `json:"error"`
}

// LoginServerRegistryRequest is the body of POST /servers/{uuid}/registries (operationId
// login-server-registry).
type LoginServerRegistryRequest struct {
	Registry string `json:"registry"`
	Username string `json:"username"`
	Password string `json:"password"`
}

func serverRegistriesPath(serverUUID string) string {
	return "/servers/" + url.PathEscape(serverUUID) + "/registries"
}

// ListServerRegistries reads the registry logins of the server over SSH. It needs a token with
// read:sensitive.
func (c *Client) ListServerRegistries(ctx context.Context, serverUUID string) (*ServerRegistries, error) {
	var out ServerRegistries
	if err := c.do(ctx, http.MethodGet, serverRegistriesPath(serverUUID), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// LoginServerRegistry runs docker login on the server; a login to the same registry replaces the
// saved one. It needs a token with write and deploy.
func (c *Client) LoginServerRegistry(ctx context.Context, serverUUID string, req LoginServerRegistryRequest) error {
	return c.do(ctx, http.MethodPost, serverRegistriesPath(serverUUID), req, nil)
}

// LogoutServerRegistry runs docker logout on the server for the registry.
func (c *Client) LogoutServerRegistry(ctx context.Context, serverUUID, registry string) error {
	return c.do(ctx, http.MethodDelete, serverRegistriesPath(serverUUID)+"/"+url.PathEscape(registry), nil, nil)
}
