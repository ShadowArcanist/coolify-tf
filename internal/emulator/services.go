package emulator

import (
	"encoding/base64"
	"net/http"
	"regexp"
	"sort"
	"strings"
)

// Services copy create_service, service_by_uuid, update_by_uuid and delete_by_uuid of
// app/Http/Controllers/Api/ServicesController.php for the fields the provider sends. The emulator
// knows one template (it-tools). A container whose image is a known database is a database, the
// others are applications. Nothing is started.

type emulatedService struct {
	UUID, Name, ServiceType string
	Description             *string
	ConnectToDockerNetwork  bool
	Applications            map[string]*string // name: fqdn
	Databases               []string
	Images                  map[string]string // name: image of the Compose file
}

var (
	emulatorServiceTemplates = map[string]string{
		"it-tools": "services:\n  it-tools:\n    image: 'corentinth/it-tools:2024.10.22-7ca5933'\n    environment:\n      - SERVICE_FQDN_ITTOOLS_80\n",
	}
	emulatorComposeService = regexp.MustCompile(`(?m)^  ([A-Za-z0-9_.-]+):\s*$`)
	emulatorDatabaseImage  = regexp.MustCompile(`(?i)(postgres|mysql|mariadb|mongo|redis|keydb|dragonfly|clickhouse)`)
)

// parseCompose returns the application and database containers of a Compose file.
func parseCompose(compose string) (apps, dbs []string) {
	blocks := emulatorComposeService.FindAllStringSubmatchIndex(compose, -1)
	for i, m := range blocks {
		end := len(compose)
		if i+1 < len(blocks) {
			end = blocks[i+1][0]
		}
		name := compose[m[2]:m[3]]
		if emulatorDatabaseImage.MatchString(compose[m[1]:end]) {
			dbs = append(dbs, name)
		} else {
			apps = append(apps, name)
		}
	}
	return apps, dbs
}

// applyCompose sets the containers of the service from the Compose file; existing applications
// keep their URLs, new ones that ask for a domain (SERVICE_FQDN_*) get a generated one.
func (s *emulatedService) applyCompose(compose string) {
	apps, dbs := parseCompose(compose)
	s.Images = composeImages(compose)
	old := s.Applications
	s.Applications, s.Databases = map[string]*string{}, dbs
	for _, name := range apps {
		if fqdn, ok := old[name]; ok {
			s.Applications[name] = fqdn
		} else if strings.Contains(compose, "SERVICE_FQDN_") {
			generated := "http://" + name + "-" + s.UUID + ".127.0.0.1.sslip.io"
			s.Applications[name] = &generated
		} else {
			s.Applications[name] = nil
		}
	}
}

// applyURLs copies applyServiceUrls(): each URL goes to the application of that name.
func (s *emulatedService) applyURLs(w http.ResponseWriter, urls any) bool {
	list, _ := urls.([]any)
	for _, item := range list {
		entry, _ := item.(map[string]any)
		name := stringOrEmpty(entry["name"])
		if _, ok := s.Applications[name]; !ok {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string]any{"urls": []string{"Service application with name '" + name + "' not found."}}})
			return false
		}
		if fqdn, ok := normalizeApplicationDomains(stringOrEmpty(entry["url"])).(string); ok {
			s.Applications[name] = &fqdn
		}
	}
	return true
}

