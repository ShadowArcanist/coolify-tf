package database_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/database"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The database tests run the same cases for every database type: TestAcc<Type>_<case> against a
// real Coolify, Test<Type>_<case> against the Coolify emulator. Each config creates a project and
// places the database in its production environment on the localhost server. Nothing is started.

// databaseType describes one database resource for the shared cases.
type databaseType struct {
	kind     database.Kind
	resource string // e.g. coolify_postgresql
	secret   string // the first secret, e.g. postgres_password; "" for none
	image    string // another image than the default, for the update case
}

func dbType(name, image string) databaseType {
	k := database.KindOf(name)
	d := databaseType{kind: k, resource: "coolify_" + name, image: image}
	if len(k.Secrets) > 0 {
		d.secret = k.Secrets[0].Name
	}
	return d
}

var (
	// covers: coolify_postgresql.postgres_password, coolify_postgresql.postgres_password_wo,
	// coolify_postgresql.postgres_password_wo_version, coolify_postgresql.postgres_conf,
	// coolify_redis.redis_password, coolify_redis.redis_password_wo, coolify_redis.redis_password_wo_version,
	// coolify_redis.redis_conf, coolify_keydb.keydb_password, coolify_keydb.keydb_password_wo,
	// coolify_keydb.keydb_password_wo_version, coolify_keydb.keydb_conf, coolify_dragonfly.dragonfly_password,
	// coolify_dragonfly.dragonfly_password_wo, coolify_dragonfly.dragonfly_password_wo_version,
	// coolify_mysql.mysql_root_password, coolify_mysql.mysql_root_password_wo,
	// coolify_mysql.mysql_root_password_wo_version, coolify_mysql.mysql_conf,
	// coolify_mariadb.mariadb_root_password, coolify_mariadb.mariadb_root_password_wo,
	// coolify_mariadb.mariadb_root_password_wo_version, coolify_mariadb.mariadb_conf,
	// coolify_mongodb.mongo_initdb_root_password, coolify_mongodb.mongo_initdb_root_password_wo,
	// coolify_mongodb.mongo_initdb_root_password_wo_version, coolify_mongodb.mongo_conf,
	// coolify_clickhouse.clickhouse_admin_password, coolify_clickhouse.clickhouse_admin_password_wo,
	// coolify_clickhouse.clickhouse_admin_password_wo_version;
	// The update and write-only cases set the first secret and the configuration file of each type.
	postgresqlType = dbType("postgresql", "postgres:17-alpine")
	redisType      = dbType("redis", "redis:7.4-alpine")
	keydbType      = dbType("keydb", "eqalpha/keydb:alpine")
	dragonflyType  = dbType("dragonfly", "docker.dragonflydb.io/dragonflydb/dragonfly:v1.30.0")
	mysqlType      = dbType("mysql", "mysql:8.4")
	mariadbType    = dbType("mariadb", "mariadb:11.4")
	mongodbType    = dbType("mongodb", "mongo:7")
	clickhouseType = dbType("clickhouse", "clickhouse/clickhouse-server:25.3-alpine")
	sqliteType     = dbType("sqlite", "peakimages/sqlite:3.53.0-v0.2.0")
)

func (d databaseType) addr() string { return d.resource + ".test" }

func (d databaseType) config(project, body string) string {
	return acctest.DatabaseConfig(d.resource, project, body)
}

func (d databaseType) testCase(t *testing.T, steps ...tfresource.TestStep) tfresource.TestCase {
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             testCheckDatabaseDestroyed(t, d.resource),
		Steps:                    steps,
	}
}

func TestAccPostgresql_basic(t *testing.T) { tfresource.Test(t, testDatabaseBasic(t, postgresqlType)) }
func TestAccPostgresql_update(t *testing.T) {
	tfresource.Test(t, testDatabaseUpdate(t, postgresqlType))
}
func TestAccPostgresql_import(t *testing.T) {
	tfresource.Test(t, testDatabaseImport(t, postgresqlType))
}
func TestAccPostgresql_disappears(t *testing.T) {
	tfresource.Test(t, testDatabaseDisappears(t, postgresqlType))
}
func TestAccPostgresql_validation(t *testing.T) {
	tfresource.Test(t, testDatabaseValidation(t, postgresqlType))
}
func TestAccPostgresql_writeOnly(t *testing.T) {
	tfresource.Test(t, testDatabaseWriteOnly(t, postgresqlType))
}
func TestAccPostgresql_public(t *testing.T) {
	tfresource.Test(t, testDatabasePublic(t, postgresqlType))
}

