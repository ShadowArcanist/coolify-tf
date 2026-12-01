package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// GitHub, GitLab and Gitea apps (git sources). The routes use the numeric database id
// (/github-apps/{github_app_id}); there is no GET of one app, only the lists. A list holds the
// apps of the token's team and the system-wide apps of every team, also Coolify's public sources
// ("Public GitHub", "Public GitLab", id 0, is_public). Secrets are not decoded: Coolify sends
// them only to tokens with read:sensitive.

// GithubApp is a GitHub app in the answer of GET /github-apps. The private key is only its
// numeric private_key_id.
type GithubApp struct {
	ID             int64   `json:"id"`
	UUID           string  `json:"uuid"`
	Name           string  `json:"name"`
	Organization   *string `json:"organization"`
	APIURL         string  `json:"api_url"`
	HTMLURL        string  `json:"html_url"`
	CustomUser     string  `json:"custom_user"`
	CustomPort     int64   `json:"custom_port"`
	AppID          *int64  `json:"app_id"`
	InstallationID *int64  `json:"installation_id"`
	ClientID       *string `json:"client_id"`
	IsPublic       bool    `json:"is_public"`
	IsSystemWide   bool    `json:"is_system_wide"`
}

// CreateGithubAppRequest is the body of POST /github-apps (operationId create-github-app).
// Coolify requires the secrets and refuses other fields. A missing api_url comes from html_url,
// custom_user defaults to git, custom_port to 22.
type CreateGithubAppRequest struct {
	Name           string  `json:"name"`
	Organization   *string `json:"organization,omitempty"`
	APIURL         *string `json:"api_url,omitempty"`
	HTMLURL        string  `json:"html_url"`
	CustomUser     *string `json:"custom_user,omitempty"`
	CustomPort     *int64  `json:"custom_port,omitempty"`
	AppID          int64   `json:"app_id"`
	InstallationID int64   `json:"installation_id"`
	ClientID       string  `json:"client_id"`
	ClientSecret   *string `json:"client_secret,omitempty"`
	WebhookSecret  *string `json:"webhook_secret,omitempty"`
	PrivateKeyUUID string  `json:"private_key_uuid"`
	IsSystemWide   *bool   `json:"is_system_wide,omitempty"`
}

// UpdateGithubAppRequest is the body of PATCH /github-apps/{id} (operationId updateGithubApp).
// Coolify changes only the fields that are sent and ignores others; organization null clears it.
// With html_url and without api_url, Coolify sets api_url from html_url again.
type UpdateGithubAppRequest struct {
	Name           string  `json:"name"`
	Organization   *string `json:"organization"`
	APIURL         *string `json:"api_url,omitempty"`
	HTMLURL        string  `json:"html_url"`
	CustomUser     *string `json:"custom_user,omitempty"`
	CustomPort     *int64  `json:"custom_port,omitempty"`
	AppID          int64   `json:"app_id"`
	InstallationID int64   `json:"installation_id"`
	ClientID       string  `json:"client_id"`
	ClientSecret   *string `json:"client_secret,omitempty"`
	WebhookSecret  *string `json:"webhook_secret,omitempty"`
	PrivateKeyUUID string  `json:"private_key_uuid"`
	IsSystemWide   *bool   `json:"is_system_wide,omitempty"`
}

// GitlabApp is a GitLab app in the answer of GET /gitlab-apps.
type GitlabApp struct {
	ID           int64   `json:"id"`
	UUID         string  `json:"uuid"`
	Name         string  `json:"name"`
	APIURL       string  `json:"api_url"`
	HTMLURL      string  `json:"html_url"`
	CustomUser   string  `json:"custom_user"`
	CustomPort   int64   `json:"custom_port"`
	GroupName    *string `json:"group_name"`
	ClientID     *string `json:"client_id"`
	RedirectURI  *string `json:"redirect_uri"`
	IsPublic     bool    `json:"is_public"`
	IsSystemWide bool    `json:"is_system_wide"`
}

// CreateGitlabAppRequest is the body of POST /gitlab-apps (operationId create-gitlab-app). A
// missing api_url is html_url + /api/v4, a missing webhook_token a random one.
type CreateGitlabAppRequest struct {
	Name         string  `json:"name"`
	HTMLURL      string  `json:"html_url"`
	APIURL       *string `json:"api_url,omitempty"`
	CustomUser   *string `json:"custom_user,omitempty"`
	CustomPort   *int64  `json:"custom_port,omitempty"`
	GroupName    *string `json:"group_name,omitempty"`
	ClientID     *string `json:"client_id,omitempty"`
	ClientSecret *string `json:"client_secret,omitempty"`
	WebhookToken *string `json:"webhook_token,omitempty"`
	RedirectURI  *string `json:"redirect_uri,omitempty"`
	IsSystemWide *bool   `json:"is_system_wide,omitempty"`
}

// UpdateGitlabAppRequest is the body of PATCH /gitlab-apps/{id} (operationId updateGitlabApp).
// Coolify changes only the fields that are sent; null clears group_name, client_id and
// redirect_uri.
type UpdateGitlabAppRequest struct {
	Name         string  `json:"name"`
	HTMLURL      string  `json:"html_url"`
	APIURL       *string `json:"api_url,omitempty"`
	CustomUser   *string `json:"custom_user,omitempty"`
	CustomPort   *int64  `json:"custom_port,omitempty"`
	GroupName    *string `json:"group_name"`
	ClientID     *string `json:"client_id"`
	ClientSecret *string `json:"client_secret,omitempty"`
	WebhookToken *string `json:"webhook_token,omitempty"`
	RedirectURI  *string `json:"redirect_uri"`
	IsSystemWide *bool   `json:"is_system_wide,omitempty"`
}

