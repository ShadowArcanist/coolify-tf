package provider

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

var (
	_ resource.Resource                     = &applicationResource{}
	_ resource.ResourceWithConfigure        = &applicationResource{}
	_ resource.ResourceWithImportState      = &applicationResource{}
	_ resource.ResourceWithConfigValidators = &applicationResource{}
)

// NewApplicationResource returns the coolify_application resource.
func NewApplicationResource() resource.Resource {
	return &applicationResource{}
}

type applicationResource struct {
	client *client.Client
}

type applicationResourceModel struct {
	UUID            types.String `tfsdk:"uuid"`
	ProjectUUID     types.String `tfsdk:"project_uuid"`
	EnvironmentUUID types.String `tfsdk:"environment_uuid"`
	ServerUUID      types.String `tfsdk:"server_uuid"`
	DestinationUUID types.String `tfsdk:"destination_uuid"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	Domains         types.List   `tfsdk:"domains"`
	PortsExposes    types.String `tfsdk:"ports_exposes"`
	DockerImage     types.Object `tfsdk:"docker_image"`
	GitPublic       types.Object `tfsdk:"git_public"`
	HealthCheck     types.Object `tfsdk:"health_check"`
	Limits          types.Object `tfsdk:"limits"`
}

type dockerImageModel struct {
	Image types.String `tfsdk:"image"`
	Tag   types.String `tfsdk:"tag"`
}

type gitPublicModel struct {
	Repository types.String `tfsdk:"repository"`
	Branch     types.String `tfsdk:"branch"`
	BuildPack  types.String `tfsdk:"build_pack"`
}

type healthCheckModel struct {
	Enabled     types.Bool   `tfsdk:"enabled"`
	Path        types.String `tfsdk:"path"`
	Port        types.String `tfsdk:"port"`
	Host        types.String `tfsdk:"host"`
	Method      types.String `tfsdk:"method"`
	ReturnCode  types.Int64  `tfsdk:"return_code"`
	Scheme      types.String `tfsdk:"scheme"`
	Interval    types.Int64  `tfsdk:"interval"`
	Timeout     types.Int64  `tfsdk:"timeout"`
	Retries     types.Int64  `tfsdk:"retries"`
	StartPeriod types.Int64  `tfsdk:"start_period"`
}

type limitsModel struct {
	Memory            types.String `tfsdk:"memory"`
	MemorySwap        types.String `tfsdk:"memory_swap"`
	MemorySwappiness  types.Int64  `tfsdk:"memory_swappiness"`
	MemoryReservation types.String `tfsdk:"memory_reservation"`
	CPUs              types.String `tfsdk:"cpus"`
	CPUSet            types.String `tfsdk:"cpuset"`
	CPUShares         types.Int64  `tfsdk:"cpu_shares"`
}

var (
	dockerImageAttrTypes = map[string]attr.Type{"image": types.StringType, "tag": types.StringType}
	gitPublicAttrTypes   = map[string]attr.Type{"repository": types.StringType, "branch": types.StringType, "build_pack": types.StringType}
	healthCheckAttrTypes = map[string]attr.Type{
		"enabled": types.BoolType, "path": types.StringType, "port": types.StringType, "host": types.StringType,
		"method": types.StringType, "return_code": types.Int64Type, "scheme": types.StringType, "interval": types.Int64Type,
		"timeout": types.Int64Type, "retries": types.Int64Type, "start_period": types.Int64Type,
	}
	limitsAttrTypes = map[string]attr.Type{
		"memory": types.StringType, "memory_swap": types.StringType, "memory_swappiness": types.Int64Type,
		"memory_reservation": types.StringType, "cpus": types.StringType, "cpuset": types.StringType, "cpu_shares": types.Int64Type,
	}
)

var (
	// A domain in the form Coolify stores it: lower-case http(s) URL without a port. Coolify lower-cases
	// the scheme and host and moves a port into its port overrides (DomainPortOverrides::normalize).
	applicationDomainPattern = regexp.MustCompile(`^https?://[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*(/[^\s,]*)?$`)
	portsExposesPattern      = regexp.MustCompile(`^\d+(,\d+)*$`)
	httpsGitURLPattern       = regexp.MustCompile(`^https?://\S+$`)
)

