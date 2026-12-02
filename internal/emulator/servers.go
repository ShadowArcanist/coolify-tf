package emulator

import (
	"fmt"
	"html"
	"maps"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Servers copy create_server, server_by_uuid, update_server and delete_server of
// app/Http/Controllers/Api/ServersController.php and the ip, port and user mutators of
// app/Models/Server.php. Validation does not connect anywhere: a validation (instant_validate or
// POST /servers/{uuid}/validate) marks the server reachable and usable at once, unless RefuseSSH
// says that the connection fails: then it writes Coolify's validation_logs and marks the server
// not reachable (app/Actions/Server/ValidateServer.php#L93-L101, Server::validateConnection).

var emulatorServerUserPattern = regexp.MustCompile(`^[a-zA-Z0-9_.][a-zA-Z0-9._-]*$`)

// normalizeServerIP copies Server::normalizeIp(): unsafe characters removed, IPv6 in short form.
func normalizeServerIP(ip string) string {
	ip = regexp.MustCompile(`[^0-9a-zA-Z.:%-]`).ReplaceAllString(ip, "")
	if addr, err := netip.ParseAddr(ip); err == nil && addr.Is6() {
		return addr.String()
	}
	return ip
}

// validateServer copies the validator and the allowed-fields check of create_server
// (create) and update_server.
func validateServer(w http.ResponseWriter, input map[string]any, create bool) bool {
	errs := validationErrors{}
	errs.checkNameDescription(input, false, false)
	switch input["ip"].(type) {
	case nil:
		if create {
			errs.add("ip", "The ip field is required.")
		}
	case string:
	default:
		errs.add("ip", "The ip field must be a string.")
	}
	switch port := input["port"].(type) {
	case nil:
	case float64:
		if port != float64(int64(port)) {
			errs.add("port", "The port field must be an integer.")
		} else if port < 1 || port > 65535 {
			errs.add("port", "The port field must be between 1 and 65535.")
		}
	default:
		errs.add("port", "The port field must be an integer.")
	}
	if key, ok := input["private_key_uuid"].(string); create && (!ok || key == "") {
		errs.add("private_key_uuid", "The private key uuid field is required.")
	}
	if user, ok := input["user"].(string); ok && !emulatorServerUserPattern.MatchString(user) {
		errs.add("user", "The user may only contain letters, numbers, dots, underscores and hyphens.")
	}
	if role, ok := input["server_role"].(string); ok && role != "deployment" && role != "build" && role != "both" {
		errs.add("server_role", "The selected server role is invalid.")
	}
	allowed := []string{"name", "description", "ip", "port", "user", "private_key_uuid", "server_role", "is_build_server", "instant_validate", "proxy_type"}
	if create {
		allowed = append(allowed, "ssh_host_key")
	} else {
		allowed = append(allowed, "concurrent_builds", "dynamic_timeout", "deployment_queue_limit", "server_disk_usage_notification_threshold",
			"server_disk_usage_check_frequency", "server_disk_usage_notification_interval_hours", "connection_timeout", "is_terminal_enabled",
			"wildcard_domain", "public_ipv4", "public_ipv6", "server_timezone", "backup_compression_cpu_percentage")
	}
	errs.checkAllowed(input, allowed...)
	return !errs.reject(w)
}

// validProxyType reports whether the proxy type is one of ProxyTypes (any case).
func validProxyType(proxyType string) bool {
	switch strings.ToUpper(proxyType) {
	case "NONE", "TRAEFIK", "NGINX", "CADDY":
		return true
	}
	return false
}

// sshEndpointInUse copies Server::sshEndpointInUse().
func (f *Emulator) sshEndpointInUse(ip string, port int64, exceptUUID string) bool {
	for _, srv := range f.servers {
		if srv.IP == normalizeServerIP(ip) && srv.Port == port && srv.UUID != exceptUUID {
			return true
		}
	}
	return false
}

// hasBuildServer copies Server::buildServers(): a reachable and usable build server.
func (f *Emulator) hasBuildServer(exceptUUID string) bool {
	for _, srv := range f.servers {
		if srv.ServerRole == "build" && srv.IsReachable && srv.IsUsable && srv.UUID != exceptUUID {
			return true
		}
	}
	return false
}

func (f *Emulator) createServer(w http.ResponseWriter, r *http.Request, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok || !validateServer(w, input, true) {
		return
	}
	// ServersController::create_server: `if (! $request->name)` and `if (! $request->user)` also
	// replace "0".
	name := stringOrEmpty(input["name"])
	if phpEmpty(input["name"]) {
		name = "emulated-" + emulatorUUID()[:8] // generate_random_name()
	}
	user := stringOrEmpty(input["user"])
	if phpEmpty(input["user"]) {
		user = "root"
	}
	port := int64(22)
	if p, ok := input["port"].(float64); ok {
		port = int64(p)
	}
	role := "both"
	if v := stringOrEmpty(input["server_role"]); v != "" {
		role = v
	}
	if role == "deployment" && !f.hasBuildServer("") {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"server_role": {"Add a usable build server before you set this server to deployments only."}}})
		return
	}
	proxyType := "TRAEFIK"
	if v := stringOrEmpty(input["proxy_type"]); v != "" {
		if !validProxyType(v) {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Invalid proxy type."})
			return
		}
		proxyType = strings.ToUpper(v)
	}
	keyUUID := stringOrEmpty(input["private_key_uuid"])
	if _, ok := f.privateKeys[keyUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private key not found."})
		return
	}
	ip := stringOrEmpty(input["ip"])
	if f.sshEndpointInUse(ip, port, "") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "A server with this IP/Domain and SSH port is already in use."})
		return
	}
	validate, _ := input["instant_validate"].(bool)
	f.nextID++
	srv := &emulatedServer{
		ID: f.nextID, UUID: emulatorUUID(), Name: name, Description: stringOrNil(input["description"]),
		IP: normalizeServerIP(ip), Port: port, User: user, PrivateKeyUUID: keyUUID,
		ProxyType: proxyType, ServerRole: role,
	}
	f.servers[srv.UUID] = srv
	// The created hook (Server.php#L211-L238) adds the default destination of the server.
	d := &emulatedDestination{UUID: emulatorUUID(), Name: "coolify", Network: "coolify", ServerUUID: srv.UUID}
	f.destinations[d.UUID] = d
	if validate {
		f.validateServer(srv)
	}
	f.justCreated = srv.UUID
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": srv.UUID})
}

