package service

import (
	"context"
	"encoding/base64"
	"fmt"
	"sort"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/coollabsio/coolify-terraform/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                     = &serviceResource{}
	_ resource.ResourceWithConfigure        = &serviceResource{}
	_ resource.ResourceWithImportState      = &serviceResource{}
	_ resource.ResourceWithConfigValidators = &serviceResource{}
)

// NewServiceResource returns the coolify_service resource.
func NewServiceResource() resource.Resource {
	return &serviceResource{}
}

type serviceResource struct {
	client *client.Client
}

type serviceModel struct {
	UUID                   types.String `tfsdk:"uuid"`
	ProjectUUID            types.String `tfsdk:"project_uuid"`
	EnvironmentUUID        types.String `tfsdk:"environment_uuid"`
	ServerUUID             types.String `tfsdk:"server_uuid"`
	DestinationUUID        types.String `tfsdk:"destination_uuid"`
	Name                   types.String `tfsdk:"name"`
	Description            types.String `tfsdk:"description"`
	Type                   types.String `tfsdk:"type"`
	DockerCompose          types.String `tfsdk:"docker_compose"`
	ConnectToDockerNetwork types.Bool   `tfsdk:"connect_to_docker_network"`
	URLs                   types.Map    `tfsdk:"urls"`
	Applications           types.List   `tfsdk:"applications"`
	Databases              types.List   `tfsdk:"databases"`
	Tags                   types.Set    `tfsdk:"tags"`
}

var (
	serviceApplicationAttrTypes = map[string]attr.Type{"name": types.StringType, "uuid": types.StringType, "fqdn": types.StringType}
	serviceDatabaseAttrTypes    = map[string]attr.Type{"name": types.StringType, "uuid": types.StringType}
)

func (r *serviceResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service"
}

// typeChanges replaces the service when its template changes, or when a template takes the place
// of a Docker Compose file. After an import neither is known (Coolify does not return them): the
// configured one is then not a change.
func typeChanges() planmodifier.String {
	description := "Changing the template will destroy and recreate the resource."
	return stringplanmodifier.RequiresReplaceIf(
		func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			if !req.StateValue.IsNull() {
				resp.RequiresReplace = true // the template changed (RequiresReplaceIf runs only on a change)
				return
			}
			var compose types.String
			resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("docker_compose"), &compose)...)
			resp.RequiresReplace = !compose.IsNull()
		},
		description, description,
	)
}

func (r *serviceResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the service, set by Coolify.",
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"name": common.ComputedString("Name of the service. Coolify requires 3 to 255 characters: letters, numbers, spaces and `- _ . / @ & ( ) # , : +`. "+
			"Default: a name that Coolify makes from the template.", common.NameRules()...),
		"description": schema.StringAttribute{
			MarkdownDescription: "Description of the service, up to 255 characters: letters, numbers, spaces and `- _ . , ! ? ( ) ' \" + = * / @ &`. " +
				"Omit it for no description (`\"\"` is not allowed).",
			Optional:   true,
			Validators: common.DescriptionRules(),
		},
		"type": schema.StringAttribute{
			MarkdownDescription: "One-click template of Coolify, e.g. `plausible` or `it-tools`. Set this or `docker_compose`. " +
				"Changing it creates a new service.",
			Optional:      true,
			Validators:    []validator.String{common.Trimmed()},
			PlanModifiers: []planmodifier.String{typeChanges()},
		},
		"docker_compose": schema.StringAttribute{
			MarkdownDescription: "Your own Docker Compose file. Set this or `type`. Coolify returns it only to tokens with `read:sensitive`, " +
				"so a change made outside Terraform does not show in the plan.",
			Optional:   true,
			Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"connect_to_docker_network": schema.BoolAttribute{
			MarkdownDescription: "Whether the containers join the destination's network, so other resources can reach them by name.",
			Optional:            true,
			Computed:            true,
			PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
		"urls": schema.MapAttribute{
			MarkdownDescription: "URL of a container, by its name in the Compose file, e.g. `{ web = \"https://app.example.com\" }`, " +
				"in the form Coolify stores it (lower case, without a port). Containers that are not in the map keep their URLs.",
			ElementType: types.StringType,
			Optional:    true,
			Validators: []validator.Map{mapvalidator.ValueStringsAre(stringvalidator.RegexMatches(common.DomainPattern,
				"must be a lower-case http or https URL without a port, because Coolify stores it in that form"))},
		},
		"applications": schema.ListNestedAttribute{
			MarkdownDescription: "The containers that the proxy can route to, by name.",
			Computed:            true,
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{Computed: true, MarkdownDescription: "Name in the Compose file."},
				"uuid": schema.StringAttribute{Computed: true, MarkdownDescription: "UUID of the container in Coolify."},
				"fqdn": schema.StringAttribute{Computed: true, MarkdownDescription: "Its URLs, comma separated."},
			}},
		},
		"databases": schema.ListNestedAttribute{
			MarkdownDescription: "The database containers, by name.",
			Computed:            true,
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{Computed: true, MarkdownDescription: "Name in the Compose file."},
				"uuid": schema.StringAttribute{Computed: true, MarkdownDescription: "UUID of the container in Coolify."},
			}},
		},
		"tags": common.TagsAttribute("service"),
	}
	for name, attribute := range common.PlacementAttributes("service") {
		attrs[name] = attribute
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A service in Coolify: a one-click template (`type`) or your own Docker Compose file (`docker_compose`). " +
			"Creating or changing it does not start or restart it: do that in the Coolify UI or with the API. " +
			"Deleting it removes its containers, volumes and configuration from the server in the background.",
		Attributes: attrs,
	}
}