func (r *applicationResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_application"
}

// computedString is an Optional + Computed string that keeps its state value when it is not configured.
func computedString(description string, validators ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: description, Optional: true, Computed: true, Validators: validators,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

// computedInt64 is an Optional + Computed number that keeps its state value when it is not configured.
func computedInt64(description string) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: description, Optional: true, Computed: true,
		PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
	}
}

// sourceChanges replaces the application when its source block appears or goes away (another
// source); a change inside the block is an update.
func sourceChanges() planmodifier.Object {
	return objectplanmodifier.RequiresReplaceIf(
		func(ctx context.Context, req planmodifier.ObjectRequest, resp *objectplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = !req.State.Raw.IsNull() && req.StateValue.IsNull() != req.PlanValue.IsNull()
		},
		"Changing the source (another block) will destroy and recreate the resource.",
		"Changing the source (another block) will destroy and recreate the resource.",
	)
}

func (r *applicationResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "An application in Coolify, from a Docker image (`docker_image`) or a public git repository (`git_public`). " +
			"Creating or changing it does not deploy it: deploy in the Coolify UI or with the API. " +
			"Deleting it removes its containers, volumes and configuration from the server in the background.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the application, set by Coolify.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the project. Changing it creates a new application.",
				Required:            true, PlanModifiers: replace,
			},
			"environment_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the environment in the project. Changing it creates a new application.",
				Required:            true, PlanModifiers: replace,
			},
			"server_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the server that runs the application. Changing it creates a new application.",
				Required:            true, PlanModifiers: replace,
			},
			"destination_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the destination (Docker network) on the server. Needed when the server has more than one; " +
					"Coolify ignores it when the server has only one. Changing it creates a new application.",
				Optional: true, PlanModifiers: replace,
			},
			"name": computedString("Name of the application. Coolify requires 3 to 255 characters: letters, numbers, spaces and `- _ . / @ & ( ) # , : +`. "+
				"Default: a name that Coolify makes from the image or the repository.", trimmed()),
			"description": schema.StringAttribute{
				MarkdownDescription: "Description of the application. Omit it for no description (`\"\"` is not allowed).",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1), trimmed()},
			},
			"domains": schema.ListAttribute{
				MarkdownDescription: "URLs that the proxy routes to the application, e.g. `https://app.example.com`, in the form Coolify stores them: " +
					"lower case, without a port (set the container port in `ports_exposes`). Default: a generated URL on the server's wildcard or sslip.io domain.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.UniqueValues(),
					listvalidator.ValueStringsAre(stringvalidator.RegexMatches(applicationDomainPattern,
						"must be a lower-case http or https URL without a port, because Coolify stores it in that form")),
				},
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"ports_exposes": computedString("Container ports that the application listens on, comma separated, e.g. `3000` or `80,443`.",
				stringvalidator.RegexMatches(portsExposesPattern, "must be port numbers separated by commas")),
			"docker_image": schema.SingleNestedAttribute{
				MarkdownDescription: "Run a Docker image. Set this or `git_public`; changing to the other one creates a new application.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"image": schema.StringAttribute{
						MarkdownDescription: "Image name without the tag, e.g. `nginx` or `ghcr.io/owner/app`.",
						Required:            true,
						Validators:          []validator.String{trimmed(), stringvalidator.LengthBetween(1, 255)},
					},
					"tag": computedString("Image tag. Default: `latest`.", trimmed()),
				},
				PlanModifiers: []planmodifier.Object{sourceChanges()},
			},
			"git_public": schema.SingleNestedAttribute{
				MarkdownDescription: "Build a public git repository. Set this or `docker_image`; changing to the other one creates a new application.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"repository": schema.StringAttribute{
						MarkdownDescription: "HTTPS URL of the repository, e.g. `https://github.com/owner/repo`. " +
							"On create, Coolify stores a github.com URL as `owner/repo`; the provider treats both forms as the same.",
						Required:   true,
						Validators: []validator.String{trimmed(), stringvalidator.RegexMatches(httpsGitURLPattern, "must be an https URL")},
					},
					"branch": schema.StringAttribute{
						MarkdownDescription: "Branch to build.",
						Required:            true,
						Validators:          []validator.String{trimmed()},
					},
					"build_pack": schema.StringAttribute{
						MarkdownDescription: "How Coolify builds it: `nixpacks`, `railpack`, `static`, `dockerfile` or `dockercompose` " +
							"(`dockercompose` does not use `domains`).",
						Required:   true,
						Validators: []validator.String{stringvalidator.OneOf("nixpacks", "railpack", "static", "dockerfile", "dockercompose")},
					},
				},
				PlanModifiers: []planmodifier.Object{sourceChanges()},
			},
			"health_check": schema.SingleNestedAttribute{
				MarkdownDescription: "HTTP health check of the container. Values that are not set keep Coolify's values.",
				Optional:            true,
				Computed:            true,
				Attributes: map[string]schema.Attribute{
					"enabled": schema.BoolAttribute{
						MarkdownDescription: "Whether Coolify checks the health.", Optional: true, Computed: true,
						PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
					},
					"path":         computedString("Path, e.g. `/health`."),
					"port":         computedString("Port; default: the first of `ports_exposes`."),
					"host":         computedString("Host header, e.g. `localhost`."),
					"method":       computedString("HTTP method, e.g. `GET`."),
					"return_code":  computedInt64("Expected HTTP status, e.g. `200`."),
					"scheme":       computedString("`http` or `https`."),
					"interval":     computedInt64("Seconds between checks."),
					"timeout":      computedInt64("Seconds before a check fails."),
					"retries":      computedInt64("Failed checks before the container is unhealthy."),
					"start_period": computedInt64("Seconds after the start in which failures do not count."),
				},
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
			},
			"limits": schema.SingleNestedAttribute{
				MarkdownDescription: "Resource limits of the container, as Docker takes them. `0` means no limit. Values that are not set keep Coolify's values.",
				Optional:            true,
				Computed:            true,
				Attributes: map[string]schema.Attribute{
					"memory":             computedString("Memory limit, e.g. `512m`."),
					"memory_swap":        computedString("Memory plus swap limit."),
					"memory_swappiness":  computedInt64("Swappiness, 0 to 100."),
					"memory_reservation": computedString("Soft memory limit."),
					"cpus":               computedString("Number of CPUs, e.g. `1.5`."),
					"cpuset":             computedString("CPUs that the container may use, e.g. `0-1`."),
					"cpu_shares":         computedInt64("Relative CPU weight, e.g. `1024`."),
				},
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *applicationResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("docker_image"), path.MatchRoot("git_public")),
	}
}

