package storage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// One implementation serves the storages of applications, databases and services: a persistent
// volume (type "persistent") or a file mount (type "file": a file, a directory or a file of the
// server), as in the API.

// storageKind describes the storages of one parent kind.
type storageKind struct {
	name   string // "application_storage": resource coolify_application_storage
	title  string // "application"
	parent string // attribute with the parent's uuid
	list   string // path of the list, with %s for the parent's uuid
	// dir is the configuration directory: a parent's resource directory is <dir>/<parent uuid>.
	dir string
	// service: the storage belongs to a container of the service (resource_uuid), and only file
	// mounts can be managed: Coolify makes every persistent volume of a service read-only, so the
	// API cannot change or delete one (LocalPersistentVolume::shouldBeReadOnlyInUI).
	service bool
	app     bool // is_preview_suffix_enabled (preview deployments are an application feature)
}

var storageKinds = map[string]storageKind{
	"application_storage": {name: "application_storage", title: "application", parent: "application_uuid",
		list: "/applications/%s/storages", dir: "/data/coolify/applications", app: true},
	"database_storage": {name: "database_storage", title: "database", parent: "database_uuid",
		list: "/databases/%s/storages", dir: "/data/coolify/databases"},
	"service_storage": {name: "service_storage", title: "service", parent: "service_uuid",
		list: "/services/%s/storages", dir: "/data/coolify/services", service: true},
}

func newStorageResource(name string) func() resource.Resource {
	return func() resource.Resource { return &storageResource{kind: storageKinds[name]} }
}

// NewApplicationStorageResource and the others return the storage resources.
var (
	NewApplicationStorageResource = newStorageResource("application_storage")
	NewDatabaseStorageResource    = newStorageResource("database_storage")
	NewServiceStorageResource     = newStorageResource("service_storage")
)

const (
	typePersistent = "persistent"
	typeFile       = "file"
)

// ValidationPatterns::VOLUME_NAME_PATTERN.
var volumeNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

// shellUnsafe are the strings that validateShellSafePath refuses in paths, plus the backslash and
// the null byte that the path helpers refuse.
var shellUnsafe = []string{"`", "$(", "${", "|", "&", ";", "\n", "\r", "\t", ">", "<", "\\", "\x00"}

// pathProblem says why Coolify would refuse or change the path, or returns "". Coolify refuses
// shell characters, "~", "." and ".." segments, and stores the path normalized ("//" and a final
// "/" removed), so only the normalized form settles.
func pathProblem(p string) string {
	for _, s := range shellUnsafe {
		if strings.Contains(p, s) {
			return fmt.Sprintf("must not contain %q, because Coolify refuses shell characters in paths", s)
		}
	}
	if strings.HasPrefix(p, "~") {
		return "must not start with ~: use an absolute path"
	}
	for _, segment := range strings.Split(strings.TrimPrefix(p, "/"), "/") {
		switch segment {
		case "":
			return `must not be "/", contain "//" or end with "/", because Coolify stores the path without them`
		case ".", "..":
			return `must not contain "." or ".." segments`
		}
	}
	return ""
}

// pathValidator checks a path with pathProblem.
type pathValidator struct{}

func (pathValidator) Description(context.Context) string {
	return "a path without shell characters, ~, . or .. segments, // or a final /"
}

func (v pathValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (pathValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if problem := pathProblem(req.ConfigValue.ValueString()); problem != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid path", fmt.Sprintf("%q %s.", req.ConfigValue.ValueString(), problem))
	}
}

var (
	_ resource.Resource                   = &storageResource{}
	_ resource.ResourceWithConfigure      = &storageResource{}
	_ resource.ResourceWithImportState    = &storageResource{}
	_ resource.ResourceWithValidateConfig = &storageResource{}
)

type storageResource struct {
	kind   storageKind
	client *client.Client
}

func (r *storageResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind.name
}

