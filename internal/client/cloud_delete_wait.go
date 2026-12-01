package client

import (
	"context"
	"sync"
	"time"
)

// CloudDeleteWait is how long a cloud token delete waits after this provider run deleted a cloud
// server of that token at the cloud. Coolify answers the server delete at once and deletes the
// machine in a background job (DeleteServer), which reads the cloud token only when it runs: when
// the token is gone by then, the job gives up without an error and the machine stays at the cloud,
// with its bill (app/Actions/Server/DeleteServer.php, deleteFromHetznerById and the others at
// v4.5.3 to v4.7.10). Terraform destroys the server first and the token right after, so the token
// delete waits for the job. Tests make it shorter.
var CloudDeleteWait = 30 * time.Second

// cloudDeletes holds when this run deleted a cloud server at the cloud, by cloud token uuid.
type cloudDeletes struct {
	mu   sync.Mutex
	last map[string]time.Time
}

// NoteCloudServerDelete records that a cloud server of the cloud token was deleted at the cloud.
func (c *Client) NoteCloudServerDelete(tokenUUID string) {
	c.cloudDeletes.mu.Lock()
	defer c.cloudDeletes.mu.Unlock()
	if c.cloudDeletes.last == nil {
		c.cloudDeletes.last = map[string]time.Time{}
	}
	c.cloudDeletes.last[tokenUUID] = time.Now()
}

// WaitForCloudServerDeletes waits until CloudDeleteWait has passed since the last cloud server
// delete of the token in this run, so that Coolify's job still finds the token. It returns at once
// when this run deleted no server of the token, and the context's error when it ends first.
func (c *Client) WaitForCloudServerDeletes(ctx context.Context, tokenUUID string) error {
	c.cloudDeletes.mu.Lock()
	last, ok := c.cloudDeletes.last[tokenUUID]
	c.cloudDeletes.mu.Unlock()
	if !ok {
		return nil
	}
	wait := time.Until(last.Add(CloudDeleteWait))
	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