func TestPostgresql_basic(t *testing.T)  { databaseEmulatorTest(t, postgresqlType, testDatabaseBasic) }
func TestPostgresql_update(t *testing.T) { databaseEmulatorTest(t, postgresqlType, testDatabaseUpdate) }
func TestPostgresql_import(t *testing.T) { databaseEmulatorTest(t, postgresqlType, testDatabaseImport) }
func TestPostgresql_disappears(t *testing.T) {
	databaseEmulatorTest(t, postgresqlType, testDatabaseDisappears)
}
func TestPostgresql_validation(t *testing.T) {
	databaseEmulatorTest(t, postgresqlType, testDatabaseValidation)
}
func TestPostgresql_writeOnly(t *testing.T) {
	databaseEmulatorTest(t, postgresqlType, testDatabaseWriteOnly)
}
func TestPostgresql_public(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testDatabasePublic(t, postgresqlType))
}
func TestPostgresql_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, database.NewPostgresqlResource()), "server_uuid", "destination_uuid")
}
func TestPostgresql_schema(t *testing.T) {
	testDatabaseSchema(t, database.NewPostgresqlResource(), postgresqlType)
}

func TestAccRedis_basic(t *testing.T)      { tfresource.Test(t, testDatabaseBasic(t, redisType)) }
func TestAccRedis_update(t *testing.T)     { tfresource.Test(t, testDatabaseUpdate(t, redisType)) }
func TestAccRedis_import(t *testing.T)     { tfresource.Test(t, testDatabaseImport(t, redisType)) }
func TestAccRedis_disappears(t *testing.T) { tfresource.Test(t, testDatabaseDisappears(t, redisType)) }
func TestAccRedis_validation(t *testing.T) { tfresource.Test(t, testDatabaseValidation(t, redisType)) }
func TestAccRedis_writeOnly(t *testing.T)  { tfresource.Test(t, testDatabaseWriteOnly(t, redisType)) }
func TestAccRedis_public(t *testing.T)     { tfresource.Test(t, testDatabasePublic(t, redisType)) }

func TestRedis_basic(t *testing.T)      { databaseEmulatorTest(t, redisType, testDatabaseBasic) }
func TestRedis_update(t *testing.T)     { databaseEmulatorTest(t, redisType, testDatabaseUpdate) }
func TestRedis_import(t *testing.T)     { databaseEmulatorTest(t, redisType, testDatabaseImport) }
func TestRedis_disappears(t *testing.T) { databaseEmulatorTest(t, redisType, testDatabaseDisappears) }
func TestRedis_validation(t *testing.T) { databaseEmulatorTest(t, redisType, testDatabaseValidation) }
func TestRedis_writeOnly(t *testing.T)  { databaseEmulatorTest(t, redisType, testDatabaseWriteOnly) }
func TestRedis_public(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testDatabasePublic(t, redisType))
}
func TestRedis_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, database.NewRedisResource()), "server_uuid", "destination_uuid")
}
func TestRedis_schema(t *testing.T) { testDatabaseSchema(t, database.NewRedisResource(), redisType) }

func TestAccKeydb_basic(t *testing.T)      { tfresource.Test(t, testDatabaseBasic(t, keydbType)) }
func TestAccKeydb_update(t *testing.T)     { tfresource.Test(t, testDatabaseUpdate(t, keydbType)) }
func TestAccKeydb_import(t *testing.T)     { tfresource.Test(t, testDatabaseImport(t, keydbType)) }
func TestAccKeydb_disappears(t *testing.T) { tfresource.Test(t, testDatabaseDisappears(t, keydbType)) }
func TestAccKeydb_validation(t *testing.T) { tfresource.Test(t, testDatabaseValidation(t, keydbType)) }
func TestAccKeydb_writeOnly(t *testing.T)  { tfresource.Test(t, testDatabaseWriteOnly(t, keydbType)) }
func TestAccKeydb_public(t *testing.T)     { tfresource.Test(t, testDatabasePublic(t, keydbType)) }

