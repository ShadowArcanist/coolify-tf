package actions

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/actionvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ action.ActionWithConfigure        = &deployAction{}
	_ action.ActionWithConfigValidators = &deployAction{}
	_ action.ActionWithModifyPlan       = &deployAction{}
)

// NewDeployAction returns the coolify_deploy action.
func NewDeployAction() action.Action {
	return &deployAction{}
}

type deployAction struct {
	client *client.Client
}

type deployActionModel struct {
	UUIDs          types.List   `tfsdk:"uuids"`
	Tags           types.List   `tfsdk:"tags"`
	Force          types.Bool   `tfsdk:"force"`
	CancelPrevious types.String `tfsdk:"cancel_previous"`
	Wait           types.Bool   `tfsdk:"wait"`
	Timeout        types.Int64  `tfsdk:"timeout"`
}

func (a *deployAction) Metadata(ctx context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_deploy"
}

// listItem is the rule of each uuid and tag: Coolify splits the list at commas.
var listItem = listvalidator.ValueStringsAre(
	stringvalidator.LengthAtLeast(1),
	stringvalidator.RegexMatches(regexp.MustCompile(`^[^,]*$`), "must not contain a comma"),
)

func (a *deployAction) Schema(ctx context.Context, req action.SchemaRequest, resp *action.SchemaResponse) {
	attributes := map[string]schema.Attribute{
		"uuids": schema.ListAttribute{
			MarkdownDescription: "UUIDs of applications, services and databases to deploy. " +
				"An application gets a new deployment; a service or a database is started (Coolify v4.7 and newer pull the latest images of a service first). " +
				"The action fails when Coolify does not find one of them.",
			ElementType: types.StringType,
			Optional:    true,
			Validators:  []validator.List{listvalidator.SizeAtLeast(1), listvalidator.UniqueValues(), listItem},
		},
		"tags": schema.ListAttribute{
			MarkdownDescription: "Deploy the applications and services that have one of these tags (Coolify does not deploy databases by tag). " +
				"Coolify skips a tag that does not exist; the action fails only when none of the tags exists.",
			ElementType: types.StringType,
			Optional:    true,
			Validators:  []validator.List{listvalidator.SizeAtLeast(1), listvalidator.UniqueValues(), listItem},
		},
		"force": schema.BoolAttribute{
			MarkdownDescription: "Build applications again without the Docker build cache. Default `false`.",
			Optional:            true,
		},
		"cancel_previous": schema.StringAttribute{
			MarkdownDescription: "Cancel older deployments of each application when Coolify queues the new one: " +
				"`none` (the Coolify default) cancels nothing, `queued` cancels the deployments that wait in the queue, " +
				"`building` also stops the deployments that still build. A deployment that started to replace containers always finishes. " +
				"Coolify cancels only the webhook, API and MCP deployments of the same application, pull request and server, " +
				"never manual, restart or rollback deployments. Services and databases have no deployments: Coolify ignores it for them. " +
				"Coolify first looks for a deployment of the same commit: when one is queued or in progress and `force` is not set, " +
				"Coolify skips the new deploy and cancels nothing. `queued` and `building` need Coolify v4.7 or newer.",
			Optional:   true,
			Validators: []validator.String{stringvalidator.OneOf("none", "queued", "building")},
		},
	}
	maps.Copy(attributes, waitAttributes("each application"))
	resp.Schema = schema.Schema{
		MarkdownDescription: "Deploys applications, services and databases, like the **Deploy** button in Coolify (`POST /deploy`). " +
			"Run it with `terraform apply -invoke=action.coolify_deploy.<name>`, or after a change with an `action_trigger` " +
			"in the `lifecycle` block of a resource. Resources never deploy on their own. " +
			"Actions need Terraform 1.14 or newer: OpenTofu has no `action` blocks yet.\n\n" +
			"Needs an API token with the **deploy** permission (or root). With `wait`, the action also reads the deployments (`read`).\n\n" +
			"Coolify skips the deploy of an application when a deployment of the same commit is already queued or in progress. " +
			"Coolify v4.7 and newer answer with that deployment, and `wait` waits for it; older versions do not, " +
			"so the action warns and does not wait for it.",
		Attributes: attributes,
	}
}

