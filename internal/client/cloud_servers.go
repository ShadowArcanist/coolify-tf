package client

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// Cloud servers: Coolify buys a machine at a cloud (POST /servers/{hetzner,digitalocean,vultr,hostinger})
// and adds it as a normal server. After that it is read, changed and deleted with the /servers/{uuid}
// routes. The catalogs (locations, sizes, images, ...) come from the cloud's API through Coolify.

// CloudServer is the answer of GET /servers/{uuid} with the ids of the machine at the cloud. A
// server that no cloud made has none of them.
type CloudServer struct {
	Server
	HetznerServerID           *int64  `json:"hetzner_server_id"`
	DigitalOceanDropletID     *int64  `json:"digitalocean_droplet_id"`
	VultrInstanceID           *string `json:"vultr_instance_id"`
	HostingerVirtualMachineID *int64  `json:"hostinger_virtual_machine_id"`
}

// CloudServerBase are the fields that every cloud server create takes.
type CloudServerBase struct {
	CloudProviderTokenUUID string  `json:"cloud_provider_token_uuid"`
	Name                   *string `json:"name,omitempty"`
	PrivateKeyUUID         string  `json:"private_key_uuid"`
	// InstantValidate: Coolify's default is true for tokens with the deploy permission, and true
	// needs that permission.
	InstantValidate *bool `json:"instant_validate,omitempty"`
}

// CreateHetznerServerRequest is the body of POST /servers/hetzner (operationId create-hetzner-server).
type CreateHetznerServerRequest struct {
	CloudServerBase
	Location           string  `json:"location"`
	ServerType         string  `json:"server_type"`
	Image              int64   `json:"image"`
	EnableIPv4         bool    `json:"enable_ipv4"`
	EnableIPv6         bool    `json:"enable_ipv6"`
	EnableBackups      bool    `json:"enable_backups"`
	HetznerSSHKeyIDs   []int64 `json:"hetzner_ssh_key_ids,omitempty"`
	HetznerFirewallIDs []int64 `json:"hetzner_firewall_ids,omitempty"`
	HetznerNetworkIDs  []int64 `json:"hetzner_network_ids,omitempty"`
	CloudInitScript    *string `json:"cloud_init_script,omitempty"`
}

// CreateDigitalOceanServerRequest is the body of POST /servers/digitalocean (operationId
// create-digitalocean-server). Image is a slug (string) or an image id (number): Coolify passes it
// to DigitalOcean as it is.
type CreateDigitalOceanServerRequest struct {
	CloudServerBase
	Region                string  `json:"region"`
	Size                  string  `json:"size"`
	Image                 any     `json:"image"`
	EnableIPv6            bool    `json:"enable_ipv6"`
	Monitoring            bool    `json:"monitoring"`
	DigitalOceanSSHKeyIDs []int64 `json:"digitalocean_ssh_key_ids,omitempty"`
	CloudInitScript       *string `json:"cloud_init_script,omitempty"`
}

// CreateVultrServerRequest is the body of POST /servers/vultr (operationId create-vultr-server).
type CreateVultrServerRequest struct {
	CloudServerBase
	Region            string   `json:"region"`
	Plan              string   `json:"plan"`
	OSID              int64    `json:"os_id"`
	EnableIPv6        bool     `json:"enable_ipv6"`
	DisablePublicIPv4 bool     `json:"disable_public_ipv4"`
	VultrSSHKeyIDs    []string `json:"vultr_ssh_key_ids,omitempty"`
	CloudInitScript   *string  `json:"cloud_init_script,omitempty"`
}

// CreateHostingerServerRequest is the body of POST /servers/hostinger (operationId
// create-hostinger-server). ItemID is the id of a price of the catalog (the plan and the billing
// period).
type CreateHostingerServerRequest struct {
	CloudServerBase
	ItemID              string  `json:"item_id"`
	DataCenterID        int64   `json:"data_center_id"`
	TemplateID          int64   `json:"template_id"`
	EnableBackups       bool    `json:"enable_backups"`
	PublicKeyIDs        []int64 `json:"public_key_ids,omitempty"`
	PostInstallScriptID *int64  `json:"post_install_script_id,omitempty"`
}