func (f *Emulator) getServer(w http.ResponseWriter, uuid string) {
	if f.failingReadBack(w, uuid) {
		return
	}
	srv, ok := f.servers[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return
	}
	writeJSON(w, http.StatusOK, f.serverJSON(srv))
}

func (f *Emulator) listServers(w http.ResponseWriter) {
	list := []map[string]any{}
	for _, srv := range f.servers {
		list = append(list, f.serverJSON(srv))
	}
	writeJSON(w, http.StatusOK, list)
}

func (f *Emulator) serverJSON(srv *emulatedServer) map[string]any {
	privateKeyID := 0
	if key, ok := f.privateKeys[srv.PrivateKeyUUID]; ok {
		privateKeyID = key.ID
	}
	var logs any
	updatedAt := "2026-01-01T00:00:00.000000Z"
	if v := f.serverValidation[srv.UUID]; v != nil {
		if v.logs != "" {
			logs = v.logs
		}
		updatedAt = fmt.Sprintf("2026-01-01T00:%02d:%02d.000000Z", v.updates/60%60, v.updates%60)
	}
	out := map[string]any{
		"uuid": srv.UUID, "name": srv.Name, "description": srv.Description, "ip": srv.IP, "port": srv.Port,
		"user": srv.User, "private_key_id": privateKeyID, "team_id": 0,
		"created_at": "2026-01-01T00:00:00.000000Z", "updated_at": updatedAt,
		"proxy": map[string]any{"type": srv.ProxyType, "status": "exited"},
		"settings": map[string]any{
			"server_role": srv.ServerRole, "is_build_server": srv.ServerRole == "build",
			"is_reachable": srv.IsReachable, "is_usable": srv.IsUsable,
		},
	}
	// Coolify leaves the validation logs out for a token without read:sensitive.
	// https://github.com/coollabsio/coolify/blob/v4.7.10/bootstrap/helpers/api.php#L171-L181
	if f.readSensitiveAbility {
		out["validation_logs"] = logs
	}
	return out
}

