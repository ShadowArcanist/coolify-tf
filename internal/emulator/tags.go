package emulator

import (
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// Tags copy app/Http/Controllers/Api/TagsController.php and Concerns/HandlesTagsApi.php (v4.7.10).

type emulatedTag struct {
	ID         int
	UUID, Name string
}

// emulatorHTMLTag is what strip_tags removes (close enough for the emulator); it removes NUL
// characters too.
var emulatorHTMLTag = regexp.MustCompile(`<[^>]*>?|\x00`)

// normalizeTagName copies normalizeTagName(): strtolower(trim(strip_tags($name))), with PHP's
// trim() and strtolower(), which changes only A-Z.
// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/TagsController.php#L25-L28
func normalizeTagName(name string) string {
	return phpStrtolower(phpTrim(emulatorHTMLTag.ReplaceAllString(name, "")))
}

// routeTags handles /tags, /tags/{uuid} and the tags of applications, databases and services. It
// reports false for other paths.
func (f *Emulator) routeTags(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	if f.tags == nil {
		f.tags, f.taggings = map[string]*emulatedTag{}, map[string][]string{}
	}
	if parts := strings.Split(strings.TrimPrefix(path, "/"), "/"); len(parts) >= 3 && parts[2] == "tags" &&
		slices.Contains([]string{"applications", "databases", "services"}, parts[0]) {
		return f.routeResourceTags(w, r, parts, body)
	}
	switch uuid, item := strings.CutPrefix(path, "/tags/"); {
	case path == "/tags" && r.Method == http.MethodGet:
		f.listTags(w)
	case path == "/tags" && r.Method == http.MethodPost:
		f.writeTag(w, r, nil, body)
	case item && !strings.Contains(uuid, "/") && r.Method == http.MethodPatch:
		tag, ok := f.tags[uuid]
		if !ok {
			// The controller validates before it looks for the tag.
			if input, ok := readInput(w, r, body); ok && validateTagName(w, input) != "" {
				writeJSON(w, http.StatusNotFound, map[string]any{"message": "Tag not found."})
			}
			return true
		}
		f.writeTag(w, r, tag, body)
	case item && !strings.Contains(uuid, "/") && r.Method == http.MethodDelete:
		if _, ok := f.tags[uuid]; !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Tag not found."})
			return true
		}
		delete(f.tags, uuid) // taggables rows cascade
		writeJSON(w, http.StatusOK, map[string]any{"message": "Tag deleted."})
	default:
		return false
	}
	return true
}

// validateTagName copies validateTagWriteRequest(): only name, a string of 2 to 255 characters,
// at least 2 after normalizing. It answers 422 and returns "" when the input is invalid.
func validateTagName(w http.ResponseWriter, input map[string]any) string {
	errs := validationErrors{}
	name, isString := input["name"].(string)
	switch {
	case input["name"] == nil:
		errs.add("name", "The name field is required.")
	case !isString:
		errs.add("name", "The name field must be a string.")
	case utf8.RuneCountInString(name) < 2:
		errs.add("name", "The name field must be at least 2 characters.")
	case utf8.RuneCountInString(name) > 255:
		errs.add("name", "The name field must not be greater than 255 characters.")
	}
	errs.checkAllowed(input, "name")
	if errs.reject(w) {
		return ""
	}
	if name = normalizeTagName(name); utf8.RuneCountInString(name) < 2 {
		validationErrors{"name": {"The tag name must be at least 2 characters after sanitization."}}.reject(w)
		return ""
	}
	return name
}

// writeTag creates a tag (tag nil) or renames it.
func (f *Emulator) writeTag(w http.ResponseWriter, r *http.Request, tag *emulatedTag, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	name := validateTagName(w, input)
	if name == "" {
		return
	}
	if other := f.tagByName(name); other != nil && other != tag {
		writeJSON(w, http.StatusConflict, map[string]any{"message": "Tag with this name already exists."})
		return
	}
	status := http.StatusOK
	if tag == nil {
		f.nextID++
		tag = &emulatedTag{ID: f.nextID, UUID: emulatorUUID()}
		f.tags[tag.UUID] = tag
		status = http.StatusCreated
	}
	tag.Name = name
	writeJSON(w, status, tag.serialize())
}

// listTags copies tags(): the team's tags ordered by name.
func (f *Emulator) listTags(w http.ResponseWriter) {
	list := make([]*emulatedTag, 0, len(f.tags))
	for _, t := range f.tags {
		list = append(list, t)
	}
	writeJSON(w, http.StatusOK, serializeTags(list))
}

func (f *Emulator) tagByName(name string) *emulatedTag {
	for _, t := range f.tags {
		if t.Name == name {
			return t
		}
	}
	return nil
}

func (t *emulatedTag) serialize() map[string]any {
	return map[string]any{"uuid": t.UUID, "name": t.Name, "created_at": "2026-01-01T00:00:00.000000Z", "updated_at": "2026-01-01T00:00:00.000000Z"}
}

func serializeTags(list []*emulatedTag) []map[string]any {
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	out := []map[string]any{}
	for _, t := range list {
		out = append(out, t.serialize())
	}
	return out
}