// createOnly is a bool that the update endpoint does not take, false by default (as in Coolify), so
// removing it from the configuration plans false again.
func createOnly(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		MarkdownDescription: description, Optional: true, Computed: true, Default: booldefault.StaticBool(false),
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
	}
}

func (r *storageResource) schema() schema.Schema {
	k := r.kind
	allowed := []string{typePersistent, typeFile}
	typeDescription := "`persistent` (a Docker volume) or `file` (a file or directory of the server, mounted in the container). " +
		"Changing it creates a new storage."
	if k.service {
		allowed = []string{typeFile}
		typeDescription = "`file` (a file or directory of the server, mounted in the container). Coolify makes every persistent volume " +
			"of a service read-only (the Compose file defines them), so the API cannot change or delete one: add volumes to the " +
			"service's Compose file instead."
	}
	resourceDir := "`" + k.dir + "/<" + k.parent + ">`"
	attrs := map[string]schema.Attribute{
		"uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the storage, set by Coolify.",
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		k.parent: schema.StringAttribute{
			MarkdownDescription: "UUID of the " + k.title + ". Changing it creates a new storage.",
			Required:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"type": schema.StringAttribute{
			MarkdownDescription: "Type of the storage: " + typeDescription,
			Required:            true,
			Validators:          []validator.String{stringvalidator.OneOf(allowed...)},
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"name": schema.StringAttribute{
			MarkdownDescription: "Name of the volume (`persistent` only, required there): letters, numbers, `.`, `_` and `-`, starting with a " +
				"letter or number. Coolify names the Docker volume `<" + k.parent + ">-<name>`. A new name is a new, empty Docker volume " +
				"after the next deployment.",
			Optional:   true,
			Validators: []validator.String{common.NotZero(), stringvalidator.RegexMatches(volumeNamePattern, "must contain only letters, numbers, ., _ and -, and start with a letter or number")},
		},
		"mount_path": schema.StringAttribute{
			MarkdownDescription: "Absolute path in the container, e.g. `/data`.",
			Required:            true,
			Validators: []validator.String{common.Trimmed(),
				stringvalidator.RegexMatches(regexp.MustCompile(`^/`), "must be an absolute path, because Coolify adds a leading /")},
		},
		"fs_path": schema.StringAttribute{
			MarkdownDescription: "Path on the server (`file` only). A relative path is in the resource directory " + resourceDir +
				"; an absolute path can be anywhere, but outside the resource directory it needs a token with the `deploy` permission. " +
				"Required for directories and host files (absolute there). Default for a file: the resource directory plus `mount_path`. " +
				"Changing it creates a new storage.",
			Optional:      true,
			Computed:      true,
			Validators:    []validator.String{pathValidator{}},
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), r.fsPathReplace()},
		},
		"is_directory": createOnly("Mount a directory of the server (`file` only; needs `fs_path`). Coolify creates it. Default: `false`. " +
			"Changing it creates a new storage."),
		"is_host_file": createOnly("Mount a file that exists on the server (`file` only; needs an absolute `fs_path`). Coolify never writes or " +
			"deletes it. Default: `false`. Changing it creates a new storage."),
		"content": schema.StringAttribute{
			MarkdownDescription: "Content of the file (a `file` that is not a directory or host file). Without content Coolify writes an " +
				"empty file. Setting or changing it needs a token with the `deploy` permission, because Coolify writes the file on the " +
				"server at once. Coolify removes whitespace at the start and end. Terraform stores it in the state; use `content_wo` to " +
				"keep it out. Coolify returns the content only to tokens with `read:sensitive`, so a change made outside Terraform does " +
				"not show in the plan.",
			Optional:   true,
			Sensitive:  true,
			Validators: []validator.String{stringvalidator.LengthAtLeast(1), stringvalidator.ConflictsWith(path.MatchRoot("content_wo"))},
		},
		"content_wo": schema.StringAttribute{
			MarkdownDescription: "Like `content`, but write-only: Terraform never stores it. Needs `content_wo_version`; change the version " +
				"to send a new content.",
			Optional:   true,
			Sensitive:  true,
			WriteOnly:  true,
			Validators: []validator.String{stringvalidator.LengthAtLeast(1), stringvalidator.AlsoRequires(path.MatchRoot("content_wo_version"))},
		},
		"content_wo_version": schema.Int64Attribute{
			MarkdownDescription: "Any number that you change together with `content_wo`: a new version sends the content.",
			Optional:            true,
			Validators:          []validator.Int64{int64validator.AlsoRequires(path.MatchRoot("content_wo"))},
		},
	}
	if k.service {
		attrs["resource_uuid"] = schema.StringAttribute{
			MarkdownDescription: "UUID of the container in the service that gets the storage: an `applications` or `databases` entry " +
				"of `coolify_service`. Changing it creates a new storage.",
			Required:      true,
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		}
	}
	if k.app {
		attrs["is_preview_suffix_enabled"] = schema.BoolAttribute{
			MarkdownDescription: "Preview deployments (pull requests) get their own copy, with `-pr-<number>` added to the volume name " +
				"or path. Default: `true`.",
			Optional:      true,
			Computed:      true,
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		}
	}
	return schema.Schema{
		MarkdownDescription: "A storage of " + map[bool]string{true: "an ", false: "a "}[k.app] + k.title + " in Coolify: a persistent volume or a file mount. Changing it does not " +
			"restart anything: redeploy in Coolify to use it. Coolify cannot delete a storage that has a backup schedule.",
		Attributes: attrs,
	}
}