func TestKeydb_basic(t *testing.T)      { databaseEmulatorTest(t, keydbType, testDatabaseBasic) }
func TestKeydb_update(t *testing.T)     { databaseEmulatorTest(t, keydbType, testDatabaseUpdate) }
func TestKeydb_import(t *testing.T)     { databaseEmulatorTest(t, keydbType, testDatabaseImport) }
func TestKeydb_disappears(t *testing.T) { databaseEmulatorTest(t, keydbType, testDatabaseDisappears) }
func TestKeydb_validation(t *testing.T) { databaseEmulatorTest(t, keydbType, testDatabaseValidation) }
func TestKeydb_writeOnly(t *testing.T)  { databaseEmulatorTest(t, keydbType, testDatabaseWriteOnly) }
func TestKeydb_public(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testDatabasePublic(t, keydbType))
}
func TestKeydb_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, database.NewKeydbResource()), "server_uuid", "destination_uuid")
}
func TestKeydb_schema(t *testing.T) { testDatabaseSchema(t, database.NewKeydbResource(), keydbType) }

func TestAccDragonfly_basic(t *testing.T)  { tfresource.Test(t, testDatabaseBasic(t, dragonflyType)) }
func TestAccDragonfly_update(t *testing.T) { tfresource.Test(t, testDatabaseUpdate(t, dragonflyType)) }
func TestAccDragonfly_import(t *testing.T) { tfresource.Test(t, testDatabaseImport(t, dragonflyType)) }
func TestAccDragonfly_disappears(t *testing.T) {
	tfresource.Test(t, testDatabaseDisappears(t, dragonflyType))
}
func TestAccDragonfly_validation(t *testing.T) {
	tfresource.Test(t, testDatabaseValidation(t, dragonflyType))
}
func TestAccDragonfly_writeOnly(t *testing.T) {
	tfresource.Test(t, testDatabaseWriteOnly(t, dragonflyType))
}
func TestAccDragonfly_public(t *testing.T) { tfresource.Test(t, testDatabasePublic(t, dragonflyType)) }

func TestDragonfly_basic(t *testing.T)  { databaseEmulatorTest(t, dragonflyType, testDatabaseBasic) }
func TestDragonfly_update(t *testing.T) { databaseEmulatorTest(t, dragonflyType, testDatabaseUpdate) }
func TestDragonfly_import(t *testing.T) { databaseEmulatorTest(t, dragonflyType, testDatabaseImport) }
func TestDragonfly_disappears(t *testing.T) {
	databaseEmulatorTest(t, dragonflyType, testDatabaseDisappears)
}
func TestDragonfly_validation(t *testing.T) {
	databaseEmulatorTest(t, dragonflyType, testDatabaseValidation)
}
func TestDragonfly_writeOnly(t *testing.T) {
	databaseEmulatorTest(t, dragonflyType, testDatabaseWriteOnly)
}
func TestDragonfly_public(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testDatabasePublic(t, dragonflyType))
}
func TestDragonfly_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, database.NewDragonflyResource()), "server_uuid", "destination_uuid")
}
func TestDragonfly_schema(t *testing.T) {
	testDatabaseSchema(t, database.NewDragonflyResource(), dragonflyType)
}

func TestAccMysql_basic(t *testing.T)      { tfresource.Test(t, testDatabaseBasic(t, mysqlType)) }
func TestAccMysql_update(t *testing.T)     { tfresource.Test(t, testDatabaseUpdate(t, mysqlType)) }
func TestAccMysql_import(t *testing.T)     { tfresource.Test(t, testDatabaseImport(t, mysqlType)) }
func TestAccMysql_disappears(t *testing.T) { tfresource.Test(t, testDatabaseDisappears(t, mysqlType)) }
func TestAccMysql_validation(t *testing.T) { tfresource.Test(t, testDatabaseValidation(t, mysqlType)) }
func TestAccMysql_writeOnly(t *testing.T)  { tfresource.Test(t, testDatabaseWriteOnly(t, mysqlType)) }
func TestAccMysql_public(t *testing.T)     { tfresource.Test(t, testDatabasePublic(t, mysqlType)) }

