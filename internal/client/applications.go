package client

import (
	"context"
	"net/http"
	"net/url"
)

// Application is the answer of GET /applications/{uuid}. Coolify returns about 150 fields; only
// what the provider uses is decoded. The environment and the destination are in the answer only
// as numeric ids. Commands, the Dockerfile, the private key id and secrets are hidden from tokens
// without read:sensitive.
type Application struct {
	UUID                    string  `json:"uuid"`
	Name                    string  `json:"name"`
	Description             *string `json:"description"`
	FQDN                    *string `json:"fqdn"` // the domains, comma separated
	PortsExposes            string  `json:"ports_exposes"`
	BuildPack               string  `json:"build_pack"`
	GitRepository           string  `json:"git_repository"`
	GitBranch               string  `json:"git_branch"`
	DockerRegistryImageName *string `json:"docker_registry_image_name"`
	DockerRegistryImageTag  *string `json:"docker_registry_image_tag"`
	Status                  string  `json:"status"` // "<state>:<health>", e.g. "exited:unhealthy"

	HealthCheckEnabled     bool    `json:"health_check_enabled"`
	HealthCheckPath        string  `json:"health_check_path"`
	HealthCheckPort        *string `json:"health_check_port"`
	HealthCheckHost        *string `json:"health_check_host"`
	HealthCheckMethod      string  `json:"health_check_method"`
	HealthCheckReturnCode  int64   `json:"health_check_return_code"`
	HealthCheckScheme      string  `json:"health_check_scheme"`
	HealthCheckInterval    int64   `json:"health_check_interval"`
	HealthCheckTimeout     int64   `json:"health_check_timeout"`
	HealthCheckRetries     int64   `json:"health_check_retries"`
	HealthCheckStartPeriod int64   `json:"health_check_start_period"`

	Limits
}

// ApplicationFields are the fields that every create variant and the update accept. Nil
// pointers are not sent: Coolify keeps its value (on create, its default).
type ApplicationFields struct {
	Name         *string `json:"name,omitempty"`
	Description  *string `json:"description,omitempty"`
	Domains      *string `json:"domains,omitempty"` // comma separated
	PortsExposes *string `json:"ports_exposes,omitempty"`

	HealthCheckEnabled     *bool   `json:"health_check_enabled,omitempty"`
	HealthCheckPath        *string `json:"health_check_path,omitempty"`
	HealthCheckPort        *string `json:"health_check_port,omitempty"`
	HealthCheckHost        *string `json:"health_check_host,omitempty"`
	HealthCheckMethod      *string `json:"health_check_method,omitempty"`
	HealthCheckReturnCode  *int64  `json:"health_check_return_code,omitempty"`
	HealthCheckScheme      *string `json:"health_check_scheme,omitempty"`
	HealthCheckInterval    *int64  `json:"health_check_interval,omitempty"`
	HealthCheckTimeout     *int64  `json:"health_check_timeout,omitempty"`
	HealthCheckRetries     *int64  `json:"health_check_retries,omitempty"`
	HealthCheckStartPeriod *int64  `json:"health_check_start_period,omitempty"`

	LimitsFields
}

// LimitsFields are the container limits that applications and databases accept.
type LimitsFields struct {
	LimitsMemory            *string `json:"limits_memory,omitempty"`
	LimitsMemorySwap        *string `json:"limits_memory_swap,omitempty"`
	LimitsMemorySwappiness  *int64  `json:"limits_memory_swappiness,omitempty"`
	LimitsMemoryReservation *string `json:"limits_memory_reservation,omitempty"`
	LimitsCPUs              *string `json:"limits_cpus,omitempty"`
	LimitsCPUSet            *string `json:"limits_cpuset,omitempty"`
	LimitsCPUShares         *int64  `json:"limits_cpu_shares,omitempty"`
}