func (a *deployAction) ConfigValidators(ctx context.Context) []action.ConfigValidator {
	return []action.ConfigValidator{
		actionvalidator.ExactlyOneOf(path.MatchRoot("uuids"), path.MatchRoot("tags")),
	}
}

func (a *deployAction) Configure(ctx context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clientFrom(req, resp)
}

func (a *deployAction) ModifyPlan(ctx context.Context, req action.ModifyPlanRequest, resp *action.ModifyPlanResponse) {
	a.requireVersions(ctx, req.Config, &resp.Diagnostics)
}

// requireVersions refuses the inputs that the Coolify instance does not take. cancel_previous came
// with Coolify v4.7.0 (DeployController.php#L395); older versions ignore the query, so the deploy
// would cancel nothing. Invoke checks again: the value can be unknown at plan time.
func (a *deployAction) requireVersions(ctx context.Context, config tfsdk.Config, diags *diag.Diagnostics) {
	common.RequireAttributeVersions(ctx, a.client, "coolify_deploy", config, []common.VersionedAttribute{{
		Name: "cancel_previous", Minimum: "4.7.0",
		Needs: func(v attr.Value) bool {
			s, ok := v.(types.String)
			return ok && s.ValueString() != "none"
		},
	}}, diags)
}

func (a *deployAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	var config deployActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	a.requireVersions(ctx, req.Config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	cancelPrevious := config.CancelPrevious.ValueString()
	var deployments []string
	if !config.UUIDs.IsNull() {
		var uuids []string
		resp.Diagnostics.Append(config.UUIDs.ElementsAs(ctx, &uuids, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		deployments = a.deployUUIDs(ctx, uuids, config.Force.ValueBool(), cancelPrevious, resp)
	} else {
		var tags []string
		resp.Diagnostics.Append(config.Tags.ElementsAs(ctx, &tags, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		deployments = a.deployTags(ctx, tags, config.Force.ValueBool(), cancelPrevious, resp)
	}
	if resp.Diagnostics.HasError() || !config.Wait.ValueBool() {
		return
	}
	for _, err := range waitForDeployments(ctx, a.client, deployments, timeoutOf(config.Timeout), resp) {
		resp.Diagnostics.AddError("Deployment did not succeed", err.Error())
	}
}

// deployUUIDs deploys by uuid and returns the deployments of the applications.
func (a *deployAction) deployUUIDs(ctx context.Context, uuids []string, force bool, cancelPrevious string, resp *action.InvokeResponse) []string {
	results, err := a.client.DeployByUUIDs(ctx, uuids, force, cancelPrevious)
	if err != nil {
		resp.Diagnostics.AddError("Error deploying", errorDetail(err))
		return nil
	}
	var deployments []string
	for _, uuid := range uuids {
		i := slices.IndexFunc(results, func(r client.DeployResult) bool { return r.ResourceUUID == uuid })
		if i < 0 {
			// Coolify leaves out what it does not find (DeployController::by_uuids).
			resp.Diagnostics.AddError("Error deploying", fmt.Sprintf("Coolify found no application, service or database with the uuid %q.", uuid))
			continue
		}
		r := results[i]
		if !deployStarted(r) {
			resp.Diagnostics.AddError("Error deploying", fmt.Sprintf("Coolify did not deploy %s: %s", uuid, r.Message))
			continue
		}
		if version, ok := a.unsavedDeployment(ctx, r.Message); ok {
			skippedDeploy(resp, uuid, version)
			continue
		}
		if r.DeploymentUUID != "" {
			deployments = append(deployments, r.DeploymentUUID)
			progress(resp, "%s: %s (deployment %s)", uuid, r.Message, r.DeploymentUUID)
		} else {
			progress(resp, "%s: %s", uuid, r.Message)
		}
	}
	return deployments
}

// deployStarted reports whether Coolify deployed the resource. An application gets a deployment
// uuid; a service answers "Service <name> started. ...", a database "Database <name> started.".
// Refusals ("Unauthorized to deploy this application.", a database that cannot start) have neither
// (DeployController::deploy_resource).
func deployStarted(r client.DeployResult) bool {
	return r.DeploymentUUID != "" || strings.Contains(r.Message, " started.")
}

// deployTags deploys by tag and returns the deployments of the applications.
func (a *deployAction) deployTags(ctx context.Context, tags []string, force bool, cancelPrevious string, resp *action.InvokeResponse) []string {
	result, err := a.client.DeployByTags(ctx, tags, force, cancelPrevious)
	if err != nil {
		resp.Diagnostics.AddError("Error deploying", errorDetail(err))
		return nil
	}
	for _, m := range result.Messages {
		switch {
		case strings.HasPrefix(m, "Unauthorized"):
			resp.Diagnostics.AddError("Error deploying", "Coolify did not deploy a resource: "+m)
		case strings.HasPrefix(m, "No resources found for tag"):
			resp.Diagnostics.AddWarning("Nothing to deploy", m+" Coolify deploys only applications and services by tag.")
		default:
			progress(resp, "%s", m)
		}
	}
	deployments := make([]string, 0, len(result.Details))
	messages := detailMessages(result.Messages, len(result.Details))
	for i, d := range result.Details {
		if messages != nil {
			if version, ok := a.unsavedDeployment(ctx, messages[i]); ok {
				skippedDeploy(resp, d.ResourceUUID, version)
				continue
			}
		}
		progress(resp, "%s: deployment %s", d.ResourceUUID, d.DeploymentUUID)
		deployments = append(deployments, d.DeploymentUUID)
	}
	return deployments
}

// skippedDeployMessage is the message of an application deploy that Coolify skips because a
// deployment of the same commit is queued or in progress (queue_application_deployment() in
// bootstrap/helpers/applications.php, the same at v4.5.3, v4.6.0 and v4.7.10).
const skippedDeployMessage = "Deployment already queued for this commit."

// unsavedDeployment reports whether the deployment uuid that Coolify answered with this message
// does not exist, and returns the Coolify version. Before v4.7, DeployController::deploy_resource
// answers a skipped deploy with a new uuid that it never saves, so GET /deployments/{uuid} answers
// 404; from v4.7 on it answers the uuid of the queued deployment, which the action can wait for.
func (a *deployAction) unsavedDeployment(ctx context.Context, message string) (string, bool) {
	if message != skippedDeployMessage {
		return "", false
	}
	version, err := a.client.Version(ctx)
	return version, err == nil && unsavedDeployment(version, message)
}

// unsavedDeployment is the decision of (*deployAction).unsavedDeployment for a known version.
func unsavedDeployment(version, message string) bool {
	return message == skippedDeployMessage && client.VersionOlder(version, "4.7.0")
}

// skippedDeploy reports a deploy that Coolify skipped and that the action cannot wait for.
func skippedDeploy(resp *action.InvokeResponse, uuid, version string) {
	progress(resp, "%s: %s", uuid, skippedDeployMessage)
	resp.Diagnostics.AddWarning("Deployment skipped", fmt.Sprintf(
		"Coolify did not deploy %s: a deployment of the same commit is already queued or in progress. "+
			"Coolify v%s does not answer with that deployment, so the action does not wait for it. "+
			"Coolify v4.7 and newer answer with it.", uuid, version))
}

// detailMessages returns the message of each of the details of a deploy by tag, or nil when the
// messages do not pair with the details. DeployController::by_tags adds a message for each
// application and service, and a detail for each application with a deployment uuid, in the same
// order. The message of such an application is "Application <name> deployment queued." or
// skippedDeployMessage; an application that Coolify refuses has another message and no detail.
func detailMessages(messages []string, details int) []string {
	var deployed []string
	for _, m := range messages {
		if m == skippedDeployMessage || (strings.HasPrefix(m, "Application ") && strings.HasSuffix(m, " deployment queued.")) {
			deployed = append(deployed, m)
		}
	}
	if len(deployed) != details {
		return nil
	}
	return deployed
}