// routeResourceTags handles GET and POST /<kind>/{uuid}/tags and DELETE /<kind>/{uuid}/tags/{tag_uuid}
// (HandlesTagsApi).
func (f *Emulator) routeResourceTags(w http.ResponseWriter, r *http.Request, parts []string, body []byte) bool {
	kind, uuid := parts[0], parts[1]
	exists := false
	switch kind {
	case "applications":
		_, exists = f.applications[uuid]
	case "databases":
		_, exists = f.databases[uuid]
	case "services":
		_, exists = f.services[uuid]
	}
	notFound := map[string]any{"message": map[string]string{
		"applications": "Application not found.", "databases": "Database not found.", "services": "Service not found.",
	}[kind]}
	switch {
	case len(parts) == 3 && r.Method == http.MethodGet:
		if !exists {
			writeJSON(w, http.StatusNotFound, notFound)
			return true
		}
		writeJSON(w, http.StatusOK, f.resourceTags(uuid))
	case len(parts) == 3 && r.Method == http.MethodPost:
		input, ok := readInput(w, r, body)
		if !ok {
			return true
		}
		if !exists {
			writeJSON(w, http.StatusNotFound, notFound)
			return true
		}
		f.addResourceTags(w, uuid, input)
	case len(parts) == 4 && r.Method == http.MethodDelete:
		if !exists {
			writeJSON(w, http.StatusNotFound, notFound)
			return true
		}
		tag, ok := f.tags[parts[3]]
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Tag not found."})
			return true
		}
		if !slices.Contains(f.taggings[uuid], tag.UUID) {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Tag not found on resource."})
			return true
		}
		f.taggings[uuid] = slices.DeleteFunc(f.taggings[uuid], func(t string) bool { return t == tag.UUID })
		writeJSON(w, http.StatusOK, map[string]any{"message": "Tag removed."}) // the tag stays
	default:
		return false
	}
	return true
}

// addResourceTags copies createTag(): tag_name or tag_names (not both), normalized, at least 2
// characters each; it answers 201 with all tags of the resource.
func (f *Emulator) addResourceTags(w http.ResponseWriter, uuid string, input map[string]any) {
	if _, one := input["tag_name"]; one {
		if _, many := input["tag_names"]; many {
			validationErrors{"tag_name": {"Provide either tag_name or tag_names, not both."}}.reject(w)
			return
		}
	}
	errs := validationErrors{}
	var names []any
	switch v := input["tag_names"].(type) {
	case nil:
		if name, ok := input["tag_name"].(string); ok {
			names = []any{name}
		} else {
			errs.add("tag_name", "The tag name field is required when tag names is not present.")
		}
	case []any:
		if len(v) == 0 {
			errs.add("tag_names", "The tag names field must have at least 1 items.")
		}
		names = v
	default:
		errs.add("tag_names", "The tag names field must be an array.")
	}
	errs.checkAllowed(input, "tag_name", "tag_names")
	if errs.reject(w) {
		return
	}
	normalized, ok := normalizeTagNames(names)
	if !ok {
		validationErrors{"tag_name": {"Each tag name must be at least 2 characters after sanitization."}}.reject(w)
		return
	}
	f.attachTags(uuid, normalized)
	writeJSON(w, http.StatusCreated, f.resourceTags(uuid))
}

// createTags copies validateTagsParameter() for the tags field of a create request. It answers 422
// and reports false for an invalid list.
func createTags(w http.ResponseWriter, input map[string]any) ([]string, bool) {
	list, _ := input["tags"].([]any)
	if input["tags"] != nil && list == nil {
		validationErrors{"tags": {"The tags field must be an array."}}.reject(w)
		return nil, false
	}
	names, ok := normalizeTagNames(list)
	if !ok {
		validationErrors{"tags": {"Each tag name must be at least 2 characters after sanitization."}}.reject(w)
	}
	return names, ok
}

// normalizeTagNames copies normalizeTagNames() and the 2-character check.
func normalizeTagNames(list []any) ([]string, bool) {
	var names []string
	for _, v := range list {
		s, _ := v.(string)
		name := normalizeTagName(s)
		if utf8.RuneCountInString(name) < 2 {
			return nil, false
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names, true
}

// attachTags copies attachTagsToResource(): it creates missing tags and adds them to the resource.
func (f *Emulator) attachTags(uuid string, names []string) {
	if f.tags == nil {
		f.tags, f.taggings = map[string]*emulatedTag{}, map[string][]string{}
	}
	for _, name := range names {
		tag := f.tagByName(name)
		if tag == nil {
			f.nextID++
			tag = &emulatedTag{ID: f.nextID, UUID: emulatorUUID(), Name: name}
			f.tags[tag.UUID] = tag
		}
		if !slices.Contains(f.taggings[uuid], tag.UUID) {
			f.taggings[uuid] = append(f.taggings[uuid], tag.UUID)
		}
	}
}

// resourceTags returns the tags of the resource, as listTags() serializes them.
func (f *Emulator) resourceTags(uuid string) []map[string]any {
	var list []*emulatedTag
	for _, tagUUID := range f.taggings[uuid] {
		if t, ok := f.tags[tagUUID]; ok { // a deleted tag cascades
			list = append(list, t)
		}
	}
	return serializeTags(list)
}
