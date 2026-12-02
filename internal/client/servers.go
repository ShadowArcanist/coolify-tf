package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// Server is the answer of GET /servers/{uuid}. Coolify also returns many more fields; only what
// the provider uses is decoded. The private key is in the answer only as a numeric id.
type Server struct {
	UUID        string         `json:"uuid"`
	Name        string         `json:"name"`
	Description *string        `json:"description"`
	IP          string         `json:"ip"`
	Port        int64          `json:"port"`
	User        string         `json:"user"`
	Proxy       ServerProxy    `json:"proxy"`
	Settings    ServerSettings `json:"settings"`
	// ValidationLogs is why the last validation failed (HTML), null when it worked or never ran.
	ValidationLogs *string `json:"validation_logs"`
	// ValidationLogsHidden: the answer has no validation_logs. Coolify leaves them out for a token
	// that cannot read the sensitive data of servers (read:sensitive), so a failure does not show.
	// https://github.com/coollabsio/coolify/blob/v4.7.10/bootstrap/helpers/api.php#L171-L181
	ValidationLogsHidden bool `json:"-"`
	// UpdatedAt changes with every save of the server (also of its validation logs).
	UpdatedAt string `json:"updated_at"`
}

// ServerProxy is the "proxy" object of a server.
type ServerProxy struct {
	// Type is TRAEFIK, CADDY, NGINX or NONE.
	Type string `json:"type"`
}

// ServerSettings is the "settings" object of a server.
type ServerSettings struct {
	// ServerRole is deployment, build or both.
	ServerRole  string `json:"server_role"`
	IsReachable bool   `json:"is_reachable"`
	IsUsable    bool   `json:"is_usable"`

	// The settings that only the update endpoint takes (UpdateServerRequest.Settings).
	ConcurrentBuilds                         int64   `json:"concurrent_builds"`
	DynamicTimeout                           int64   `json:"dynamic_timeout"`
	DeploymentQueueLimit                     int64   `json:"deployment_queue_limit"`
	ServerDiskUsageNotificationThreshold     int64   `json:"server_disk_usage_notification_threshold"`
	ServerDiskUsageCheckFrequency            string  `json:"server_disk_usage_check_frequency"`
	ServerDiskUsageNotificationIntervalHours int64   `json:"server_disk_usage_notification_interval_hours"`
	ConnectionTimeout                        int64   `json:"connection_timeout"`
	ServerTimezone                           string  `json:"server_timezone"`
	BackupCompressionCPUPercentage           int64   `json:"backup_compression_cpu_percentage"`
	WildcardDomain                           *string `json:"wildcard_domain"`
	IsTerminalEnabled                        bool    `json:"is_terminal_enabled"`
	// PublicIPv4 and PublicIPv6 exist since Coolify v4.7 (nil before).
	PublicIPv4 *string `json:"public_ipv4"`
	PublicIPv6 *string `json:"public_ipv6"`
	// SSHHostKey is the pinned host key (Coolify v4.7, nil before): "type base64" lines.
	// SSHHostKeySource tells where it came from: manual (the create or the host key reset), tofu
	// (the first connection), upgrade or transfer.
	SSHHostKey       *string `json:"ssh_host_key"`
	SSHHostKeySource *string `json:"ssh_host_key_source"`
}

// CreateServerRequest is the body of POST /servers (operationId create-server). Coolify names the
// server randomly, uses user root and port 22 when they are missing.
type CreateServerRequest struct {
	Name            string  `json:"name"`
	Description     *string `json:"description,omitempty"`
	IP              string  `json:"ip"`
	Port            int64   `json:"port"`
	User            string  `json:"user"`
	PrivateKeyUUID  string  `json:"private_key_uuid"`
	ServerRole      *string `json:"server_role,omitempty"`
	InstantValidate bool    `json:"instant_validate,omitempty"`
	ProxyType       *string `json:"proxy_type,omitempty"`
	// SSHHostKey is the host key that Coolify trusts (Coolify v4.7; older versions refuse it).
	SSHHostKey *string `json:"ssh_host_key,omitempty"`
}

