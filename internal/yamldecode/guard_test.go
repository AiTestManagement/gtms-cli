package yamldecode

// BUG-270 Decision 3: a source-reading guard with NO exceptions. It fails when any file
// outside this package decodes YAML with the library directly -- as a call in any of the
// three forms (whole document, one document from a decoder, a node into a value), as the
// decode function handed to other code (a method value or method expression), however the
// receiver is spelled, and whether or not the file imports the library (a *yaml.Node can be
// reached from another package). It reads internal/ and cmd/ only; test files are excluded
// (they decode YAML directly in many places), and repoguard/ and the okf-migrate tools live
// outside those trees (Decision 5), so they are excluded too.
//
// Strategy (BUG-270 REV-420 T1 / CLAUDE-001 / CODEX-002): rather than trust that a receiver
// is a bare variable in a yaml-importing file, the guard flags EVERY `.Decode` selector
// (called or handed on) in internal/ and cmd/ unless its receiver is proven -- in the same
// function -- to come from a known non-YAML decoder constructor (encoding/json, encoding/xml,
// encoding/gob, or this package's own wrapper), or to be a value of such a decoder type.
// yaml.Unmarshal / yaml.NewDecoder are flagged under every name the library is imported
// under, including a dot import (a bare `Unmarshal` / `NewDecoder`).

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const yamlImportPath = "gopkg.in/yaml.v3"

type finding struct {
	line int
	what string
}

// safeDecoderPath reports whether importPath is a decoder package whose NewDecoder /
// Decoder is NOT the YAML library (so a .Decode on one of its decoders is not a yaml decode).
func safeDecoderPath(importPath string) bool {
	switch importPath {
	case "encoding/json", "encoding/xml", "encoding/gob":
		return true
	}
	return importPath == "github.com/aitestmanagement/gtms-cli/internal/yamldecode" ||
		strings.HasSuffix(importPath, "/internal/yamldecode")
}

