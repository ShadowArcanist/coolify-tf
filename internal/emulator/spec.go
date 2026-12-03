package emulator

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
)

// The contract check: every request that the provider sends in an emulator test must be one that
// api/openapi.json has (the method and the path, each query parameter, each top-level body
// field). So a wrong path or field fails in the emulator tests, also for requests that only the
// emulator can test. The spec is not exact: client.SpecMissingFields and the lists below are the
// exceptions, each with the controller line that allows it.

// specMissingRoutes are routes that Coolify v4.7.10 has but the spec lacks, as "METHOD /path"
// with the spec's {name} for a path parameter. Their query and body are not checked.
var specMissingRoutes = map[string]bool{}

// specMissingQuery are query parameters that the controller reads but the spec does not list,
// by operation id.
var specMissingQuery = map[string][]string{
	// The Vultr and Hostinger catalogs need the cloud token (the spec has no parameters for them):
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/VultrController.php#L40-L43
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/HostingerController.php#L358-L361
	"get-vultr-regions":                  {"cloud_provider_token_uuid"},
	"get-vultr-plans":                    {"cloud_provider_token_uuid"},
	"get-vultr-operating-systems":        {"cloud_provider_token_uuid"},
	"get-vultr-ssh-keys":                 {"cloud_provider_token_uuid"},
	"get-hostinger-data-centers":         {"cloud_provider_token_uuid"},
	"get-hostinger-catalog":              {"cloud_provider_token_uuid"},
	"get-hostinger-templates":            {"cloud_provider_token_uuid"},
	"get-hostinger-ssh-keys":             {"cloud_provider_token_uuid"},
	"get-hostinger-post-install-scripts": {"cloud_provider_token_uuid"},
}

// specOperation is one operation of the spec.
type specOperation struct {
	id     string
	method string
	parts  []string        // the path in parts, "{uuid}" for a parameter
	query  map[string]bool // the query parameters
	body   map[string]bool // the top-level fields of the JSON body
}

var (
	specOnce       sync.Once
	specOperations []specOperation
	specLoadErr    error
)

// loadSpec reads api/openapi.json once per test process.
func loadSpec() ([]specOperation, error) {
	specOnce.Do(func() {
		_, file, _, _ := runtime.Caller(0)
		raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "api", "openapi.json"))
		if err != nil {
			specLoadErr = err
			return
		}
		specOperations, specLoadErr = parseSpec(raw)
	})
	return specOperations, specLoadErr
}

func parseSpec(raw []byte) ([]specOperation, error) {
	var spec map[string]any
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, fmt.Errorf("api/openapi.json: %w", err)
	}
	// resolve follows a {"$ref": "#/components/..."} to its target.
	resolve := func(v any) map[string]any {
		m, _ := v.(map[string]any)
		for ref, ok := m["$ref"].(string); ok; ref, ok = m["$ref"].(string) {
			var target any = spec
			for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
				parent, _ := target.(map[string]any)
				target = parent[part]
			}
			m, _ = target.(map[string]any)
		}
		return m
	}
	// properties collects the property names of a schema, also through allOf, oneOf and anyOf.
	var properties func(schema map[string]any, into map[string]bool)
	properties = func(schema map[string]any, into map[string]bool) {
		props, _ := schema["properties"].(map[string]any)
		for name := range props {
			into[name] = true
		}
		for _, group := range []string{"allOf", "oneOf", "anyOf"} {
			parts, _ := schema[group].([]any)
			for _, part := range parts {
				properties(resolve(part), into)
			}
		}
	}
	var ops []specOperation
	paths, _ := spec["paths"].(map[string]any)
	for path, item := range paths {
		methods, _ := item.(map[string]any)
		shared, _ := methods["parameters"].([]any)
		for method, op := range methods {
			o, ok := op.(map[string]any)
			if !ok || method == "parameters" {
				continue
			}
			id, _ := o["operationId"].(string)
			operation := specOperation{id: id, method: strings.ToUpper(method),
				parts: strings.Split(strings.Trim(path, "/"), "/"), query: map[string]bool{}, body: map[string]bool{}}
			params, _ := o["parameters"].([]any)
			for _, p := range append(slices.Clone(shared), params...) {
				param := resolve(p)
				if name, _ := param["name"].(string); param["in"] == "query" {
					operation.query[name] = true
				}
			}
			content, _ := resolve(o["requestBody"])["content"].(map[string]any)
			properties(resolve(resolve(content["application/json"])["schema"]), operation.body)
			ops = append(ops, operation)
		}
	}
	return ops, nil
}

// matchOperation finds the operation of a request path (without /api/v1): the template with the
// most fixed parts wins (/applications/public before /applications/{uuid}).
func matchOperation(ops []specOperation, method, path string) (specOperation, bool) {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	best, fixed, found := specOperation{}, -1, false
	for _, op := range ops {
		if op.method != method || len(op.parts) != len(parts) {
			continue
		}
		n, ok := 0, true
		for i, part := range op.parts {
			switch {
			case strings.HasPrefix(part, "{"):
				ok = ok && parts[i] != ""
			case part == parts[i]:
				n++
			default:
				ok = false
			}
		}
		if ok && n > fixed {
			best, fixed, found = op, n, true
		}
	}
	return best, found
}

// missingRoute reports whether a request path matches a route of specMissingRoutes.
func missingRoute(method, path string) bool {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for route := range specMissingRoutes {
		m, template, _ := strings.Cut(route, " ")
		t := strings.Split(strings.Trim(template, "/"), "/")
		if m != method || len(t) != len(parts) {
			continue
		}
		ok := true
		for i := range t {
			ok = ok && (strings.HasPrefix(t[i], "{") && parts[i] != "" || t[i] == parts[i])
		}
		if ok {
			return true
		}
	}
	return false
}

// specProblems returns what in a request (path without /api/v1) the spec does not have.
func specProblems(ops []specOperation, method, path, rawQuery, body string) []string {
	op, ok := matchOperation(ops, method, path)
	if !ok {
		if missingRoute(method, path) {
			return nil
		}
		return []string{fmt.Sprintf("%s %s is not in api/openapi.json: fix the path, or add the route to "+
			"specMissingRoutes (internal/emulator/spec.go) with its line in routes/api.php", method, path)}
	}
	var problems []string
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		problems = append(problems, fmt.Sprintf("%s %s: query %q: %v", method, path, rawQuery, err))
	}
	for _, name := range sortedKeys(query) {
		if !op.query[name] && !slices.Contains(specMissingQuery[op.id], name) {
			problems = append(problems, fmt.Sprintf("%s %s: query parameter %q is not in %s of api/openapi.json "+
				"(add it to specMissingQuery with the controller line that reads it)", method, path, name, op.id))
		}
	}
	if strings.TrimSpace(body) == "" {
		return problems
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(body), &fields); err != nil {
		return append(problems, fmt.Sprintf("%s %s: the body is not a JSON object: %s", method, path, body))
	}
	var extra []string
	for name := range fields {
		if !op.body[name] && !slices.Contains(client.SpecMissingFields[op.id], name) {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	for _, name := range extra {
		problems = append(problems, fmt.Sprintf("%s %s: body field %q is not in %s of api/openapi.json "+
			"(add it to client.SpecMissingFields with the controller line that accepts it)", method, path, name, op.id))
	}
	return problems
}