const fsPathReplaceDescription = "If the value of this attribute changes (other than to the same path in its relative or absolute form), " +
	"Terraform will destroy and recreate the resource."

// fsPathReplace replaces the storage when fs_path changes, but not for the same path in the other
// form: after an import the state has the absolute path of a relative one in the configuration.
func (r *storageResource) fsPathReplace() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
		var parent types.String
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(r.kind.parent), &parent)...)
		resp.RequiresReplace = r.absolutePath(req.StateValue, parent) != r.absolutePath(req.PlanValue, parent)
	}, fsPathReplaceDescription, fsPathReplaceDescription)
}

// absolutePath returns the path on the server of fs_path: a relative one is in the resource directory.
func (r *storageResource) absolutePath(fsPath, parent types.String) string {
	if p := fsPath.ValueString(); strings.HasPrefix(p, "/") {
		return p
	}
	return r.kind.dir + "/" + parent.ValueString() + "/" + fsPath.ValueString()
}

func (r *storageResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema()
}

func (r *storageResource) attrTypes() map[string]attr.Type {
	out := map[string]attr.Type{}
	for name, attribute := range r.schema().Attributes {
		out[name] = attribute.GetType()
	}
	return out
}

// ValidateConfig copies the type rules of create_storage: a persistent volume has only a name and
// a mount path; a directory or host file needs fs_path and has no content.
func (r *storageResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	config := common.ValuesFrom(ctx, req.Config.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	typ := config.Str("type")
	if typ.IsUnknown() || typ.IsNull() {
		return
	}
	set := func(name string) bool { v, ok := config[name]; return ok && !v.IsNull() }
	refuse := func(name, why string) {
		if set(name) {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Invalid attribute for this storage", fmt.Sprintf("%s %s.", name, why))
		}
	}
	if typ.ValueString() == typePersistent {
		if !set("name") {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Missing name", "A persistent storage needs a name.")
		}
		for _, name := range []string{"fs_path", "is_directory", "is_host_file", "content", "content_wo", "content_wo_version"} {
			refuse(name, "is only for type file")
		}
		return
	}
	refuse("name", "is only for type persistent")
	if mount := config.Str("mount_path"); !mount.IsUnknown() && !mount.IsNull() {
		if problem := pathProblem(mount.ValueString()); problem != "" {
			resp.Diagnostics.AddAttributeError(path.Root("mount_path"), "Invalid path", fmt.Sprintf("%q %s.", mount.ValueString(), problem))
		}
	}
	directory, hostFile := config.Bool("is_directory"), config.Bool("is_host_file")
	if directory.ValueBool() && hostFile.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("is_host_file"), "Invalid attribute combination", "A host file cannot also be a directory.")
	}
	if directory.ValueBool() || hostFile.ValueBool() {
		if !set("fs_path") {
			resp.Diagnostics.AddAttributeError(path.Root("fs_path"), "Missing fs_path", "A directory or host file needs fs_path.")
		}
		refuse("content", "is only for files that Coolify writes, not for a directory or host file")
		refuse("content_wo", "is only for files that Coolify writes, not for a directory or host file")
	}
	if fs := config.Str("fs_path"); hostFile.ValueBool() && !fs.IsUnknown() && !fs.IsNull() && !strings.HasPrefix(fs.ValueString(), "/") {
		resp.Diagnostics.AddAttributeError(path.Root("fs_path"), "Invalid path", "The fs_path of a host file must be absolute.")
	}
}