// Limits are the container limits in a GET answer of an application or a database.
type Limits struct {
	LimitsMemory            string  `json:"limits_memory"`
	LimitsMemorySwap        string  `json:"limits_memory_swap"`
	LimitsMemorySwappiness  int64   `json:"limits_memory_swappiness"`
	LimitsMemoryReservation string  `json:"limits_memory_reservation"`
	LimitsCPUs              string  `json:"limits_cpus"`
	LimitsCPUSet            *string `json:"limits_cpuset"`
	LimitsCPUShares         int64   `json:"limits_cpu_shares"`
}

// Placement says where a new application, database or service goes, and its first tags. The
// destination is needed only when the server has more than one (Coolify ignores it otherwise).
type Placement struct {
	ProjectUUID     string   `json:"project_uuid"`
	EnvironmentUUID string   `json:"environment_uuid"`
	ServerUUID      string   `json:"server_uuid"`
	DestinationUUID *string  `json:"destination_uuid,omitempty"`
	Tags            []string `json:"tags,omitempty"`
}

// CreateDockerImageApplicationRequest is the body of POST /applications/dockerimage (operationId
// create-dockerimage-application). A missing tag becomes "latest".
type CreateDockerImageApplicationRequest struct {
	Placement
	ApplicationFields
	DockerRegistryImageName string  `json:"docker_registry_image_name"`
	DockerRegistryImageTag  *string `json:"docker_registry_image_tag,omitempty"`
}

// CreatePublicApplicationRequest is the body of POST /applications/public (operationId
// create-public-application): a public git repository. Coolify stores a github.com URL as
// "owner/repo".
type CreatePublicApplicationRequest struct {
	Placement
	ApplicationFields
	GitRepository string `json:"git_repository"`
	GitBranch     string `json:"git_branch"`
	BuildPack     string `json:"build_pack"`
}

// CreateDockerfileApplicationRequest is the body of POST /applications/dockerfile (operationId
// create-dockerfile-application). Dockerfile is base64 encoded. Coolify takes ports_exposes from
// the Dockerfile's EXPOSE (80 without one), not from the request.
type CreateDockerfileApplicationRequest struct {
	Placement
	ApplicationFields
	Dockerfile string `json:"dockerfile"`
}

// CreateDeployKeyApplicationRequest is the body of POST /applications/private-deploy-key
// (operationId create-private-deploy-key-application): a private git repository that Coolify
// clones with a private key. The update cannot change the key.
type CreateDeployKeyApplicationRequest struct {
	Placement
	ApplicationFields
	GitRepository  string `json:"git_repository"`
	GitBranch      string `json:"git_branch"`
	BuildPack      string `json:"build_pack"`
	PrivateKeyUUID string `json:"private_key_uuid"`
}

// CreateGithubAppApplicationRequest is the body of POST /applications/private-github-app
// (operationId create-private-github-app-application): a repository that Coolify clones with a
// GitHub app. Coolify asks GitHub for an installation token and checks that the app can read the
// repository, and stores the repository as "owner/repo".
type CreateGithubAppApplicationRequest struct {
	Placement
	ApplicationFields
	GithubAppUUID string `json:"github_app_uuid"`
	GitRepository string `json:"git_repository"`
	GitBranch     string `json:"git_branch"`
	BuildPack     string `json:"build_pack"`
}

// CreateGiteaAppApplicationRequest is the body of POST /applications/private-gitea-app
// (operationId create-private-gitea-app-application): a repository that Coolify clones with a
// Gitea app. Coolify checks the repository with the Gitea API and stores it as "owner/name".
type CreateGiteaAppApplicationRequest struct {
	Placement
	ApplicationFields
	GiteaAppUUID  string `json:"gitea_app_uuid"`
	GitRepository string `json:"git_repository"`
	GitBranch     string `json:"git_branch"`
	BuildPack     string `json:"build_pack"`
}

