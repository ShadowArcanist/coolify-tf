package client

import (
	"context"
	"net/http"
)

// Team is the team of the API token in the answer of GET /team (operationId get-token-team).
// The settings resource coolify_team reads the same answer as Settings. ScanImagesOnNewServers is
// nil before Coolify v4.7 (no such column).
type Team struct {
	ID                           int64   `json:"id"`
	Name                         string  `json:"name"`
	Description                  *string `json:"description"`
	PersonalTeam                 bool    `json:"personal_team"`
	IsBuildServerFallbackEnabled bool    `json:"is_build_server_fallback_enabled"`
	ScanImagesOnNewServers       *bool   `json:"scan_images_on_new_servers"`
}

// TeamMember is a user of the team in the answer of GET /team/members. Coolify hides the role
// (the pivot), the password and the two-factor secrets; the provider reads only these fields.
type TeamMember struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// GetTokenTeam returns the team of the API token.
func (c *Client) GetTokenTeam(ctx context.Context) (*Team, error) {
	var out Team
	if err := c.do(ctx, http.MethodGet, "/team", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListTokenTeamMembers returns the users of the API token's team.
func (c *Client) ListTokenTeamMembers(ctx context.Context) ([]TeamMember, error) {
	var out []TeamMember
	if err := c.do(ctx, http.MethodGet, "/team/members", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}