func (r *storageResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *storageResource) listPath(v common.Values) string {
	return fmt.Sprintf(r.kind.list, url.PathEscape(v.Str(r.kind.parent).ValueString()))
}

// volumePrefix is what create_storage puts before the name of a persistent volume.
func (r *storageResource) volumePrefix(v common.Values) string {
	return v.Str(r.kind.parent).ValueString() + "-"
}

// nameTaken explains Coolify's 500 to a persistent volume whose name the parent has already:
// Coolify does not check the name, its unique index refuses it. It returns "" for other errors.
func (r *storageResource) nameTaken(ctx context.Context, plan common.Values, err error) string {
	var apiErr *client.APIError
	if plan.Str("type").ValueString() != typePersistent || !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusInternalServerError {
		return ""
	}
	list, err := r.client.ListStorages(ctx, r.listPath(plan))
	if err != nil {
		return ""
	}
	name := plan.Str("name").ValueString()
	for _, s := range list.Persistent {
		if s.Name != nil && *s.Name == r.volumePrefix(plan)+name {
			return common.AlreadyExists("A volume named "+name, plan.Str(r.kind.parent).ValueString()+"/"+s.UUID)
		}
	}
	return ""
}

// isPlainFile reports whether the storage is a file that Coolify writes (it can have content).
func isPlainFile(v common.Values) bool {
	return v.Str("type").ValueString() == typeFile && !v.Bool("is_directory").ValueBool() && !v.Bool("is_host_file").ValueBool()
}

// content returns the content to send: the configured one (or the write-only one when its version
// changed), "" (Coolify stores null) when it was removed, or nil to keep it.
func content(ctx context.Context, config tfsdk.Config, plan, state common.Values, creating bool, diags *diag.Diagnostics) *string {
	if !isPlainFile(plan) {
		return nil
	}
	value, d := common.SecretToSend(ctx, config, "content", plan.Str("content"), state.Str("content"),
		plan.Int64("content_wo_version"), state.Int64("content_wo_version"), creating)
	diags.Append(d...)
	if value == nil && !creating && plan.Str("content").IsNull() && plan.Int64("content_wo_version").IsNull() &&
		(!state.Str("content").IsNull() || !state.Int64("content_wo_version").IsNull()) {
		empty := ""
		return &empty
	}
	return value
}

// find returns the storage of prior and its type, or nil when it is gone.
func (r *storageResource) find(ctx context.Context, prior common.Values) (*client.Storage, string, error) {
	storages, err := r.client.ListStorages(ctx, r.listPath(prior))
	if err != nil {
		return nil, "", err
	}
	uuid := prior.Str("uuid").ValueString()
	for _, s := range storages.Persistent {
		if s.UUID == uuid {
			return &s, typePersistent, nil
		}
	}
	for _, s := range storages.File {
		if s.UUID == uuid {
			return &s, typeFile, nil
		}
	}
	return nil, "", nil
}

