package common

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
)

// TestRetryOnConflict: a 409 is tried again until it ends or the wait has passed; other errors
// and success return at once.
func TestRetryOnConflict(t *testing.T) {
	conflictRetryInterval = time.Millisecond
	t.Cleanup(func() { conflictRetryInterval = 5 * time.Second })
	conflict := &client.APIError{StatusCode: http.StatusConflict}
	other := errors.New("other")
	for name, c := range map[string]struct {
		answers []error
		wait    time.Duration
		want    error
		calls   int
	}{
		"conflict then success": {[]error{conflict, conflict, nil}, time.Minute, nil, 3},
		"other error":           {[]error{other, nil}, time.Minute, other, 1},
		"conflict past wait":    {[]error{conflict, conflict}, 0, conflict, 1},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			err := RetryOnConflict(t.Context(), c.wait, func() error {
				calls++
				return c.answers[calls-1]
			})
			if !errors.Is(err, c.want) || calls != c.calls {
				t.Errorf("err = %v after %d calls, want %v after %d", err, calls, c.want, c.calls)
			}
		})
	}
}
