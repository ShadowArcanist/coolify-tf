package s3storage

import (
	"context"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                     = &s3StorageResource{}
	_ resource.ResourceWithConfigure        = &s3StorageResource{}
	_ resource.ResourceWithImportState      = &s3StorageResource{}
	_ resource.ResourceWithModifyPlan       = &s3StorageResource{}
	_ resource.ResourceWithValidateConfig   = &s3StorageResource{}
	_ resource.ResourceWithConfigValidators = &s3StorageResource{}
)

// NewS3StorageResource returns the coolify_s3_storage resource.
func NewS3StorageResource() resource.Resource {
	return &s3StorageResource{}
}

type s3StorageResource struct {
	client *client.Client
}

type s3StorageResourceModel struct {
	UUID                 types.String `tfsdk:"uuid"`
	Type                 types.String `tfsdk:"type"`
	Name                 types.String `tfsdk:"name"`
	Description          types.String `tfsdk:"description"`
	Endpoint             types.String `tfsdk:"endpoint"`
	Bucket               types.String `tfsdk:"bucket"`
	Region               types.String `tfsdk:"region"`
	UsePathStyleEndpoint types.Bool   `tfsdk:"use_path_style_endpoint"`
	SkipTLSVerification  types.Bool   `tfsdk:"skip_tls_verification"`
	Key                  types.String `tfsdk:"key"`
	// KeyWO and SecretWO are write-only: always null in the plan and the state.
	KeyWO           types.String `tfsdk:"key_wo"`
	KeyWOVersion    types.Int64  `tfsdk:"key_wo_version"`
	Secret          types.String `tfsdk:"secret"`
	SecretWO        types.String `tfsdk:"secret_wo"`
	SecretWOVersion types.Int64  `tfsdk:"secret_wo_version"`
	PrivateKeyUUID  types.String `tfsdk:"private_key_uuid"`
	IsUsable        types.Bool   `tfsdk:"is_usable"`
}

// storageSchemes copies BackupStorageType::endpointSchemes(): the URL schemes of each type.
var storageSchemes = map[string][]string{"s3": {"https", "http"}, "sftp": {"sftp"}, "ftps": {"ftps"}, "webdav": {"https", "http"}}

func (r *s3StorageResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_s3_storage"
}

// secretAttributes are a value that Coolify hides: <name> (in the state), <name>_wo (write-only,
// never in the state) and <name>_wo_version. Coolify trims it and allows up to 255 characters.
func secretAttributes(name, description string) map[string]schema.Attribute {
	rules := func(extra ...validator.String) []validator.String {
		return append([]validator.String{common.Characters(1, 255), common.Trimmed()}, extra...)
	}
	return map[string]schema.Attribute{
		name: schema.StringAttribute{
			MarkdownDescription: description + " Terraform stores it in the state; use `" + name + "_wo` to keep it out. " +
				"Coolify returns it only to tokens with `read:sensitive`, so the provider never reads it back: a change made outside " +
				"Terraform does not show in the plan, and after an import the next apply sends it again.",
			Optional:   true,
			Sensitive:  true,
			Validators: rules(stringvalidator.ConflictsWith(path.MatchRoot(name + "_wo"))),
		},
		name + "_wo": schema.StringAttribute{
			MarkdownDescription: "Like `" + name + "`, but write-only: Terraform never stores it, so it can come from an ephemeral value. " +
				"Needs `" + name + "_wo_version`; change the version to send a new value.",
			Optional:   true,
			Sensitive:  true,
			WriteOnly:  true,
			Validators: rules(stringvalidator.AlsoRequires(path.MatchRoot(name + "_wo_version"))),
		},
		name + "_wo_version": schema.Int64Attribute{
			MarkdownDescription: "Any number that you change together with `" + name + "_wo`: a new version sends the value.",
			Optional:            true,
			Validators:          []validator.Int64{int64validator.AlsoRequires(path.MatchRoot(name + "_wo"))},
		},
	}
}