func TestMysql_basic(t *testing.T)      { databaseEmulatorTest(t, mysqlType, testDatabaseBasic) }
func TestMysql_update(t *testing.T)     { databaseEmulatorTest(t, mysqlType, testDatabaseUpdate) }
func TestMysql_import(t *testing.T)     { databaseEmulatorTest(t, mysqlType, testDatabaseImport) }
func TestMysql_disappears(t *testing.T) { databaseEmulatorTest(t, mysqlType, testDatabaseDisappears) }
func TestMysql_validation(t *testing.T) { databaseEmulatorTest(t, mysqlType, testDatabaseValidation) }
func TestMysql_writeOnly(t *testing.T)  { databaseEmulatorTest(t, mysqlType, testDatabaseWriteOnly) }
func TestMysql_public(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testDatabasePublic(t, mysqlType))
}
func TestMysql_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, database.NewMysqlResource()), "server_uuid", "destination_uuid")
}
func TestMysql_schema(t *testing.T) { testDatabaseSchema(t, database.NewMysqlResource(), mysqlType) }

func TestAccMariadb_basic(t *testing.T)  { tfresource.Test(t, testDatabaseBasic(t, mariadbType)) }
func TestAccMariadb_update(t *testing.T) { tfresource.Test(t, testDatabaseUpdate(t, mariadbType)) }
func TestAccMariadb_import(t *testing.T) { tfresource.Test(t, testDatabaseImport(t, mariadbType)) }
func TestAccMariadb_disappears(t *testing.T) {
	tfresource.Test(t, testDatabaseDisappears(t, mariadbType))
}
func TestAccMariadb_validation(t *testing.T) {
	tfresource.Test(t, testDatabaseValidation(t, mariadbType))
}
func TestAccMariadb_writeOnly(t *testing.T) {
	tfresource.Test(t, testDatabaseWriteOnly(t, mariadbType))
}
func TestAccMariadb_public(t *testing.T) { tfresource.Test(t, testDatabasePublic(t, mariadbType)) }

func TestMariadb_basic(t *testing.T)  { databaseEmulatorTest(t, mariadbType, testDatabaseBasic) }
func TestMariadb_update(t *testing.T) { databaseEmulatorTest(t, mariadbType, testDatabaseUpdate) }
func TestMariadb_import(t *testing.T) { databaseEmulatorTest(t, mariadbType, testDatabaseImport) }
func TestMariadb_disappears(t *testing.T) {
	databaseEmulatorTest(t, mariadbType, testDatabaseDisappears)
}
func TestMariadb_validation(t *testing.T) {
	databaseEmulatorTest(t, mariadbType, testDatabaseValidation)
}
func TestMariadb_writeOnly(t *testing.T) { databaseEmulatorTest(t, mariadbType, testDatabaseWriteOnly) }
func TestMariadb_public(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testDatabasePublic(t, mariadbType))
}
func TestMariadb_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, database.NewMariadbResource()), "server_uuid", "destination_uuid")
}
func TestMariadb_schema(t *testing.T) {
	testDatabaseSchema(t, database.NewMariadbResource(), mariadbType)
}

func TestAccMongodb_basic(t *testing.T)  { tfresource.Test(t, testDatabaseBasic(t, mongodbType)) }
func TestAccMongodb_update(t *testing.T) { tfresource.Test(t, testDatabaseUpdate(t, mongodbType)) }
func TestAccMongodb_import(t *testing.T) { tfresource.Test(t, testDatabaseImport(t, mongodbType)) }
func TestAccMongodb_disappears(t *testing.T) {
	tfresource.Test(t, testDatabaseDisappears(t, mongodbType))
}
func TestAccMongodb_validation(t *testing.T) {
	tfresource.Test(t, testDatabaseValidation(t, mongodbType))
}
func TestAccMongodb_writeOnly(t *testing.T) {
	tfresource.Test(t, testDatabaseWriteOnly(t, mongodbType))
}
func TestAccMongodb_public(t *testing.T) { tfresource.Test(t, testDatabasePublic(t, mongodbType)) }

func TestMongodb_basic(t *testing.T)  { databaseEmulatorTest(t, mongodbType, testDatabaseBasic) }
func TestMongodb_update(t *testing.T) { databaseEmulatorTest(t, mongodbType, testDatabaseUpdate) }
func TestMongodb_import(t *testing.T) { databaseEmulatorTest(t, mongodbType, testDatabaseImport) }
func TestMongodb_disappears(t *testing.T) {
	databaseEmulatorTest(t, mongodbType, testDatabaseDisappears)
}
func TestMongodb_validation(t *testing.T) {
	databaseEmulatorTest(t, mongodbType, testDatabaseValidation)
}
func TestMongodb_writeOnly(t *testing.T) { databaseEmulatorTest(t, mongodbType, testDatabaseWriteOnly) }
func TestMongodb_public(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testDatabasePublic(t, mongodbType))
}
func TestMongodb_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, database.NewMongodbResource()), "server_uuid", "destination_uuid")
}
func TestMongodb_schema(t *testing.T) {
	testDatabaseSchema(t, database.NewMongodbResource(), mongodbType)
}

