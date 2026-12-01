package actions

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/actionvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ action.ActionWithConfigure        = &resourceOperationAction{}
	_ action.ActionWithConfigValidators = &resourceOperationAction{}
	_ action.ActionWithValidateConfig   = &resourceOperationAction{}
)

// NewStartAction returns the coolify_start action.
func NewStartAction() action.Action { return &resourceOperationAction{operation: "start"} }

// NewStopAction returns the coolify_stop action.
func NewStopAction() action.Action { return &resourceOperationAction{operation: "stop"} }

// NewRestartAction returns the coolify_restart action.
func NewRestartAction() action.Action { return &resourceOperationAction{operation: "restart"} }

// resourceOperationAction is coolify_start, coolify_stop or coolify_restart: POST
// /<applications|services|databases>/{uuid}/<operation>.
type resourceOperationAction struct {
	operation string
	client    *client.Client
}

// operationOptions are the options of each operation besides the uuid, and the kind they work
// with ("" for all kinds).
var operationOptions = map[string]map[string]string{
	"start":   {"force": "application_uuid", "wait": "application_uuid", "timeout": "application_uuid"},
	"stop":    {"docker_cleanup": ""},
	"restart": {"pull_latest": "service_uuid", "wait": "application_uuid", "timeout": "application_uuid"},
}

// configValue reads an attribute of the configuration: types.String, types.Bool or types.Int64.
func configValue[T any](ctx context.Context, config tfsdk.Config, name string, diags *diag.Diagnostics) T {
	var v T
	diags.Append(config.GetAttribute(ctx, path.Root(name), &v)...)
	return v
}

func (a *resourceOperationAction) Metadata(ctx context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + a.operation
}

func (a *resourceOperationAction) Schema(ctx context.Context, req action.SchemaRequest, resp *action.SchemaResponse) {
	attributes := map[string]schema.Attribute{}
	for _, kind := range []string{"application", "service", "database"} {
		attributes[kind+"_uuid"] = schema.StringAttribute{
			MarkdownDescription: "UUID of the " + kind + " to " + a.operation + ". Set exactly one of `application_uuid`, `service_uuid` and `database_uuid`.",
			Optional:            true,
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		}
	}
	var description string
	switch a.operation {
	case "start":
		description = "Starts an application, a service or a database, like the **Start** button in Coolify. " +
			"For an application this queues a deployment (the same as `coolify_deploy`). " +
			"A service or database that is already running gives a warning, not an error."
		attributes["force"] = schema.BoolAttribute{
			MarkdownDescription: "Applications only: build again without the Docker build cache. Default `false`.",
			Optional:            true,
		}
		maps.Copy(attributes, waitAttributes("the application (applications only)"))
	case "stop":
		description = "Stops an application, a service or a database, like the **Stop** button in Coolify. Coolify stops it in the background. " +
			"A service or database that is already stopped gives a warning, not an error."
		attributes["docker_cleanup"] = schema.BoolAttribute{
			MarkdownDescription: "Run Coolify's Docker cleanup on the server after the stop (as the server's Docker cleanup does). Coolify's default is `true`.",
			Optional:            true,
		}
	case "restart":
		description = "Restarts an application, a service or a database, like the **Restart** button in Coolify. " +
			"An application restarts with a deployment that does not build again; services and databases restart in the background."
		attributes["pull_latest"] = schema.BoolAttribute{
			MarkdownDescription: "Services only: pull the latest images before the restart. Default `false`.",
			Optional:            true,
		}
		maps.Copy(attributes, waitAttributes("the application (applications only)"))
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: description + "\n\nRun it with `terraform apply -invoke=action.coolify_" + a.operation + ".<name>` or an `action_trigger` " +
			"in the `lifecycle` block of a resource.\n\nNeeds an API token with the **deploy** permission (or root).",
		Attributes: attributes,
	}
}

func (a *resourceOperationAction) ConfigValidators(ctx context.Context) []action.ConfigValidator {
	return []action.ConfigValidator{
		actionvalidator.ExactlyOneOf(path.MatchRoot("application_uuid"), path.MatchRoot("service_uuid"), path.MatchRoot("database_uuid")),
	}
}

// ValidateConfig refuses options that Coolify ignores for the configured kind.
func (a *resourceOperationAction) ValidateConfig(ctx context.Context, req action.ValidateConfigRequest, resp *action.ValidateConfigResponse) {
	for option, kind := range operationOptions[a.operation] {
		var set bool
		if option == "timeout" {
			set = !configValue[types.Int64](ctx, req.Config, option, &resp.Diagnostics).IsNull()
		} else {
			set = !configValue[types.Bool](ctx, req.Config, option, &resp.Diagnostics).IsNull()
		}
		if set && kind != "" && configValue[types.String](ctx, req.Config, kind, &resp.Diagnostics).IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root(option), "Option does not apply",
				"`"+option+"` works only with `"+kind+"`: Coolify ignores it for other kinds.")
		}
	}
}

func (a *resourceOperationAction) Configure(ctx context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clientFrom(req, resp)
}

func (a *resourceOperationAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	option := func(name string) types.Bool { // null when the operation has no such option
		if _, ok := operationOptions[a.operation][name]; !ok {
			return types.BoolNull()
		}
		return configValue[types.Bool](ctx, req.Config, name, &resp.Diagnostics)
	}
	kind, uuid := "", ""
	for _, k := range []string{"application", "service", "database"} {
		if v := configValue[types.String](ctx, req.Config, k+"_uuid", &resp.Diagnostics); !v.IsNull() {
			kind, uuid = k+"s", v.ValueString()
		}
	}
	query := url.Values{}
	if option("force").ValueBool() {
		query.Set("force", "true")
	}
	if cleanup := option("docker_cleanup"); !cleanup.IsNull() {
		query.Set("docker_cleanup", strconv.FormatBool(cleanup.ValueBool()))
	}
	if option("pull_latest").ValueBool() {
		query.Set("latest", "true")
	}
	wait := option("wait").ValueBool()
	var timeout types.Int64
	if wait {
		timeout = configValue[types.Int64](ctx, req.Config, "timeout", &resp.Diagnostics)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := a.client.RunResourceOperation(ctx, kind, uuid, a.operation, query)
	if message, ok := alreadyDone(err); ok {
		resp.Diagnostics.AddWarning("Nothing to "+a.operation, uuid+": "+message)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error running "+a.operation, errorDetail(err))
		return
	}
	if result.DeploymentUUID == "" {
		progress(resp, "%s: %s", uuid, result.Message)
		return
	}
	progress(resp, "%s: %s (deployment %s)", uuid, result.Message, result.DeploymentUUID)
	if !wait {
		return
	}
	for _, err := range waitForDeployments(ctx, a.client, []string{result.DeploymentUUID}, timeoutOf(timeout), resp) {
		resp.Diagnostics.AddError("Deployment did not succeed", err.Error())
	}
}

// alreadyDone returns Coolify's message when it refused the operation because the service or
// database already is in the wanted state: 400 "Service is already running." or "... already
// stopped." (ServicesController and DatabasesController, action_deploy and action_stop).
func alreadyDone(err error) (string, bool) {
	var apiErr *client.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusBadRequest &&
		(strings.HasSuffix(apiErr.Message, " is already running.") || strings.HasSuffix(apiErr.Message, " is already stopped.")) {
		return apiErr.Message, true
	}
	return "", false
}
