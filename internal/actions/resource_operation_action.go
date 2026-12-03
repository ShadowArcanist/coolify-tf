package actions

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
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
// /<applications|services|databases>/{uuid}/<operation>, or for one container of a service POST
// /services/{uuid}/<applications|databases>/{container_uuid}/<operation>.
type resourceOperationAction struct {
	operation string
	client    *client.Client
}

// operationOptions are the options of each operation besides the uuids, and the targets they work
// with (see target). The container routes read only force and latest of a start
// (ServiceApplicationsController::action_start, ServiceDatabasesController::start).
var operationOptions = map[string]map[string][]string{
	"start": {
		"force":       {"application", "service_application", "service_database"},
		"pull_latest": {"service_application", "service_database"},
		"wait":        {"application"}, "timeout": {"application"},
	},
	"stop":    {"docker_cleanup": {"application", "service", "database"}},
	"restart": {"pull_latest": {"service"}, "wait": {"application"}, "timeout": {"application"}},
}

// targetAttributes names the attribute of each target in the messages of ValidateConfig.
var targetAttributes = map[string]string{
	"application": "`application_uuid`", "service": "`service_uuid` (the whole service)", "database": "`database_uuid`",
	"service_application": "`service_application_uuid`", "service_database": "`service_database_uuid`",
}

func (a *resourceOperationAction) Metadata(ctx context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + a.operation
}

func (a *resourceOperationAction) Schema(ctx context.Context, req action.SchemaRequest, resp *action.SchemaResponse) {
	attributes := map[string]schema.Attribute{}
	parentAttributes(attributes, "application", "service", "database")
	containerAttributes(attributes)
	var description string
	switch a.operation {
	case "start":
		description = "Starts an application, a service, one container of a service or a database, like the **Start** button in Coolify. " +
			"For an application this queues a deployment (the same as `coolify_deploy`). " +
			"A container of a service starts in the background with `docker compose up` for that container only: " +
			"a running container is created again only when its configuration changed. " +
			"A service or database that is already running gives a warning, not an error."
		attributes["force"] = schema.BoolAttribute{
			MarkdownDescription: "Applications: build again without the Docker build cache. Containers of a service: build the image " +
				"again (`docker compose up --build`). Not for a whole service or a database. Default `false`.",
			Optional: true,
		}
		attributes["pull_latest"] = schema.BoolAttribute{
			MarkdownDescription: "Containers of a service only: pull the latest image of the container before the start. Default `false`.",
			Optional:            true,
		}
		maps.Copy(attributes, waitAttributes("the application (applications only)"))
	case "stop":
		description = "Stops an application, a service, one container of a service or a database, like the **Stop** button in Coolify. " +
			"Coolify stops it in the background; a container of a service stops with `docker stop` and then has the status `exited`. " +
			"A service or database that is already stopped gives a warning, not an error."
		attributes["docker_cleanup"] = schema.BoolAttribute{
			MarkdownDescription: "Run Coolify's Docker cleanup on the server after the stop (as the server's Docker cleanup does). " +
				"Not for one container of a service. Coolify's default is `true`.",
			Optional: true,
		}
	case "restart":
		description = "Restarts an application, a service, one container of a service or a database, like the **Restart** button in Coolify. " +
			"An application restarts with a deployment that does not build again; services, their containers (`docker restart`) " +
			"and databases restart in the background."
		attributes["pull_latest"] = schema.BoolAttribute{
			MarkdownDescription: "Whole services only (not one container): pull the latest images before the restart. Default `false`.",
			Optional:            true,
		}
		maps.Copy(attributes, waitAttributes("the application (applications only)"))
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: description + usage(a.operation) + "\n\nNeeds an API token with the **deploy** permission (or root).",
		Attributes:          attributes,
	}
}

func (a *resourceOperationAction) ConfigValidators(ctx context.Context) []action.ConfigValidator {
	return []action.ConfigValidator{parentAttributes(map[string]schema.Attribute{}, "application", "service", "database")}
}

// containerAttributes adds service_application_uuid and service_database_uuid: with service_uuid,
// the operation works on one container of the service.
func containerAttributes(attributes map[string]schema.Attribute) {
	if service, ok := attributes["service_uuid"].(schema.StringAttribute); ok {
		service.MarkdownDescription += " With `service_application_uuid` or `service_database_uuid`, the action works on that one container of the service."
		attributes["service_uuid"] = service
	}
	for kind, other := range map[string]string{"application": "database", "database": "application"} {
		attributes["service_"+kind+"_uuid"] = schema.StringAttribute{
			MarkdownDescription: "UUID of " + map[string]string{"application": "an application", "database": "a database"}[kind] +
				" container of the service in `service_uuid` (`uuid` of `coolify_service_" + kind + "`, or of an entry of `" + kind +
				"s` of `coolify_service`): the action works on this container only. Needs `service_uuid`; not with `service_" + other + "_uuid`.",
			Optional: true,
			Validators: []validator.String{
				stringvalidator.LengthAtLeast(1),
				stringvalidator.AlsoRequires(path.MatchRoot("service_uuid")),
				stringvalidator.ConflictsWith(path.MatchRoot("service_" + other + "_uuid")),
			},
		}
	}
}

// target returns what the configuration names: application, service, database,
// service_application or service_database ("" when it names nothing).
func target(c actionConfig) string {
	for _, kind := range []string{"service_application", "service_database", "application", "service", "database"} {
		if !configValue[types.String](c.ctx, c.config, kind+"_uuid", c.diags).IsNull() {
			return kind
		}
	}
	return ""
}

// ValidateConfig refuses options that Coolify ignores for the configured target.
func (a *resourceOperationAction) ValidateConfig(ctx context.Context, req action.ValidateConfigRequest, resp *action.ValidateConfigResponse) {
	configured := target(actionConfig{ctx: ctx, config: req.Config, diags: &resp.Diagnostics})
	for option, kinds := range operationOptions[a.operation] {
		var set bool
		if option == "timeout" {
			set = !configValue[types.Int64](ctx, req.Config, option, &resp.Diagnostics).IsNull()
		} else {
			set = !configValue[types.Bool](ctx, req.Config, option, &resp.Diagnostics).IsNull()
		}
		if set && configured != "" && !slices.Contains(kinds, configured) {
			names := make([]string, 0, len(kinds))
			for _, kind := range kinds {
				names = append(names, targetAttributes[kind])
			}
			list := names[0]
			if len(names) > 1 {
				list = strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
			}
			resp.Diagnostics.AddAttributeError(path.Root(option), "Option does not apply",
				"`"+option+"` works only with "+list+": Coolify ignores it for "+targetAttributes[configured]+".")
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
	config := actionConfig{ctx: ctx, config: req.Config, diags: &resp.Diagnostics}
	configured := target(config)
	uuid := config.String(configured + "_uuid")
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
	if container, ok := strings.CutPrefix(configured, "service_"); ok {
		message, err := a.client.RunServiceContainerOperation(ctx, config.String("service_uuid"), container+"s", uuid, a.operation, query)
		done(resp, "Error running "+a.operation, uuid, message, err)
		return
	}
	result, err := a.client.RunResourceOperation(ctx, configured+"s", uuid, a.operation, query)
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
