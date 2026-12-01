package client

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// MinimumVersion is the oldest Coolify version that the provider supports: v4.5 (decided with the
// user 2026-12-01), from its first patch v4.5.1, because an env var update on v4.5.0 clears the
// value when the request has none (EnvironmentVariablesController, fixed in v4.5.1). Items that
// need a newer Coolify say so at plan time (NeedsVersion).
const MinimumVersion = "4.5.1"

// Version returns the version of the Coolify instance (GET /version answers it as plain text).
// The first answer is kept: the version does not change while Terraform runs.
func (c *Client) Version(ctx context.Context) (string, error) {
	c.versionMu.Lock()
	defer c.versionMu.Unlock()
	if c.version != "" {
		return c.version, nil
	}
	body, err := c.roundTrip(ctx, requestTimeout, http.MethodGet, "/version", nil)
	if err != nil {
		return "", err
	}
	c.version = strings.TrimSpace(string(body))
	return c.version, nil
}

// NeedsVersion returns an error message when the instance runs a Coolify version older than minimum,
// the first version that has item (e.g. "coolify_tag", or "coolify_s3_storage.type"). It returns
// "" when the instance is new enough, or when its version is not known: then the request itself
// reports the problem.
func (c *Client) NeedsVersion(ctx context.Context, item, minimum string) string {
	v, err := c.Version(ctx)
	if err != nil || !VersionOlder(v, minimum) {
		return ""
	}
	return fmt.Sprintf("%s needs Coolify v%s or newer; the instance runs v%s. Update Coolify, or remove %s from the configuration.",
		item, minimum, v, item)
}

// VersionOlder reports whether Coolify version v (e.g. "4.7.10" or "4.0.0-beta.420") is older
// than version than. A version it cannot read is not older.
func VersionOlder(v, than string) bool {
	a, aPre, ok := splitVersion(v)
	b, bPre, ok2 := splitVersion(than)
	if !ok || !ok2 {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return aPre && !bPre // a pre-release comes before its release
}

func splitVersion(v string) (nums [3]int, pre, ok bool) {
	core, _, pre := strings.Cut(strings.TrimPrefix(strings.TrimSpace(v), "v"), "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return nums, false, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nums, false, false
		}
		nums[i] = n
	}
	return nums, pre, true
}
