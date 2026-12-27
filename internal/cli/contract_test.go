package cli

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type apiSpec struct {
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components struct {
		Schemas map[string]struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"schemas"`
	} `json:"components"`
}

// fields are the names (in small letters) a POST to this address reads.
func (s apiSpec) fields(path string) map[string]bool {
	out := map[string]bool{}
	var op struct {
		RequestBody struct {
			Content map[string]struct {
				Schema struct {
					Ref string `json:"$ref"`
				} `json:"schema"`
			} `json:"content"`
		} `json:"requestBody"`
	}
	_ = json.Unmarshal(s.Paths[path]["post"], &op)
	ref := op.RequestBody.Content["application/json"].Schema.Ref
	for k := range s.Components.Schemas[ref[strings.LastIndex(ref, "/")+1:]].Properties {
		out[strings.ToLower(k)] = true
	}
	return out
}

// TestContract compares every address written in the commands with the API's own
// description: HIOK_SPEC=/path/swagger.json go test ./internal/cli -run TestContract
func TestContract(t *testing.T) {
	file := os.Getenv("HIOK_SPEC")
	if file == "" {
		t.Skip("set HIOK_SPEC to the API's swagger.json")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var spec apiSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	const any1 = "\x00" // stands for a part of the address that is only known when it runs
	fits := func(method, path string) bool {
		path, _, _ = strings.Cut(path, "?")
		have := strings.Split(strings.ToLower(strings.Trim(path, "/")), "/")
		for p, ops := range spec.Paths {
			want := strings.Split(strings.ToLower(strings.Trim(p, "/")), "/")
			if len(want) != len(have) || (method != "" && ops[strings.ToLower(method)] == nil) {
				continue
			}
			same := true
			for i := range want {
				same = same && (want[i] == have[i] || strings.HasPrefix(want[i], "{") || strings.Contains(have[i], any1))
			}
			if same {
				return true
			}
		}
		return false
	}
	files, _ := filepath.Glob("*.go")
	set, checked := token.NewFileSet(), 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(set, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		var text func(e ast.Expr) string
		text = func(e ast.Expr) string {
			switch x := e.(type) {
			case *ast.BasicLit:
				if x.Kind == token.STRING {
					s := x.Value[1 : len(x.Value)-1]
					for _, verb := range []string{"%s", "%d", "%v", "%q"} {
						s = strings.ReplaceAll(s, verb, any1)
					}
					return s
				}
			case *ast.BinaryExpr:
				return text(x.X) + text(x.Y)
			case *ast.CallExpr:
				if s, ok := x.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Sprintf" {
					return text(x.Args[0])
				}
			}
			return any1
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			method := ""
			for _, a := range call.Args {
				s := text(a)
				switch s {
				case "GET", "POST", "PUT", "PATCH", "DELETE":
					method = s
				}
				if !strings.HasPrefix(s, "/api/") {
					continue
				}
				checked++
				if name, ok := call.Fun.(*ast.Ident); ok && (name.Name == "get" || name.Name == "listItems" || name.Name == "resolve" || name.Name == "idOf") {
					method = "GET"
				}
				if !fits(method, s) && !strings.HasSuffix(s, any1+any1) {
					t.Errorf("%s: the API has no %s %s", set.Position(a.Pos()), method, strings.ReplaceAll(s, any1, "…"))
				}
			}
			return true
		})
	}
	for _, r := range simpleResources {
		create := r.path
		if r.createPath != "" {
			create = r.createPath
		}
		for method, p := range map[string]string{"GET": r.path, "POST": create, "DELETE": r.path + "/" + any1} {
			if checked++; !fits(method, p) {
				t.Errorf("%s: the API has no %s %s", r.topic, method, p)
			}
		}
		known := spec.fields(create)
		for _, o := range r.options {
			if !known[strings.ToLower(o.json)] {
				t.Errorf("%s: POST %s does not read %q", r.topic, create, o.json)
			}
		}
	}
	if checked < 50 {
		t.Errorf("only %d addresses were found to check", checked)
	}
	t.Logf("%d addresses checked", checked)
}
