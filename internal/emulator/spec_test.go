package emulator

import (
	"strings"
	"testing"
)

// TestSpecProblems: the contract check finds a wrong path, a wrong body field and a wrong query
// parameter, and accepts a request that the spec has.
func TestSpecProblems(t *testing.T) {
	ops, err := loadSpec()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, method, path, query, body string
		want                            string // part of the one problem; "" for none
	}{
		{"ok", "PATCH", "/projects/abc", "", `{"name":"x","description":null}`, ""},
		{"fixed part wins", "POST", "/applications/public", "", `{"project_uuid":"p","custom_nginx_configuration":"x"}`, ""},
		{"query ok", "DELETE", "/applications/abc", "delete_volumes=true", "", ""},
		{"wrong path", "GET", "/project/abc", "", "", "GET /project/abc is not in api/openapi.json"},
		{"wrong method", "PUT", "/projects/abc", "", "", "PUT /projects/abc is not in api/openapi.json"},
		{"empty parameter", "GET", "/projects/", "", "", "GET /projects/ is not in api/openapi.json"},
		{"wrong field", "POST", "/projects", "", `{"name":"x","colour":"red"}`, `body field "colour" is not in create-project`},
		{"wrong query", "DELETE", "/applications/abc", "delete_everything=true", "", `query parameter "delete_everything" is not in delete-application-by-uuid`},
		{"not an object", "POST", "/projects", "", `["x"]`, "the body is not a JSON object"},
	} {
		t.Run(c.name, func(t *testing.T) {
			problems := specProblems(ops, c.method, c.path, c.query, c.body)
			switch {
			case c.want == "" && len(problems) > 0:
				t.Errorf("problems = %q, want none", problems)
			case c.want != "" && (len(problems) != 1 || !strings.Contains(problems[0], c.want)):
				t.Errorf("problems = %q, want one with %q", problems, c.want)
			}
		})
	}
}