func (r *serviceResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{resourcevalidator.ExactlyOneOf(path.MatchRoot("type"), path.MatchRoot("docker_compose"))}
}

func (r *serviceResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return // The provider is not configured yet (e.g. during validation).
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. Please report this issue.", req.ProviderData))
		return
	}
	r.client = c
}

func base64Pointer(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(v.ValueString()))
	return &encoded
}

// serviceURLs returns the configured URLs, sorted by container name.
func serviceURLs(ctx context.Context, urls types.Map, diags *diag.Diagnostics) []client.ServiceURL {
	if urls.IsNull() || urls.IsUnknown() {
		return nil
	}
	var m map[string]string
	diags.Append(urls.ElementsAs(ctx, &m, false)...)
	out := make([]client.ServiceURL, 0, len(m))
	for name, url := range m {
		out = append(out, client.ServiceURL{Name: name, URL: url})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (r *serviceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan serviceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	urls := serviceURLs(ctx, plan.URLs, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	uuid, err := r.client.CreateService(ctx, client.CreateServiceRequest{
		Placement:              common.PlacementFrom(ctx, plan.ProjectUUID, plan.EnvironmentUUID, plan.ServerUUID, plan.DestinationUUID, plan.Tags, &resp.Diagnostics),
		Type:                   common.KnownStringPointer(plan.Type),
		DockerComposeRaw:       base64Pointer(plan.DockerCompose),
		Name:                   common.KnownStringPointer(plan.Name),
		Description:            common.KnownStringPointer(plan.Description),
		ConnectToDockerNetwork: common.KnownBoolPointer(plan.ConnectToDockerNetwork),
		URLs:                   urls,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating service", err.Error())
		return
	}
	if uuid == "" {
		resp.Diagnostics.AddError("Error creating service", "Coolify answered without the uuid of the new service.")
		return
	}

	// The service exists now. Save it before the read-back: if that fails, Terraform keeps it
	// (tainted, replaced on the next apply) instead of losing track of it.
	saved := plan
	saved.UUID = types.StringValue(uuid)
	if saved.Name.IsUnknown() {
		saved.Name = types.StringNull()
	}
	if saved.ConnectToDockerNetwork.IsUnknown() {
		saved.ConnectToDockerNetwork = types.BoolNull()
	}
	saved.Applications = types.ListNull(types.ObjectType{AttrTypes: serviceApplicationAttrTypes})
	saved.Databases = types.ListNull(types.ObjectType{AttrTypes: serviceDatabaseAttrTypes})
	resp.Diagnostics.Append(resp.State.Set(ctx, saved)...)
	if resp.Diagnostics.HasError() {
		return
	}

	service, err := r.client.GetService(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, serviceState(ctx, service, plan, &resp.Diagnostics))...)
}

func (r *serviceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state serviceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	service, err := r.client.GetService(ctx, state.UUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading service", err.Error())
		return
	}
	state.Tags = common.ReadTags(ctx, r.client, common.ResourcePath("service", service.UUID), &resp.Diagnostics)
	model := serviceState(ctx, service, state, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
	}
}

func (r *serviceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state serviceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	update := client.UpdateServiceRequest{
		Name:                   common.KnownStringPointer(plan.Name),
		Description:            common.KnownStringPointer(plan.Description),
		ConnectToDockerNetwork: common.KnownBoolPointer(plan.ConnectToDockerNetwork),
	}
	if update.Description == nil && !state.Description.IsNull() {
		empty := "" // Coolify turns "" into null: this clears the description.
		update.Description = &empty
	}
	if !plan.DockerCompose.Equal(state.DockerCompose) {
		update.DockerComposeRaw = base64Pointer(plan.DockerCompose)
	}
	if !plan.URLs.Equal(state.URLs) {
		update.URLs = serviceURLs(ctx, plan.URLs, &resp.Diagnostics)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	uuid := state.UUID.ValueString()
	if err := r.client.UpdateService(ctx, uuid, update); err != nil {
		resp.Diagnostics.AddError("Error updating service", err.Error())
		return
	}
	if !plan.Tags.Equal(state.Tags) {
		if common.SyncTags(ctx, r.client, common.ResourcePath("service", uuid), plan.Tags, &resp.Diagnostics); resp.Diagnostics.HasError() {
			return
		}
	}
	service, err := r.client.GetService(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, serviceState(ctx, service, plan, &resp.Diagnostics))...)
}

func (r *serviceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state serviceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteService(ctx, state.UUID.ValueString(), client.DeleteOptions{
		DeleteConfigurations: true, DeleteVolumes: true, DockerCleanup: true, DeleteConnectedNetworks: true, // Coolify's defaults
	}); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting service", err.Error())
	}
}

// ImportState takes "<project_uuid>/<environment_uuid>/<server_uuid>/<service_uuid>".
func (r *serviceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	common.ImportPlacement(ctx, req, resp, "service")
}

// serviceState maps the GET answer to the state. The placement, the template and the Compose file
// are not in the answer (or not in the configured form), so they come from prior. A configured
// URL is read back from the container of that name.
func serviceState(ctx context.Context, s *client.Service, prior serviceModel, diags *diag.Diagnostics) serviceModel {
	m := serviceModel{
		UUID: types.StringValue(s.UUID), ProjectUUID: prior.ProjectUUID, EnvironmentUUID: prior.EnvironmentUUID,
		ServerUUID: prior.ServerUUID, DestinationUUID: prior.DestinationUUID, Tags: prior.Tags,
		Name: types.StringValue(s.Name), Description: types.StringNull(),
		Type: prior.Type, DockerCompose: prior.DockerCompose,
		ConnectToDockerNetwork: types.BoolValue(s.ConnectToDockerNetwork),
		URLs:                   types.MapNull(types.StringType),
	}
	if s.Description != nil && *s.Description != "" {
		m.Description = types.StringValue(*s.Description)
	}

	apps := append([]client.ServiceApplication(nil), s.Applications...)
	sort.Slice(apps, func(i, j int) bool { return apps[i].Name < apps[j].Name })
	appValues := make([]attr.Value, 0, len(apps))
	fqdn := map[string]*string{}
	for _, a := range apps {
		fqdn[a.Name] = a.FQDN
		v, d := types.ObjectValue(serviceApplicationAttrTypes, map[string]attr.Value{
			"name": types.StringValue(a.Name), "uuid": types.StringValue(a.UUID), "fqdn": types.StringPointerValue(a.FQDN),
		})
		diags.Append(d...)
		appValues = append(appValues, v)
	}
	var d diag.Diagnostics
	m.Applications, d = types.ListValue(types.ObjectType{AttrTypes: serviceApplicationAttrTypes}, appValues)
	diags.Append(d...)

	dbs := append([]client.ServiceDatabase(nil), s.Databases...)
	sort.Slice(dbs, func(i, j int) bool { return dbs[i].Name < dbs[j].Name })
	dbList := make([]attr.Value, 0, len(dbs))
	for _, db := range dbs {
		v, d := types.ObjectValue(serviceDatabaseAttrTypes, map[string]attr.Value{"name": types.StringValue(db.Name), "uuid": types.StringValue(db.UUID)})
		diags.Append(d...)
		dbList = append(dbList, v)
	}
	m.Databases, d = types.ListValue(types.ObjectType{AttrTypes: serviceDatabaseAttrTypes}, dbList)
	diags.Append(d...)

	if !prior.URLs.IsNull() && !prior.URLs.IsUnknown() {
		var configured map[string]string
		diags.Append(prior.URLs.ElementsAs(ctx, &configured, false)...)
		urls := map[string]attr.Value{}
		for name := range configured {
			if url := fqdn[name]; url != nil && *url != "" {
				urls[name] = types.StringValue(*url)
			}
		}
		m.URLs, d = types.MapValue(types.StringType, urls)
		diags.Append(d...)
	}
	return m
}