func (r *s3StorageResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the storage, set by Coolify.",
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"type": schema.StringAttribute{
			MarkdownDescription: "Protocol of the storage: `s3` (default), `sftp`, `ftps` or `webdav`. Changing it creates a new storage. " +
				"The types other than `s3` need Coolify v4.7.",
			Optional:      true,
			Computed:      true,
			Default:       stringdefault.StaticString("s3"),
			Validators:    []validator.String{stringvalidator.OneOf("s3", "sftp", "ftps", "webdav")},
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"name": schema.StringAttribute{
			MarkdownDescription: "Name of the storage. Coolify requires 3 to 255 characters: letters, numbers, spaces and `- _ . / @ & ( ) # , : +`.",
			Required:            true,
			Validators:          common.NameRules(),
		},
		"description": schema.StringAttribute{
			MarkdownDescription: "Description of the storage, up to 255 characters: letters, numbers, spaces and `- _ . , ! ? ( ) ' \" + = * / @ &`. " +
				"Omit it for no description (`\"\"` is not allowed).",
			Optional:   true,
			Validators: common.DescriptionRules(),
		},
		"endpoint": schema.StringAttribute{
			MarkdownDescription: "URL of the storage, up to 255 characters, without a username or password. " +
				"`s3`: the S3 API URL, e.g. `https://s3.eu-central-1.amazonaws.com`. " +
				"`sftp` and `ftps`: `sftp://host:port/directory` or `ftps://host:port/directory` (explicit TLS); the directory is an absolute path, " +
				"and without one Coolify uses the login directory. `webdav`: the `https` URL of the backup directory. " +
				"Coolify resolves the host and refuses local and private addresses unless they are allowed in its advanced settings.",
			Required:   true,
			Validators: []validator.String{common.Characters(1, 255), common.Trimmed()},
		},
		"bucket": schema.StringAttribute{
			MarkdownDescription: "Name of the S3 bucket: 3 to 63 letters, numbers, dots or hyphens, starting and ending with a letter or number. " +
				"Required for `s3`, not allowed for the other types.",
			Optional:   true,
			Validators: []validator.String{bucketName{}},
		},
		"region": schema.StringAttribute{
			MarkdownDescription: "Region of the S3 bucket, e.g. `us-east-1`, up to 255 characters. Required for `s3`, not allowed for the other types.",
			Optional:            true,
			Validators:          []validator.String{common.Characters(1, 255), common.Trimmed()},
		},
		"use_path_style_endpoint": schema.BoolAttribute{
			MarkdownDescription: "`s3` only: use path-style URLs (`endpoint/bucket`) instead of virtual-hosted-style URLs (`bucket.endpoint`). " +
				"Without it, Coolify uses `false` for Alibaba Cloud OSS, Tencent Cloud COS and Volcengine TOS endpoints and `true` for all others. " +
				"Removing it from the configuration keeps the current value. Coolify sets `true` for the other types.",
			Optional:      true,
			Computed:      true,
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
		"skip_tls_verification": schema.BoolAttribute{
			MarkdownDescription: "`s3` only: do not check the TLS certificate of the endpoint. Use it only for an endpoint with a self-signed or " +
				"private CA certificate. Default: `false`. `true` needs Coolify v4.7.",
			Optional: true,
			Computed: true,
			Default:  booldefault.StaticBool(false),
		},
		"private_key_uuid": schema.StringAttribute{
			MarkdownDescription: "`sftp` only: UUID of a private key of the team (not a git deploy key) to log in with instead of `secret`. " +
				"Set this or a `secret`, not both. Coolify refuses to delete the key while the storage uses it. Needs Coolify v4.7.",
			Optional:   true,
			Validators: []validator.String{stringvalidator.LengthAtLeast(1), common.Trimmed()},
		},
		"is_usable": schema.BoolAttribute{
			MarkdownDescription: "Whether Coolify may use the storage for backups. Coolify sets it to `true` when a connection check " +
				"(**Validate** in the UI) works and to `false` when it fails, and to `false` when the host of an `sftp` storage changes. " +
				"Without it in the configuration, the provider leaves it to Coolify (a new storage starts with `false`). " +
				"The provider never runs the connection check.",
			Optional:      true,
			Computed:      true,
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
	}
	for name, a := range secretAttributes("key", "`s3`: the access key ID. Other types: the username (without `\"` or control characters). "+
		"Set `key` or `key_wo`.") {
		attrs[name] = a
	}
	for name, a := range secretAttributes("secret", "`s3`: the secret access key. Other types: the password. "+
		"Set `secret` or `secret_wo`; an `sftp` storage can log in with `private_key_uuid` instead.") {
		attrs[name] = a
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A backup storage of the team in Coolify: an S3-compatible bucket, or an SFTP, FTPS or WebDAV server. " +
			"Database backups upload to it. Creating or changing it does not connect to the storage: validate it in Coolify. " +
			"Deleting it removes it from every backup schedule that uses it; Coolify moves such a schedule to another storage or stops its uploads.",
		Attributes: attrs,
	}
}

func (r *s3StorageResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("key"), path.MatchRoot("key_wo")),
	}
}

