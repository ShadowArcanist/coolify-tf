package provider_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// TestCoverage pins what no acceptance test reaches: testdata/not-covered.txt lists each resource
// (coolify_x), data source (data.coolify_x) and action (action.coolify_x) that no TestAcc* test
// names, and each top-level attribute of a covered resource (coolify_x.attr) that no acceptance
// config sets. The test fails when the list changes, so a new item gets an acceptance test or a
// line in the file, on purpose. UPDATE_SNAPSHOTS=1 go test ./internal/provider/ -run TestCoverage
// writes the file again.
//
// The check is static. It starts at every TestAcc* function of internal/ and follows the names
// that the code uses (functions, methods, variables, constants of the same package and of acctest)
// and reads their string literals:
//   - a resource, data source or action counts when a literal has `resource "coolify_x"`,
//     `data "coolify_x"` or `action "coolify_x"`, or an address (coolify_x.name,
//     data.coolify_x.name), or when a test is named for it (TestAcc<Name>_<case> for coolify_<name>,
//     TestAcc<Name>DataSource_<case> for data.coolify_<name>);
//   - an attribute counts when a literal of the resource's package or of acctest sets it
//     (`attr =` or a block `attr {`), or when it is the key of a map literal ({"attr": value}, for
//     a config built from a map). Required attributes of a reached resource count. Computed-only
//     attributes do not count; the attributes of a resource that no acceptance test names are
//     not listed.
//
// A test that builds a config from parts names what it covers in a comment line of a reached
// function or variable that starts with `// covers:`, e.g.
// `// covers: coolify_x, coolify_x.attr, data.coolify_y;` (the `;` ends it, it may go on over
// several comment lines).
func TestCoverage(t *testing.T) {
	reach := reachAcceptanceTests(t, filepath.Join("..", "..", "internal"))

	p := provider.New("test")()
	var known, missing []string // every item; the items that no acceptance test reaches
	add := func(item string, covered bool) {
		known = append(known, item)
		if !covered {
			missing = append(missing, item)
		}
	}
	counts := map[string][2]int{} // covered, total by kind
	count := func(kind string, covered bool) {
		c := counts[kind]
		c[1]++
		if covered {
			c[0]++
		}
		counts[kind] = c
	}

	for _, factory := range p.Resources(t.Context()) {
		r := factory()
		meta := &resource.MetadataResponse{}
		r.Metadata(t.Context(), resource.MetadataRequest{ProviderTypeName: "coolify"}, meta)
		name := meta.TypeName
		resourceCovered := reach.names[name]
		add(name, resourceCovered)
		count("resources", resourceCovered)
		s := &resource.SchemaResponse{}
		r.Schema(t.Context(), resource.SchemaRequest{}, s)
		text := reach.text[packageDir(r)] + reach.text[reach.tests[name]] + reach.text["acctest"]
		var attrs []string
		isRequired := map[string]bool{}
		for attr, a := range s.Schema.Attributes {
			if a.IsRequired() || a.IsOptional() {
				attrs = append(attrs, attr)
			}
			isRequired[attr] = a.IsRequired()
		}
		for block := range s.Schema.Blocks {
			attrs = append(attrs, block)
		}
		for _, attr := range attrs {
			if !resourceCovered { // the resource is in the list already
				known = append(known, name+"."+attr)
				continue
			}
			set := regexp.MustCompile(`(^|[^\w.])` + regexp.QuoteMeta(attr) + `\s*(=($|[^=>])|\{)`)
			// A config of the resource sets its required attributes.
			covered := isRequired[attr] || set.MatchString(text) || reach.names[name+"."+attr]
			add(name+"."+attr, covered)
			count("attributes", covered)
		}
	}
	for _, factory := range p.DataSources(t.Context()) {
		meta := &datasource.MetadataResponse{}
		factory().Metadata(t.Context(), datasource.MetadataRequest{ProviderTypeName: "coolify"}, meta)
		covered := reach.names["data."+meta.TypeName]
		add("data."+meta.TypeName, covered)
		count("data sources", covered)
	}
	withActions, ok := p.(fwprovider.ProviderWithActions)
	if !ok {
		t.Fatal("the provider has no actions")
	}
	for _, factory := range withActions.Actions(t.Context()) {
		meta := &action.MetadataResponse{}
		factory().Metadata(t.Context(), action.MetadataRequest{ProviderTypeName: "coolify"}, meta)
		covered := reach.names["action."+meta.TypeName]
		add("action."+meta.TypeName, covered)
		count("actions", covered)
	}

	for _, kind := range []string{"resources", "attributes", "data sources", "actions"} {
		t.Logf("acceptance tests reach %d of %d %s", counts[kind][0], counts[kind][1], kind)
	}
	for note := range reach.names {
		if strings.HasPrefix(note, "covers:") && !slices.Contains(known, strings.TrimPrefix(note, "covers:")) {
			t.Errorf("a // covers: note names %q, which the provider does not have", strings.TrimPrefix(note, "covers:"))
		}
	}

	slices.Sort(missing)
	file := filepath.Join("testdata", "not-covered.txt")
	list := strings.Join(missing, "\n") + "\n"
	if os.Getenv("UPDATE_SNAPSHOTS") != "" {
		if err := os.WriteFile(file, []byte(list), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	pinned := strings.Fields(string(raw))
	var now, gone []string
	for _, item := range missing {
		if !slices.Contains(pinned, item) {
			now = append(now, item)
		}
	}
	for _, item := range pinned {
		if !slices.Contains(missing, item) {
			gone = append(gone, item)
		}
	}
	if len(now) > 0 || len(gone) > 0 {
		t.Errorf("internal/provider/testdata/not-covered.txt is out of date.\nWithout an acceptance test now: %v\n"+
			"With an acceptance test now: %v\nAdd an acceptance test, or run "+
			"UPDATE_SNAPSHOTS=1 go test ./internal/provider/ -run TestCoverage", now, gone)
	}
}

// packageDir returns the folder under internal/ of the package that defines a resource.
func packageDir(r any) string {
	typ := reflect.TypeOf(r)
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	return filepath.Base(typ.PkgPath())
}

// reached is what the acceptance tests reach.
type reached struct {
	text  map[string]string // the string literals, by package folder (e.g. "project")
	names map[string]bool   // coolify_x, data.coolify_x, action.coolify_x, the notes as names and "covers:" + name
	tests map[string]string // the package folder of the TestAcc<Name>_* tests of coolify_<name>
}

var (
	coverageBlock   = regexp.MustCompile(`(resource|data|action)\s+"(coolify_\w+)"`)
	coverageAcronym = regexp.MustCompile(`([A-Z]+)([A-Z][a-z])`) // DNSZone: DNS_Zone
	coverageWord    = regexp.MustCompile(`([a-z0-9])([A-Z])`)    // S3Storage: S3_Storage
	coverageAddress = regexp.MustCompile(`(^|[^\w.])(data\.)?(coolify_\w+)\.[a-z]`)
)

// reachAcceptanceTests parses the tests of every package under dir and the code of acctest, and
// follows the names from each TestAcc* function.
func reachAcceptanceTests(t *testing.T, dir string) reached {
	t.Helper()
	type decl struct {
		pkg  string
		node ast.Node
		src  string // the source with the doc comment
	}
	fset := token.NewFileSet()
	decls := map[string][]decl{} // by package folder + "." + name
	var roots, testNames []string
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pkg := entry.Name()
		files, _ := filepath.Glob(filepath.Join(dir, pkg, "*.go"))
		for _, path := range files {
			if pkg != "acctest" && !strings.HasSuffix(path, "_test.go") {
				continue
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			file, err := parser.ParseFile(fset, path, src, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			source := func(start, end token.Pos) string {
				return string(src[fset.Position(start).Offset:fset.Position(end).Offset])
			}
			for _, d := range file.Decls {
				switch d := d.(type) {
				case *ast.FuncDecl:
					start := d.Pos()
					if d.Doc != nil {
						start = d.Doc.Pos()
					}
					key := pkg + "." + d.Name.Name
					decls[key] = append(decls[key], decl{pkg, d, source(start, d.End())})
					if name, ok := strings.CutPrefix(d.Name.Name, "TestAcc"); ok && d.Recv == nil {
						roots = append(roots, key)
						testNames = append(testNames, pkg+"."+name)
					}
				case *ast.GenDecl:
					for _, spec := range d.Specs {
						v, ok := spec.(*ast.ValueSpec)
						if !ok {
							continue
						}
						start, end := v.Pos(), v.End()
						if v.Doc != nil {
							start = v.Doc.Pos()
						} else if !d.Lparen.IsValid() && d.Doc != nil {
							start = d.Doc.Pos()
						}
						if v.Comment != nil {
							end = v.Comment.End()
						}
						for _, n := range v.Names {
							key := pkg + "." + n.Name
							decls[key] = append(decls[key], decl{pkg, v, source(start, end)})
						}
					}
				}
			}
		}
	}

	r := reached{text: map[string]string{}, names: map[string]bool{}, tests: map[string]string{}}
	// TestAcc<Name>_<case> tests coolify_<name> (AGENTS.md "Test patterns"): ApplicationDNS is
	// coolify_application_dns, ProjectDataSource is data.coolify_project.
	for _, test := range testNames {
		pkg, name, _ := strings.Cut(test, ".")
		name, _, _ = strings.Cut(name, "_")
		snake := coverageAcronym.ReplaceAllString(name, "${1}_${2}")
		snake = strings.ToLower(coverageWord.ReplaceAllString(snake, "${1}_${2}"))
		if source, ok := strings.CutSuffix(snake, "_data_source"); ok {
			r.names["data.coolify_"+source] = true
		} else {
			r.names["coolify_"+snake] = true
			r.tests["coolify_"+snake] = pkg
			r.names["action.coolify_"+snake] = true
		}
	}
	seen := map[string]bool{}
	queue := slices.Clone(roots)
	for len(queue) > 0 {
		key := queue[0]
		queue = queue[1:]
		if seen[key] {
			continue
		}
		seen[key] = true
		for _, d := range decls[key] {
			var literals strings.Builder
			ast.Inspect(d.node, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.BasicLit:
					if n.Kind == token.STRING {
						s, err := strconv.Unquote(n.Value)
						if err == nil {
							literals.WriteString(s + "\n")
						}
					}
				case *ast.KeyValueExpr:
					// A map of attribute values that a test turns into a config: {"smtp_host": "x"}, not
					// a map of state checks: {"smtp_host": knownvalue.Null()}.
					call, _ := n.Value.(*ast.CallExpr)
					if call != nil {
						if fn, ok := call.Fun.(*ast.SelectorExpr); ok {
							if x, ok := fn.X.(*ast.Ident); ok && x.Name == "knownvalue" {
								break
							}
						}
					}
					if key, ok := n.Key.(*ast.BasicLit); ok && key.Kind == token.STRING {
						if s, err := strconv.Unquote(key.Value); err == nil {
							literals.WriteString(s + " = (a map key)\n")
						}
					}
				case *ast.SelectorExpr:
					if x, ok := n.X.(*ast.Ident); ok && x.Name == "acctest" {
						queue = append(queue, "acctest."+n.Sel.Name)
						return false
					}
					queue = append(queue, d.pkg+"."+n.Sel.Name) // a method or a field of this package
				case *ast.Ident:
					queue = append(queue, d.pkg+"."+n.Name)
				}
				return true
			})
			text := literals.String()
			r.text[d.pkg] += text
			for _, m := range coverageBlock.FindAllStringSubmatch(text, -1) {
				prefix := map[string]string{"resource": "", "data": "data.", "action": "action."}[m[1]]
				r.names[prefix+m[2]] = true
			}
			for _, m := range coverageAddress.FindAllStringSubmatch(text, -1) {
				r.names[m[2]+m[3]] = true
			}
			for _, note := range strings.Split(d.src, "// covers:")[1:] {
				note, _, _ = strings.Cut(note, ";")
				for _, name := range strings.Split(note, ",") {
					name = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "//"))
					r.names[name] = true
					r.names["covers:"+name] = true
				}
			}
		}
	}
	if len(roots) == 0 {
		t.Fatalf("no TestAcc* functions in %s", dir)
	}
	return r
}