func TestAccClickhouse_basic(t *testing.T) { tfresource.Test(t, testDatabaseBasic(t, clickhouseType)) }
func TestAccClickhouse_update(t *testing.T) {
	tfresource.Test(t, testDatabaseUpdate(t, clickhouseType))
}
func TestAccClickhouse_import(t *testing.T) {
	tfresource.Test(t, testDatabaseImport(t, clickhouseType))
}
func TestAccClickhouse_disappears(t *testing.T) {
	tfresource.Test(t, testDatabaseDisappears(t, clickhouseType))
}
func TestAccClickhouse_validation(t *testing.T) {
	tfresource.Test(t, testDatabaseValidation(t, clickhouseType))
}
func TestAccClickhouse_writeOnly(t *testing.T) {
	tfresource.Test(t, testDatabaseWriteOnly(t, clickhouseType))
}
func TestAccClickhouse_public(t *testing.T) {
	tfresource.Test(t, testDatabasePublic(t, clickhouseType))
}

func TestClickhouse_basic(t *testing.T)  { databaseEmulatorTest(t, clickhouseType, testDatabaseBasic) }
func TestClickhouse_update(t *testing.T) { databaseEmulatorTest(t, clickhouseType, testDatabaseUpdate) }
func TestClickhouse_import(t *testing.T) { databaseEmulatorTest(t, clickhouseType, testDatabaseImport) }
func TestClickhouse_disappears(t *testing.T) {
	databaseEmulatorTest(t, clickhouseType, testDatabaseDisappears)
}
func TestClickhouse_validation(t *testing.T) {
	databaseEmulatorTest(t, clickhouseType, testDatabaseValidation)
}
func TestClickhouse_writeOnly(t *testing.T) {
	databaseEmulatorTest(t, clickhouseType, testDatabaseWriteOnly)
}
func TestClickhouse_public(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).ExpectRejections = true
	tfresource.UnitTest(t, testDatabasePublic(t, clickhouseType))
}
func TestClickhouse_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, database.NewClickhouseResource()), "server_uuid", "destination_uuid")
}
func TestClickhouse_schema(t *testing.T) {
	testDatabaseSchema(t, database.NewClickhouseResource(), clickhouseType)
}

func TestAccSqlite_basic(t *testing.T)  { tfresource.Test(t, testDatabaseBasic(t, sqliteType)) }
func TestAccSqlite_update(t *testing.T) { tfresource.Test(t, testDatabaseUpdate(t, sqliteType)) }
func TestAccSqlite_import(t *testing.T) { tfresource.Test(t, testDatabaseImport(t, sqliteType)) }
func TestAccSqlite_disappears(t *testing.T) {
	tfresource.Test(t, testDatabaseDisappears(t, sqliteType))
}
func TestAccSqlite_validation(t *testing.T) {
	tfresource.Test(t, testDatabaseValidation(t, sqliteType))
}

func TestSqlite_basic(t *testing.T)      { databaseEmulatorTest(t, sqliteType, testDatabaseBasic) }
func TestSqlite_update(t *testing.T)     { databaseEmulatorTest(t, sqliteType, testDatabaseUpdate) }
func TestSqlite_import(t *testing.T)     { databaseEmulatorTest(t, sqliteType, testDatabaseImport) }
func TestSqlite_disappears(t *testing.T) { databaseEmulatorTest(t, sqliteType, testDatabaseDisappears) }
func TestSqlite_validation(t *testing.T) { databaseEmulatorTest(t, sqliteType, testDatabaseValidation) }
func TestSqlite_replace(t *testing.T) {
	acctest.CheckRequiresReplace(t, acctest.ResourceSchema(t, database.NewSqliteResource()), "server_uuid", "destination_uuid")
}
func TestSqlite_schema(t *testing.T) { testDatabaseSchema(t, database.NewSqliteResource(), sqliteType) }

// databaseEmulatorTest runs a shared case against the emulator.
func databaseEmulatorTest(t *testing.T, d databaseType, testCase func(*testing.T, databaseType) tfresource.TestCase) {
	t.Helper()
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testCase(t, d))
}

