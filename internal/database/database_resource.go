package database

import (
	"context"
	"fmt"
	"regexp"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// One implementation serves every database type (coolify_postgresql, coolify_mysql, ...): a
// databaseKind describes the fields of the type. The shared attributes are in database_common.go.

// databaseKind describes a database type of Coolify.
type databaseKind struct {
	name     string          // "postgresql": resource coolify_postgresql, POST /databases/postgresql
	title    string          // "PostgreSQL"
	fields   []databaseField // returned by GET: Optional + Computed
	secrets  []databaseField // never returned: <name>, <name>_wo, <name>_wo_version
	conf     string          // configuration file (base64 in requests, never returned); "" for none
	confFile string          // its name in the container, e.g. postgresql.conf
	public   bool            // has is_public and public_port
}

type databaseField struct {
	name, description string
	validators        []validator.String
}

// The patterns of ValidationPatterns::databaseIdentifierRules and databasePasswordRules, the same
// from v4.5 to v4.7 (app/Support/ValidationPatterns.php#L131-L138 at v4.7.10).
var (
	identifierPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)
	passwordPattern   = regexp.MustCompile(`^[A-Za-z0-9!@#%^*()_+\-=\[\]{}:,.?/~]+$`)
)

func identifier(name, description string) databaseField {
	return databaseField{name, description, []validator.String{common.Trimmed(), stringvalidator.LengthBetween(1, 63),
		stringvalidator.RegexMatches(identifierPattern, "must start with a letter or _ and contain only letters, numbers and _, as Coolify requires")}}
}

// passwordRules are the rules of a database password: 1 to 128 characters of passwordPattern.
func passwordRules() []validator.String {
	return []validator.String{stringvalidator.LengthBetween(1, 128),
		stringvalidator.RegexMatches(passwordPattern, "must contain only letters, numbers and !@#%^*()_+-=[]{}:,.?/~, as Coolify requires")}
}

func password(name, description string) databaseField {
	return databaseField{name: name, description: description + ", 1 to 128 characters: letters, numbers and `!@#%^*()_+-=[]{}:,.?/~`."}
}