// UpdateServerRequest is the body of PATCH /servers/{uuid} (operationId update-server-by-uuid).
// Description is always sent: null clears it.
type UpdateServerRequest struct {
	Name            string  `json:"name"`
	Description     *string `json:"description"`
	IP              string  `json:"ip"`
	Port            int64   `json:"port"`
	User            string  `json:"user"`
	PrivateKeyUUID  string  `json:"private_key_uuid"`
	ServerRole      *string `json:"server_role,omitempty"`
	InstantValidate bool    `json:"instant_validate,omitempty"`
	ProxyType       *string `json:"proxy_type,omitempty"`
	// Settings are the settings that only the update endpoint takes (concurrent_builds,
	// wildcard_domain, ...), sent next to the other fields: a nil value is sent as null.
	Settings map[string]any `json:"-"`
}

// MarshalJSON sends the settings next to the other fields.
func (r UpdateServerRequest) MarshalJSON() ([]byte, error) {
	type fields UpdateServerRequest
	return withFields(fields(r), r.Settings)
}

// CreateServer adds a server and returns its uuid. It does not wait for the validation that
// InstantValidate starts.
func (c *Client) CreateServer(ctx context.Context, req CreateServerRequest) (string, error) {
	var out struct {
		UUID string `json:"uuid"`
	}
	if err := c.do(ctx, http.MethodPost, "/servers", req, &out); err != nil {
		return "", err
	}
	return out.UUID, nil
}

// ListServers returns every server of the token's team (Coolify does not page the list). The
// list has no proxy, and only the settings of each server.
func (c *Client) ListServers(ctx context.Context) ([]Server, error) {
	var out []Server
	if err := c.do(ctx, http.MethodGet, "/servers", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetServer returns the server. A missing server is an *APIError with status 404.
func (c *Client) GetServer(ctx context.Context, uuid string) (*Server, error) {
	var raw json.RawMessage
	if err := c.do(ctx, http.MethodGet, "/servers/"+url.PathEscape(uuid), nil, &raw); err != nil {
		return nil, err
	}
	var out Server
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	_, ok := fields["validation_logs"]
	out.ValidationLogsHidden = !ok
	return &out, nil
}

// UpdateServer changes the server.
func (c *Client) UpdateServer(ctx context.Context, uuid string, req UpdateServerRequest) error {
	return c.do(ctx, http.MethodPatch, "/servers/"+url.PathEscape(uuid), req, nil)
}

// UpdateServerSettings sends only the settings that the create endpoint does not take (a PATCH
// right after the create).
func (c *Client) UpdateServerSettings(ctx context.Context, uuid string, settings map[string]any) error {
	return c.do(ctx, http.MethodPatch, "/servers/"+url.PathEscape(uuid), settings, nil)
}

// DeleteServer deletes the server. Coolify refuses (400) while the server has resources, and
// always for the server it runs on (localhost). removeSSHKey (Coolify v4.7; older versions ignore
// it) first removes the public key of the server's private key from ~/.ssh/authorized_keys on the
// server; when that fails, Coolify keeps the server (422).
func (c *Client) DeleteServer(ctx context.Context, uuid string, removeSSHKey bool) error {
	path := "/servers/" + url.PathEscape(uuid)
	if removeSSHKey {
		path += "?remove_ssh_key=true"
	}
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}

// ServerDomains are the domains of the applications and service containers on a server that
// point to one IP address, in the answer of GET /servers/{uuid}/domains. Coolify gives only the
// host of each URL (no scheme, port or path). For the server that Coolify runs on, the IP is the
// instance's public IPv4 and IPv6 address (one entry each), or host.docker.internal when neither
// is set.
type ServerDomains struct {
	IP      string   `json:"ip"`
	Domains []string `json:"domains"`
}

// ListServerDomains returns the domains on the server, by IP address. A missing server is an
// *APIError with status 404 ("Server not found.").
func (c *Client) ListServerDomains(ctx context.Context, uuid string) ([]ServerDomains, error) {
	var out []ServerDomains
	if err := c.do(ctx, http.MethodGet, "/servers/"+url.PathEscape(uuid)+"/domains", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListServerResources returns the applications, databases and services on the server. A missing
// server is an *APIError with status 404 ("Server not found.").
func (c *Client) ListServerResources(ctx context.Context, uuid string) ([]Resource, error) {
	var out []Resource
	if err := c.do(ctx, http.MethodGet, "/servers/"+url.PathEscape(uuid)+"/resources", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}
