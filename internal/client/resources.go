package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// Shared by the resources that live in an environment (databases, services): moving to another
// environment and the options of a delete.

// MoveRequest is the body of POST /databases/{uuid}/move and /services/{uuid}/move (operationIds
// move-database-by-uuid, move-service-by-uuid): the target environment, also of another project.
type MoveRequest struct {
	EnvironmentUUID string `json:"environment_uuid"`
}

// Moved is the answer of a move: the uuid stays, the project is the one of the new environment.
type Moved struct {
	UUID            string `json:"uuid"`
	ProjectUUID     string `json:"project_uuid"`
	EnvironmentUUID string `json:"environment_uuid"`
}

// move moves the resource at path (e.g. /databases/{uuid}) to the environment. Coolify answers 400
// when it is in that environment already and 404 for an environment of another team.
func (c *Client) move(ctx context.Context, path, environmentUUID string) (*Moved, error) {
	var out Moved
	if err := c.do(ctx, http.MethodPost, path+"/move", MoveRequest{EnvironmentUUID: environmentUUID}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteOptions are the query options of DELETE /databases/{uuid} and /services/{uuid}. All are
// always sent, so Coolify's defaults (all true except DeleteBackups) do not apply.
type DeleteOptions struct {
	DeleteConfigurations bool // the configuration files of the resource on the server
	DeleteVolumes        bool // the Docker volumes, with the data in them
	DockerCleanup        bool // a docker cleanup on the server when its disk is full enough
	// DeleteConnectedNetworks removes the Docker networks of the resource; Coolify uses it only for
	// applications and services.
	DeleteConnectedNetworks bool
	DeleteBackups           bool // the backup files of the resource, on the server and on S3
}

func (o DeleteOptions) query() string {
	return url.Values{
		"delete_configurations":     {strconv.FormatBool(o.DeleteConfigurations)},
		"delete_volumes":            {strconv.FormatBool(o.DeleteVolumes)},
		"docker_cleanup":            {strconv.FormatBool(o.DockerCleanup)},
		"delete_connected_networks": {strconv.FormatBool(o.DeleteConnectedNetworks)},
		"delete_backups":            {strconv.FormatBool(o.DeleteBackups)},
	}.Encode()
}