func TestPostgresql_readBackFails(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	emu.ExpectRejections = true
	project := tfacctest.RandomWithPrefix("tfacc")
	tfresource.UnitTest(t, tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		Steps: []tfresource.TestStep{
			{Config: acctest.PlacementConfig(project)},
			{
				PreConfig: func() {
					emu.FailNextReadBack()
				},
				Config:      postgresqlType.config(project, ""),
				ExpectError: regexp.MustCompile(`Error reading PostgreSQL database after create`),
			},
			{
				Config: postgresqlType.config(project, ""),
				Check: func(*terraform.State) error {
					if n := emu.Count("databases"); n != 1 {
						return fmt.Errorf("Coolify has %d databases, want 1 (the tainted one replaced)", n)
					}
					return nil
				},
			},
		},
	})
}

// testDatabaseSchema: only the secrets and the connection URLs are Sensitive, and only the _wo
// attributes of the secrets are write-only.
func testDatabaseSchema(t *testing.T, r resource.Resource, d databaseType) {
	t.Helper()
	secret := map[string]bool{}
	for _, s := range d.kind.Secrets {
		secret[s.Name], secret[s.Name+"_wo"] = true, true
	}
	if d.kind.Public {
		secret["internal_db_url"], secret["external_db_url"] = true, true
	}
	for name, attr := range acctest.ResourceSchema(t, r).Attributes {
		if got := attr.IsSensitive(); got != secret[name] {
			t.Errorf("attribute %s: Sensitive = %t, want %t", name, got, secret[name])
		}
		wantWriteOnly := secret[name] && strings.HasSuffix(name, "_wo")
		if got := attr.IsWriteOnly(); got != wantWriteOnly {
			t.Errorf("attribute %s: WriteOnly = %t, want %t", name, got, wantWriteOnly)
		}
	}
}

// testDatabaseBasic: Coolify's defaults, read back, no changes on the second plan, delete.
func testDatabaseBasic(t *testing.T, d databaseType) tfresource.TestCase {
	return d.testCase(t, tfresource.TestStep{
		Config: d.config(tfacctest.RandomWithPrefix("tfacc"), ""),
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(d.addr(), plancheck.ResourceActionCreate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("uuid"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("name"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("image"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("limits").AtMapKey("memory"), knownvalue.NotNull()),
		},
		Check: testCheckDatabaseMatchesAPI(t, d),
	})
}

// testDatabaseUpdate: name, description, image, limits, the password and the configuration file
// change in place (same uuid); without the description it is cleared.
func testDatabaseUpdate(t *testing.T, d databaseType) tfresource.TestCase {
	project, name := tfacctest.RandomWithPrefix("tfacc"), tfacctest.RandomWithPrefix("tfacc")
	sameUUID := statecheck.CompareValue(compare.ValuesSame())
	step := func(body string, action plancheck.ResourceActionType, checks ...statecheck.StateCheck) tfresource.TestStep {
		return tfresource.TestStep{
			Config: d.config(project, body),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(d.addr(), action)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: append(checks, sameUUID.AddStateValue(d.addr(), tfjsonpath.New("uuid"))),
			Check:             testCheckDatabaseMatchesAPI(t, d),
		}
	}
	secret := func(value string) string {
		if d.secret == "" {
			return ""
		}
		return fmt.Sprintf("  %s = %q\n", d.secret, value)
	}
	conf := ""
	if d.kind.Conf != "" {
		conf = fmt.Sprintf("  %s = \"# set by Terraform tests\\n\"\n", d.kind.Conf)
	}
	return d.testCase(t,
		step(fmt.Sprintf("  name = %q\n", name)+secret("first-Password-1"), plancheck.ResourceActionCreate),
		step(fmt.Sprintf(`
  name        = %q
  description = "Updated by Terraform tests"
  image       = %q
  limits = {
    memory = "256m"
  }
`, name+"-renamed", d.image)+secret("second-Password-2")+conf, plancheck.ResourceActionUpdate,
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("name"), knownvalue.StringExact(name+"-renamed")),
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("image"), knownvalue.StringExact(d.image)),
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("limits").AtMapKey("memory"), knownvalue.StringExact("256m")),
		),
		step(fmt.Sprintf("  name = %q\n", name+"-renamed")+secret("second-Password-2"), plancheck.ResourceActionUpdate,
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("description"), knownvalue.Null()),
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("image"), knownvalue.StringExact(d.image)),
		),
	)
}

