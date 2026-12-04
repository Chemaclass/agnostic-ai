package companionapp

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The Companion module checks its side of the same table.
func TestUpdateOutcomes_TheCLIWritesEveryDocumentedCodeAndNoOther(t *testing.T) {
	documented := documentedUpdateOutcomes(t, filepath.Join("..", "..", "companion", "README.md"))
	scan := updateOutcomeScan{files: token.NewFileSet(), codes: map[string][]string{}}
	scan.walk(t, "..")
	for _, place := range scan.unknown {
		t.Errorf("%s: cannot tell which outcome code this writes; pass a string literal", place)
	}
	for _, code := range slices.Sorted(maps.Keys(scan.codes)) {
		if !documented[code] {
			t.Errorf("the CLI writes %q, which companion/README.md does not list: %s", code, strings.Join(scan.codes[code], ", "))
		}
	}
	for _, code := range slices.Sorted(maps.Keys(documented)) {
		if scan.codes[code] == nil {
			t.Errorf("companion/README.md lists %q, which the CLI never writes", code)
		}
	}
}

func documentedUpdateOutcomes(t *testing.T, path string) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, table, found := strings.Cut(string(data), "| What happened | Outcome codes |")
	if !found {
		t.Fatal("companion/README.md has no outcome code table")
	}
	codes := map[string]bool{}
	for line := range strings.Lines(strings.TrimLeft(table, "\r\n")) {
		cells := strings.Split(strings.TrimSpace(line), "|")
		if len(cells) != 4 {
			break
		}
		for i, word := range strings.Split(cells[2], "`") {
			if i%2 == 1 {
				codes[word] = true
			}
		}
	}
	return codes
}

// updateOutcomeScan reads the outcome codes from the source: no run takes
// every failure path. It follows only the plain shapes the code uses, and
// reports an outcome it cannot trace to string literals as unknown, so a
// new way to pass a code fails the test instead of hiding from it.
type updateOutcomeScan struct {
	files   *token.FileSet
	codes   map[string][]string
	unknown []string
}

func (s *updateOutcomeScan) walk(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(s.files, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		// Only this package can call write or set an outcome field.
		local := file.Name.Name == "companionapp"
		for _, decl := range file.Decls {
			scope := outcomeScope{scan: s, root: decl, local: local, unsure: map[string]bool{}}
			if fn, ok := decl.(*ast.FuncDecl); ok {
				scope.function = fn.Name.Name
				scope.markUnsure(fn.Type)
			}
			scope.collect()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// outcomeScope is one top-level declaration. unsure holds the names whose
// value can come from outside it: parameters, results, loop variables and
// variables whose address is taken.
type outcomeScope struct {
	scan     *updateOutcomeScan
	root     ast.Node
	function string
	local    bool
	unsure   map[string]bool
}

func (o *outcomeScope) markUnsure(signature *ast.FuncType) {
	for _, list := range []*ast.FieldList{signature.Params, signature.Results} {
		if list == nil {
			continue
		}
		for _, field := range list.List {
			for _, name := range field.Names {
				o.unsure[name.Name] = true
			}
		}
	}
}

func (o *outcomeScope) collect() {
	ast.Inspect(o.root, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.FuncLit:
			o.markUnsure(node.Type)
		case *ast.RangeStmt:
			for _, variable := range []ast.Expr{node.Key, node.Value} {
				if name, ok := variable.(*ast.Ident); ok {
					o.unsure[name.Name] = true
				}
			}
		case *ast.UnaryExpr:
			if name, ok := node.X.(*ast.Ident); ok && node.Op == token.AND {
				o.unsure[name.Name] = true
			}
		}
		return true
	})
	called := map[ast.Expr]bool{}
	ast.Inspect(o.root, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.CallExpr:
			called[node.Fun] = true
			_, method := node.Fun.(*ast.SelectorExpr)
			switch name := calleeName(node.Fun); {
			case name == "UpdateError":
				o.argument(node, 0)
			case name == "write" && method && o.local:
				o.argument(node, 1)
			}
		case *ast.SelectorExpr:
			if node.Sel.Name == "write" && o.local && !called[node] {
				o.unknown(node)
			}
		case *ast.CompositeLit:
			o.literal(node)
		case *ast.AssignStmt:
			for i, target := range node.Lhs {
				field, ok := target.(*ast.SelectorExpr)
				switch {
				case !ok || !o.local || o.function == "write" || !strings.EqualFold(field.Sel.Name, "outcome"):
				case len(node.Lhs) == len(node.Rhs):
					o.outcome(node.Rhs[i], nil)
				default:
					o.unknown(node)
				}
			}
		}
		return true
	})
	if !o.local || o.function != "updateOutcome" && o.function != "companionOutcome" {
		return
	}
	ast.Inspect(o.root, func(node ast.Node) bool {
		if _, closure := node.(*ast.FuncLit); closure {
			return false
		}
		if result, ok := node.(*ast.ReturnStmt); ok && len(result.Results) == 1 {
			o.outcome(result.Results[0], nil)
		}
		return true
	})
}

