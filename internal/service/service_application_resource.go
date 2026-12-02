package service

import (
	"context"
	"regexp"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/coollabsio/coolify-terraform/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &serviceApplicationResource{}
	_ resource.ResourceWithConfigure   = &serviceApplicationResource{}
	_ resource.ResourceWithImportState = &serviceApplicationResource{}
)

// NewServiceApplicationResource returns the coolify_service_application resource.
func NewServiceApplicationResource() resource.Resource {
	return &serviceApplicationResource{}
}

type serviceApplicationResource struct {
	client *client.Client
}

type serviceApplicationModel struct {
	ServiceUUID                types.String `tfsdk:"service_uuid"`
	Name                       types.String `tfsdk:"name"`
	UUID                       types.String `tfsdk:"uuid"`
	HumanName                  types.String `tfsdk:"human_name"`
	Description                types.String `tfsdk:"description"`
	Image                      types.String `tfsdk:"image"`
	ExcludeFromStatus          types.Bool   `tfsdk:"exclude_from_status"`
	IsLogDrainEnabled          types.Bool   `tfsdk:"is_log_drain_enabled"`
	IsGzipEnabled              types.Bool   `tfsdk:"is_gzip_enabled"`
	IsStripprefixEnabled       types.Bool   `tfsdk:"is_stripprefix_enabled"`
	IsForceHTTPSEnabled        types.Bool   `tfsdk:"is_force_https_enabled"`
	IsPermanentRedirectEnabled types.Bool   `tfsdk:"is_permanent_redirect_enabled"`
	Redirect                   types.String `tfsdk:"redirect"`
	TraefikCertificateResolver types.String `tfsdk:"traefik_certificate_resolver"`
	MaxRestartCount            types.Int64  `tfsdk:"max_restart_count"`
}

// ServerSetting::TRAEFIK_CERTIFICATE_RESOLVER_PATTERN.
var certificateResolverPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func (r *serviceApplicationResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_application"
}

func (r *serviceApplicationResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := containerAttributes("application")
	attrs["image"] = imageAttribute()
	attrs["is_gzip_enabled"] = computedBool("Whether the proxy compresses the answers of the container (gzip).")
	attrs["is_stripprefix_enabled"] = computedBool("Whether the proxy removes the path of a URL with a path before it passes the request on.")
	attrs["is_force_https_enabled"] = computedBool("Whether the proxy redirects HTTP to HTTPS.")
	attrs["is_permanent_redirect_enabled"] = computedBool("Whether the HTTP to HTTPS and the www redirects are permanent (301/308) instead of temporary (302/307).")
	attrs["redirect"] = common.ComputedString("How the proxy handles www and non-www domains: `both` (no redirect), `www` (non-www to www) "+
		"or `non-www` (www to non-www). Coolify refuses `www` and `non-www` (422) unless the URLs of the container have both a www and a "+
		"non-www domain.", stringvalidator.OneOf("both", "www", "non-www"))
	attrs["traefik_certificate_resolver"] = common.ComputedString("Traefik certificate resolver of the container: letters, numbers, `_` and `-`, "+
		"up to 255 characters; `none` uses no resolver. Without it Coolify uses the setting of the server.",
		stringvalidator.LengthAtMost(255),
		stringvalidator.RegexMatches(certificateResolverPattern, "may only contain letters, numbers, _ and -"))
	attrs["max_restart_count"] = computedInt64("How often Docker may restart the crashed container before Coolify stops it; `0` turns the limit off.",
		int64validator.AtLeast(0))
	resp.Schema = schema.Schema{
		MarkdownDescription: "The settings of an application container of a `coolify_service` (a container that is not a database). " +
			containerDescription + " Its URLs are set with `urls` of `coolify_service`.",
		Attributes: attrs,
	}
}

func (r *serviceApplicationResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := configureContainer(req, resp); c != nil {
		r.client = c
	}
}

func serviceApplicationToModel(a *client.ServiceApplicationSettings, prior serviceApplicationModel) serviceApplicationModel {
	return serviceApplicationModel{
		ServiceUUID:                prior.ServiceUUID,
		Name:                       types.StringValue(a.Name),
		UUID:                       types.StringValue(a.UUID),
		HumanName:                  stringValue(a.HumanName),
		Description:                stringValue(a.Description),
		Image:                      stringValue(a.Image),
		ExcludeFromStatus:          types.BoolPointerValue(a.ExcludeFromStatus),
		IsLogDrainEnabled:          types.BoolPointerValue(a.IsLogDrainEnabled),
		IsGzipEnabled:              types.BoolPointerValue(a.IsGzipEnabled),
		IsStripprefixEnabled:       types.BoolPointerValue(a.IsStripprefixEnabled),
		IsForceHTTPSEnabled:        types.BoolPointerValue(a.IsForceHTTPSEnabled),
		IsPermanentRedirectEnabled: types.BoolPointerValue(a.IsPermanentRedirectEnabled),
		Redirect:                   stringValue(a.Redirect),
		TraefikCertificateResolver: stringValue(a.TraefikCertificateResolver),
		MaxRestartCount:            types.Int64PointerValue(a.MaxRestartCount),
	}
}

