package acctest

import (
	"fmt"
)

// ProjectConfig is the project "test"; an empty description leaves it out.
func ProjectConfig(name, description string) string {
	if description == "" {
		return fmt.Sprintf(`
resource "coolify_project" "test" {
  name = %q
}
`, name)
	}
	return fmt.Sprintf(`
resource "coolify_project" "test" {
  name        = %q
  description = %q
}
`, name, description)
}

// ProjectEnvironmentConfig is the project "test" with the environment "test" in it; an empty
// description leaves it out.
func ProjectEnvironmentConfig(project, name, description string) string {
	config := fmt.Sprintf(`
resource "coolify_project" "test" {
  name = %q
}
`, project)
	if description == "" {
		return config + fmt.Sprintf(`
resource "coolify_project_environment" "test" {
  project_uuid = coolify_project.test.uuid
  name         = %q
}
`, name)
	}
	return config + fmt.Sprintf(`
resource "coolify_project_environment" "test" {
  project_uuid = coolify_project.test.uuid
  name         = %q
  description  = %q
}
`, name, description)
}

// PlacementConfig is a project and the lookups that place an application: the project's
// production environment and the default destination of the localhost server.
func PlacementConfig(project string) string {
	return fmt.Sprintf(`
resource "coolify_project" "test" {
  name = %q
}

data "coolify_project_environment" "production" {
  project_uuid = coolify_project.test.uuid
  name         = "production"
}

data "coolify_server" "localhost" {
  name = %q
}

data "coolify_server_destination" "default" {
  server_uuid = data.coolify_server.localhost.uuid
  network     = "coolify"
}
`, project, TestServer())
}

// ApplicationConfig places an application with the given attributes (source block and more).
func ApplicationConfig(project, body string) string {
	return PlacementConfig(project) + fmt.Sprintf(`
resource "coolify_application" "test" {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
%s
}
`, body)
}

// NginxBlock is the docker_image block of the nginx image; an empty tag leaves it out.
func NginxBlock(tag string) string {
	if tag == "" {
		return "  docker_image = {\n    image = \"nginx\"\n  }\n"
	}
	return fmt.Sprintf("  docker_image = {\n    image = \"nginx\"\n    tag   = %q\n  }\n", tag)
}

// ServiceConfig places the service "test" with the given attributes (a template or a Compose file).
func ServiceConfig(project, body string) string {
	return PlacementConfig(project) + fmt.Sprintf(`
resource "coolify_service" "test" {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
%s
}
`, body)
}

// DatabaseConfig places the database resource "test" of the type (e.g. coolify_postgresql) with
// the given attributes.
func DatabaseConfig(resource, project, body string) string {
	return PlacementConfig(project) + fmt.Sprintf(`
resource %q "test" {
  project_uuid     = coolify_project.test.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  destination_uuid = data.coolify_server_destination.default.uuid
%s
}
`, resource, body)
}
