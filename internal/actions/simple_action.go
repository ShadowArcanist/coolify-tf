package actions

import (
	"context"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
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
	_ action.ActionWithConfigure        = &simpleAction{}
	_ action.ActionWithConfigValidators = &simpleAction{}
)

// simpleAction is an action that sends one request: the validations and the run-now actions.
type simpleAction struct {
	name        string // without coolify_
	description string
	attributes  map[string]schema.Attribute
	validators  []action.ConfigValidator
	// minimum is the first Coolify version with the route, when it is newer than
	// client.MinimumVersion.
	minimum string
	// invoke sends the request; errors go into resp.Diagnostics.
	invoke func(ctx context.Context, c *client.Client, config actionConfig, resp *action.InvokeResponse)
	client *client.Client
}

func (a *simpleAction) Metadata(ctx context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + a.name
}

func (a *simpleAction) Schema(ctx context.Context, req action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{MarkdownDescription: a.description, Attributes: a.attributes}
}

func (a *simpleAction) ConfigValidators(ctx context.Context) []action.ConfigValidator {
	return a.validators
}

func (a *simpleAction) Configure(ctx context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clientFrom(req, resp)
	if a.minimum != "" {
		common.RequireVersion(ctx, a.client, "coolify_"+a.name, a.minimum, &resp.Diagnostics)
	}
}

func (a *simpleAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	a.invoke(ctx, a.client, actionConfig{ctx: ctx, config: req.Config, diags: &resp.Diagnostics}, resp)
}

// actionConfig reads attributes of an action's configuration; errors go into diags.
type actionConfig struct {
	ctx    context.Context
	config tfsdk.Config
	diags  *diag.Diagnostics
}

func (c actionConfig) String(name string) string {
	return configValue[types.String](c.ctx, c.config, name, c.diags).ValueString()
}

func (c actionConfig) Bool(name string) types.Bool {
	return configValue[types.Bool](c.ctx, c.config, name, c.diags)
}

// parent returns the path part (applications, services, databases) and the uuid of the one
// <kind>_uuid attribute of parentAttributes that is set.
func (c actionConfig) parent(kinds ...string) (string, string) {
	for _, kind := range kinds {
		if v := configValue[types.String](c.ctx, c.config, kind+"_uuid", c.diags); !v.IsNull() {
			return kind + "s", v.ValueString()
		}
	}
	return "", ""
}

// configValue reads an attribute of the configuration: types.String, types.Bool or types.Int64.
func configValue[T any](ctx context.Context, config tfsdk.Config, name string, diags *diag.Diagnostics) T {
	var v T
	diags.Append(config.GetAttribute(ctx, path.Root(name), &v)...)
	return v
}

// uuidAttribute is a required uuid of the thing the action works on.
func uuidAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: description,
		Required:            true,
		Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
	}
}

// parentAttributes are <kind>_uuid attributes (application, service, database) of which the
// configuration sets exactly one, and the validator that checks it.
func parentAttributes(attributes map[string]schema.Attribute, kinds ...string) action.ConfigValidator {
	names := make([]string, 0, len(kinds))
	paths := make([]path.Expression, 0, len(kinds))
	for _, kind := range kinds {
		names = append(names, "`"+kind+"_uuid`")
		paths = append(paths, path.MatchRoot(kind+"_uuid"))
	}
	for _, kind := range kinds {
		attributes[kind+"_uuid"] = schema.StringAttribute{
			MarkdownDescription: "UUID of the " + kind + ". Set exactly one of " + strings.Join(names, ", ") + ".",
			Optional:            true,
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		}
	}
	return actionvalidator.ExactlyOneOf(paths...)
}

// usage is the paragraph about running an action, for its description.
func usage(name string) string {
	return "\n\nRun it with `terraform apply -invoke=action.coolify_" + name + ".<name>` or an `action_trigger` in the `lifecycle` block of a resource. " +
		"Actions need Terraform 1.14 or newer: OpenTofu has no `action` blocks yet."
}

// done reports the message of a request that worked as progress, or its error.
func done(resp *action.InvokeResponse, summary, uuid, message string, err error) {
	if err != nil {
		resp.Diagnostics.AddError(summary, errorDetail(err))
		return
	}
	progress(resp, "%s: %s", uuid, message)
}
