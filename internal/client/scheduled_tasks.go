package client

import (
	"context"
	"net/http"
	"net/url"
)

// ScheduledTask is a scheduled task of an application or a service. Command is nil for tokens
// without read:sensitive (ScheduledTasksController::removeSensitiveData), UseShell before
// Coolify v4.7 (no such field).
type ScheduledTask struct {
	UUID      string  `json:"uuid"`
	Name      string  `json:"name"`
	Command   *string `json:"command"`
	Frequency string  `json:"frequency"`
	Container *string `json:"container"`
	Timeout   int64   `json:"timeout"`
	UseShell  *bool   `json:"use_shell"`
	Enabled   bool    `json:"enabled"`
}

// ScheduledTaskRequest is the body of create and update (operationIds
// create-scheduled-task-by-application-uuid, update-scheduled-task-by-service-uuid, ...): both
// accept exactly these fields (Coolify before v4.7 has no use_shell and refuses it). Container is
// always sent: null clears it on update.
type ScheduledTaskRequest struct {
	Name      *string `json:"name,omitempty"`
	Command   *string `json:"command,omitempty"`
	Frequency *string `json:"frequency,omitempty"`
	Container *string `json:"container"`
	Timeout   *int64  `json:"timeout,omitempty"`
	UseShell  *bool   `json:"use_shell,omitempty"`
	Enabled   *bool   `json:"enabled,omitempty"`
}

// ListScheduledTasks returns the tasks of the application or service at parent (e.g.
// /applications/{uuid}). There is no GET of one task.
func (c *Client) ListScheduledTasks(ctx context.Context, parent string) ([]ScheduledTask, error) {
	var out []ScheduledTask
	if err := c.do(ctx, http.MethodGet, parent+"/scheduled-tasks", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateScheduledTask creates a task and returns it (201). An enabled task needs the deploy
// ability (403).
func (c *Client) CreateScheduledTask(ctx context.Context, parent string, req ScheduledTaskRequest) (*ScheduledTask, error) {
	var out ScheduledTask
	if err := c.do(ctx, http.MethodPost, parent+"/scheduled-tasks", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateScheduledTask changes the task and returns it. A task that stays enabled needs the
// deploy ability (403).
func (c *Client) UpdateScheduledTask(ctx context.Context, parent, uuid string, req ScheduledTaskRequest) (*ScheduledTask, error) {
	var out ScheduledTask
	if err := c.do(ctx, http.MethodPatch, parent+"/scheduled-tasks/"+url.PathEscape(uuid), req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteScheduledTask deletes the task. 404 "Scheduled task not found." when it is gone.
func (c *Client) DeleteScheduledTask(ctx context.Context, parent, uuid string) error {
	return c.do(ctx, http.MethodDelete, parent+"/scheduled-tasks/"+url.PathEscape(uuid), nil, nil)
}