// CreatedCloudServer is the answer of a cloud server create: the server and the machine at the
// cloud. IP is Coolify's placeholder 1.2.3.4 while the cloud has not given the machine an address.
type CreatedCloudServer struct {
	UUID                      string  `json:"uuid"`
	IP                        string  `json:"ip"`
	HetznerServerID           *int64  `json:"hetzner_server_id"`
	DigitalOceanDropletID     *int64  `json:"digitalocean_droplet_id"`
	VultrInstanceID           *string `json:"vultr_instance_id"`
	HostingerVirtualMachineID *int64  `json:"hostinger_virtual_machine_id"`
	// Message is set when Hostinger has not made the machine yet (202, no uuid).
	Message string `json:"message"`
}

// UpdateCloudServerRequest is the body of PATCH /servers/{uuid} (operationId update-server-by-uuid)
// with the fields that a cloud server resource manages. Coolify keeps the fields that are not sent;
// Description is always sent: null clears it.
type UpdateCloudServerRequest struct {
	Name            *string `json:"name,omitempty"`
	Description     *string `json:"description"`
	PrivateKeyUUID  *string `json:"private_key_uuid,omitempty"`
	ServerRole      *string `json:"server_role,omitempty"`
	ProxyType       *string `json:"proxy_type,omitempty"`
	InstantValidate *bool   `json:"instant_validate,omitempty"`
}

// CreateCloudServer buys a machine at the cloud (hetzner, digitalocean, vultr or hostinger) and
// adds it as a server. req is the Create<Cloud>ServerRequest of the cloud.
func (c *Client) CreateCloudServer(ctx context.Context, cloud string, req any) (*CreatedCloudServer, error) {
	var out CreatedCloudServer
	// The DigitalOcean, Vultr and Hostinger creates wait for the machine's IP inside the request.
	if err := c.doWithTimeout(ctx, slowRequestTimeout, http.MethodPost, "/servers/"+url.PathEscape(cloud), req, &out); err != nil {
		return nil, err
	}
	if out.UUID == "" {
		if out.Message != "" {
			return nil, errors.New(out.Message)
		}
		return nil, errors.New("the answer of Coolify has no uuid of the new server")
	}
	return &out, nil
}

// GetCloudServer returns the server with the ids of its machine. A missing server is an *APIError
// with status 404.
func (c *Client) GetCloudServer(ctx context.Context, uuid string) (*CloudServer, error) {
	var out CloudServer
	if err := c.do(ctx, http.MethodGet, "/servers/"+url.PathEscape(uuid), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateCloudServer changes the server.
func (c *Client) UpdateCloudServer(ctx context.Context, uuid string, req UpdateCloudServerRequest) error {
	return c.do(ctx, http.MethodPatch, "/servers/"+url.PathEscape(uuid), req, nil)
}

// DeleteCloudServer deletes the server, and with deleteFromProvider also the machine at the cloud
// (Hetzner, DigitalOcean and Vultr only; it needs the deploy permission). Coolify deletes the
// machine in a background job after it answers.
func (c *Client) DeleteCloudServer(ctx context.Context, uuid string, deleteFromProvider bool) error {
	path := "/servers/" + url.PathEscape(uuid)
	if deleteFromProvider {
		path += "?delete_from_provider=true"
	}
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}

// ListCloudCatalog returns a catalog of a cloud (e.g. /hetzner/locations) as Coolify passes it from
// the cloud's API: a list of the cloud's own objects. query has the filters besides the token.
func (c *Client) ListCloudCatalog(ctx context.Context, path, cloudTokenUUID string, query url.Values) ([]map[string]any, error) {
	q := url.Values{"cloud_provider_token_uuid": {cloudTokenUUID}}
	for k, v := range query {
		q[k] = v
	}
	var out []map[string]any
	if err := c.do(ctx, http.MethodGet, path+"?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}