// GiteaApp is a Gitea app in the answer of GET /gitea-apps. The API can only list them.
type GiteaApp struct {
	ID           int64   `json:"id"`
	UUID         string  `json:"uuid"`
	Name         string  `json:"name"`
	Organization *string `json:"organization"`
	APIURL       string  `json:"api_url"`
	HTMLURL      string  `json:"html_url"`
	CustomUser   string  `json:"custom_user"`
	CustomPort   int64   `json:"custom_port"`
	ClientID     *string `json:"client_id"`
	IsPublic     bool    `json:"is_public"`
	IsSystemWide bool    `json:"is_system_wide"`
	IsConnected  bool    `json:"is_connected"`
}

// createdGitApp is the part of a create answer the provider uses (both answer the whole app).
type createdGitApp struct {
	ID   int64  `json:"id"`
	UUID string `json:"uuid"`
}

// CreateGithubApp stores a GitHub app and returns its id and uuid. Coolify does not call GitHub.
// 404 when the private key is not in the team.
func (c *Client) CreateGithubApp(ctx context.Context, req CreateGithubAppRequest) (id int64, uuid string, err error) {
	var out createdGitApp
	err = c.do(ctx, http.MethodPost, "/github-apps", req, &out)
	return out.ID, out.UUID, err
}

// ListGithubApps returns the GitHub apps of the team and the system-wide ones.
func (c *Client) ListGithubApps(ctx context.Context) ([]GithubApp, error) {
	var out []GithubApp
	if err := c.do(ctx, http.MethodGet, "/github-apps", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateGithubApp changes the GitHub app with the id.
func (c *Client) UpdateGithubApp(ctx context.Context, id int64, req UpdateGithubAppRequest) error {
	return c.do(ctx, http.MethodPatch, "/github-apps/"+strconv.FormatInt(id, 10), req, nil)
}

// DeleteGithubApp deletes the GitHub app. Coolify refuses (409) while applications use it, and
// also deletes its private key when nothing else uses the key.
func (c *Client) DeleteGithubApp(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, "/github-apps/"+strconv.FormatInt(id, 10), nil, nil)
}

// CreateGitlabApp stores a GitLab app and returns its id and uuid. Coolify does not call GitLab.
func (c *Client) CreateGitlabApp(ctx context.Context, req CreateGitlabAppRequest) (id int64, uuid string, err error) {
	var out createdGitApp
	err = c.do(ctx, http.MethodPost, "/gitlab-apps", req, &out)
	return out.ID, out.UUID, err
}

// ListGitlabApps returns the GitLab apps of the team and the system-wide ones.
func (c *Client) ListGitlabApps(ctx context.Context) ([]GitlabApp, error) {
	var out []GitlabApp
	if err := c.do(ctx, http.MethodGet, "/gitlab-apps", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateGitlabApp changes the GitLab app with the id.
func (c *Client) UpdateGitlabApp(ctx context.Context, id int64, req UpdateGitlabAppRequest) error {
	return c.do(ctx, http.MethodPatch, "/gitlab-apps/"+strconv.FormatInt(id, 10), req, nil)
}

// DeleteGitlabApp deletes the GitLab app. Coolify refuses (409) while applications use it.
func (c *Client) DeleteGitlabApp(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, "/gitlab-apps/"+strconv.FormatInt(id, 10), nil, nil)
}

// ListGiteaApps returns the Gitea apps of the team and the system-wide ones.
func (c *Client) ListGiteaApps(ctx context.Context) ([]GiteaApp, error) {
	var out []GiteaApp
	if err := c.do(ctx, http.MethodGet, "/gitea-apps", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GithubRepository is a repository that the installation of a GitHub app can access, in the
// answer of GET /github-apps/{id}/repositories. Coolify passes GitHub's repository objects on;
// the provider reads only these fields.
type GithubRepository struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	FullName string `json:"full_name"`
	Owner    struct {
		Login string `json:"login"`
	} `json:"owner"`
	Private       bool   `json:"private"`
	Archived      bool   `json:"archived"`
	DefaultBranch string `json:"default_branch"`
	HTMLURL       string `json:"html_url"`
}

// GithubBranch is a branch in the answer of GET /github-apps/{id}/repositories/{owner}/{repo}/branches
// (GitHub's branch objects).
type GithubBranch struct {
	Name   string `json:"name"`
	Commit struct {
		SHA string `json:"sha"`
	} `json:"commit"`
	Protected bool `json:"protected"`
}

// ListGithubAppRepositories asks GitHub, with the installation of the team's GitHub app, for every
// repository the installation can access (Coolify reads all pages and sorts them by name). An app
// that is not in the token's team is an *APIError with status 404 ("GitHub app not found").
func (c *Client) ListGithubAppRepositories(ctx context.Context, id int64) ([]GithubRepository, error) {
	var out struct {
		Repositories []GithubRepository `json:"repositories"`
	}
	if err := c.do(ctx, http.MethodGet, "/github-apps/"+strconv.FormatInt(id, 10)+"/repositories", nil, &out); err != nil {
		return nil, err
	}
	return out.Repositories, nil
}

// ListGithubAppBranches asks GitHub, with the installation of the team's GitHub app, for the
// branches of the repository owner/repo. Coolify reads only GitHub's first page (30 branches).
func (c *Client) ListGithubAppBranches(ctx context.Context, id int64, owner, repo string) ([]GithubBranch, error) {
	var out struct {
		Branches []GithubBranch `json:"branches"`
	}
	path := "/github-apps/" + strconv.FormatInt(id, 10) + "/repositories/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/branches"
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.Branches, nil
}
