package actions

import (
	"testing"
	"time"
)

// FastPolling makes the actions read deployments and servers every 10 milliseconds, and wait 50
// milliseconds for the failure of a server that was usable, for the test.
func FastPolling(t *testing.T) {
	oldPoll, oldGrace := pollInterval, validationGrace
	pollInterval, validationGrace = 10*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { pollInterval, validationGrace = oldPoll, oldGrace })
}

// Deploy decisions, for unit tests.
var (
	UnsavedDeployment = unsavedDeployment
	DetailMessages    = detailMessages
	ValidationLogs    = validationLogsText
)
