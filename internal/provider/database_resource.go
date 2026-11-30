package provider

import (
	"context"
	"fmt"
	"regexp"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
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

func identifier(name, description string) databaseField {
	return databaseField{name, description, []validator.String{trimmed(), stringvalidator.LengthBetween(1, 63)}}
}

func password(name, description string) databaseField {
	return databaseField{name: name, description: description + ", 1 to 128 characters."}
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
)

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
	if !k.public {
		delete(attrs, "is_public")
		delete(attrs, "public_port")
	}
	for _, f := range k.fields {
		attrs[f.name] = computedString(f.description, f.validators...)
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
			"Deleting it removes its container, volumes and configuration from the server in the background.",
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

// dbValues are the attributes of a plan or state.
type dbValues map[string]attr.Value

func (v dbValues) str(name string) types.String {
	if x, ok := v[name].(types.String); ok {
		return x
	}
	return types.StringNull()
}

func (v dbValues) i64(name string) types.Int64 {
	if x, ok := v[name].(types.Int64); ok {
		return x
	}
	return types.Int64Null()
}

func (v dbValues) common() databaseModel {
	m := databaseModel{
		UUID: v.str("uuid"), ProjectUUID: v.str("project_uuid"), EnvironmentUUID: v.str("environment_uuid"),
		ServerUUID: v.str("server_uuid"), DestinationUUID: v.str("destination_uuid"), Name: v.str("name"),
		Description: v.str("description"), Image: v.str("image"), PublicPort: v.i64("public_port"),
		Limits: types.ObjectNull(limitsAttrTypes), Tags: types.SetNull(types.StringType),
	}
	m.IsPublic = v.boolean("is_public")
	if x, ok := v["limits"].(types.Object); ok {
		m.Limits = x
	}
	if x, ok := v["tags"].(types.Set); ok {
		m.Tags = x
	}
	return m
}

// dbValuesFrom reads a plan or state (get is its Get method) as a map of attributes.
func dbValuesFrom(ctx context.Context, get func(context.Context, any) diag.Diagnostics, diags *diag.Diagnostics) dbValues {
	var obj types.Object
	diags.Append(get(ctx, &obj)...)
	return obj.Attributes()
}

func (v dbValues) boolean(name string) types.Bool {
	if x, ok := v[name].(types.Bool); ok {
		return x
	}
	return types.BoolNull()
}

// typeFields returns the fields of the type to send; state is empty on create.
func (r *databaseResource) typeFields(ctx context.Context, config tfsdk.Config, plan, state dbValues, creating bool, diags *diag.Diagnostics) map[string]any {
	out := map[string]any{}
	for _, f := range r.kind.fields {
		if v := knownStringPointer(plan.str(f.name)); v != nil {
			out[f.name] = *v
		}
	}
	for _, s := range r.kind.secrets {
		v, d := secretToSend(ctx, config, s.name, plan.str(s.name), state.str(s.name), plan.i64(s.name+"_wo_version"), state.i64(s.name+"_wo_version"), creating)
		diags.Append(d...)
		if v != nil {
			out[s.name] = *v
		}
	}
	if r.kind.conf != "" {
		if v := configToSend(plan.str(r.kind.conf), state.str(r.kind.conf), creating); v != nil {
			out[r.kind.conf] = *v
		}
	}
	return out
}

// stateFrom maps the GET answer to the state. The placement, the secrets and the configuration
// file are not in the answer, so they come from prior (the plan or the state).
func (r *databaseResource) stateFrom(ctx context.Context, db *client.Database, prior dbValues, diags *diag.Diagnostics) types.Object {
	c := databaseState(ctx, db, prior.common(), diags)
	m := map[string]attr.Value{
		"uuid": c.UUID, "project_uuid": c.ProjectUUID, "environment_uuid": c.EnvironmentUUID, "server_uuid": c.ServerUUID,
		"destination_uuid": c.DestinationUUID, "name": c.Name, "description": c.Description, "image": c.Image, "limits": c.Limits,
		"tags": c.Tags,
	}
	if r.kind.public {
		m["is_public"], m["public_port"] = c.IsPublic, c.PublicPort
	}
	for _, f := range r.kind.fields {
		m[f.name] = types.StringNull()
		if v, ok := db.Extra[f.name]; ok && v != nil {
			m[f.name] = types.StringValue(fmt.Sprint(v))
		}
	}
	for _, s := range r.kind.secrets {
		m[s.name], m[s.name+"_wo"], m[s.name+"_wo_version"] = prior.str(s.name), types.StringNull(), prior.i64(s.name+"_wo_version")
	}
	if r.kind.conf != "" {
		m[r.kind.conf] = prior.str(r.kind.conf)
	}
	obj, d := types.ObjectValue(r.attrTypes(), m)
	diags.Append(d...)
	return obj
}

func (r *databaseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	title := r.kind.title + " database"
	plan := dbValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	common := plan.common()
	fields := databaseFields(ctx, common, nil, &resp.Diagnostics)
	typeFields := r.typeFields(ctx, req.Config, plan, dbValues{}, true, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	uuid, err := r.client.CreateDatabase(ctx, r.kind.name, client.CreateDatabaseRequest{
		Placement:      placementFrom(ctx, common.ProjectUUID, common.EnvironmentUUID, common.ServerUUID, common.DestinationUUID, common.Tags, &resp.Diagnostics),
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
		if !fullyKnown(v) {
			saved[name] = nullValue(ctx, attrTypes[name])
		}
	}
	saved["uuid"] = types.StringValue(uuid)
	obj, d := types.ObjectValue(attrTypes, saved)
	resp.Diagnostics.Append(d...)
	resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	if resp.Diagnostics.HasError() {
		return
	}

	db, err := r.client.GetDatabase(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+title+" after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, r.stateFrom(ctx, db, plan, &resp.Diagnostics))...)
}

func (r *databaseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state := dbValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	db, err := r.client.GetDatabase(ctx, state.str("uuid").ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.kind.title+" database", err.Error())
		return
	}
	state["tags"] = readTags(ctx, r.client, resourcePath("database", db.UUID), &resp.Diagnostics)
	obj := r.stateFrom(ctx, db, state, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, obj)...)
	}
}

func (r *databaseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	title := r.kind.title + " database"
	plan := dbValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	state := dbValuesFrom(ctx, req.State.Get, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	stateCommon := state.common()
	fields := databaseFields(ctx, plan.common(), &stateCommon, &resp.Diagnostics)
	typeFields := r.typeFields(ctx, req.Config, plan, state, false, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	uuid := state.str("uuid").ValueString()
	if err := r.client.UpdateDatabase(ctx, uuid, client.UpdateDatabaseRequest{DatabaseFields: fields, TypeFields: typeFields}); err != nil {
		resp.Diagnostics.AddError("Error updating "+title, err.Error())
		return
	}
	if !plan.common().Tags.Equal(stateCommon.Tags) {
		if syncTags(ctx, r.client, resourcePath("database", uuid), plan.common().Tags, &resp.Diagnostics); resp.Diagnostics.HasError() {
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
	if err := r.client.DeleteDatabase(ctx, uuid.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting "+r.kind.title+" database", err.Error())
	}
}

// ImportState takes "<project_uuid>/<environment_uuid>/<server_uuid>/<database_uuid>".
func (r *databaseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importPlacement(ctx, req, resp, "database")
}

// nullValue returns the null value of the type.
func nullValue(ctx context.Context, t attr.Type) attr.Value {
	v, err := t.ValueFromTerraform(ctx, tftypes.NewValue(t.TerraformType(ctx), nil))
	if err != nil {
		panic(fmt.Sprintf("null value of %s: %v", t, err)) // only for the schema's own types
	}
	return v
}
