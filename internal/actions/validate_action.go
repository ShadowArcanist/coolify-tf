package actions

import (
	"context"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
)

// NewValidateServerAction returns the coolify_validate_server action.
func NewValidateServerAction() action.Action {
	return &simpleAction{
		name: "validate_server",
		description: "Starts the validation of a server, like **Validate Server** in Coolify (`POST /servers/{uuid}/validate`): " +
			"Coolify connects over SSH and checks the operating system, the prerequisites and Docker. " +
			"The validation runs in the background, so the action ends when it has started; the result shows in " +
			"`is_reachable` and `is_usable` of `coolify_server` and the `coolify_server` data source after the next refresh. " +
			"`coolify_server` can also validate on create with `instant_validate`." + usage("validate_server") +
			"\n\nNeeds an API token with the **write** permission; with `install = true` also **deploy**.",
		attributes: map[string]schema.Attribute{
			"server_uuid": uuidAttribute("UUID of the server."),
			"install": schema.BoolAttribute{
				MarkdownDescription: "Also install what is missing (Docker) and start the proxy. Default `false`. " +
					"This runs commands on the server, so it needs the **deploy** permission.",
				Optional: true,
			},
		},
		invoke: func(ctx context.Context, c *client.Client, config actionConfig, resp *action.InvokeResponse) {
			uuid, install := config.String("server_uuid"), config.Bool("install").ValueBool()
			if resp.Diagnostics.HasError() {
				return
			}
			message, err := c.ValidateServer(ctx, uuid, install)
			done(resp, "Error validating server", uuid, message, err)
		},
	}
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