func (r *applicationResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *applicationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan applicationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	fields := applicationFields(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	placement := client.ApplicationPlacement{
		ProjectUUID:     plan.ProjectUUID.ValueString(),
		EnvironmentUUID: plan.EnvironmentUUID.ValueString(),
		ServerUUID:      plan.ServerUUID.ValueString(),
		DestinationUUID: plan.DestinationUUID.ValueStringPointer(),
	}

	var uuid string
	var err error
	if image, ok := dockerImageFrom(ctx, plan.DockerImage, &resp.Diagnostics); ok {
		uuid, err = r.client.CreateDockerImageApplication(ctx, client.CreateDockerImageApplicationRequest{
			ApplicationPlacement: placement, ApplicationFields: fields,
			DockerRegistryImageName: image.Image.ValueString(), DockerRegistryImageTag: knownStringPointer(image.Tag),
		})
	} else if git, ok := gitPublicFrom(ctx, plan.GitPublic, &resp.Diagnostics); ok {
		uuid, err = r.client.CreatePublicApplication(ctx, client.CreatePublicApplicationRequest{
			ApplicationPlacement: placement, ApplicationFields: fields,
			GitRepository: git.Repository.ValueString(), GitBranch: git.Branch.ValueString(), BuildPack: git.BuildPack.ValueString(),
		})
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error creating application", err.Error())
		return
	}
	if uuid == "" {
		resp.Diagnostics.AddError("Error creating application", "Coolify answered without the uuid of the new application.")
		return
	}

	// The application exists now. Save it before the read-back: if that fails, Terraform keeps it
	// (tainted, replaced on the next apply) instead of losing track of it. A state holds no unknown
	// values, so the values that only the read-back knows are null until then.
	saved := plan
	saved.UUID = types.StringValue(uuid)
	nullUnknown(&saved)
	resp.Diagnostics.Append(resp.State.Set(ctx, saved)...)
	if resp.Diagnostics.HasError() {
		return
	}

	app, err := r.client.GetApplication(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading application after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, applicationToModel(ctx, app, plan, &resp.Diagnostics))...)
}