var databaseKinds = map[string]databaseKind{
	"postgresql": {
		name: "postgresql", title: "PostgreSQL", conf: "postgres_conf", confFile: "postgresql.conf", public: true,
		fields: []databaseField{
			identifier("postgres_user", "Superuser name. Default: `postgres`. Changing it later does not change the user of an existing database."),
			identifier("postgres_db", "Name of the database that PostgreSQL creates at the first start. Default: `postgres`."),
			{name: "postgres_initdb_args", description: "Extra arguments for `initdb` at the first start, e.g. `--data-checksums`."},
			{name: "postgres_host_auth_method", description: "`POSTGRES_HOST_AUTH_METHOD`, e.g. `scram-sha-256`."},
		},
		secrets: []databaseField{password("postgres_password", "Password of the superuser")},
	},
	"redis": {
		name: "redis", title: "Redis", conf: "redis_conf", confFile: "redis.conf", public: true,
		secrets: []databaseField{password("redis_password", "Password of the `default` user (Coolify keeps it in the env var `REDIS_PASSWORD`)")},
	},
	"keydb": {
		name: "keydb", title: "KeyDB", conf: "keydb_conf", confFile: "keydb.conf", public: true,
		secrets: []databaseField{password("keydb_password", "Password")},
	},
	"dragonfly": {
		name: "dragonfly", title: "Dragonfly", public: true,
		secrets: []databaseField{password("dragonfly_password", "Password")},
	},
	"mysql": {
		name: "mysql", title: "MySQL", conf: "mysql_conf", confFile: "my.cnf", public: true,
		fields: []databaseField{
			identifier("mysql_user", "Name of the normal user that MySQL creates at the first start."),
			identifier("mysql_database", "Name of the database that MySQL creates at the first start."),
		},
		secrets: []databaseField{password("mysql_root_password", "Password of `root`"), password("mysql_password", "Password of `mysql_user`")},
	},
	"mariadb": {
		name: "mariadb", title: "MariaDB", conf: "mariadb_conf", confFile: "my.cnf", public: true,
		fields: []databaseField{
			identifier("mariadb_user", "Name of the normal user that MariaDB creates at the first start."),
			identifier("mariadb_database", "Name of the database that MariaDB creates at the first start."),
		},
		secrets: []databaseField{password("mariadb_root_password", "Password of `root`"), password("mariadb_password", "Password of `mariadb_user`")},
	},
	"mongodb": {
		name: "mongodb", title: "MongoDB", conf: "mongo_conf", confFile: "mongod.conf", public: true,
		fields: []databaseField{
			identifier("mongo_initdb_root_username", "Name of the root user that MongoDB creates at the first start."),
			identifier("mongo_initdb_database", "Name of the database that MongoDB creates at the first start."),
		},
		secrets: []databaseField{password("mongo_initdb_root_password", "Password of the root user")},
	},
	"clickhouse": {
		name: "clickhouse", title: "ClickHouse", public: true,
		fields:  []databaseField{identifier("clickhouse_admin_user", "Name of the admin user.")},
		secrets: []databaseField{password("clickhouse_admin_password", "Password of the admin user")},
	},
	"sqlite": {
		name: "sqlite", title: "SQLite",
		fields: []databaseField{{
			name:        "sqlite_databases",
			description: "Database files, comma separated, e.g. `app.db,cache.db`: letters, numbers and `. _ -`, up to 255 characters.",
			validators: []validator.String{stringvalidator.LengthAtMost(255), stringvalidator.RegexMatches(
				regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(,[A-Za-z0-9][A-Za-z0-9._-]*)*$`), "must be file names separated by commas")},
		}},
	},
}

func newDatabaseResource(name string) func() resource.Resource {
	return func() resource.Resource { return &databaseResource{kind: databaseKinds[name]} }
}

// NewPostgresqlResource and the others return the database resources.
var (
	NewPostgresqlResource = newDatabaseResource("postgresql")
	NewRedisResource      = newDatabaseResource("redis")
	NewKeydbResource      = newDatabaseResource("keydb")
	NewDragonflyResource  = newDatabaseResource("dragonfly")
	NewMysqlResource      = newDatabaseResource("mysql")
	NewMariadbResource    = newDatabaseResource("mariadb")
	NewMongodbResource    = newDatabaseResource("mongodb")
	NewClickhouseResource = newDatabaseResource("clickhouse")
	NewSqliteResource     = newDatabaseResource("sqlite")
)

var (
	_ resource.Resource                   = &databaseResource{}
	_ resource.ResourceWithConfigure      = &databaseResource{}
	_ resource.ResourceWithImportState    = &databaseResource{}
	_ resource.ResourceWithValidateConfig = &databaseResource{}
	_ resource.ResourceWithModifyPlan     = &databaseResource{}
)

func (r *databaseResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	common.RequireAttributeVersions(ctx, r.client, "coolify_"+r.kind.name, req.Config,
		[]common.VersionedAttribute{common.DeleteBackupsVersion}, &resp.Diagnostics)
}

type databaseResource struct {
	kind   databaseKind
	client *client.Client
}

func (r *databaseResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind.name
}

func (r *databaseResource) schema() schema.Schema {
	k := r.kind
	attrs := databaseAttributes(k.title + " database")
	if !k.public { // SQLite: no port, so no connection URLs either
		for _, name := range []string{"is_public", "public_port", "public_port_timeout", "internal_db_url", "external_db_url"} {
			delete(attrs, name)
		}
	}
	for _, f := range k.fields {
		attrs[f.name] = common.ComputedString(f.description, f.validators...)
	}
	for _, s := range k.secrets {
		for name, attribute := range secretAttributes(s.name, s.description) {
			attrs[name] = attribute
		}
	}
	if k.conf != "" {
		attrs[k.conf] = schema.StringAttribute{
			MarkdownDescription: "Content of `" + k.confFile + "` that Coolify mounts. Coolify returns it only to tokens with `read:sensitive`, " +
				"so a change made outside Terraform does not show in the plan.",
			Optional: true,
		}
	}
	return schema.Schema{
		MarkdownDescription: "A " + k.title + " database in Coolify. Creating or changing it does not start or restart it: do that in the Coolify UI or with the API. " +
			"Deleting it removes its container (and what the `delete_*` attributes say) from the server in the background; by default the " +
			"volumes with the data stay.",
		Attributes: attrs,
	}
}

func (r *databaseResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema()
}

// attrTypes are the types of the attributes, for building a state value.
func (r *databaseResource) attrTypes() map[string]attr.Type {
	out := map[string]attr.Type{}
	for name, attribute := range r.schema().Attributes {
		out[name] = attribute.GetType()
	}
	return out
}

func (r *databaseResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	if !r.kind.public {
		return
	}
	var isPublic types.Bool
	var port types.Int64
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("is_public"), &isPublic)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("public_port"), &port)...)
	validatePublic(isPublic, port, &resp.Diagnostics)
}

func (r *databaseResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// databaseCommon reads the attributes that every database type has.
func databaseCommon(v common.Values) databaseModel {
	m := databaseModel{
		UUID: v.Str("uuid"), ProjectUUID: v.Str("project_uuid"), EnvironmentUUID: v.Str("environment_uuid"),
		ServerUUID: v.Str("server_uuid"), DestinationUUID: v.Str("destination_uuid"), Name: v.Str("name"),
		Description: v.Str("description"), Image: v.Str("image"), PublicPort: v.Int64("public_port"), PortTimeout: v.Int64("public_port_timeout"),
		Limits: types.ObjectNull(common.LimitsAttrTypes), Tags: types.SetNull(types.StringType),
	}
	m.IsPublic = v.Bool("is_public")
	if x, ok := v["limits"].(types.Object); ok {
		m.Limits = x
	}
	if x, ok := v["tags"].(types.Set); ok {
		m.Tags = x
	}
	return m
}

// typeFields returns the fields of the type to send; state is empty on create.
func (r *databaseResource) typeFields(ctx context.Context, config tfsdk.Config, plan, state common.Values, creating bool, diags *diag.Diagnostics) map[string]any {
	out := map[string]any{}
	for _, f := range r.kind.fields {
		if v := common.KnownStringPointer(plan.Str(f.name)); v != nil {
			out[f.name] = *v
		}
	}
	for _, s := range r.kind.secrets {
		planned := plan.Str(s.name)
		if planned.IsUnknown() { // not configured: Coolify keeps (or on create generates) it
			planned = types.StringNull()
		}
		v, d := common.SecretToSend(ctx, config, s.name, planned, state.Str(s.name), plan.Int64(s.name+"_wo_version"), state.Int64(s.name+"_wo_version"), creating)
		diags.Append(d...)
		if v != nil {
			out[s.name] = *v
		}
	}
	if r.kind.conf != "" {
		if v := configToSend(plan.Str(r.kind.conf), state.Str(r.kind.conf), creating); v != nil {
			out[r.kind.conf] = *v
		}
	}
	return out
}

// stateFrom maps the GET answer to the state. The placement, the secrets and the configuration
// file are not in the answer, so they come from prior (the plan or the state).
func (r *databaseResource) stateFrom(ctx context.Context, db *client.Database, prior common.Values, diags *diag.Diagnostics) types.Object {
	c := databaseState(ctx, db, databaseCommon(prior), diags)
	m := map[string]attr.Value{
		"uuid": c.UUID, "project_uuid": c.ProjectUUID, "environment_uuid": c.EnvironmentUUID, "server_uuid": c.ServerUUID,
		"destination_uuid": c.DestinationUUID, "name": c.Name, "description": c.Description, "image": c.Image, "limits": c.Limits,
		"tags": c.Tags,
	}
	settingsState(db, m)
	if r.kind.public {
		m["is_public"], m["public_port"], m["public_port_timeout"] = c.IsPublic, c.PublicPort, c.PortTimeout
	} else {
		delete(m, "internal_db_url")
		delete(m, "external_db_url")
	}
	for name, v := range common.DeleteOptionsState(prior, false) {
		m[name] = v
	}
	for _, f := range r.kind.fields {
		m[f.name] = types.StringNull()
		if v, ok := db.Extra[f.name]; ok && v != nil {
			m[f.name] = types.StringValue(fmt.Sprint(v))
		}
	}
	for _, s := range r.kind.secrets {
		m[s.name], m[s.name+"_wo"], m[s.name+"_wo_version"] = secretState(db, s.name, prior), types.StringNull(), prior.Int64(s.name+"_wo_version")
	}
	if r.kind.conf != "" {
		m[r.kind.conf] = prior.Str(r.kind.conf)
	}
	obj, d := types.ObjectValue(r.attrTypes(), m)
	diags.Append(d...)
	return obj
}

func (r *databaseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	title := r.kind.title + " database"
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	shared := databaseCommon(plan)
	fields := databaseFields(ctx, shared, nil, &resp.Diagnostics)
	typeFields := r.typeFields(ctx, req.Config, plan, common.Values{}, true, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	uuid, err := r.client.CreateDatabase(ctx, r.kind.name, client.CreateDatabaseRequest{
		Placement:      common.PlacementFrom(ctx, shared.ProjectUUID, shared.EnvironmentUUID, shared.ServerUUID, shared.DestinationUUID, shared.Tags, &resp.Diagnostics),
		DatabaseFields: fields,
		TypeFields:     typeFields,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating "+title, err.Error())
		return
	}
	if uuid == "" {
		resp.Diagnostics.AddError("Error creating "+title, "Coolify answered without the uuid of the new database.")
		return
	}

	// The database exists now. Save it before the read-back: if that fails, Terraform keeps it
	// (tainted, replaced on the next apply) instead of losing track of it. A state holds no unknown
	// values, so the values that only the read-back knows are null until then.
	attrTypes := r.attrTypes()
	saved := map[string]attr.Value{}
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

	// The create does not take these settings: set them with a PATCH.
	if settings, ok := settingsToSend(plan, common.Values{}); ok {
		if err := r.client.UpdateDatabase(ctx, uuid, client.UpdateDatabaseRequest{DatabaseSettings: settings}); err != nil {
			resp.Diagnostics.AddError("Error setting the update-only settings of the new "+title, err.Error())
			return
		}
	}

	db, err := r.client.GetDatabase(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+title+" after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, r.stateFrom(ctx, db, plan, &resp.Diagnostics))...)
}

func (r *databaseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	db, err := r.client.GetDatabase(ctx, state.Str("uuid").ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.kind.title+" database", err.Error())
		return
	}
	state["tags"] = common.ReadTags(ctx, r.client, common.ResourcePath("database", db.UUID), &resp.Diagnostics)
	obj := r.stateFrom(ctx, db, state, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	}
}

func (r *databaseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	title := r.kind.title + " database"
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	stateCommon := databaseCommon(state)
	fields := databaseFields(ctx, databaseCommon(plan), &stateCommon, &resp.Diagnostics)
	typeFields := r.typeFields(ctx, req.Config, plan, state, false, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	uuid := state.Str("uuid").ValueString()
	planCommon := databaseCommon(plan)
	project, environment := common.Move(ctx, func(ctx context.Context, environmentUUID string) (*client.Moved, error) {
		return r.client.MoveDatabase(ctx, uuid, environmentUUID)
	}, planCommon.ProjectUUID, planCommon.EnvironmentUUID, stateCommon.ProjectUUID, stateCommon.EnvironmentUUID, &resp.Diagnostics)
	plan["project_uuid"], plan["environment_uuid"] = project, environment
	// The response state starts as the prior state, which Terraform keeps on an error: it gets the
	// placement after the move, so a later error does not move the database again.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_uuid"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("environment_uuid"), environment)...)
	if resp.Diagnostics.HasError() {
		return
	}
	settings, _ := settingsToSend(plan, state)
	if err := r.client.UpdateDatabase(ctx, uuid, client.UpdateDatabaseRequest{DatabaseFields: fields, DatabaseSettings: settings, TypeFields: typeFields}); err != nil {
		resp.Diagnostics.AddError("Error updating "+title, err.Error())
		return
	}
	if !databaseCommon(plan).Tags.Equal(stateCommon.Tags) {
		if common.SyncTags(ctx, r.client, common.ResourcePath("database", uuid), databaseCommon(plan).Tags, &resp.Diagnostics); resp.Diagnostics.HasError() {
			return
		}
	}
	db, err := r.client.GetDatabase(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+title+" after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, r.stateFrom(ctx, db, plan, &resp.Diagnostics))...)
}

func (r *databaseResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var uuid types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("uuid"), &uuid)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := common.ValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteDatabase(ctx, uuid.ValueString(), common.DeleteOptionsFrom(state)); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting "+r.kind.title+" database", err.Error())
	}
}

// ImportState takes "<project_uuid>/<environment_uuid>/<server_uuid>/<database_uuid>".
func (r *databaseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	common.ImportPlacement(ctx, req, resp, "database")
}

var _ resource.ResourceWithMoveState = &databaseResource{}

// MoveState takes the database from the community providers (`moved {}` blocks, docs-src/internal/migration.md).
func (r *databaseResource) MoveState(ctx context.Context) []resource.StateMover {
	placement := map[string]string{"uuid": "uuid", "project_uuid": "project_uuid", "environment_uuid": "environment_uuid", "server_uuid": "server_uuid"}
	destination := map[string]string{"destination_uuid": "destination_uuid"}
	sources := []common.MoveSource{
		{Provider: common.CoolifyTerraformProvider, Type: "coolify_database_" + r.kind.name, Copy: placement, Optional: destination},
	}
	if r.kind.name == "postgresql" || r.kind.name == "mysql" { // SierraJC has only these two
		sources = append(sources, common.MoveSource{Provider: common.SierraJCProvider, Type: "coolify_" + r.kind.name + "_database", Copy: placement, Optional: destination})
	}
	return common.MoveFrom(sources...)
}
