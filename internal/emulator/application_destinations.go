package emulator

import (
	"net/http"
	"regexp"
	"slices"
)

// Additional destinations of applications copy destinations, add_destination and
// remove_destination of app/Http/Controllers/Api/ApplicationsController.php and
// Application::additionalServersUnavailableReason(). Nothing is deployed.

var emulatorApplicationDestinationRoute = regexp.MustCompile(`^/applications/([^/]+)/destinations(?:/([^/]+))?$`)

// routeApplicationDestinations handles the destination routes of applications and reports false
// for other paths.
func (f *Emulator) routeApplicationDestinations(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	m := emulatorApplicationDestinationRoute.FindStringSubmatch(path)
	if m == nil {
		return false
	}
	appUUID, destinationUUID := m[1], m[2]
	switch {
	case destinationUUID == "" && r.Method == http.MethodGet:
		f.listApplicationDestinations(w, appUUID)
	case destinationUUID == "" && r.Method == http.MethodPost:
		f.addApplicationDestination(w, r, appUUID, body)
	case destinationUUID != "" && r.Method == http.MethodDelete:
		f.removeApplicationDestination(w, appUUID, destinationUUID)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"message": "Method not allowed."})
	}
	return true
}

func (f *Emulator) applicationDestinationJSON(d *emulatedDestination, primary bool) map[string]any {
	return map[string]any{"uuid": d.UUID, "name": d.Name, "network": d.Network, "server_uuid": d.ServerUUID,
		"server_id": f.servers[d.ServerUUID].ID, "is_primary": primary}
}

func (f *Emulator) listApplicationDestinations(w http.ResponseWriter, appUUID string) {
	a, ok := f.applications[appUUID]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Application not found."})
		return
	}
	out := []map[string]any{}
	if d, ok := f.destinations[a.DestinationUUID]; ok {
		out = append(out, f.applicationDestinationJSON(d, true))
	}
	for _, uuid := range f.applicationDestinations[appUUID] {
		if d, ok := f.destinations[uuid]; ok {
			out = append(out, f.applicationDestinationJSON(d, false))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (f *Emulator) addApplicationDestination(w http.ResponseWriter, r *http.Request, appUUID string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	switch input["destination_uuid"].(type) {
	case nil:
		errs.add("destination_uuid", "The destination uuid field is required.")
	case string:
	default:
		errs.add("destination_uuid", "The destination uuid field must be a string.")
	}
	errs.checkAllowed(input, "destination_uuid")
	if errs.reject(w) {
		return
	}
	a, ok := f.applications[appUUID]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Application not found."})
		return
	}
	d, ok := f.destinations[stringOrEmpty(input["destination_uuid"])]
	if !ok || f.servers[d.ServerUUID] == nil || f.servers[d.ServerUUID].ServerRole == "build" { // canHostResources()
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Destination not found."})
		return
	}
	reject := func(message string) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": message})
	}
	attached := f.applicationDestinations[appUUID]
	primary := f.destinations[a.DestinationUUID]
	switch {
	case d.UUID == a.DestinationUUID:
		reject("Destination is already the primary destination.")
		return
	case slices.Contains(attached, d.UUID):
		reject("Destination is already attached.")
		return
	case primary != nil && primary.ServerUUID == d.ServerUUID:
		reject("Cannot attach a destination on the same server as the primary destination.")
		return
	}
	for _, uuid := range attached {
		if other, ok := f.destinations[uuid]; ok && other.ServerUUID == d.ServerUUID {
			reject("A destination on this server is already attached.")
			return
		}
	}
	if reason := f.additionalServersUnavailableReason(a, primary, d); reason != "" {
		reject(reason)
		return
	}
	if f.applicationDestinations == nil {
		f.applicationDestinations = map[string][]string{}
	}
	f.applicationDestinations[appUUID] = append(attached, d.UUID)
	writeJSON(w, http.StatusCreated, map[string]any{"message": "Destination attached.", "uuid": d.UUID})
}

// additionalServersUnavailableReason copies Application::additionalServersUnavailableReason() and
// proxyMismatchReason().
func (f *Emulator) additionalServersUnavailableReason(a *emulatedApplication, primary, d *emulatedDestination) string {
	if a.Fields["build_pack"] == "dockercompose" {
		return "Docker Compose applications cannot use multiple servers."
	}
	for _, s := range f.storages["applications/"+a.UUID] {
		if s.Persistent {
			return "Applications with persistent storage cannot use multiple servers because volumes are not shared between servers."
		}
	}
	if primary == nil {
		return ""
	}
	primaryProxy, serverProxy := f.servers[primary.ServerUUID].ProxyType, f.servers[d.ServerUUID].ProxyType
	routing := []string{"TRAEFIK", "CADDY"}
	if slices.Contains(routing, primaryProxy) && slices.Contains(routing, serverProxy) && primaryProxy != serverProxy {
		return "The primary server uses " + primaryProxy + " and " + f.servers[d.ServerUUID].Name + " uses " + serverProxy +
			". All servers of an application must use the same proxy, because they share the same proxy labels."
	}
	return ""
}

func (f *Emulator) removeApplicationDestination(w http.ResponseWriter, appUUID, destinationUUID string) {
	a, ok := f.applications[appUUID]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Application not found."})
		return
	}
	if _, ok := f.destinations[destinationUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Destination not found."})
		return
	}
	if destinationUUID == a.DestinationUUID {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Cannot remove the primary destination."})
		return
	}
	attached := f.applicationDestinations[appUUID]
	i := slices.Index(attached, destinationUUID)
	if i < 0 {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Destination not found."})
		return
	}
	f.applicationDestinations[appUUID] = slices.Delete(attached, i, i+1)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Destination detached."})
}