func (r *applicationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state applicationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	app, err := r.client.GetApplication(ctx, state.UUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading application", err.Error())
		return
	}
	model := applicationToModel(ctx, app, state, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
	}
}

func (r *applicationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state applicationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	update := client.UpdateApplicationRequest{ApplicationFields: applicationFields(ctx, plan, &resp.Diagnostics)}
	if resp.Diagnostics.HasError() {
		return
	}
	if update.Description == nil && !state.Description.IsNull() {
		empty := "" // Coolify turns "" into null: this clears the description.
		update.Description = &empty
	}
	if image, ok := dockerImageFrom(ctx, plan.DockerImage, &resp.Diagnostics); ok {
		update.DockerRegistryImageName = image.Image.ValueStringPointer()
		update.DockerRegistryImageTag = knownStringPointer(image.Tag)
	} else if git, ok := gitPublicFrom(ctx, plan.GitPublic, &resp.Diagnostics); ok {
		update.GitRepository = git.Repository.ValueStringPointer()
		update.GitBranch = git.Branch.ValueStringPointer()
		update.BuildPack = git.BuildPack.ValueStringPointer()
	}
	if resp.Diagnostics.HasError() {
		return
	}

	uuid := state.UUID.ValueString()
	if err := r.client.UpdateApplication(ctx, uuid, update); err != nil {
		resp.Diagnostics.AddError("Error updating application", err.Error())
		return
	}
	app, err := r.client.GetApplication(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading application after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, applicationToModel(ctx, app, plan, &resp.Diagnostics))...)
}

func (r *applicationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state applicationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteApplication(ctx, state.UUID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting application", err.Error())
	}
}

// ImportState takes "<project_uuid>/<environment_uuid>/<server_uuid>/<application_uuid>": Coolify
// returns the placement only as numeric ids.
func (r *applicationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 4 || slicesContainEmpty(parts) {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected <project_uuid>/<environment_uuid>/<server_uuid>/<application_uuid>, got %q.", req.ID))
		return
	}
	for i, name := range []string{"project_uuid", "environment_uuid", "server_uuid", "uuid"} {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), parts[i])...)
	}
}

func slicesContainEmpty(parts []string) bool {
	for _, p := range parts {
		if p == "" {
			return true
		}
	}
	return false
}