// scanYAMLDecodes returns every direct YAML-library decode in file.
func scanYAMLDecodes(fset *token.FileSet, file *ast.File) []finding {
	// Resolve every import name -> path, the set of names the yaml library is bound to, and
	// whether it is dot-imported.
	importPath := map[string]string{}
	yamlNames := map[string]bool{}
	dotYAML := false
	for _, imp := range file.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		name := ""
		if imp.Name != nil {
			name = imp.Name.Name
		} else if p == yamlImportPath {
			// gopkg.in/yaml.v3 declares package `yaml`, not the path basename "yaml.v3".
			name = "yaml"
		} else {
			name = p[strings.LastIndex(p, "/")+1:]
		}
		if name != "." && name != "_" {
			importPath[name] = p
		}
		if p == yamlImportPath {
			switch name {
			case ".":
				dotYAML = true
			case "_":
				// a blank import cannot be used to decode; nothing to flag
			default:
				yamlNames[name] = true
			}
		}
	}

	// parent[n] is the AST parent of n; used to find a node's enclosing function and to tell
	// a bare identifier apart from a selector's field.
	parent := map[ast.Node]ast.Node{}
	var stack []ast.Node
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if len(stack) > 0 {
			parent[n] = stack[len(stack)-1]
		}
		stack = append(stack, n)
		return true
	})

	// isSafeCtorCall reports whether expr is <pkg>.NewDecoder(...) for a non-YAML decoder pkg.
	isSafeCtorCall := func(expr ast.Expr) bool {
		call, ok := expr.(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "NewDecoder" {
			return false
		}
		pkg, ok := sel.X.(*ast.Ident)
		return ok && safeDecoderPath(importPath[pkg.Name])
	}
	// isSafeDecoderType reports whether a type expression is *pkg.Decoder / pkg.Decoder for a
	// non-YAML decoder pkg (so a param or var of that type is a safe .Decode receiver).
	isSafeDecoderType := func(texpr ast.Expr) bool {
		if star, ok := texpr.(*ast.StarExpr); ok {
			texpr = star.X
		}
		sel, ok := texpr.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Decoder" {
			return false
		}
		pkg, ok := sel.X.(*ast.Ident)
		return ok && safeDecoderPath(importPath[pkg.Name])
	}

	// safeIdentsFor computes the identifiers that are proven safe .Decode receivers within a
	// function body (params/vars typed as a safe decoder, and locals assigned from a safe
	// constructor). Keyed per function so a safe `dec` in one function does not excuse a
	// `dec *yaml.Node` in another (the shadowing hole REV-420 named).
	safeIdentsFor := func(body ast.Node, params *ast.FieldList) map[string]bool {
		safe := map[string]bool{}
		record := func(fl *ast.FieldList) {
			if fl == nil {
				return
			}
			for _, f := range fl.List {
				if isSafeDecoderType(f.Type) {
					for _, nm := range f.Names {
						safe[nm.Name] = true
					}
				}
			}
		}
		record(params)
		ast.Inspect(body, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.AssignStmt:
				for i, rhs := range v.Rhs {
					if i < len(v.Lhs) && isSafeCtorCall(rhs) {
						if id, ok := v.Lhs[i].(*ast.Ident); ok {
							safe[id.Name] = true
						}
					}
				}
			case *ast.ValueSpec:
				if isSafeDecoderType(v.Type) {
					for _, nm := range v.Names {
						safe[nm.Name] = true
					}
				}
				for i, val := range v.Values {
					if i < len(v.Names) && isSafeCtorCall(val) {
						safe[v.Names[i].Name] = true
					}
				}
			}
			return true
		})
		return safe
	}

	// safeFor memoises each function's safe set; enclosingSafe unions the sets of all
	// functions enclosing a node (a closure can use an outer function's safe decoder).
	safeFor := map[ast.Node]map[string]bool{}
	funcParams := func(n ast.Node) (ast.Node, *ast.FieldList) {
		switch f := n.(type) {
		case *ast.FuncDecl:
			if f.Body != nil {
				return f.Body, f.Type.Params
			}
		case *ast.FuncLit:
			return f.Body, f.Type.Params
		}
		return nil, nil
	}
	enclosingSafe := func(n ast.Node) map[string]bool {
		union := map[string]bool{}
		for p := parent[n]; p != nil; p = parent[p] {
			switch p.(type) {
			case *ast.FuncDecl, *ast.FuncLit:
				s, ok := safeFor[p]
				if !ok {
					body, params := funcParams(p)
					if body != nil {
						s = safeIdentsFor(body, params)
					} else {
						s = map[string]bool{}
					}
					safeFor[p] = s
				}
				for k := range s {
					union[k] = true
				}
			}
		}
		return union
	}

	var out []finding
	line := func(n ast.Node) int { return fset.Position(n.Pos()).Line }

	ast.Inspect(file, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.SelectorExpr:
			// yaml.Unmarshal / yaml.NewDecoder under any import name (call or value).
			if x, ok := v.X.(*ast.Ident); ok && yamlNames[x.Name] {
				if v.Sel.Name == "Unmarshal" {
					out = append(out, finding{line(v), "direct " + x.Name + ".Unmarshal (whole-document form or handed as a value)"})
				}
				if v.Sel.Name == "NewDecoder" {
					out = append(out, finding{line(v), "direct " + x.Name + ".NewDecoder (decoder form)"})
				}
			}
			// Any .Decode (called or handed on) whose receiver is not a proven non-YAML
			// decoder. This catches the node form for every receiver spelling and in files
			// that do not import yaml at all.
			if v.Sel.Name == "Decode" {
				recvSafe := false
				if id, ok := v.X.(*ast.Ident); ok {
					recvSafe = enclosingSafe(v)[id.Name]
				} else if isSafeCtorCall(v.X) {
					recvSafe = true
				}
				if !recvSafe {
					out = append(out, finding{line(v), "direct .Decode (node/decoder form) on a receiver not proven to be a non-YAML decoder"})
				}
			}
		case *ast.Ident:
			// Dot-imported library: a bare Unmarshal / NewDecoder (not a selector's field).
			if dotYAML && (v.Name == "Unmarshal" || v.Name == "NewDecoder") {
				if sel, ok := parent[v].(*ast.SelectorExpr); ok && sel.Sel == v {
					return true // this is x.Unmarshal, not the dot-imported one
				}
				out = append(out, finding{line(v), "direct " + v.Name + " via dot import of the YAML library"})
			}
		}
		return true
	})
	return out
}