// ValidateConfig copies the rules that depend on the type (connectionFields() and connectionRules()):
// which fields the type accepts, which it needs, and the form of the endpoint and the username.
func (r *s3StorageResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config s3StorageResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.Type.IsUnknown() {
		return
	}
	storageType := config.Type.ValueString()
	if config.Type.IsNull() {
		storageType = "s3"
	}
	set := func(v attr.Value) bool { return !v.IsNull() }
	notAllowed := func(name string, v attr.Value, allowedFor string) {
		if set(v) {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Attribute not allowed for this type",
				fmt.Sprintf("Coolify accepts %s only for a storage of type %s, not %s.", name, allowedFor, storageType))
		}
	}
	required := func(name string, ok bool, what string) {
		if !ok {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Missing attribute", fmt.Sprintf("A storage of type %s needs %s.", storageType, what))
		}
	}

	if storageType == "s3" {
		required("bucket", set(config.Bucket), "bucket")
		required("region", set(config.Region), "region")
	} else {
		notAllowed("bucket", config.Bucket, "s3")
		notAllowed("region", config.Region, "s3")
		notAllowed("use_path_style_endpoint", config.UsePathStyleEndpoint, "s3")
		notAllowed("skip_tls_verification", config.SkipTLSVerification, "s3")
	}
	hasSecret := set(config.Secret) || set(config.SecretWO)
	if storageType == "sftp" {
		required("secret", hasSecret || set(config.PrivateKeyUUID), "secret, secret_wo or private_key_uuid")
		if hasSecret && set(config.PrivateKeyUUID) {
			resp.Diagnostics.AddAttributeError(path.Root("private_key_uuid"), "Conflicting attributes",
				"Set private_key_uuid or a secret, not both: with a private key Coolify logs in with the key and empties the password.")
		}
	} else {
		notAllowed("private_key_uuid", config.PrivateKeyUUID, "sftp")
		required("secret", hasSecret, "secret or secret_wo")
	}

	if storageType != "s3" {
		for name, key := range map[string]types.String{"key": config.Key, "key_wo": config.KeyWO} {
			if !key.IsNull() && !key.IsUnknown() && !usernamePattern.MatchString(key.ValueString()) {
				resp.Diagnostics.AddAttributeError(path.Root(name), "Invalid username",
					"The username of a storage other than s3 must not contain \" or control characters.")
			}
		}
	}
	if !config.Endpoint.IsNull() && !config.Endpoint.IsUnknown() {
		if problem := endpointProblem(config.Endpoint.ValueString(), storageSchemes[storageType]); problem != "" {
			resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Invalid endpoint", problem)
		}
	}
}

// usernamePattern copies the key rule of the types other than s3: rclone reads the username from
// a line of its config file.
var usernamePattern = regexp.MustCompile(`^[^\x00-\x1f\x7f"]+$`)

// endpointProblem copies the checks of an endpoint that need no DNS: a URL with a host, a scheme
// of the type, no username or password (connectionRules()), and no trailing dot on the host
// (SafeWebhookUrl).
func endpointProblem(endpoint string, schemes []string) string {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return "The endpoint must be a URL with a host, e.g. " + schemes[0] + "://host."
	}
	if !slices.Contains(schemes, strings.ToLower(u.Scheme)) {
		return "The endpoint of this type must use the " + strings.Join(schemes, " or ") + " scheme."
	}
	if u.User != nil {
		return "The endpoint must not contain a username or password: set them in key and secret."
	}
	if strings.HasSuffix(u.Hostname(), ".") {
		return "The host of the endpoint must not end with a dot."
	}
	return ""
}

// bucketName copies ValidationPatterns::isValidS3BucketName(): 3 to 63 letters, numbers, dots or
// hyphens, a letter or number at both ends, no "..", ".-" or "-.", not an IPv4 address.
type bucketName struct{}

var bucketPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{1,61}[A-Za-z0-9]$`)

func (bucketName) Description(context.Context) string {
	return "must be a valid S3 bucket name: 3 to 63 letters, numbers, dots or hyphens, a letter or number at both ends, " +
		"no consecutive dots or dot-hyphen pairs, not an IP address"
}

func (v bucketName) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v bucketName) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	name := req.ConfigValue.ValueString()
	addr, err := netip.ParseAddr(name)
	if !bucketPattern.MatchString(name) || strings.Contains(name, "..") || strings.Contains(name, ".-") || strings.Contains(name, "-.") ||
		(err == nil && addr.Is4()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid bucket name", fmt.Sprintf("%q %s.", name, v.Description(ctx)))
	}
}

func (r *s3StorageResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// versionedAttributes need Coolify v4.7: before it, Coolify has only s3 storages and refuses the
// fields type, skip_tls_verification and private_key_uuid (S3StoragesController $allowedFields).
var versionedAttributes = []common.VersionedAttribute{
	{Name: "type", Minimum: "4.7.0", Needs: func(v attr.Value) bool {
		s, ok := v.(types.String)
		return ok && s.ValueString() != "s3"
	}},
	{Name: "skip_tls_verification", Minimum: "4.7.0", Needs: func(v attr.Value) bool {
		b, ok := v.(types.Bool)
		return ok && b.ValueBool()
	}},
	{Name: "private_key_uuid", Minimum: "4.7.0"},
}

// ModifyPlan refuses the attributes that need a newer Coolify (versionedAttributes), and marks
// is_usable as unknown when the endpoint of an sftp storage changes and is_usable is not
// configured: Coolify then forgets the host key and may set it to false.
func (r *s3StorageResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	common.RequireAttributeVersions(ctx, r.client, "coolify_s3_storage", req.Config, versionedAttributes, &resp.Diagnostics)
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return // Create or destroy.
	}
	var plan, state, config s3StorageResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || plan.Type.ValueString() != "sftp" || plan.Endpoint.Equal(state.Endpoint) || !config.IsUsable.IsNull() {
		return
	}
	plan.IsUsable = types.BoolUnknown()
	resp.Diagnostics.Append(resp.Plan.Set(ctx, plan)...)
}

func (r *s3StorageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan s3StorageResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, diags := common.SecretToSend(ctx, req.Config, "key", plan.Key, types.StringNull(), plan.KeyWOVersion, types.Int64Null(), true)
	resp.Diagnostics.Append(diags...)
	secret, diags := common.SecretToSend(ctx, req.Config, "secret", plan.Secret, types.StringNull(), plan.SecretWOVersion, types.Int64Null(), true)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if key == nil {
		resp.Diagnostics.AddAttributeError(path.Root("key"), "Missing key", "Set key or key_wo.")
		return
	}
	storageType := plan.Type.ValueString()
	create := client.CreateS3StorageRequest{
		Name:           plan.Name.ValueString(),
		Description:    plan.Description.ValueStringPointer(),
		Endpoint:       plan.Endpoint.ValueString(),
		Bucket:         plan.Bucket.ValueStringPointer(),
		Region:         plan.Region.ValueStringPointer(),
		Key:            *key,
		Secret:         secret,
		PrivateKeyUUID: plan.PrivateKeyUUID.ValueStringPointer(),
		IsUsable:       common.KnownBoolPointer(plan.IsUsable),
	}
	// Send type and skip_tls_verification only when they are not the default (s3 and false):
	// Coolify before v4.7 refuses both fields (versionedAttributes).
	if storageType != "s3" {
		create.Type = storageType
	} else {
		create.UsePathStyleEndpoint = common.KnownBoolPointer(plan.UsePathStyleEndpoint)
		if plan.SkipTLSVerification.ValueBool() {
			create.SkipTLSVerification = plan.SkipTLSVerification.ValueBoolPointer()
		}
	}
	uuid, err := r.client.CreateS3Storage(ctx, create)
	if err != nil {
		resp.Diagnostics.AddError("Error creating S3 storage", err.Error())
		return
	}
	if uuid == "" {
		resp.Diagnostics.AddError("Error creating S3 storage", "Coolify answered without the uuid of the new storage.")
		return
	}

	// The storage exists now. Save it before the read-back: if that fails, Terraform keeps it
	// (tainted, replaced on the next apply) instead of losing track of it. A state holds no
	// unknown values, so the values that only the read-back knows are null until then.
	plan.UUID = types.StringValue(uuid)
	for _, v := range []*types.Bool{&plan.UsePathStyleEndpoint, &plan.IsUsable} {
		if v.IsUnknown() {
			*v = types.BoolNull()
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	storage, err := r.client.GetS3Storage(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading S3 storage after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, s3StorageToModel(storage, plan))...)
}

func (r *s3StorageResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state s3StorageResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	storage, err := r.client.GetS3Storage(ctx, state.UUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading S3 storage", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, s3StorageToModel(storage, state))...)
}

func (r *s3StorageResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state s3StorageResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, diags := common.SecretToSend(ctx, req.Config, "key", plan.Key, state.Key, plan.KeyWOVersion, state.KeyWOVersion, false)
	resp.Diagnostics.Append(diags...)
	secret, diags := common.SecretToSend(ctx, req.Config, "secret", plan.Secret, state.Secret, plan.SecretWOVersion, state.SecretWOVersion, false)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Send only what changed: Coolify checks a sent endpoint again (DNS included).
	changed := func(p, s attr.Value) bool { return !p.IsUnknown() && !p.IsNull() && !p.Equal(s) }
	update := client.UpdateS3StorageRequest{
		Name:        plan.Name.ValueString(),
		Description: plan.Description.ValueStringPointer(),
		Key:         key,
		Secret:      secret,
	}
	endpointChanged := changed(plan.Endpoint, state.Endpoint)
	if endpointChanged {
		update.Endpoint = plan.Endpoint.ValueStringPointer()
	}
	if changed(plan.Bucket, state.Bucket) {
		update.Bucket = plan.Bucket.ValueStringPointer()
	}
	if changed(plan.Region, state.Region) {
		update.Region = plan.Region.ValueStringPointer()
	}
	if changed(plan.UsePathStyleEndpoint, state.UsePathStyleEndpoint) {
		update.UsePathStyleEndpoint = plan.UsePathStyleEndpoint.ValueBoolPointer()
	}
	if changed(plan.SkipTLSVerification, state.SkipTLSVerification) {
		update.SkipTLSVerification = plan.SkipTLSVerification.ValueBoolPointer()
	}
	if changed(plan.PrivateKeyUUID, state.PrivateKeyUUID) {
		update.PrivateKeyUUID = plan.PrivateKeyUUID.ValueStringPointer()
	}
	// A new sftp host sets is_usable to false: send a configured value again.
	if changed(plan.IsUsable, state.IsUsable) || (endpointChanged && !plan.IsUsable.IsUnknown()) {
		update.IsUsable = plan.IsUsable.ValueBoolPointer()
	}
	uuid := state.UUID.ValueString()
	if err := r.client.UpdateS3Storage(ctx, uuid, update); err != nil {
		resp.Diagnostics.AddError("Error updating S3 storage", err.Error())
		return
	}

	storage, err := r.client.GetS3Storage(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading S3 storage after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, s3StorageToModel(storage, plan))...)
}

func (r *s3StorageResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state s3StorageResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteS3Storage(ctx, state.UUID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting S3 storage", err.Error())
	}
}

func (r *s3StorageResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
}

// s3StorageToModel maps the API answer to the Terraform model. Key and secret are not in the
// answer, so they come from prior (the plan or the state). The other types have a placeholder
// region, which is null here.
func s3StorageToModel(s *client.S3Storage, prior s3StorageResourceModel) s3StorageResourceModel {
	m := s3StorageResourceModel{
		UUID:                 types.StringValue(s.UUID),
		Type:                 types.StringValue(s.Type),
		Name:                 types.StringValue(s.Name),
		Description:          types.StringNull(),
		Endpoint:             types.StringValue(s.Endpoint),
		Bucket:               types.StringNull(),
		Region:               types.StringNull(),
		UsePathStyleEndpoint: types.BoolValue(s.UsePathStyleEndpoint),
		SkipTLSVerification:  types.BoolValue(s.SkipTLSVerification),
		Key:                  prior.Key,
		KeyWO:                types.StringNull(),
		KeyWOVersion:         prior.KeyWOVersion,
		Secret:               prior.Secret,
		SecretWO:             types.StringNull(),
		SecretWOVersion:      prior.SecretWOVersion,
		PrivateKeyUUID:       types.StringNull(),
		IsUsable:             types.BoolValue(s.IsUsable),
	}
	if s.Description != nil {
		m.Description = common.EmptyIsNull(*s.Description)
	}
	if s.Bucket != nil {
		m.Bucket = common.EmptyIsNull(*s.Bucket)
	}
	if s.Region != nil && s.Type == "s3" {
		m.Region = common.EmptyIsNull(*s.Region)
	}
	if s.PrivateKeyUUID != nil {
		m.PrivateKeyUUID = common.EmptyIsNull(*s.PrivateKeyUUID)
	}
	return m
}

var _ resource.ResourceWithMoveState = &s3StorageResource{}

// MoveState takes the S3 storage from the community providers (`moved {}` blocks, docs-src/internal/migration.md).
func (r *s3StorageResource) MoveState(ctx context.Context) []resource.StateMover {
	return common.MoveFrom(
		common.MoveSource{Provider: common.CoolifyTerraformProvider, Type: "coolify_s3_storage", Copy: map[string]string{"uuid": "uuid"}},
	)
}
