package client

import (
	"context"
	"net/http"
	"net/url"
)

// ApplicationDestination is one item of GET /applications/{uuid}/destinations: the primary
// destination of the application or an additional one on another server.
type ApplicationDestination struct {
	UUID       string  `json:"uuid"`
	Name       string  `json:"name"`
	Network    *string `json:"network"`
	ServerUUID *string `json:"server_uuid"`
	IsPrimary  bool    `json:"is_primary"`
}

// AddApplicationDestinationRequest is the body of POST /applications/{uuid}/destinations
// (operationId add-application-destination).
type AddApplicationDestinationRequest struct {
	DestinationUUID string `json:"destination_uuid"`
}

func applicationDestinationsPath(applicationUUID string) string {
	return "/applications/" + url.PathEscape(applicationUUID) + "/destinations"
}

// ListApplicationDestinations returns the primary and the additional destinations of the application.
func (c *Client) ListApplicationDestinations(ctx context.Context, applicationUUID string) ([]ApplicationDestination, error) {
	var out []ApplicationDestination
	if err := c.do(ctx, http.MethodGet, applicationDestinationsPath(applicationUUID), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// AddApplicationDestination attaches a destination on another server to the application.
func (c *Client) AddApplicationDestination(ctx context.Context, applicationUUID string, req AddApplicationDestinationRequest) error {
	return c.do(ctx, http.MethodPost, applicationDestinationsPath(applicationUUID), req, nil)
}

// RemoveApplicationDestination detaches an additional destination from the application.
func (c *Client) RemoveApplicationDestination(ctx context.Context, applicationUUID, destinationUUID string) error {
	return c.do(ctx, http.MethodDelete, applicationDestinationsPath(applicationUUID)+"/"+url.PathEscape(destinationUUID), nil, nil)
}