func TestYAMLDecodeGuard_NoDirectDecodeOutsidePackage(t *testing.T) {
	root := guardModuleRoot(t)
	fset := token.NewFileSet()
	visited := 0
	var violations []string
	for _, subtree := range []string{"internal", "cmd"} {
		base := filepath.Join(root, subtree)
		err := filepath.Walk(base, func(path string, info os.FileInfo, werr error) error {
			if werr != nil {
				return werr
			}
			if info.IsDir() {
				if filepath.Base(path) == "yamldecode" && filepath.Dir(path) == filepath.Join(root, "internal") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, perr := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if perr != nil {
				return fmt.Errorf("parsing %s: %w", path, perr)
			}
			visited++
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			for _, fd := range scanYAMLDecodes(fset, f) {
				violations = append(violations, fmt.Sprintf("%s:%d: %s", rel, fd.line, fd.what))
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walking %s: %v", base, err)
		}
	}
	if visited == 0 {
		t.Fatal("guard visited no production Go files")
	}
	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("every YAML decode in shipped code must go through internal/yamldecode (BUG-270 Decision 3).\n"+
			"These files decode YAML with the library directly:\n  %s", strings.Join(violations, "\n  "))
	}
}

// TestYAMLDecodeGuard_Controls proves the scanner catches each forbidden form -- including
// the ones REV-420 found it missed -- and does not fire on a JSON/XML decode or on this
// package's wrapper (BUG-270 AC7).
func TestYAMLDecodeGuard_Controls(t *testing.T) {
	flagged := func(src string) []finding {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "synthetic.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parsing synthetic source: %v", err)
		}
		return scanYAMLDecodes(fset, f)
	}

	forbidden := map[string]string{
		"whole-document": `package p
import "gopkg.in/yaml.v3"
func f(data []byte) { var v any; _ = yaml.Unmarshal(data, &v) }`,
		"decoder": `package p
import ("io"; "gopkg.in/yaml.v3")
func f(r io.Reader) { var v any; _ = yaml.NewDecoder(r).Decode(&v) }`,
		"node-param": `package p
import "gopkg.in/yaml.v3"
func f(node *yaml.Node) { var v any; _ = node.Decode(&v) }`,
		// T1.1: receiver is not a plain identifier.
		"node-selector-receiver": `package p
import "gopkg.in/yaml.v3"
type h struct{ n *yaml.Node }
func f(x h) { var v any; _ = x.n.Decode(&v) }`,
		"node-index-receiver": `package p
import "gopkg.in/yaml.v3"
func f(n *yaml.Node) { var v any; _ = n.Content[0].Decode(&v) }`,
		"node-call-receiver": `package p
import "gopkg.in/yaml.v3"
func child(root *yaml.Node) *yaml.Node { return root }
func f(root *yaml.Node) { var b bool; _ = child(root).Decode(&b) }`,
		// T1.2: a node reached from another package, in a file with NO yaml import.
		"node-field-no-yaml-import": `package p
type carrier struct{ Node interface{ Decode(any) error } }
func f(c carrier) { var v any; _ = c.Node.Decode(&v) }`,
		"node-other-pkg-no-yaml-import": `package p
import "other"
func f() { n := other.Node(); var v any; _ = n.Decode(&v) }`,
		// T1.3: Decode handed on without being called.
		"method-value": `package p
import "gopkg.in/yaml.v3"
func f(n *yaml.Node) func(any) error { return n.Decode }`,
		"method-expression": `package p
import "gopkg.in/yaml.v3"
func f() func(*yaml.Node, any) error { return (*yaml.Node).Decode }`,
		// T1.4: dot import, and the blank-import sibling cannot decode so is not required here.
		"dot-import-unmarshal": `package p
import . "gopkg.in/yaml.v3"
func f(data []byte) { var v any; _ = Unmarshal(data, &v) }`,
		// T1.5: library imported twice under two names.
		"second-import-name": `package p
import y2 "gopkg.in/yaml.v3"
func f(data []byte) { var v any; _ = y2.Unmarshal(data, &v) }`,
		// T1.6: a safe dec in one function must not excuse a yaml node dec in another.
		"shadowed-identifier": `package p
import ("io"; "encoding/json"; "gopkg.in/yaml.v3")
func g(r io.Reader) { dec := json.NewDecoder(r); var v any; _ = dec.Decode(&v) }
func f(dec *yaml.Node) { var v any; _ = dec.Decode(&v) }`,
	}
	for name, src := range forbidden {
		if len(flagged(src)) == 0 {
			t.Errorf("control %q: a forbidden direct YAML decode was NOT flagged", name)
		}
	}

	allowed := map[string]string{
		"json-unmarshal": `package p
import "encoding/json"
func f(data []byte) { var v any; _ = json.Unmarshal(data, &v) }`,
		"json-decoder-inline": `package p
import ("encoding/json"; "io")
func f(r io.Reader) { var v any; _ = json.NewDecoder(r).Decode(&v) }`,
		"json-decoder-var": `package p
import ("encoding/json"; "io")
func f(r io.Reader) { d := json.NewDecoder(r); var v any; _ = d.Decode(&v) }`,
		"xml-decoder-param": `package p
import "encoding/xml"
func f(d *xml.Decoder) { var v any; _ = d.Decode(&v) }`,
		"yamldecode-wrapper-inline": `package p
import ("io"; yd "github.com/aitestmanagement/gtms-cli/internal/yamldecode")
func f(r io.Reader) { var v any; _ = yd.NewDecoder(r).Decode(&v) }`,
		"yamldecode-wrapper-var-in-yaml-file": `package p
import ("io"; "gopkg.in/yaml.v3"; yd "github.com/aitestmanagement/gtms-cli/internal/yamldecode")
func f(r io.Reader) *yaml.Node { dec := yd.NewDecoder(r); var rec yaml.Node; _ = dec.Decode(&rec); return &rec }`,
		"yaml-node-type-only": `package p
import "gopkg.in/yaml.v3"
func f() *yaml.Node { return &yaml.Node{Kind: yaml.MappingNode} }`,
	}
	for name, src := range allowed {
		if got := flagged(src); len(got) != 0 {
			t.Errorf("control %q: an allowed construct was wrongly flagged: %+v", name, got)
		}
	}
}

func guardModuleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	t.Fatal("could not locate the module root (go.mod)")
	return ""
}