// stateFrom maps the storage in the list to the state. The parent and the content are not in the
// answer, so they come from prior.
func (r *storageResource) stateFrom(s *client.Storage, typ string, prior common.Values, diags *diag.Diagnostics) types.Object {
	m := map[string]attr.Value{
		"uuid":               types.StringValue(s.UUID),
		r.kind.parent:        prior.Str(r.kind.parent),
		"type":               types.StringValue(typ),
		"name":               types.StringNull(),
		"mount_path":         types.StringValue(s.MountPath),
		"fs_path":            types.StringNull(),
		"is_directory":       types.BoolValue(s.IsDirectory),
		"is_host_file":       types.BoolValue(s.IsHostFile),
		"content":            prior.Str("content"),
		"content_wo":         types.StringNull(),
		"content_wo_version": prior.Int64("content_wo_version"),
	}
	if r.kind.service {
		m["resource_uuid"] = types.StringValue(s.ResourceUUID)
	}
	if r.kind.app {
		m["is_preview_suffix_enabled"] = types.BoolValue(s.IsPreviewSuffixEnabled == nil || *s.IsPreviewSuffixEnabled)
	}
	if typ == typePersistent {
		if s.Name != nil {
			m["name"] = types.StringValue(strings.TrimPrefix(*s.Name, r.volumePrefix(prior)))
		}
		m["content"], m["content_wo_version"] = types.StringNull(), types.Int64Null()
	} else if s.FsPath != nil {
		m["fs_path"] = types.StringValue(*s.FsPath)
		// Coolify stores a relative path in the resource directory: keep the configured form.
		if p := prior.Str("fs_path"); !p.IsNull() && !p.IsUnknown() && *s.FsPath == r.absolutePath(p, prior.Str(r.kind.parent)) {
			m["fs_path"] = p
		}
	}
	obj, d := types.ObjectValue(r.attrTypes(), m)
	diags.Append(d...)
	return obj
}

// readBack finds the storage after a create or an update and returns its state.
func (r *storageResource) readBack(ctx context.Context, prior common.Values, diags *diag.Diagnostics) (types.Object, *client.Storage) {
	s, typ, err := r.find(ctx, prior)
	if err == nil && s == nil {
		err = fmt.Errorf("the storage %s is not in the list of Coolify", prior.Str("uuid").ValueString())
	}
	if err != nil {
		diags.AddError("Error reading storage", err.Error())
		return types.Object{}, nil
	}
	return r.stateFrom(s, typ, prior, diags), s
}

