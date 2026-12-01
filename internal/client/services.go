package client

import (
	"context"
	"net/http"
	"net/url"
)

// Service is the answer of GET /services/{uuid}. The Docker Compose file is hidden from tokens
// without read:sensitive; the placement is in the answer only as numeric ids.
type Service struct {
	UUID                   string               `json:"uuid"`
	Name                   string               `json:"name"`
	Description            *string              `json:"description"`
	ServiceType            *string              `json:"service_type"`
	ConnectToDockerNetwork bool                 `json:"connect_to_docker_network"`
	Status                 string               `json:"status"` // of all containers, e.g. "exited" or "running:healthy"
	Applications           []ServiceApplication `json:"applications"`
	Databases              []ServiceDatabase    `json:"databases"`
	ServiceSettings
}

// ServiceSettings are flags of a service that GET returns. Nil pointers are not sent.
// RedactAllEnvValuesInLogs and IncludeCoolifyDefaultVariables need a team admin; create does not
// accept IncludeCoolifyDefaultVariables.
type ServiceSettings struct {
	IsContainerLabelEscapeEnabled  *bool `json:"is_container_label_escape_enabled,omitempty"`
	RedactAllEnvValuesInLogs       *bool `json:"redact_all_env_values_in_logs,omitempty"`
	IncludeCoolifyDefaultVariables *bool `json:"include_coolify_default_variables,omitempty"`
}

// ServiceApplication is a container of a service that the proxy can route to.
type ServiceApplication struct {
	UUID string  `json:"uuid"`
	Name string  `json:"name"`
	FQDN *string `json:"fqdn"` // its URLs, comma separated
}

// ServiceDatabase is a database container of a service.
type ServiceDatabase struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// ServiceURL sets the URLs of the container Name (comma separated in URL).
type ServiceURL struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// CreateServiceRequest is the body of POST /services (operationId create-service): a one-click
// template (Type) or a Docker Compose file (DockerComposeRaw, base64), not both.
type CreateServiceRequest struct {
	Placement
	Type                   *string      `json:"type,omitempty"`
	DockerComposeRaw       *string      `json:"docker_compose_raw,omitempty"`
	Name                   *string      `json:"name,omitempty"`
	Description            *string      `json:"description,omitempty"`
	ConnectToDockerNetwork *bool        `json:"connect_to_docker_network,omitempty"`
	URLs                   []ServiceURL `json:"urls,omitempty"`
	// ForceDomainOverride sets the URLs also when another resource uses them (409 otherwise).
	ForceDomainOverride           *bool `json:"force_domain_override,omitempty"`
	IsContainerLabelEscapeEnabled *bool `json:"is_container_label_escape_enabled,omitempty"`
	RedactAllEnvValuesInLogs      *bool `json:"redact_all_env_values_in_logs,omitempty"`
}

// UpdateServiceRequest is the body of PATCH /services/{uuid} (operationId update-service-by-uuid).
// The template cannot change.
type UpdateServiceRequest struct {
	DockerComposeRaw       *string      `json:"docker_compose_raw,omitempty"`
	Name                   *string      `json:"name,omitempty"`
	Description            *string      `json:"description,omitempty"`
	ConnectToDockerNetwork *bool        `json:"connect_to_docker_network,omitempty"`
	URLs                   []ServiceURL `json:"urls,omitempty"`
	ForceDomainOverride    *bool        `json:"force_domain_override,omitempty"`
	ServiceSettings
}

// CreateService creates a service, without starting it, and returns its uuid.
func (c *Client) CreateService(ctx context.Context, req CreateServiceRequest) (string, error) {
	var out struct {
		UUID string `json:"uuid"`
	}
	if err := c.do(ctx, http.MethodPost, "/services", req, &out); err != nil {
		return "", err
	}
	return out.UUID, nil
}

// ListServices returns the services of the team. Use GetService for the containers of one.
func (c *Client) ListServices(ctx context.Context) ([]Service, error) {
	var out []Service
	if err := c.do(ctx, http.MethodGet, "/services", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetService returns the service. A missing service is an *APIError with status 404.
func (c *Client) GetService(ctx context.Context, uuid string) (*Service, error) {
	var out Service
	if err := c.do(ctx, http.MethodGet, "/services/"+url.PathEscape(uuid), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateService changes the service. It does not restart it.
func (c *Client) UpdateService(ctx context.Context, uuid string, req UpdateServiceRequest) error {
	return c.do(ctx, http.MethodPatch, "/services/"+url.PathEscape(uuid), req, nil)
}

// DeleteService deletes the service. Coolify answers at once and removes the containers and, as
// the options say, the volumes, configuration, networks and backups in the background.
func (c *Client) DeleteService(ctx context.Context, uuid string, options DeleteOptions) error {
	return c.do(ctx, http.MethodDelete, "/services/"+url.PathEscape(uuid)+"?"+options.query(), nil, nil)
}

// MoveService moves the service to another environment (also of another project); the uuid stays.
func (c *Client) MoveService(ctx context.Context, uuid, environmentUUID string) (*Moved, error) {
	return c.move(ctx, "/services/"+url.PathEscape(uuid), environmentUUID)
}
