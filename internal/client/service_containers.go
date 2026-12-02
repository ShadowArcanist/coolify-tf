package client

import (
	"context"
	"net/http"
	"net/url"
)

// ServiceApplicationSettings is the answer of GET and PATCH /services/{uuid}/applications/{app_uuid}:
// a container of a service that Coolify made from the Compose file, with its settings.
type ServiceApplicationSettings struct {
	UUID                       string  `json:"uuid"`
	Name                       string  `json:"name"`
	HumanName                  *string `json:"human_name"`
	Description                *string `json:"description"`
	Image                      *string `json:"image"`
	ExcludeFromStatus          *bool   `json:"exclude_from_status"`
	IsLogDrainEnabled          *bool   `json:"is_log_drain_enabled"`
	IsGzipEnabled              *bool   `json:"is_gzip_enabled"`
	IsStripprefixEnabled       *bool   `json:"is_stripprefix_enabled"`
	IsForceHTTPSEnabled        *bool   `json:"is_force_https_enabled"`
	IsPermanentRedirectEnabled *bool   `json:"is_permanent_redirect_enabled"`
	Redirect                   *string `json:"redirect"`
	TraefikCertificateResolver *string `json:"traefik_certificate_resolver"`
	MaxRestartCount            *int64  `json:"max_restart_count"`
	// NoindexDomains is null until it is set once, then a list (maybe empty).
	NoindexDomains []string `json:"noindex_domains"`
	Status         string   `json:"status"` // "<state>:<health>" or "exited"
}

// UpdateServiceApplicationRequest is the body of PATCH /services/{uuid}/applications/{app_uuid}
// (operationId patch-service-application-by-service-and-app-uuid). The provider leaves out url:
// coolify_service sets the URLs.
type UpdateServiceApplicationRequest struct {
	HumanName                  *string `json:"human_name,omitempty"`
	Description                *string `json:"description,omitempty"`
	Image                      *string `json:"image,omitempty"`
	ExcludeFromStatus          *bool   `json:"exclude_from_status,omitempty"`
	IsLogDrainEnabled          *bool   `json:"is_log_drain_enabled,omitempty"`
	IsGzipEnabled              *bool   `json:"is_gzip_enabled,omitempty"`
	IsStripprefixEnabled       *bool   `json:"is_stripprefix_enabled,omitempty"`
	IsForceHTTPSEnabled        *bool   `json:"is_force_https_enabled,omitempty"`
	IsPermanentRedirectEnabled *bool   `json:"is_permanent_redirect_enabled,omitempty"`
	Redirect                   *string `json:"redirect,omitempty"`
	TraefikCertificateResolver *string `json:"traefik_certificate_resolver,omitempty"`
	MaxRestartCount            *int64  `json:"max_restart_count,omitempty"`
	// NoindexDomains is a pointer, so that an empty list (no noindex domains) is sent.
	NoindexDomains *[]string `json:"noindex_domains,omitempty"`
}

// ServiceDatabaseSettings is the answer of GET and PATCH /services/{uuid}/databases/{database_uuid}:
// a database container of a service, with its settings.
type ServiceDatabaseSettings struct {
	UUID              string  `json:"uuid"`
	Name              string  `json:"name"`
	HumanName         *string `json:"human_name"`
	Description       *string `json:"description"`
	Image             *string `json:"image"`
	ExcludeFromStatus *bool   `json:"exclude_from_status"`
	IsLogDrainEnabled *bool   `json:"is_log_drain_enabled"`
	IsPublic          *bool   `json:"is_public"`
	PublicPort        *int64  `json:"public_port"`
	PublicPortTimeout *int64  `json:"public_port_timeout"`
	Status            string  `json:"status"` // "<state>:<health>" or "exited"
}

// UpdateServiceDatabaseRequest is the body of PATCH /services/{uuid}/databases/{database_uuid}
// (operationId patch-service-database-by-service-and-database-uuid).
type UpdateServiceDatabaseRequest struct {
	HumanName         *string `json:"human_name,omitempty"`
	Description       *string `json:"description,omitempty"`
	Image             *string `json:"image,omitempty"`
	ExcludeFromStatus *bool   `json:"exclude_from_status,omitempty"`
	IsLogDrainEnabled *bool   `json:"is_log_drain_enabled,omitempty"`
	IsPublic          *bool   `json:"is_public,omitempty"`
	PublicPort        *int64  `json:"public_port,omitempty"`
	PublicPortTimeout *int64  `json:"public_port_timeout,omitempty"`
}

func serviceContainerPath(serviceUUID, kind, uuid string) string {
	p := "/services/" + url.PathEscape(serviceUUID) + "/" + kind
	if uuid != "" {
		p += "/" + url.PathEscape(uuid)
	}
	return p
}

// ListServiceApplications returns the application containers of the service.
func (c *Client) ListServiceApplications(ctx context.Context, serviceUUID string) ([]ServiceApplicationSettings, error) {
	var out []ServiceApplicationSettings
	if err := c.do(ctx, http.MethodGet, serviceContainerPath(serviceUUID, "applications", ""), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetServiceApplication returns the application container. A missing service or container is an
// *APIError with status 404.
func (c *Client) GetServiceApplication(ctx context.Context, serviceUUID, uuid string) (*ServiceApplicationSettings, error) {
	var out ServiceApplicationSettings
	if err := c.do(ctx, http.MethodGet, serviceContainerPath(serviceUUID, "applications", uuid), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateServiceApplication changes the sent settings of the application container and returns it.
func (c *Client) UpdateServiceApplication(ctx context.Context, serviceUUID, uuid string, req UpdateServiceApplicationRequest) (*ServiceApplicationSettings, error) {
	var out ServiceApplicationSettings
	if err := c.do(ctx, http.MethodPatch, serviceContainerPath(serviceUUID, "applications", uuid), req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListServiceDatabases returns the database containers of the service.
func (c *Client) ListServiceDatabases(ctx context.Context, serviceUUID string) ([]ServiceDatabaseSettings, error) {
	var out []ServiceDatabaseSettings
	if err := c.do(ctx, http.MethodGet, serviceContainerPath(serviceUUID, "databases", ""), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetServiceDatabase returns the database container. A missing service or container is an
// *APIError with status 404.
func (c *Client) GetServiceDatabase(ctx context.Context, serviceUUID, uuid string) (*ServiceDatabaseSettings, error) {
	var out ServiceDatabaseSettings
	if err := c.do(ctx, http.MethodGet, serviceContainerPath(serviceUUID, "databases", uuid), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateServiceDatabase changes the sent settings of the database container and returns it.
func (c *Client) UpdateServiceDatabase(ctx context.Context, serviceUUID, uuid string, req UpdateServiceDatabaseRequest) (*ServiceDatabaseSettings, error) {
	var out ServiceDatabaseSettings
	if err := c.do(ctx, http.MethodPatch, serviceContainerPath(serviceUUID, "databases", uuid), req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
