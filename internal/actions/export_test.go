package actions

import (
	"testing"
	"time"
)

// FastPolling makes the actions read deployments every 10 milliseconds for the test.
func FastPolling(t *testing.T) {
	old := pollInterval
	pollInterval = 10 * time.Millisecond
	t.Cleanup(func() { pollInterval = old })
}

// Deploy decisions, for unit tests.
var (
	UnsavedDeployment = unsavedDeployment
	DetailMessages    = detailMessages
)