func (o *outcomeScope) argument(call *ast.CallExpr, index int) {
	if index >= len(call.Args) {
		o.unknown(call)
		return
	}
	o.outcome(call.Args[index], nil)
}

// literal reads the outcome a struct literal sets. UpdateError builds its
// error from the outcome its callers pass, which their calls account for.
func (o *outcomeScope) literal(literal *ast.CompositeLit) {
	if !o.local || o.function == "UpdateError" {
		return
	}
	positional := false
	for _, element := range literal.Elts {
		pair, keyed := element.(*ast.KeyValueExpr)
		if !keyed {
			positional = true
		} else if key, ok := pair.Key.(*ast.Ident); ok && strings.EqualFold(key.Name, "outcome") {
			o.outcome(pair.Value, nil)
		}
	}
	if name := calleeName(literal.Type); positional && (name == "UpdateRecord" || name == "companionUpdateError") {
		o.unknown(literal)
	}
}

func (o *outcomeScope) unknown(node ast.Node) {
	o.scan.unknown = append(o.scan.unknown, o.scan.files.Position(node.Pos()).String())
}

func calleeName(callee ast.Expr) string {
	switch callee := callee.(type) {
	case *ast.Ident:
		return callee.Name
	case *ast.SelectorExpr:
		return callee.Sel.Name
	}
	return ""
}

// outcome adds the codes value can hold: a string literal, the code of a
// record this process holds or of an update error, the result of
// updateOutcome, or a local variable that only ever holds those.
func (o *outcomeScope) outcome(value ast.Expr, seen []string) {
	switch value := value.(type) {
	case *ast.BasicLit:
		if code, err := strconv.Unquote(value.Value); value.Kind == token.STRING && err == nil {
			o.scan.codes[code] = append(o.scan.codes[code], o.scan.files.Position(value.Pos()).String())
			return
		}
	case *ast.SelectorExpr:
		holder, _ := value.X.(*ast.SelectorExpr)
		recorded := value.Sel.Name == "Outcome" && holder != nil && (holder.Sel.Name == "want" || holder.Sel.Name == "last")
		if o.local && (recorded || value.Sel.Name == "outcome") {
			return
		}
	case *ast.CallExpr:
		if name := calleeName(value.Fun); o.local && (name == "updateOutcome" || name == "companionOutcome") {
			return
		}
	case *ast.Ident:
		values := o.assignedTo(value.Name)
		if o.function != "" && !o.unsure[value.Name] && len(values) > 0 && !slices.Contains(seen, value.Name) {
			for _, assigned := range values {
				o.outcome(assigned, append(seen, value.Name))
			}
			return
		}
	}
	o.unknown(value)
}

// assignedTo lists what the declaration assigns to the variable name. A
// value that comes with others from one call is listed as that call, which
// outcome rejects.
func (o *outcomeScope) assignedTo(name string) []ast.Expr {
	var values []ast.Expr
	add := func(targets []string, sources []ast.Expr) {
		for i, target := range targets {
			switch {
			case target != name:
			case len(targets) == len(sources):
				values = append(values, sources[i])
			case len(sources) == 1:
				values = append(values, sources[0])
			}
		}
	}
	ast.Inspect(o.root, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.AssignStmt:
			targets := make([]string, len(node.Lhs))
			for i, target := range node.Lhs {
				if plain, ok := target.(*ast.Ident); ok {
					targets[i] = plain.Name
				}
			}
			add(targets, node.Rhs)
		case *ast.ValueSpec:
			targets := make([]string, len(node.Names))
			for i, target := range node.Names {
				targets[i] = target.Name
			}
			add(targets, node.Values)
		}
		return true
	})
	return values
}
