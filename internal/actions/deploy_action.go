package actions

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/actionvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ action.ActionWithConfigure        = &deployAction{}
	_ action.ActionWithConfigValidators = &deployAction{}
)

// NewDeployAction returns the coolify_deploy action.
func NewDeployAction() action.Action {
	return &deployAction{}
}

type deployAction struct {
	client *client.Client
}

type deployActionModel struct {
	UUIDs   types.List  `tfsdk:"uuids"`
	Tags    types.List  `tfsdk:"tags"`
	Force   types.Bool  `tfsdk:"force"`
	Wait    types.Bool  `tfsdk:"wait"`
	Timeout types.Int64 `tfsdk:"timeout"`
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
				"An application gets a new deployment; a service or a database is started (pulling the latest images for a service). " +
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
	}
	maps.Copy(attributes, waitAttributes("each application"))
	resp.Schema = schema.Schema{
		MarkdownDescription: "Deploys applications, services and databases, like the **Deploy** button in Coolify (`POST /deploy`). " +
			"Run it with `terraform apply -invoke=action.coolify_deploy.<name>`, or after a change with an `action_trigger` " +
			"in the `lifecycle` block of a resource. Resources never deploy on their own.\n\n" +
			"Needs an API token with the **deploy** permission (or root). With `wait`, the action also reads the deployments (`read`).",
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

func (a *deployAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	var config deployActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var deployments []string
	if !config.UUIDs.IsNull() {
		var uuids []string
		resp.Diagnostics.Append(config.UUIDs.ElementsAs(ctx, &uuids, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		deployments = a.deployUUIDs(ctx, uuids, config.Force.ValueBool(), resp)
	} else {
		var tags []string
		resp.Diagnostics.Append(config.Tags.ElementsAs(ctx, &tags, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		deployments = a.deployTags(ctx, tags, config.Force.ValueBool(), resp)
	}
	if resp.Diagnostics.HasError() || !config.Wait.ValueBool() {
		return
	}
	for _, err := range waitForDeployments(ctx, a.client, deployments, timeoutOf(config.Timeout), resp) {
		resp.Diagnostics.AddError("Deployment did not succeed", err.Error())
	}
}

// deployUUIDs deploys by uuid and returns the deployments of the applications.
func (a *deployAction) deployUUIDs(ctx context.Context, uuids []string, force bool, resp *action.InvokeResponse) []string {
	results, err := a.client.DeployByUUIDs(ctx, uuids, force)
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
func (a *deployAction) deployTags(ctx context.Context, tags []string, force bool, resp *action.InvokeResponse) []string {
	result, err := a.client.DeployByTags(ctx, tags, force)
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
	for _, d := range result.Details {
		progress(resp, "%s: deployment %s", d.ResourceUUID, d.DeploymentUUID)
		deployments = append(deployments, d.DeploymentUUID)
	}
	return deployments
}