func (f *Emulator) updateServer(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok || !validateServer(w, input, false) {
		return
	}
	srv, ok := f.servers[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return
	}
	ip, port := srv.IP, srv.Port
	if v := stringOrEmpty(input["ip"]); v != "" {
		ip = v
	}
	if v, ok := input["port"].(float64); ok {
		port = int64(v)
	}
	if (normalizeServerIP(ip) != srv.IP || port != srv.Port) && f.sshEndpointInUse(ip, port, srv.UUID) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "A server with this IP/Domain and SSH port is already in use."})
		return
	}
	proxyType := stringOrEmpty(input["proxy_type"])
	if proxyType != "" && !validProxyType(proxyType) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Invalid proxy type."})
		return
	}
	keyUUID := srv.PrivateKeyUUID
	if v := stringOrEmpty(input["private_key_uuid"]); v != "" {
		if _, ok := f.privateKeys[v]; !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private key not found."})
			return
		}
		keyUUID = v
	}
	role := stringOrEmpty(input["server_role"])
	if role == "deployment" && !f.hasBuildServer(srv.UUID) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"server_role": {"Add a usable build server before you set this server to deployments only."}}})
		return
	}
	proxyChanged := proxyType != "" && !strings.EqualFold(proxyType, srv.ProxyType)
	if proxyChanged && !f.deployAbility {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy. " +
			"Changing the proxy type starts the new proxy on the server, so it needs a token with the deploy permission."})
		return
	}
	// $server->update($request->only(['name', 'description', 'ip', 'port', 'user'])) only
	// touches sent keys.
	if v, sent := input["name"]; sent {
		srv.Name = stringOrEmpty(v)
	}
	if v, sent := input["description"]; sent {
		srv.Description = stringOrNil(v)
	}
	if v, sent := input["user"]; sent {
		srv.User = stringOrEmpty(v)
	}
	srv.IP, srv.Port, srv.PrivateKeyUUID = normalizeServerIP(ip), port, keyUUID
	if role != "" {
		srv.ServerRole = role
	}
	if proxyChanged {
		srv.ProxyType = strings.ToUpper(proxyType)
		// Server::changeProxy() (Server.php#L2906) drops the saved proxy configuration.
		f.serverSettings(srv)["configuration"] = nil
	}
	if validate, _ := input["instant_validate"].(bool); validate {
		f.validateServer(srv)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": srv.UUID})
}

// deleteServer copies delete_server (ServersController.php#L1044-L1092) without force: 400 while
// the server has resources (primaryResources: applications whose primary destination is on it,
// databases; the emulator does not know the server of a service) and for the localhost server.
// The forceDeleting hook (Server.php#L266) deletes its destinations.
func (f *Emulator) deleteServer(w http.ResponseWriter, uuid string) {
	srv, ok := f.servers[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return
	}
	hasDatabases := slices.ContainsFunc(slices.Collect(maps.Values(f.databases)), func(d *emulatedDatabase) bool { return d.ServerUUID == uuid })
	if len(f.serverApplications(srv, false)) > 0 || hasDatabases {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Server has resources. Use ?force=true to delete all resources and the server, or delete resources manually first."})
		return
	}
	if srv.ID == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Local server cannot be deleted."})
		return
	}
	for id, d := range f.destinations {
		if d.ServerUUID == uuid {
			delete(f.destinations, id)
		}
	}
	delete(f.servers, uuid)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Server deleted."})
}

// emulatedServerValidation is what the last validation of a server left: Coolify's
// validation_logs ("" when it worked) and the number of saves, for updated_at.
type emulatedServerValidation struct {
	logs    string
	updates int
}

// RefuseSSH makes validations fail: refuse gets the address, the port and the private key of a
// server and returns the error of ssh ("" when the connection works).
func (f *Emulator) RefuseSSH(refuse func(ip string, port int64, privateKey string) string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sshRefusal = refuse
}

// validateServer runs ValidateServer::handle: the connection (RefuseSSH), then the checks of the
// operating system and Docker, which pass on every emulated server.
func (f *Emulator) validateServer(srv *emulatedServer) {
	if f.serverValidation == nil {
		f.serverValidation = map[string]*emulatedServerValidation{}
	}
	v := f.serverValidation[srv.UUID]
	if v == nil {
		v = &emulatedServerValidation{}
		f.serverValidation[srv.UUID] = v
	}
	if v.logs != "" {
		v.logs, v.updates = "", v.updates+1 // $server->update(['validation_logs' => null])
	}
	sshError := ""
	if f.sshRefusal != nil {
		key := ""
		if k := f.privateKeys[srv.PrivateKeyUUID]; k != nil {
			key = k.PrivateKey
		}
		sshError = f.sshRefusal(srv.IP, srv.Port, key)
	}
	if sshError != "" {
		v.logs = "Server is not reachable. Please validate your configuration and connection.<br>Check this " +
			`<a target="_blank" class="text-black underline dark:text-white" href="https://coolify.io/docs/knowledge-base/server/openssh">documentation</a>` +
			` for further help. <br><br><div class="text-error">Error: ` + html.EscapeString(sshError) + "</div>"
		v.updates++
		srv.IsReachable = false
		return
	}
	srv.IsReachable, srv.IsUsable = true, true
}

// AddLocalhostServer adds the server that Coolify runs on, as ProductionSeeder creates it: id 0,
// validated, with the destination "localhost-coolify" (network coolify).
// AddLocalhostServer adds the server and the destination that every Coolify has: localhost with
// the coolify network.
func (f *Emulator) AddLocalhostServer() {
	f.mu.Lock()
	defer f.mu.Unlock()
	srv := &emulatedServer{
		UUID: emulatorUUID(), Name: "localhost", IP: "host.docker.internal", Port: 22, User: "root",
		ProxyType: "TRAEFIK", ServerRole: "both", IsReachable: true, IsUsable: true,
	}
	f.servers[srv.UUID] = srv
	d := &emulatedDestination{UUID: emulatorUUID(), Name: "localhost-coolify", Network: "coolify", ServerUUID: srv.UUID}
	f.destinations[d.UUID] = d
}

