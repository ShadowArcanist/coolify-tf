package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
)

// DNSRecord is a DNS record that Coolify manages at Cloudflare (ResourceDnsRecords::recordData()).
type DNSRecord struct {
	UUID     string `json:"uuid"`
	Hostname string `json:"hostname"`
	Type     string `json:"type"` // A or AAAA
	Address  string `json:"address"`
	// Owned is true when Coolify created the record at Cloudflare, so it may delete it.
	Owned                bool    `json:"owned"`
	IntegrationTokenUUID *string `json:"integration_token_uuid"`
}

// DNSStatus is the answer of GET /applications|services/{uuid}/dns: the hostnames that the
// resource uses now, each with the zones that manage it and the managed records of that name.
type DNSStatus struct {
	DefaultAddress  *string       `json:"default_address"`
	PublicAddresses []string      `json:"public_addresses"`
	Hostnames       []DNSHostname `json:"hostnames"`
}

// DNSHostname is one hostname of DNSStatus.
type DNSHostname struct {
	Hostname string      `json:"hostname"`
	Records  []DNSRecord `json:"records"`
}

// Hostname returns the entry of the hostname, or nil when the resource does not use it.
func (s *DNSStatus) Hostname(hostname string) *DNSHostname {
	for i := range s.Hostnames {
		if s.Hostnames[i].Hostname == hostname {
			return &s.Hostnames[i]
		}
	}
	return nil
}

// DNSRecordRequest is the body of POST /applications|services/{uuid}/dns (operationIds
// create-application-dns-record, create-service-dns-record).
type DNSRecordRequest struct {
	Hostname             string  `json:"hostname"`
	IntegrationTokenUUID *string `json:"integration_token_uuid,omitempty"`
	Address              *string `json:"address,omitempty"`
}

// ReplaceDNSRecordRequest is the body of POST /applications|services/{uuid}/dns/replace
// (operationIds replace-application-dns-record, replace-service-dns-record): RecordID and Current
// come from the conflict of a create.
type ReplaceDNSRecordRequest struct {
	Hostname             string  `json:"hostname"`
	IntegrationTokenUUID *string `json:"integration_token_uuid,omitempty"`
	RecordID             string  `json:"record_id"`
	Current              string  `json:"current"`
	Address              *string `json:"address,omitempty"`
}

// DNSConflict is the conflict of a 409 answer to a create: another record at Cloudflare uses the
// hostname (RecordID, with the value Current).
type DNSConflict struct {
	RecordID string `json:"record_id"`
	Current  string `json:"current"`
	Proposed string `json:"proposed"`
}

// DNSZone is an item of GET /dns/zones: a zone that a Cloudflare token of the team can access.
type DNSZone struct {
	Zone                 string  `json:"zone"`
	AccountName          *string `json:"account_name"`
	IntegrationTokenUUID string  `json:"integration_token_uuid"`
	IntegrationTokenName string  `json:"integration_token_name"`
	ManagedRecordsCount  int64   `json:"managed_records_count"`
}

// GetDNSStatus returns the DNS status of the application or service at parentPath (e.g.
// "/applications/<uuid>"). A missing parent is an *APIError with status 404.
func (c *Client) GetDNSStatus(ctx context.Context, parentPath string) (*DNSStatus, error) {
	var out DNSStatus
	if err := c.do(ctx, http.MethodGet, parentPath+"/dns", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateDNSRecord creates the record at Cloudflare, or adopts a record that already has the
// address. When another record uses the hostname, Coolify answers 409: the error is an *APIError
// and the conflict is returned too.
func (c *Client) CreateDNSRecord(ctx context.Context, parentPath string, req DNSRecordRequest) (*DNSRecord, *DNSConflict, error) {
	var out struct {
		Record DNSRecord `json:"record"`
	}
	err := c.do(ctx, http.MethodPost, parentPath+"/dns", req, &out)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict {
		var body struct {
			Conflict *DNSConflict `json:"conflict"`
		}
		if json.Unmarshal(apiErr.Raw, &body) == nil && body.Conflict != nil {
			return nil, body.Conflict, err
		}
	}
	if err != nil {
		return nil, nil, err
	}
	return &out.Record, nil, nil
}

// ReplaceDNSRecord points the conflicting record of a create at the server.
func (c *Client) ReplaceDNSRecord(ctx context.Context, parentPath string, req ReplaceDNSRecordRequest) (*DNSRecord, error) {
	var out struct {
		Record DNSRecord `json:"record"`
	}
	if err := c.do(ctx, http.MethodPost, parentPath+"/dns/replace", req, &out); err != nil {
		return nil, err
	}
	return &out.Record, nil
}

// DNSRelease is the answer of DELETE /applications|services/{uuid}/dns/{hostname}.
type DNSRelease struct {
	// Result is deleted, already_gone, not_owned, changed_externally or kept.
	Result  string `json:"result"`
	Message string `json:"message"`
}

// ReleaseDNSRecord releases the resource's reference to the managed record of the hostname.
// Coolify deletes the record at Cloudflare only when it created it, the record did not change and
// nothing else uses the hostname. It answers 422 while the resource still uses the hostname.
func (c *Client) ReleaseDNSRecord(ctx context.Context, parentPath, hostname string) (*DNSRelease, error) {
	var out DNSRelease
	if err := c.do(ctx, http.MethodDelete, parentPath+"/dns/"+url.PathEscape(hostname), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListDNSZones returns the zones that the Cloudflare tokens of the team can access.
func (c *Client) ListDNSZones(ctx context.Context) ([]DNSZone, error) {
	var out []DNSZone
	if err := c.do(ctx, http.MethodGet, "/dns/zones", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}
