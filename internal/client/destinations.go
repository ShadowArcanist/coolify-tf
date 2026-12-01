package client

import (
	"context"
	"net/http"
	"net/url"
)

// Destination is the answer of the destination routes: a Docker network on a server that
// applications, databases and services are deployed to. Create and update answer with it too.
type Destination struct {
	UUID       string `json:"uuid"`
	Name       string `json:"name"`
	Network    string `json:"network"`
	Type       string `json:"type"` // standalone or swarm
	ServerUUID string `json:"server_uuid"`
}

// CreateDestinationRequest is the body of POST /servers/{server_uuid}/destinations (operationId
// create-server-destination). Coolify names the destination "<server name>-<network>" when the
// name is missing, and takes the type from the server.
type CreateDestinationRequest struct {
	Name    *string `json:"name,omitempty"`
	Network string  `json:"network"`
}

// UpdateDestinationRequest is the body of PATCH /destinations/{uuid} (operationId
// update-destination-by-uuid). Only the name can change.
type UpdateDestinationRequest struct {
	Name string `json:"name"`
}

// CreateDestination adds a destination to the server. Coolify checks over SSH that the network
// does not exist yet, so the server must be validated and reachable.
func (c *Client) CreateDestination(ctx context.Context, serverUUID string, req CreateDestinationRequest) (*Destination, error) {
	var out Destination
	if err := c.do(ctx, http.MethodPost, "/servers/"+url.PathEscape(serverUUID)+"/destinations", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListServerDestinations returns every destination of the server.
func (c *Client) ListServerDestinations(ctx context.Context, serverUUID string) ([]Destination, error) {
	var out []Destination
	if err := c.do(ctx, http.MethodGet, "/servers/"+url.PathEscape(serverUUID)+"/destinations", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetDestination returns the destination. A missing destination is an *APIError with status 404.
func (c *Client) GetDestination(ctx context.Context, uuid string) (*Destination, error) {
	var out Destination
	if err := c.do(ctx, http.MethodGet, "/destinations/"+url.PathEscape(uuid), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateDestination renames the destination.
func (c *Client) UpdateDestination(ctx context.Context, uuid string, req UpdateDestinationRequest) (*Destination, error) {
	var out Destination
	if err := c.do(ctx, http.MethodPatch, "/destinations/"+url.PathEscape(uuid), req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteDestination deletes the destination and removes its Docker network from the server.
// Coolify refuses (409) while resources use it.
func (c *Client) DeleteDestination(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, "/destinations/"+url.PathEscape(uuid), nil, nil)
}

// ListDestinations returns every destination of the token's team, on all servers (GET
// /destinations, Coolify does not page the list).
func (c *Client) ListDestinations(ctx context.Context) ([]Destination, error) {
	var out []Destination
	if err := c.do(ctx, http.MethodGet, "/destinations", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}