// applicationFields returns the fields of the plan that every variant and the update share.
// Unknown and null values are not sent: Coolify keeps its value.
func applicationFields(ctx context.Context, plan applicationResourceModel, diags *diag.Diagnostics) client.ApplicationFields {
	fields := client.ApplicationFields{
		Name:         knownStringPointer(plan.Name),
		Description:  knownStringPointer(plan.Description),
		PortsExposes: knownStringPointer(plan.PortsExposes),
	}
	if !plan.Domains.IsNull() && !plan.Domains.IsUnknown() {
		var domains []string
		diags.Append(plan.Domains.ElementsAs(ctx, &domains, false)...)
		joined := strings.Join(domains, ",")
		fields.Domains = &joined
	}
	if !plan.HealthCheck.IsNull() && !plan.HealthCheck.IsUnknown() {
		var h healthCheckModel
		diags.Append(plan.HealthCheck.As(ctx, &h, basetypes.ObjectAsOptions{UnhandledUnknownAsEmpty: true})...)
		fields.HealthCheckEnabled = knownBoolPointer(h.Enabled)
		fields.HealthCheckPath, fields.HealthCheckPort, fields.HealthCheckHost = knownStringPointer(h.Path), knownStringPointer(h.Port), knownStringPointer(h.Host)
		fields.HealthCheckMethod, fields.HealthCheckScheme = knownStringPointer(h.Method), knownStringPointer(h.Scheme)
		fields.HealthCheckReturnCode, fields.HealthCheckInterval = knownInt64Pointer(h.ReturnCode), knownInt64Pointer(h.Interval)
		fields.HealthCheckTimeout, fields.HealthCheckRetries = knownInt64Pointer(h.Timeout), knownInt64Pointer(h.Retries)
		fields.HealthCheckStartPeriod = knownInt64Pointer(h.StartPeriod)
	}
	if !plan.Limits.IsNull() && !plan.Limits.IsUnknown() {
		var l limitsModel
		diags.Append(plan.Limits.As(ctx, &l, basetypes.ObjectAsOptions{UnhandledUnknownAsEmpty: true})...)
		fields.LimitsMemory, fields.LimitsMemorySwap = knownStringPointer(l.Memory), knownStringPointer(l.MemorySwap)
		fields.LimitsMemorySwappiness, fields.LimitsCPUShares = knownInt64Pointer(l.MemorySwappiness), knownInt64Pointer(l.CPUShares)
		fields.LimitsMemoryReservation, fields.LimitsCPUs = knownStringPointer(l.MemoryReservation), knownStringPointer(l.CPUs)
		fields.LimitsCPUSet = knownStringPointer(l.CPUSet)
	}
	return fields
}

func knownBoolPointer(v types.Bool) *bool {
	if v.IsUnknown() {
		return nil
	}
	return v.ValueBoolPointer()
}

func knownInt64Pointer(v types.Int64) *int64 {
	if v.IsUnknown() {
		return nil
	}
	return v.ValueInt64Pointer()
}

func dockerImageFrom(ctx context.Context, v types.Object, diags *diag.Diagnostics) (dockerImageModel, bool) {
	var m dockerImageModel
	if v.IsNull() || v.IsUnknown() {
		return m, false
	}
	diags.Append(v.As(ctx, &m, basetypes.ObjectAsOptions{UnhandledUnknownAsEmpty: true})...)
	return m, true
}

func gitPublicFrom(ctx context.Context, v types.Object, diags *diag.Diagnostics) (gitPublicModel, bool) {
	var m gitPublicModel
	if v.IsNull() || v.IsUnknown() {
		return m, false
	}
	diags.Append(v.As(ctx, &m, basetypes.ObjectAsOptions{UnhandledUnknownAsEmpty: true})...)
	return m, true
}

// nullUnknown sets the values that only the read-back knows to null, for the state that Create
// saves before the read-back.
func nullUnknown(m *applicationResourceModel) {
	for _, v := range []*types.String{&m.Name, &m.PortsExposes} {
		if v.IsUnknown() {
			*v = types.StringNull()
		}
	}
	if m.Domains.IsUnknown() {
		m.Domains = types.ListNull(types.StringType)
	}
	if !fullyKnown(m.HealthCheck) {
		m.HealthCheck = types.ObjectNull(healthCheckAttrTypes)
	}
	if !fullyKnown(m.Limits) {
		m.Limits = types.ObjectNull(limitsAttrTypes)
	}
	if !fullyKnown(m.DockerImage) {
		m.DockerImage = types.ObjectNull(dockerImageAttrTypes)
	}
}

// fullyKnown reports whether the value and everything in it is known.
func fullyKnown(v attr.Value) bool {
	tv, err := v.ToTerraformValue(context.Background())
	return err == nil && tv.IsFullyKnown()
}

// normalizedGitRepository returns the repository as Coolify stores it: a github.com URL becomes
// "owner/repo" (ApplicationsController::create_application).
func normalizedGitRepository(repository string) string {
	repository = strings.TrimSpace(repository)
	u, err := url.Parse(repository)
	if err != nil || !strings.EqualFold(u.Host, "github.com") {
		return repository
	}
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segments) < 2 {
		return repository
	}
	return segments[0] + "/" + segments[1]
}

