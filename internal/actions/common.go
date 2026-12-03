package actions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// clientFrom returns the provider's API client, or nil before the provider is configured.
func clientFrom(req action.ConfigureRequest, resp *action.ConfigureResponse) *client.Client {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. Please report this issue.", req.ProviderData))
	}
	return c
}

// errorDetail is the text of an API error, with a hint when the token lacks a permission:
// Coolify answers 403 "Missing required permissions: deploy" (or write), sometimes with a reason.
func errorDetail(err error) string {
	var apiErr *client.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden {
		if rest, ok := strings.CutPrefix(apiErr.Message, "Missing required permissions: "); ok {
			ability, _, _ := strings.Cut(rest, ".")
			return err.Error() + "\n\nThe API token of the provider needs the " + strings.TrimSpace(ability) +
				" permission (or root) for this action. Create such a token in Coolify under Keys & Tokens > API tokens."
		}
	}
	return err.Error()
}

// progress sends a progress message to Terraform, which shows it while the action runs.
func progress(resp *action.InvokeResponse, format string, args ...any) {
	if resp.SendProgress != nil {
		resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf(format, args...)})
	}
}

// pollInterval is the time between two reads of a deployment. Tests make it shorter.
var pollInterval = 5 * time.Second

// defaultTimeout is how long wait waits when the configuration has no timeout.
const defaultTimeout = 30 * time.Minute

// waitAttributes are the attributes of the actions that can wait for application deployments.
func waitAttributes(what string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"wait": schema.BoolAttribute{
			MarkdownDescription: "Wait until the deployment of " + what + " has finished, and fail when it failed or was cancelled. " +
				"Default `false`: the action ends when Coolify has queued the deployment. " +
				"Coolify starts services and databases without a deployment, so there is nothing to wait for.",
			Optional: true,
		},
		"timeout": schema.Int64Attribute{
			MarkdownDescription: "How long `wait` waits, in seconds. Default `1800` (30 minutes). " +
				"When the time is over, the action fails, but the deployment goes on in Coolify.",
			Optional:   true,
			Validators: []validator.Int64{int64validator.AtLeast(1)},
		},
	}
}

// timeoutOf returns the configured timeout, or the default.
func timeoutOf(seconds types.Int64) time.Duration {
	if seconds.IsNull() || seconds.IsUnknown() {
		return defaultTimeout
	}
	return time.Duration(seconds.ValueInt64()) * time.Second
}

// waitForDeployments reads each deployment until it ends or the timeout is over, and returns
// an error per deployment that failed, was cancelled or did not end in time.
func waitForDeployments(ctx context.Context, c *client.Client, deployments []string, timeout time.Duration, resp *action.InvokeResponse) []error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var errs []error
	for _, uuid := range deployments {
		if err := waitForDeployment(ctx, c, uuid, timeout, resp); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// waitForDeployment reads the deployment until its status is final
// (ApplicationDeploymentStatus::isFinal: finished, failed, cancelled-by-user, skipped).
func waitForDeployment(ctx context.Context, c *client.Client, uuid string, timeout time.Duration, resp *action.InvokeResponse) error {
	last := ""
	for {
		d, err := c.GetDeployment(ctx, uuid)
		if err != nil {
			if ctx.Err() != nil {
				return deploymentTimeout(uuid, last, timeout)
			}
			return fmt.Errorf("reading deployment %s: %s", uuid, errorDetail(err))
		}
		if d.Status != last {
			last = d.Status
			name := ""
			if d.ApplicationName != "" {
				name = " (" + d.ApplicationName + ")"
			}
			progress(resp, "Deployment %s%s: %s", uuid, name, d.Status)
		}
		switch d.Status {
		case "finished", "skipped":
			return nil
		case "failed", "cancelled-by-user":
			return fmt.Errorf("deployment %s ended with status %s. Its logs are in Coolify, on the application's Deployments page", uuid, d.Status)
		}
		timer := time.NewTimer(pollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return deploymentTimeout(uuid, last, timeout)
		case <-timer.C:
		}
	}
}

func deploymentTimeout(uuid, status string, timeout time.Duration) error {
	return fmt.Errorf("deployment %s did not finish within %s (last status %q). It goes on in Coolify; "+
		"set a longer timeout to wait for it", uuid, timeout, status)
}