func (r *storageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	body := client.CreateStorageRequest{
		Type:      plan.Str("type").ValueString(),
		Name:      common.KnownStringPointer(plan.Str("name")),
		MountPath: plan.Str("mount_path").ValueString(),
		Content:   content(ctx, req.Config, plan, common.Values{}, true, &resp.Diagnostics),
	}
	if body.Type == typeFile {
		body.IsDirectory = common.KnownBoolPointer(plan.Bool("is_directory"))
		body.IsHostFile = common.KnownBoolPointer(plan.Bool("is_host_file"))
		body.FsPath = common.KnownStringPointer(plan.Str("fs_path"))
	}
	if resp.Diagnostics.HasError() {
		return
	}
	var request any = body
	if r.kind.service {
		request = client.CreateServiceStorageRequest{CreateStorageRequest: body, ResourceUUID: plan.Str("resource_uuid").ValueString()}
	}
	uuid, err := r.client.CreateStorage(ctx, r.listPath(plan), request)
	if err != nil {
		resp.Diagnostics.AddError("Error creating storage", err.Error()+r.nameTaken(ctx, plan, err))
		return
	}

	// The storage exists now. Save it before the read-back: if that fails, Terraform keeps it
	// (tainted, replaced on the next apply) instead of losing track of it.
	attrTypes := r.attrTypes()
	saved := common.Values{}
	for name, v := range plan {
		saved[name] = v
		if !common.FullyKnown(v) {
			saved[name] = common.NullValue(ctx, attrTypes[name])
		}
	}
	saved["uuid"] = types.StringValue(uuid)
	obj, d := types.ObjectValue(attrTypes, saved)
	resp.Diagnostics.Append(d...)
	resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	if resp.Diagnostics.HasError() {
		return
	}

	obj, s := r.readBack(ctx, saved, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// Create does not take is_preview_suffix_enabled: set it with an update.
	if want := plan.Bool("is_preview_suffix_enabled"); r.kind.app && !want.IsUnknown() && !want.IsNull() &&
		want.ValueBool() != (s.IsPreviewSuffixEnabled == nil || *s.IsPreviewSuffixEnabled) {
		update := client.UpdateStorageRequest{UUID: uuid, Type: body.Type, IsPreviewSuffixEnabled: want.ValueBoolPointer()}
		if err := r.client.UpdateStorage(ctx, r.listPath(plan), update); err != nil {
			resp.Diagnostics.AddError("Error updating storage after create", err.Error())
			return
		}
		if obj, _ = r.readBack(ctx, saved, &resp.Diagnostics); resp.Diagnostics.HasError() {
			return
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
}

func (r *storageResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	s, typ, err := r.find(ctx, state)
	if client.IsNotFound(err) || (err == nil && s == nil) {
		resp.State.RemoveResource(ctx) // The storage or its parent was deleted outside Terraform.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading storage", err.Error())
		return
	}
	obj := r.stateFrom(s, typ, state, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	}
}

func (r *storageResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	body := client.UpdateStorageRequest{
		UUID:    state.Str("uuid").ValueString(),
		Type:    state.Str("type").ValueString(),
		Content: content(ctx, req.Config, plan, state, false, &resp.Diagnostics),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	// Send only what changed: update stores a name as sent, without the uuid that create puts
	// before it, so the provider adds it.
	if name := plan.Str("name"); !name.IsNull() && !name.Equal(state.Str("name")) {
		volume := r.volumePrefix(state) + name.ValueString()
		body.Name = &volume
	}
	if mount := plan.Str("mount_path"); !mount.Equal(state.Str("mount_path")) {
		body.MountPath = mount.ValueStringPointer()
	}
	if suffix := plan.Bool("is_preview_suffix_enabled"); r.kind.app && !suffix.IsUnknown() && !suffix.Equal(state.Bool("is_preview_suffix_enabled")) {
		body.IsPreviewSuffixEnabled = suffix.ValueBoolPointer()
	}
	if err := r.client.UpdateStorage(ctx, r.listPath(state), body); err != nil {
		resp.Diagnostics.AddError("Error updating storage", err.Error())
		return
	}
	plan["uuid"] = state["uuid"]
	if !common.FullyKnown(plan["fs_path"]) {
		plan["fs_path"] = state["fs_path"]
	}
	obj, _ := r.readBack(ctx, plan, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	}
}

func (r *storageResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	target := r.listPath(state) + "/" + url.PathEscape(state.Str("uuid").ValueString())
	if err := r.client.DeleteStorage(ctx, target); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting storage", err.Error())
	}
}

// ImportState takes "<parent uuid>/<storage uuid>".
func (r *storageResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 2 || common.ContainsEmpty(parts) {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected <%s>/<uuid>, got %q.", r.kind.parent, req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(r.kind.parent), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("uuid"), parts[1])...)
}

var _ resource.ResourceWithMoveState = &storageResource{}

// MoveState takes the storage from the community providers (`moved {}` blocks, docs-src/internal/migration.md).
func (r *storageResource) MoveState(ctx context.Context) []resource.StateMover {
	src := common.MoveSource{
		Provider: common.CoolifyTerraformProvider, Type: "coolify_storage", When: r.kind.parent,
		Copy: map[string]string{"uuid": "uuid", r.kind.parent: r.kind.parent},
	}
	if r.kind.service {
		src.Copy["resource_uuid"] = "resource_uuid"
	}
	return common.MoveFrom(src)
}
