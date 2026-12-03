package emulator

import (
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/coollabsio/terraform-provider-coolify/internal/common"
)

// Scheduled tasks copy ScheduledTasksController of Coolify v4.7.10
// (app/Http/Controllers/Api/ScheduledTasksController.php#L61-L250): list, create, update and
// delete for applications and services. The command is never returned (the emulator token has no
// read:sensitive ability), and an enabled task needs the deploy ability, which the emulator token
// does not have either (#L42-L49).

type emulatedScheduledTask struct {
	UUID, Name, Command, Frequency string
	Container                      *string
	Timeout                        int64
	UseShell, Enabled              bool
}

// ScheduledTaskBodies returns the bodies of the scheduled task creates and updates that the
// emulator received, to test what the provider sends.
func (f *Emulator) ScheduledTaskBodies() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.requests {
		if (r.Method == http.MethodPost || r.Method == http.MethodPatch) && strings.Contains(r.Path, "/scheduled-tasks") {
			out = append(out, r.Body)
		}
	}
	return out
}

var emulatorScheduledTaskRoute = regexp.MustCompile(`^/(applications|services)/([^/]+)/scheduled-tasks(?:/([^/]+))?$`)

// routeScheduledTask handles the scheduled task routes and reports false for other paths.
func (f *Emulator) routeScheduledTask(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	m := emulatorScheduledTaskRoute.FindStringSubmatch(path)
	if m == nil {
		return false
	}
	if !f.envParentExists(m[1], m[2]) {
		names := map[string]string{"applications": "Application not found.", "services": "Service not found."}
		writeJSON(w, http.StatusNotFound, map[string]any{"message": names[m[1]]})
		return true
	}
	if f.scheduledTasks == nil {
		f.scheduledTasks = map[string][]*emulatedScheduledTask{}
	}
	parent, item := m[1]+"/"+m[2], m[3]
	tasks := f.scheduledTasks[parent]
	find := func() int {
		for i, task := range tasks {
			if task.UUID == item {
				return i
			}
		}
		return -1
	}
	switch {
	case item == "" && r.Method == http.MethodGet:
		out := []map[string]any{}
		for _, task := range tasks {
			out = append(out, scheduledTaskJSON(task))
		}
		writeJSON(w, http.StatusOK, out)
	case item == "" && r.Method == http.MethodPost:
		input, ok := readInput(w, r, body)
		if !ok || !validateScheduledTaskInput(w, input, true) || !f.enabledTaskAllowed(w, input["enabled"] != false) {
			return true
		}
		// Defaults of createTask (#L115-L129): timeout 300, use_shell and enabled true.
		task := &emulatedScheduledTask{UUID: emulatorUUID(), Timeout: 300, UseShell: true, Enabled: true}
		scheduledTaskFields(task, input)
		f.scheduledTasks[parent] = append(tasks, task)
		writeJSON(w, http.StatusCreated, scheduledTaskJSON(task))
	case item != "" && r.Method == http.MethodPatch:
		input, ok := readInput(w, r, body)
		if !ok || !validateScheduledTaskInput(w, input, false) {
			return true
		}
		i := find()
		if i < 0 {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Scheduled task not found."})
			return true
		}
		enabled := tasks[i].Enabled
		if v, sent := input["enabled"].(bool); sent {
			enabled = v
		}
		if !f.enabledTaskAllowed(w, enabled) {
			return true
		}
		scheduledTaskFields(tasks[i], input)
		writeJSON(w, http.StatusOK, scheduledTaskJSON(tasks[i]))
	case item != "" && r.Method == http.MethodDelete:
		i := find()
		if i < 0 {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Scheduled task not found."})
			return true
		}
		f.scheduledTasks[parent] = append(tasks[:i], tasks[i+1:]...)
		writeJSON(w, http.StatusOK, map[string]any{"message": "Scheduled task deleted."})
	default:
		f.t.Errorf("Coolify emulator: unexpected request %s %s", r.Method, r.URL.Path)
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Not found."})
	}
	return true
}

// enabledTaskAllowed copies enabledTaskForbiddenResponse: an enabled task needs the deploy ability.
func (f *Emulator) enabledTaskAllowed(w http.ResponseWriter, enabled bool) bool {
	if !enabled || f.deployAbility {
		return true
	}
	writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy. " +
		"An enabled scheduled task runs commands in the resource containers, so it needs a token with the deploy permission."})
	return false
}

// scheduledTaskJSON is the answer without the command (no read:sensitive) and the timestamps.
func scheduledTaskJSON(t *emulatedScheduledTask) map[string]any {
	return map[string]any{"uuid": t.UUID, "name": t.Name, "frequency": t.Frequency, "container": t.Container,
		"timeout": t.Timeout, "use_shell": t.UseShell, "enabled": t.Enabled}
}

// scheduledTaskFields applies the sent fields ($task->fill($request->only($allowedFields))). The
// model's strip_tags on the name is not copied: the provider refuses "<".
func scheduledTaskFields(t *emulatedScheduledTask, input map[string]any) {
	for field, target := range map[string]*string{"name": &t.Name, "command": &t.Command, "frequency": &t.Frequency} {
		if v, ok := input[field].(string); ok {
			*target = v
		}
	}
	if v, sent := input["container"]; sent {
		t.Container = stringOrNil(v)
	}
	if v, ok := input["timeout"].(float64); ok {
		t.Timeout = int64(v)
	}
	for field, target := range map[string]*bool{"use_shell": &t.UseShell, "enabled": &t.Enabled} {
		if v, ok := input[field].(bool); ok {
			*target = v
		}
	}
}

// validateScheduledTaskInput copies the validator, the allowed-fields check and the
// validate_cron_expression() check of createTask and updateTask (#L81-L113, #L164-L196).
func validateScheduledTaskInput(w http.ResponseWriter, input map[string]any, creating bool) bool {
	errs := validationErrors{}
	for _, field := range []string{"name", "command", "frequency"} {
		switch v := input[field].(type) {
		case nil:
			if _, sent := input[field]; creating {
				errs.add(field, "The "+field+" field is required.")
			} else if sent {
				errs.add(field, "The "+field+" field must be a string.") // update: string without nullable
			}
		case string:
			if field == "name" && utf8.RuneCountInString(v) > 255 {
				errs.add(field, "The name field must not be greater than 255 characters.")
			}
		default:
			errs.add(field, "The "+field+" field must be a string.")
		}
	}
	if _, ok := input["container"].(string); !ok && input["container"] != nil {
		errs.add("container", "The container field must be a string.")
	}
	if v, sent := input["timeout"]; sent {
		n, ok := v.(float64)
		switch {
		case !ok || n != float64(int64(n)):
			errs.add("timeout", "The timeout field must be an integer.")
		case n < 1:
			errs.add("timeout", "The timeout field must be at least 1.")
		case n > 36000:
			errs.add("timeout", "The timeout field must not be greater than 36000.")
		}
	}
	for _, field := range []string{"use_shell", "enabled"} {
		if _, ok := input[field].(bool); !ok && input[field] != nil {
			errs.add(field, "The "+field+" field must be true or false.")
		}
	}
	errs.checkAllowed(input, "name", "command", "frequency", "container", "timeout", "use_shell", "enabled")
	if errs.reject(w) {
		return false
	}
	if frequency, sent := input["frequency"].(string); sent && !common.ValidFrequency(frequency) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"frequency": {"Invalid cron expression or frequency format."}}})
		return false
	}
	return true
}