// find returns the container of the state: by uuid, or by name (or uuid) after an import.
func (r *serviceApplicationResource) find(ctx context.Context, m serviceApplicationModel) (*client.ServiceApplicationSettings, []string, error) {
	if !m.UUID.IsNull() && !m.UUID.IsUnknown() {
		a, err := r.client.GetServiceApplication(ctx, m.ServiceUUID.ValueString(), m.UUID.ValueString())
		return a, nil, err
	}
	list, err := r.client.ListServiceApplications(ctx, m.ServiceUUID.ValueString())
	if err != nil {
		return nil, nil, err
	}
	a, names := findContainer(list, func(a client.ServiceApplicationSettings) string { return a.Name },
		func(a client.ServiceApplicationSettings) string { return a.UUID }, m.Name.ValueString())
	return a, names, nil
}

// apply sends the settings of plan that differ from prior and returns the container.
func (r *serviceApplicationResource) apply(ctx context.Context, plan, prior serviceApplicationModel) (*client.ServiceApplicationSettings, error) {
	req := client.UpdateServiceApplicationRequest{
		HumanName:                  sendString(plan.HumanName, prior.HumanName),
		Description:                sendString(plan.Description, prior.Description),
		Image:                      sendString(plan.Image, prior.Image),
		ExcludeFromStatus:          sendBool(plan.ExcludeFromStatus, prior.ExcludeFromStatus),
		IsLogDrainEnabled:          sendBool(plan.IsLogDrainEnabled, prior.IsLogDrainEnabled),
		IsGzipEnabled:              sendBool(plan.IsGzipEnabled, prior.IsGzipEnabled),
		IsStripprefixEnabled:       sendBool(plan.IsStripprefixEnabled, prior.IsStripprefixEnabled),
		IsForceHTTPSEnabled:        sendBool(plan.IsForceHTTPSEnabled, prior.IsForceHTTPSEnabled),
		IsPermanentRedirectEnabled: sendBool(plan.IsPermanentRedirectEnabled, prior.IsPermanentRedirectEnabled),
		Redirect:                   sendString(plan.Redirect, prior.Redirect),
		TraefikCertificateResolver: sendString(plan.TraefikCertificateResolver, prior.TraefikCertificateResolver),
		MaxRestartCount:            sendInt64(plan.MaxRestartCount, prior.MaxRestartCount),
	}
	serviceUUID, uuid := plan.ServiceUUID.ValueString(), prior.UUID.ValueString()
	if req == (client.UpdateServiceApplicationRequest{}) {
		return r.client.GetServiceApplication(ctx, serviceUUID, uuid) // nothing to change (Coolify refuses an empty body)
	}
	return r.client.UpdateServiceApplication(ctx, serviceUUID, uuid, req)
}

func (r *serviceApplicationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan serviceApplicationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.UUID = types.StringNull()
	current, names, err := r.find(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service application", err.Error())
		return
	}
	if current == nil {
		resp.Diagnostics.AddError("Service application not found", notFoundError("application", plan.ServiceUUID.ValueString(), plan.Name.ValueString(), names))
		return
	}
	// Compare with Coolify's values: a configured value that Coolify has already is not sent.
	a, err := r.apply(ctx, plan, serviceApplicationToModel(current, plan))
	if err != nil {
		resp.Diagnostics.AddError("Error updating service application", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, serviceApplicationToModel(a, plan))...)
}

func (r *serviceApplicationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state serviceApplicationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	a, _, err := r.find(ctx, state)
	if client.IsNotFound(err) || (err == nil && a == nil) {
		resp.State.RemoveResource(ctx) // The service or the container is gone.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading service application", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, serviceApplicationToModel(a, state))...)
}

func (r *serviceApplicationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state serviceApplicationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	a, err := r.apply(ctx, plan, state)
	if err != nil {
		resp.Diagnostics.AddError("Error updating service application", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, serviceApplicationToModel(a, plan))...)
}

// Delete only forgets the settings: the container belongs to the Compose file of the service.
func (r *serviceApplicationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
}

func (r *serviceApplicationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importContainer(ctx, req, resp)
}

var _ resource.ResourceWithMoveState = &serviceApplicationResource{}

// MoveState takes the container from coolify-terraform's coolify_service_application (`moved {}`
// blocks, docs-src/internal/plan/13-migration.md). Their identity is the container uuid: like an import by uuid, it
// goes into name, and Read finds the container and sets its name.
func (r *serviceApplicationResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_service_application",
		Copy: map[string]string{"service_uuid": "service_uuid", "name": "uuid", "uuid": "uuid"}})
}
