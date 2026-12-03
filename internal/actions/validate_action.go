package actions

import (
	"context"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// NewValidateServerAction returns the coolify_validate_server action.
func NewValidateServerAction() action.Action {
	return &simpleAction{
		name: "validate_server",
		description: "Starts the validation of a server, like **Validate Server** in Coolify (`POST /servers/{uuid}/validate`): " +
			"Coolify connects over SSH and checks the operating system, the prerequisites and Docker. " +
			"The validation runs in the background, so the action ends when it has started; the result shows in " +
			"`is_reachable` and `is_usable` of `coolify_server` and the `coolify_server` data source after the next refresh. " +
			"`coolify_server` can also validate on create with `instant_validate`. With `wait = true` the action waits for the " +
			"result and fails with Coolify's reason when the validation fails (for example a wrong key, a closed port or no Docker)." +
			usage("validate_server") +
			"\n\nNeeds an API token with the **write** permission; with `install = true` also **deploy**; with `wait` also **read** " +
			"and **read:sensitive** (Coolify shows the validation logs only to such a token).",
		attributes: map[string]schema.Attribute{
			"server_uuid": uuidAttribute("UUID of the server."),
			"install": schema.BoolAttribute{
				MarkdownDescription: "Also install what is missing (Docker) and start the proxy. Default `false`. " +
					"This runs commands on the server, so it needs the **deploy** permission.",
				Optional: true,
			},
			"wait": schema.BoolAttribute{
				MarkdownDescription: "Wait until Coolify has validated the server: the action ends when the server is reachable over SSH " +
					"and usable (Docker works), and fails with Coolify's validation logs when the validation fails. Default `false`: the " +
					"action ends when the validation has started. A server that was reachable and usable before shows no change when " +
					"the new validation works: for it the action waits up to a minute for a failure and then ends. Needs a token with " +
					"**read:sensitive**: without it the action fails before the validation starts.",
				Optional: true,
			},
			"timeout": schema.Int64Attribute{
				MarkdownDescription: "How long `wait` waits, in seconds. Default `300` (5 minutes; an installation can take longer).",
				Optional:            true,
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
		},
		invoke: func(ctx context.Context, c *client.Client, config actionConfig, resp *action.InvokeResponse) {
			uuid, install, wait := config.String("server_uuid"), config.Bool("install").ValueBool(), config.Bool("wait").ValueBool()
			timeout := configValue[types.Int64](config.ctx, config.config, "timeout", config.diags)
			if resp.Diagnostics.HasError() {
				return
			}
			var before *client.Server
			if wait {
				var err error
				if before, err = c.GetServer(ctx, uuid); err != nil {
					resp.Diagnostics.AddError("Error validating server", errorDetail(err))
					return
				}
				// Without the logs a failed validation looks like one that still runs: stop before
				// the validation starts instead of waiting until the timeout.
				if before.ValidationLogsHidden {
					resp.Diagnostics.AddError("Cannot wait for the server validation",
						"Coolify shows the validation logs of a server only to an API token with the read:sensitive "+
							"permission, and without them the action cannot see a failed validation. Use a token with "+
							"read:sensitive, or set wait = false. The validation of server "+uuid+" did not start.")
					return
				}
			}
			message, err := c.ValidateServer(ctx, uuid, install)
			done(resp, "Error validating server", uuid, message, err)
			if err != nil || !wait {
				return
			}
			limit := defaultValidationTimeout
			if !timeout.IsNull() && !timeout.IsUnknown() {
				limit = time.Duration(timeout.ValueInt64()) * time.Second
			}
			waitForValidation(ctx, c, before, limit, resp)
		},
	}
}

// defaultValidationTimeout is how long the server validation waits without a timeout.
const defaultValidationTimeout = 5 * time.Minute

// validationGrace is how long the action waits for a failure of a server that was reachable and
// usable before: a validation that works again changes nothing that the API shows, a failure
// shows within seconds (one SSH connection, Server::validateConnection). Tests make it shorter.
var validationGrace = time.Minute

// waitForValidation reads the server until the validation that started after before (the server
// as it was) has a result. ValidateServer (app/Actions/Server/ValidateServer.php) first clears the
// logs of the last validation, saves them again when a check fails (and Server::validateConnection
// marks the server not reachable), and marks the server usable when Docker works.
func waitForValidation(ctx context.Context, c *client.Client, before *client.Server, timeout time.Duration, resp *action.InvokeResponse) {
	uuid := before.UUID
	wasUsable := before.Settings.IsReachable && before.Settings.IsUsable && before.ValidationLogs == nil
	if wasUsable {
		timeout = min(timeout, validationGrace)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var last *client.Server
	for {
		s, err := c.GetServer(ctx, uuid)
		switch {
		case err != nil && ctx.Err() == nil:
			resp.Diagnostics.AddError("Error reading server "+uuid, errorDetail(err))
			return
		case err == nil:
			last = s
			// A new result: the logs changed, or the server was saved since (the logs were cleared).
			fresh := before.ValidationLogs == nil || s.UpdatedAt != before.UpdatedAt || s.ValidationLogs == nil || *s.ValidationLogs != *before.ValidationLogs
			switch {
			case !wasUsable && s.ValidationLogs == nil && s.Settings.IsReachable && s.Settings.IsUsable:
				progress(resp, "%s: Coolify reached the server over SSH and found Docker: the server is usable", uuid)
				return
			case s.ValidationLogs != nil && fresh:
				resp.Diagnostics.AddError("Server validation failed",
					fmt.Sprintf("Coolify could not validate server %s (is_reachable=%t, is_usable=%t):\n\n%s",
						uuid, s.Settings.IsReachable, s.Settings.IsUsable, validationLogsText(*s.ValidationLogs)))
				return
			}
		}
		timer := time.NewTimer(pollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			if wasUsable {
				progress(resp, "%s: the server was reachable and usable, and the validation reported no failure within %s", uuid, timeout)
				return
			}
			validationTimeout(resp, uuid, last, timeout)
			return
		case <-timer.C:
		}
	}
}

// validationTimeout reports a validation without a result in time. Logs that are still there are
// the result of this validation or of the last one: the same failure again.
func validationTimeout(resp *action.InvokeResponse, uuid string, last *client.Server, timeout time.Duration) {
	detail := fmt.Sprintf("Coolify gave no result of the validation of server %s within %s. The validation may still run; "+
		"set a longer timeout to wait for it.", uuid, timeout)
	if last != nil {
		detail += fmt.Sprintf(" Last state: is_reachable=%t, is_usable=%t.", last.Settings.IsReachable, last.Settings.IsUsable)
		if last.ValidationLogs != nil {
			detail += "\n\nValidation logs:\n\n" + validationLogsText(*last.ValidationLogs)
		}
	}
	resp.Diagnostics.AddError("Server validation did not end in time", detail)
}

var (
	htmlBreak = regexp.MustCompile(`(?i)<br\s*/?>|</div>|</p>`)
	htmlTag   = regexp.MustCompile(`<[^>]*>`)
	manyLines = regexp.MustCompile(`\n{3,}`)
)

// validationLogsText turns Coolify's validation logs (HTML for its UI) into plain text.
func validationLogsText(logs string) string {
	text := htmlTag.ReplaceAllString(htmlBreak.ReplaceAllString(logs, "\n"), "")
	lines := strings.Split(html.UnescapeString(text), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSpace(line)
	}
	return strings.TrimSpace(manyLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

// NewValidateS3StorageAction returns the coolify_validate_s3_storage action.
func NewValidateS3StorageAction() action.Action {
	return validateConnection("s3_storage", "S3 storage",
		"Connects to a backup storage (S3, SFTP, FTPS or WebDAV) and fails when the connection does not work, "+
			"like **Validate Connection** in Coolify (`POST /s3-storages/{uuid}/validate`). "+
			"Coolify saves the result in `is_usable` of `coolify_s3_storage` (shown after the next refresh); an SFTP storage "+
			"without a pinned host key gets the key that the server presents.",
		(*client.Client).ValidateS3Storage)
}

// NewValidateCloudTokenAction returns the coolify_validate_cloud_token action.
func NewValidateCloudTokenAction() action.Action {
	return validateConnection("cloud_token", "cloud token",
		"Checks a cloud provider token with the cloud's API and fails when the cloud refuses it, "+
			"like **Validate** in Coolify (`POST /cloud-tokens/{uuid}/validate`).",
		(*client.Client).ValidateCloudToken)
}

// validateConnection is a validation that Coolify runs at once and answers with {valid, message}.
func validateConnection(name, what, description string,
	validate func(*client.Client, context.Context, string) (*client.ValidationResult, error),
) action.Action {
	return &simpleAction{
		name:        "validate_" + name,
		description: description + usage("validate_"+name) + "\n\nNeeds an API token with the **write** permission.",
		attributes:  map[string]schema.Attribute{name + "_uuid": uuidAttribute("UUID of the " + what + ".")},
		invoke: func(ctx context.Context, c *client.Client, config actionConfig, resp *action.InvokeResponse) {
			uuid := config.String(name + "_uuid")
			if resp.Diagnostics.HasError() {
				return
			}
			result, err := validate(c, ctx, uuid)
			if err != nil {
				resp.Diagnostics.AddError("Error validating "+what, errorDetail(err))
				return
			}
			if !result.Valid {
				resp.Diagnostics.AddError("The "+what+" is not valid", "Coolify checked "+what+" "+uuid+": "+result.Message)
				return
			}
			progress(resp, "%s: %s", uuid, result.Message)
		},
	}
}