// testDatabaseWriteOnly: the write-only password never reaches the state; a new version sends it.
func testDatabaseWriteOnly(t *testing.T, d databaseType) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	body := func(password string, version int) string {
		return fmt.Sprintf("  %s_wo = %q\n  %s_wo_version = %d\n", d.secret, password, d.secret, version)
	}
	checks := func(version int64) []statecheck.StateCheck {
		return []statecheck.StateCheck{
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New(d.secret), knownvalue.Null()),
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New(d.secret+"_wo"), knownvalue.Null()),
			statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New(d.secret+"_wo_version"), knownvalue.Int64Exact(version)),
		}
	}
	return d.testCase(t,
		tfresource.TestStep{Config: d.config(project, body("first-Password-1", 1)), ConfigStateChecks: checks(1)},
		tfresource.TestStep{Config: d.config(project, body("second-Password-2", 1)), PlanOnly: true}, // same version: no change
		tfresource.TestStep{
			Config: d.config(project, body("second-Password-2", 2)),
			ConfigPlanChecks: tfresource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(d.addr(), plancheck.ResourceActionUpdate)},
			},
			ConfigStateChecks: checks(2),
		},
	)
}

// testDatabasePublic: is_public and public_port are set on create; making the database private
// later needs the deploy permission, which the CI token does not have.
func testDatabasePublic(t *testing.T, d databaseType) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	port := 20000 + tfacctest.RandIntRange(0, 9999)
	public := fmt.Sprintf("  is_public   = true\n  public_port = %d\n", port)
	return d.testCase(t,
		tfresource.TestStep{
			Config: d.config(project, public),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("is_public"), knownvalue.Bool(true)),
				statecheck.ExpectKnownValue(d.addr(), tfjsonpath.New("public_port"), knownvalue.Int64Exact(int64(port))),
			},
			Check: testCheckDatabaseMatchesAPI(t, d),
		},
		tfresource.TestStep{
			SkipFunc:    acctest.WithDeploy,
			Config:      d.config(project, fmt.Sprintf("  is_public   = false\n  public_port = %d\n", port)),
			ExpectError: acctest.ErrorText("HTTP 403: Missing required permissions: deploy."),
		},
		tfresource.TestStep{Config: d.config(project, public)}, // the destroy at the end runs with this config
	)
}

// testDatabaseImport: import by "<project>/<environment>/<server>/<uuid>" gives the same state,
// except the values that Coolify does not return.
func testDatabaseImport(t *testing.T, d databaseType) tfresource.TestCase {
	return d.testCase(t,
		tfresource.TestStep{Config: d.config(tfacctest.RandomWithPrefix("tfacc"), "  description = \"Imported by Terraform tests\"\n")},
		tfresource.TestStep{
			ResourceName:                         d.addr(),
			ImportState:                          true,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "uuid",
			ImportStateVerifyIgnore:              []string{"destination_uuid"},
			ImportStateIdFunc: func(s *terraform.State) (string, error) {
				a := s.RootModule().Resources[d.addr()].Primary.Attributes
				return a["project_uuid"] + "/" + a["environment_uuid"] + "/" + a["server_uuid"] + "/" + a["uuid"], nil
			},
		},
	)
}

// testDatabaseDisappears: when the database is deleted outside Terraform, the next plan wants to
// create it again instead of failing.
func testDatabaseDisappears(t *testing.T, d databaseType) tfresource.TestCase {
	return d.testCase(t, tfresource.TestStep{
		Config: d.config(tfacctest.RandomWithPrefix("tfacc"), ""),
		Check: func(s *terraform.State) error {
			return acctest.Client(t).DeleteDatabase(t.Context(), s.RootModule().Resources[d.addr()].Primary.Attributes["uuid"], client.DeleteOptions{})
		},
		ConfigPlanChecks: tfresource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(d.addr(), plancheck.ResourceActionCreate)},
		},
		ExpectNonEmptyPlan: true,
	})
}

