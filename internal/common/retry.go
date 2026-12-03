package common

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
)

// conflictRetryInterval is how long RetryOnConflict waits between tries. Tests make it shorter.
var conflictRetryInterval = 5 * time.Second

// RetryOnConflict calls fn until it does not answer HTTP 409 or wait has passed, and returns its
// last error. Coolify answers 409 to a delete while background work still uses the object (a
// running backup, DNS records that it releases).
func RetryOnConflict(ctx context.Context, wait time.Duration, fn func() error) error {
	deadline := time.Now().Add(wait)
	for {
		err := fn()
		var apiErr *client.APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusConflict || !time.Now().Before(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(conflictRetryInterval):
		}
	}
}