// UpdateApplicationRequest is the body of PATCH /applications/{uuid} (operationId
// update-application-by-uuid). The source fields are set for the source of the application only.
type UpdateApplicationRequest struct {
	ApplicationFields
	GitRepository           *string `json:"git_repository,omitempty"`
	GitBranch               *string `json:"git_branch,omitempty"`
	BuildPack               *string `json:"build_pack,omitempty"`
	DockerRegistryImageName *string `json:"docker_registry_image_name,omitempty"`
	DockerRegistryImageTag  *string `json:"docker_registry_image_tag,omitempty"`
	// Dockerfile is base64 encoded; Coolify accepts it only for an application made from a Dockerfile.
	Dockerfile *string `json:"dockerfile,omitempty"`
	// GithubAppUUID and GiteaAppUUID move a git application to another app; a new Gitea app (or a
	// repository sent with it) is checked with the Gitea API.
	GithubAppUUID *string `json:"github_app_uuid,omitempty"`
	GiteaAppUUID  *string `json:"gitea_app_uuid,omitempty"`
}

// CreateDockerImageApplication creates an application that runs a Docker image, without a
// deployment, and returns its uuid.
func (c *Client) CreateDockerImageApplication(ctx context.Context, req CreateDockerImageApplicationRequest) (string, error) {
	return c.createApplication(ctx, "/applications/dockerimage", req)
}

// CreatePublicApplication creates an application from a public git repository, without a
// deployment, and returns its uuid.
func (c *Client) CreatePublicApplication(ctx context.Context, req CreatePublicApplicationRequest) (string, error) {
	return c.createApplication(ctx, "/applications/public", req)
}

// CreateDockerfileApplication creates an application from a Dockerfile, without a deployment,
// and returns its uuid.
func (c *Client) CreateDockerfileApplication(ctx context.Context, req CreateDockerfileApplicationRequest) (string, error) {
	return c.createApplication(ctx, "/applications/dockerfile", req)
}

// CreateDeployKeyApplication creates an application from a private git repository with a deploy
// key, without a deployment, and returns its uuid.
func (c *Client) CreateDeployKeyApplication(ctx context.Context, req CreateDeployKeyApplicationRequest) (string, error) {
	return c.createApplication(ctx, "/applications/private-deploy-key", req)
}

// CreateGithubAppApplication creates an application from a repository of a GitHub app, without a
// deployment, and returns its uuid.
func (c *Client) CreateGithubAppApplication(ctx context.Context, req CreateGithubAppApplicationRequest) (string, error) {
	return c.createApplication(ctx, "/applications/private-github-app", req)
}

// CreateGiteaAppApplication creates an application from a repository of a Gitea app, without a
// deployment, and returns its uuid.
func (c *Client) CreateGiteaAppApplication(ctx context.Context, req CreateGiteaAppApplicationRequest) (string, error) {
	return c.createApplication(ctx, "/applications/private-gitea-app", req)
}

func (c *Client) createApplication(ctx context.Context, path string, req any) (string, error) {
	var out struct {
		UUID string `json:"uuid"`
	}
	if err := c.do(ctx, http.MethodPost, path, req, &out); err != nil {
		return "", err
	}
	return out.UUID, nil
}

// ListApplications returns the applications of the team, with the same fields as GetApplication.
func (c *Client) ListApplications(ctx context.Context) ([]Application, error) {
	var out []Application
	if err := c.do(ctx, http.MethodGet, "/applications", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetApplication returns the application. A missing application is an *APIError with status 404.
func (c *Client) GetApplication(ctx context.Context, uuid string) (*Application, error) {
	var out Application
	if err := c.do(ctx, http.MethodGet, "/applications/"+url.PathEscape(uuid), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateApplication changes the application. It does not deploy the change.
func (c *Client) UpdateApplication(ctx context.Context, uuid string, req UpdateApplicationRequest) error {
	return c.do(ctx, http.MethodPatch, "/applications/"+url.PathEscape(uuid), req, nil)
}

// DeleteApplication deletes the application. Coolify answers at once and removes the containers,
// volumes and configuration in the background (its defaults for the delete options).
func (c *Client) DeleteApplication(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, "/applications/"+url.PathEscape(uuid), nil, nil)
}