func (f *Emulator) createService(w http.ResponseWriter, r *http.Request, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	if deploy, _ := input["instant_deploy"].(bool); deploy && !f.deployAbility {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy"})
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, false)
	errs.checkAllowed(input, "type", "name", "description", "project_uuid", "environment_name", "environment_uuid", "server_uuid", "destination_uuid",
		"instant_deploy", "docker_compose_raw", "connect_to_docker_network", "urls", "force_domain_override", "is_container_label_escape_enabled",
		"redact_all_env_values_in_logs", "tags")
	if input["type"] == nil && input["docker_compose_raw"] == nil {
		errs.add("type", "The type field is required when docker compose raw is not present.")
	}
	if errs.reject(w) {
		return
	}
	tags, ok := createTags(w, input)
	if !ok {
		return
	}
	if input["type"] != nil && input["docker_compose_raw"] != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "You cannot provide both service type and docker_compose_raw. Use one or the other."})
		return
	}
	if stringOrEmpty(input["environment_uuid"]) == "" && stringOrEmpty(input["environment_name"]) == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "You need to provide at least one of environment_name or environment_uuid."})
		return
	}
	projectUUID := stringOrEmpty(input["project_uuid"])
	if _, ok := f.projects[projectUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return
	}
	found := false
	for _, e := range f.environments {
		found = found || (e.ProjectUUID == projectUUID && (e.Name == stringOrEmpty(input["environment_name"]) || e.UUID == stringOrEmpty(input["environment_uuid"])))
	}
	if !found {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Environment not found."})
		return
	}
	if _, ok := f.servers[stringOrEmpty(input["server_uuid"])]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return
	}

	s := &emulatedService{UUID: emulatorUUID(), Description: stringOrNil(input["description"]), Applications: map[string]*string{}}
	s.ConnectToDockerNetwork, _ = input["connect_to_docker_network"].(bool)
	if t := stringOrEmpty(input["type"]); t != "" {
		compose, ok := emulatorServiceTemplates[t]
		if !ok {
			names := []string{}
			for k := range emulatorServiceTemplates {
				names = append(names, k)
			}
			// An unknown type falls through to the last branch of create_service.
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Invalid service type.", "valid_service_types": names})
			return
		}
		s.ServiceType, s.Name = t, t+"-"+s.UUID
		s.applyCompose(compose)
	} else {
		compose, err := base64.StdEncoding.DecodeString(stringOrEmpty(input["docker_compose_raw"]))
		if err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string]any{"docker_compose_raw": "The docker_compose_raw should be base64 encoded."}})
			return
		}
		s.Name = "service-" + s.UUID[:10]
		s.applyCompose(string(compose))
	}
	if name := stringOrEmpty(input["name"]); name != "" {
		s.Name = name
	}
	if input["urls"] != nil && !s.applyURLs(w, input["urls"]) {
		return
	}
	if f.services == nil {
		f.services = map[string]*emulatedService{}
	}
	f.services[s.UUID] = s
	f.attachTags(s.UUID, tags)
	f.justCreated = s.UUID
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": s.UUID})
}

func (f *Emulator) getService(w http.ResponseWriter, uuid string) {
	if f.failingReadBack(w, uuid) {
		return
	}
	s, ok := f.services[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Service not found."})
		return
	}
	writeJSON(w, http.StatusOK, s.answer())
}

// listServices copies services(): every service of the team. The emulator answers each as GET
// does; the provider reads only uuid and name of the list.
func (f *Emulator) listServices(w http.ResponseWriter) {
	out := []map[string]any{}
	for _, uuid := range sortedKeys(f.services) {
		out = append(out, f.services[uuid].answer())
	}
	writeJSON(w, http.StatusOK, out)
}

// answer is the service as GET answers it to a token without read:sensitive.
func (s *emulatedService) answer() map[string]any {
	names := make([]string, 0, len(s.Applications))
	for name := range s.Applications {
		names = append(names, name)
	}
	sort.Strings(names)
	apps := []map[string]any{}
	for _, name := range names {
		apps = append(apps, map[string]any{"uuid": s.UUID + "-" + name, "name": name, "fqdn": s.Applications[name]})
	}
	dbs := []map[string]any{}
	for _, name := range s.Databases {
		dbs = append(dbs, map[string]any{"uuid": s.UUID + "-" + name, "name": name})
	}
	var serviceType any
	if s.ServiceType != "" {
		serviceType = s.ServiceType
	}
	// docker_compose_raw is hidden: the emulator token has no read:sensitive ability. The status of
	// containers that never ran is "exited" (Service::getStatusAttribute, ContainerStatusAggregator).
	return map[string]any{
		"uuid": s.UUID, "name": s.Name, "description": s.Description, "service_type": serviceType,
		"connect_to_docker_network": s.ConnectToDockerNetwork, "applications": apps, "databases": dbs, "status": "exited",
	}
}

func (f *Emulator) updateService(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	s, ok := f.services[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Service not found."})
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, true)
	errs.checkAllowed(input, "name", "description", "instant_deploy", "docker_compose_raw", "connect_to_docker_network", "urls",
		"force_domain_override", "is_container_label_escape_enabled", "redact_all_env_values_in_logs", "include_coolify_default_variables")
	if errs.reject(w) {
		return
	}
	if raw, sent := input["docker_compose_raw"]; sent {
		compose, err := base64.StdEncoding.DecodeString(stringOrEmpty(raw))
		if err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string]any{"docker_compose_raw": "The docker_compose_raw should be base64 encoded."}})
			return
		}
		s.applyCompose(string(compose))
	}
	if v, sent := input["name"]; sent {
		s.Name = stringOrEmpty(v)
	}
	if v, sent := input["description"]; sent {
		s.Description = stringOrNil(v)
	}
	if v, sent := input["connect_to_docker_network"].(bool); sent {
		s.ConnectToDockerNetwork = v
	}
	if input["urls"] != nil && !s.applyURLs(w, input["urls"]) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"uuid": s.UUID})
}

func (f *Emulator) deleteService(w http.ResponseWriter, uuid string) {
	if _, ok := f.services[uuid]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Service not found."})
		return
	}
	delete(f.services, uuid)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Service deletion request queued."})
}