// applicationToModel maps the API answer to the Terraform model. The placement is not in the
// answer (only numeric ids), so it comes from prior (the plan or the state). The repository keeps
// the configured form when Coolify stored the same repository in its own form.
func applicationToModel(ctx context.Context, a *client.Application, prior applicationResourceModel, diags *diag.Diagnostics) applicationResourceModel {
	m := applicationResourceModel{
		UUID:            types.StringValue(a.UUID),
		ProjectUUID:     prior.ProjectUUID,
		EnvironmentUUID: prior.EnvironmentUUID,
		ServerUUID:      prior.ServerUUID,
		DestinationUUID: prior.DestinationUUID,
		Name:            types.StringValue(a.Name),
		Description:     types.StringNull(),
		PortsExposes:    types.StringValue(a.PortsExposes),
		DockerImage:     types.ObjectNull(dockerImageAttrTypes),
		GitPublic:       types.ObjectNull(gitPublicAttrTypes),
	}
	if a.Description != nil && *a.Description != "" {
		m.Description = types.StringValue(*a.Description)
	}

	var domains []string
	if a.FQDN != nil && *a.FQDN != "" {
		domains = strings.Split(*a.FQDN, ",")
	}
	var d diag.Diagnostics
	if domains == nil {
		m.Domains = types.ListNull(types.StringType)
	} else {
		m.Domains, d = types.ListValueFrom(ctx, types.StringType, domains)
		diags.Append(d...)
	}

	if a.BuildPack == "dockerimage" {
		image := dockerImageModel{Image: types.StringValue(derefString(a.DockerRegistryImageName)), Tag: types.StringValue(derefString(a.DockerRegistryImageTag))}
		m.DockerImage, d = types.ObjectValueFrom(ctx, dockerImageAttrTypes, image)
		diags.Append(d...)
	} else {
		repository := a.GitRepository
		if prev, ok := gitPublicFrom(ctx, prior.GitPublic, diags); ok && normalizedGitRepository(prev.Repository.ValueString()) == repository {
			repository = prev.Repository.ValueString()
		}
		git := gitPublicModel{Repository: types.StringValue(repository), Branch: types.StringValue(a.GitBranch), BuildPack: types.StringValue(a.BuildPack)}
		m.GitPublic, d = types.ObjectValueFrom(ctx, gitPublicAttrTypes, git)
		diags.Append(d...)
	}

	m.HealthCheck, d = types.ObjectValueFrom(ctx, healthCheckAttrTypes, healthCheckModel{
		Enabled: types.BoolValue(a.HealthCheckEnabled), Path: types.StringValue(a.HealthCheckPath),
		Port: types.StringPointerValue(a.HealthCheckPort), Host: types.StringPointerValue(a.HealthCheckHost),
		Method: types.StringValue(a.HealthCheckMethod), ReturnCode: types.Int64Value(a.HealthCheckReturnCode),
		Scheme: types.StringValue(a.HealthCheckScheme), Interval: types.Int64Value(a.HealthCheckInterval),
		Timeout: types.Int64Value(a.HealthCheckTimeout), Retries: types.Int64Value(a.HealthCheckRetries),
		StartPeriod: types.Int64Value(a.HealthCheckStartPeriod),
	})
	diags.Append(d...)
	m.Limits, d = types.ObjectValueFrom(ctx, limitsAttrTypes, limitsModel{
		Memory: types.StringValue(a.LimitsMemory), MemorySwap: types.StringValue(a.LimitsMemorySwap),
		MemorySwappiness: types.Int64Value(a.LimitsMemorySwappiness), MemoryReservation: types.StringValue(a.LimitsMemoryReservation),
		CPUs: types.StringValue(a.LimitsCPUs), CPUSet: types.StringPointerValue(a.LimitsCPUSet), CPUShares: types.Int64Value(a.LimitsCPUShares),
	})
	diags.Append(d...)
	return m
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
