package client

import (
	"context"
	"net/http"
	"net/url"
)

// Tag is a tag of the token's team (TagsController::serializeTag; timestamps are not decoded).
type Tag struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// TagRequest is the body of POST /tags and PATCH /tags/{uuid} (operationIds create-tag,
// update-tag-by-uuid). The endpoints accept exactly this field.
type TagRequest struct {
	Name string `json:"name"`
}

// AddTagsRequest is the body of POST /<kind>/{uuid}/tags (operationIds create-tag-by-application-uuid,
// ...). Coolify also accepts tag_name for one tag, but not both fields.
type AddTagsRequest struct {
	TagNames []string `json:"tag_names"`
}

// CreateTag creates a tag and returns it. 409 when the team has a tag with this name.
func (c *Client) CreateTag(ctx context.Context, req TagRequest) (*Tag, error) {
	var out Tag
	if err := c.do(ctx, http.MethodPost, "/tags", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListTags returns every tag of the token's team. There is no GET of one tag.
func (c *Client) ListTags(ctx context.Context) ([]Tag, error) {
	var out []Tag
	if err := c.do(ctx, http.MethodGet, "/tags", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateTag renames the tag and returns it. 409 when another tag has the name.
func (c *Client) UpdateTag(ctx context.Context, uuid string, req TagRequest) (*Tag, error) {
	var out Tag
	if err := c.do(ctx, http.MethodPatch, "/tags/"+url.PathEscape(uuid), req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteTag deletes the tag. Coolify removes it from all resources.
func (c *Client) DeleteTag(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, "/tags/"+url.PathEscape(uuid), nil, nil)
}

// ListResourceTags returns the tags of the application, database or service at path (e.g.
// /applications/{uuid}).
func (c *Client) ListResourceTags(ctx context.Context, path string) ([]Tag, error) {
	var out []Tag
	if err := c.do(ctx, http.MethodGet, path+"/tags", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// AddResourceTags adds tags to the resource at path. Coolify creates missing tags and ignores
// tags the resource has already.
func (c *Client) AddResourceTags(ctx context.Context, path string, names []string) error {
	return c.do(ctx, http.MethodPost, path+"/tags", AddTagsRequest{TagNames: names}, nil)
}

// RemoveResourceTag removes the tag from the resource at path. The tag itself stays.
func (c *Client) RemoveResourceTag(ctx context.Context, path, tagUUID string) error {
	return c.do(ctx, http.MethodDelete, path+"/tags/"+url.PathEscape(tagUUID), nil, nil)
}