// testDatabaseValidation: plan-time validation catches settings that Coolify would refuse or change.
func testDatabaseValidation(t *testing.T, d databaseType) tfresource.TestCase {
	project := tfacctest.RandomWithPrefix("tfacc")
	var steps []tfresource.TestStep
	if d.kind.Public {
		steps = append(steps,
			tfresource.TestStep{Config: d.config(project, "  is_public = true\n"), ExpectError: regexp.MustCompile(`is_public = true needs public_port`)},
			tfresource.TestStep{Config: d.config(project, "  public_port = 80\n"), ExpectError: regexp.MustCompile(`must be between 1024 and 65535`)},
		)
	} else {
		steps = append(steps, tfresource.TestStep{Config: d.config(project, "  is_public = true\n"), ExpectError: regexp.MustCompile(`Unsupported argument`)})
	}
	if d.secret != "" {
		steps = append(steps, tfresource.TestStep{
			Config:      d.config(project, fmt.Sprintf("  %s = \"pass word\"\n", d.secret)),
			ExpectError: acctest.ErrorText("must contain only letters, numbers and !@#%^*()_+-=[]{}:,.?/~"),
		})
	}
	for _, f := range d.kind.Fields {
		if f.Name != "postgres_initdb_args" && f.Name != "postgres_host_auth_method" && f.Name != "sqlite_databases" {
			steps = append(steps, tfresource.TestStep{
				Config:      d.config(project, fmt.Sprintf("  %s = \"my-user\"\n", f.Name)),
				ExpectError: acctest.ErrorText("must start with a letter or _ and contain only letters, numbers and _"),
			})
		}
	}
	if d.secret != "" {
		steps = append(steps, tfresource.TestStep{
			Config:      d.config(project, fmt.Sprintf("  %s = \"one\"\n  %s_wo = \"two\"\n  %s_wo_version = 1\n", d.secret, d.secret, d.secret)),
			ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
		})
	}
	// A valid config last: the destroy at the end runs with it.
	steps = append(steps, tfresource.TestStep{Config: d.config(project, ""), PlanOnly: true, ExpectNonEmptyPlan: true})
	return d.testCase(t, steps...)
}

// testCheckDatabaseMatchesAPI compares the state with a GET from the API.
func testCheckDatabaseMatchesAPI(t *testing.T, d databaseType) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[d.addr()].Primary.Attributes
		db, err := acctest.Client(t).GetDatabase(t.Context(), attrs["uuid"])
		if err != nil {
			return err
		}
		want := map[string]string{"name": db.Name, "image": db.Image, "limits.memory": db.LimitsMemory}
		if d.kind.Public {
			want["is_public"] = fmt.Sprint(db.IsPublic)
		}
		if d.kind.Public && db.PublicPortTimeout != nil {
			want["public_port_timeout"] = fmt.Sprint(*db.PublicPortTimeout)
		}
		for attr, v := range map[string]any{"health_check_enabled": db.HealthCheckEnabled,
			"health_check_interval": db.HealthCheckInterval, "health_check_timeout": db.HealthCheckTimeout,
			"health_check_retries": db.HealthCheckRetries, "health_check_start_period": db.HealthCheckStartPeriod,
			"redact_all_env_values_in_logs": db.RedactAllEnvValuesInLogs, "include_coolify_default_variables": db.IncludeCoolifyDefaultVariables,
			"is_log_drain_enabled": db.IsLogDrainEnabled} {
			switch p := v.(type) {
			case *int64:
				if p != nil {
					want[attr] = fmt.Sprint(*p)
				}
			case *bool:
				if p != nil {
					want[attr] = fmt.Sprint(*p)
				}
			}
		}
		if db.PublicPort != nil {
			want["public_port"] = fmt.Sprint(*db.PublicPort)
		}
		for _, f := range d.kind.Fields {
			if v := db.Extra[f.Name]; v != nil {
				want[f.Name] = fmt.Sprint(v)
			}
		}
		for attr, value := range want {
			if attrs[attr] != value {
				return fmt.Errorf("state %s = %q, API %q", attr, attrs[attr], value)
			}
		}
		return nil
	}
}

// testCheckDatabaseDestroyed expects a 404 for every database of the type left in the final state.
func testCheckDatabaseDestroyed(t *testing.T, resourceType string) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != resourceType {
				continue
			}
			uuid := rs.Primary.Attributes["uuid"]
			_, err := acctest.Client(t).GetDatabase(t.Context(), uuid)
			if err == nil {
				return fmt.Errorf("database %s still exists after destroy", uuid)
			}
			if !client.IsNotFound(err) {
				return fmt.Errorf("checking database %s after destroy: %w", uuid, err)
			}
		}
		return nil
	}
}