// Destinations copy create, show, update and delete of
// app/Http/Controllers/Api/DestinationsController.php. Every emulated server has the Docker
// networks bridge, host, none and coolify; a destination does not create its network. Swarm
// servers and destinations with resources do not exist in the emulator.

var emulatorDockerNetworks = []string{"bridge", "host", "none", "coolify"}

func destinationJSON(d *emulatedDestination) map[string]any {
	return map[string]any{"uuid": d.UUID, "name": d.Name, "network": d.Network, "type": "standalone", "server_uuid": d.ServerUUID}
}

// destinationName checks the name rule of create (nullable) and update (required).
func destinationName(errs validationErrors, input map[string]any, required bool) {
	switch name := input["name"].(type) {
	case nil:
		if required {
			errs.add("name", "The name field is required.")
		}
	case string:
		if utf8.RuneCountInString(name) > 255 {
			errs.add("name", "The name field must not be greater than 255 characters.")
		}
	default:
		errs.add("name", "The name field must be a string.")
	}
}

func (f *Emulator) createDestination(w http.ResponseWriter, r *http.Request, serverUUID string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	srv, ok := f.servers[serverUUID]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "No query results for model [App\\Models\\Server]."})
		return
	}
	errs := validationErrors{}
	destinationName(errs, input, false)
	network, isString := input["network"].(string)
	switch {
	case input["network"] == nil:
		errs.add("network", "The network field is required.")
	case !isString:
		errs.add("network", "The network field must be a string.")
	case !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`).MatchString(network) || len(network) > 255:
		errs.add("network", "The network field format is invalid.")
	}
	if t, ok := input["type"].(string); ok && t != "standalone" && t != "swarm" {
		errs.add("type", "The selected type is invalid.")
	}
	errs.checkAllowed(input, "name", "network", "type")
	if errs.reject(w) {
		return
	}
	if slices.Contains([]string{"bridge", "host", "none"}, strings.ToLower(network)) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"network": {"The network name is reserved by Docker. Use a different name."}}})
		return
	}
	if t, ok := input["type"].(string); ok && t != "standalone" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Destination type must be standalone for this server."})
		return
	}
	name := stringOrEmpty(input["name"])
	if name == "" {
		name = srv.Name + "-" + network
	}
	for _, d := range f.destinations {
		if d.ServerUUID == srv.UUID && d.Network == network {
			writeJSON(w, http.StatusConflict, map[string]any{"message": "A destination with this network already exists on the server."})
			return
		}
	}
	if !srv.IsReachable || !srv.IsUsable {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Server is not functional."})
		return
	}
	if slices.Contains(emulatorDockerNetworks, network) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"network": {"A Docker network with this name already exists on the server. Use a new network name."}}})
		return
	}
	d := &emulatedDestination{UUID: emulatorUUID(), Name: name, Network: network, ServerUUID: srv.UUID}
	f.destinations[d.UUID] = d
	writeJSON(w, http.StatusCreated, destinationJSON(d))
}

func (f *Emulator) findDestination(w http.ResponseWriter, uuid string) *emulatedDestination {
	d, ok := f.destinations[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "No query results for model [App\\Models\\SwarmDocker]."})
	}
	return d
}

func (f *Emulator) getDestination(w http.ResponseWriter, uuid string) {
	if d := f.findDestination(w, uuid); d != nil {
		writeJSON(w, http.StatusOK, destinationJSON(d))
	}
}

func (f *Emulator) updateDestination(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	destinationName(errs, input, true)
	errs.checkAllowed(input, "name")
	if errs.reject(w) {
		return
	}
	d := f.findDestination(w, uuid)
	if d == nil {
		return
	}
	d.Name = stringOrEmpty(input["name"])
	writeJSON(w, http.StatusOK, destinationJSON(d))
}

func (f *Emulator) listServerDestinations(w http.ResponseWriter, serverUUID string) {
	if _, ok := f.servers[serverUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "No query results for model [App\\Models\\Server]."})
		return
	}
	list := []map[string]any{}
	for _, d := range f.destinations {
		if d.ServerUUID == serverUUID {
			list = append(list, destinationJSON(d))
		}
	}
	writeJSON(w, http.StatusOK, list)
}

func (f *Emulator) deleteDestination(w http.ResponseWriter, uuid string) {
	if d := f.findDestination(w, uuid); d != nil {
		delete(f.destinations, uuid)
		writeJSON(w, http.StatusOK, map[string]any{"message": "Deleted."})
	}
}
