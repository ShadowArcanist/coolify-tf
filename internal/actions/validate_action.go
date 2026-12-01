package actions

import (
	"context"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ action.ActionWithConfigure = &validateServerAction{}
	_ action.ActionWithConfigure = &validateConnectionAction{}
)

// NewValidateServerAction returns the coolify_validate_server action.
func NewValidateServerAction() action.Action {
	return &validateServerAction{}
}

type validateServerAction struct {
	client *client.Client
}

type validateServerModel struct {
	ServerUUID types.String `tfsdk:"server_uuid"`
	Install    types.Bool   `tfsdk:"install"`
}

func (a *validateServerAction) Metadata(ctx context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_validate_server"
}

func (a *validateServerAction) Schema(ctx context.Context, req action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Starts the validation of a server, like **Validate Server** in Coolify (`POST /servers/{uuid}/validate`): " +
			"Coolify connects over SSH and checks the operating system, the prerequisites and Docker. " +
			"The validation runs in the background, so the action ends when it has started; the result shows in " +
			"`is_reachable` and `is_usable` of `coolify_server` and the `coolify_server` data source after the next refresh. " +
			"`coolify_server` can also validate on create with `instant_validate`.\n\n" +
			"Needs an API token with the **write** permission; with `install = true` also **deploy**.",
		Attributes: map[string]schema.Attribute{
			"server_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the server.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"install": schema.BoolAttribute{
				MarkdownDescription: "Also install what is missing (Docker) and start the proxy. Default `false`. " +
					"This runs commands on the server, so it needs the **deploy** permission.",
				Optional: true,
			},
		},
	}
}

func (a *validateServerAction) Configure(ctx context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clientFrom(req, resp)
}

func (a *validateServerAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	var config validateServerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	message, err := a.client.ValidateServer(ctx, config.ServerUUID.ValueString(), config.Install.ValueBool())
	if err != nil {
		resp.Diagnostics.AddError("Error validating server", errorDetail(err))
		return
	}
	progress(resp, "%s: %s", config.ServerUUID.ValueString(), message)
}

// NewValidateS3StorageAction returns the coolify_validate_s3_storage action.
func NewValidateS3StorageAction() action.Action {
	return &validateConnectionAction{
		name: "s3_storage", what: "S3 storage",
		description: "Connects to a backup storage (S3, SFTP, FTPS or WebDAV) and fails when the connection does not work, " +
			"like **Validate Connection** in Coolify (`POST /s3-storages/{uuid}/validate`). " +
			"Coolify saves the result in `is_usable` of `coolify_s3_storage` (shown after the next refresh); an SFTP storage " +
			"without a pinned host key gets the key that the server presents.\n\n" +
			"Needs an API token with the **write** permission.",
		validate: func(ctx context.Context, c *client.Client, uuid string) (*client.ValidationResult, error) {
			return c.ValidateS3Storage(ctx, uuid)
		},
	}
}

// NewValidateCloudTokenAction returns the coolify_validate_cloud_token action.
func NewValidateCloudTokenAction() action.Action {
	return &validateConnectionAction{
		name: "cloud_token", what: "cloud token",
		description: "Checks a cloud provider token with the cloud's API and fails when the cloud refuses it, " +
			"like **Validate** in Coolify (`POST /cloud-tokens/{uuid}/validate`).\n\n" +
			"Needs an API token with the **write** permission.",
		validate: func(ctx context.Context, c *client.Client, uuid string) (*client.ValidationResult, error) {
			return c.ValidateCloudToken(ctx, uuid)
		},
	}
}

// validateConnectionAction is a validation that Coolify runs at once and answers {valid, message}.
type validateConnectionAction struct {
	name, what, description string
	validate                func(context.Context, *client.Client, string) (*client.ValidationResult, error)
	client                  *client.Client
}

func (a *validateConnectionAction) Metadata(ctx context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_validate_" + a.name
}

func (a *validateConnectionAction) Schema(ctx context.Context, req action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: a.description,
		Attributes: map[string]schema.Attribute{
			a.name + "_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the " + a.what + ".",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (a *validateConnectionAction) Configure(ctx context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clientFrom(req, resp)
}

func (a *validateConnectionAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	uuid := configValue[types.String](ctx, req.Config, a.name+"_uuid", &resp.Diagnostics).ValueString()
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := a.validate(ctx, a.client, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error validating "+a.what, errorDetail(err))
		return
	}
	if !result.Valid {
		resp.Diagnostics.AddError("The "+a.what+" is not valid", "Coolify checked "+a.what+" "+uuid+": "+result.Message)
		return
	}
	progress(resp, "%s: %s", uuid, result.Message)
}
