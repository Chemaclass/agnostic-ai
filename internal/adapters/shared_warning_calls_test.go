package adapters

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	warningModule      = "github.com/chemaclass/agnostic-ai"
	warningAdaptersPkg = warningModule + "/internal/adapters"
	warningEmitPkg     = warningAdaptersPkg + "/internal/emit"
	warningGolden      = "testdata/shared_warning_calls.golden"
)

func TestSharedWarningCallSites(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	inventory := newWarningInventory()
	// The host and the WebAssembly dependency closure can select different
	// production files. Type-check a selected package as a whole, then
	// inventory each file once.
	checkWarningPackages(t, root, runtime.GOARCH, nil, []string{"./..."}, inventory)
	checkWarningPackages(t, root, "wasm", []string{"GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0"}, []string{"./cmd/agnostic-ai-wasm"}, inventory)
	got, files := inventory.calls, inventory.files

	want := readWarningGolden(t)
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		for key := range want {
			if warningFileSelected(t, root, files, key) {
				delete(want, key)
			}
		}
		maps.Copy(want, got)
		var content strings.Builder
		content.WriteString("# Existing statically recognizable shared warning uses. Update with UPDATE_GOLDEN=1.\n")
		for _, key := range slices.Sorted(maps.Keys(want)) {
			fmt.Fprintf(&content, "%s\t%d\n", key, want[key])
		}
		if err := os.MkdirAll(filepath.Dir(warningGolden), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(warningGolden, []byte(content.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	for _, key := range slices.Sorted(maps.Keys(got)) {
		if got[key] > want[key] {
			t.Errorf("new shared warning fallback: %s (%d calls, %d allowed)", key, got[key], want[key])
		}
	}
	for _, key := range slices.Sorted(maps.Keys(want)) {
		if got[key] < want[key] && warningFileSelected(t, root, files, key) {
			t.Errorf("stale shared warning allowance: %s (%d calls, %d allowed)", key, got[key], want[key])
		}
	}
}

func readWarningGolden(t *testing.T) map[string]int {
	t.Helper()
	want := map[string]int{}
	data, err := os.ReadFile(warningGolden)
	if errors.Is(err, os.ErrNotExist) && os.Getenv("UPDATE_GOLDEN") == "1" {
		return want
	}
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		last := strings.LastIndexByte(line, '\t')
		if last < 0 {
			t.Fatalf("%s: missing count: %q", warningGolden, line)
		}
		key := line[:last]
		count, err := strconv.Atoi(line[last+1:])
		if err != nil || count <= 0 || want[key] != 0 {
			t.Fatalf("%s: invalid or duplicate allowance: %q", warningGolden, line)
		}
		want[key] = count
	}
	return want
}

func warningFileSelected(t *testing.T, root string, files map[string]bool, site string) bool {
	t.Helper()
	file, _, _ := strings.Cut(site, "\t")
	if files[file] {
		return true
	}
	// An existing file may be inactive under this host's build tags. A deleted
	// file cannot be active on another host, so remove its stale allowance.
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(file)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return errors.Is(err, os.ErrNotExist)
}

type warningInventory struct {
	calls   map[string]int
	files   map[string]bool
	scanned map[string]bool
}

func newWarningInventory() *warningInventory {
	return &warningInventory{
		calls:   map[string]int{},
		files:   map[string]bool{},
		scanned: map[string]bool{},
	}
}

type warningListedPackage struct {
	Dir        string
	ImportPath string
	Export     string
	GoFiles    []string
	Deps       []string
}

func checkWarningPackages(t *testing.T, root, arch string, env, patterns []string, inventory *warningInventory) {
	t.Helper()
	args := append([]string{"list", "-deps", "-export", "-json=Dir,ImportPath,Export,GoFiles,Deps"}, patterns...)
	cmd := exec.CommandContext(t.Context(), "go", args...)
	cmd.Dir = root
	cmd.Env = append(cmd.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, &stderr)
	}
	exports := map[string]string{}
	var source []warningListedPackage
	dec := json.NewDecoder(bytes.NewReader(data))
	for {
		var pkg warningListedPackage
		if err := dec.Decode(&pkg); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			t.Fatalf("read go list output: %v", err)
		}
		exports[pkg.ImportPath] = pkg.Export
		if (pkg.ImportPath != warningModule && !strings.HasPrefix(pkg.ImportPath, warningModule+"/")) ||
			pkg.ImportPath == warningAdaptersPkg+"/internal/adaptertest" || pkg.ImportPath == warningModule+"/internal/testutil" {
			continue
		}
		if pkg.ImportPath == warningEmitPkg || slices.Contains(pkg.Deps, warningEmitPkg) {
			source = append(source, pkg)
			continue
		}
		relative, err := filepath.Rel(root, pkg.Dir)
		if err != nil {
			t.Fatalf("locate selected package %s: %v", pkg.ImportPath, err)
		}
		for _, name := range pkg.GoFiles {
			inventory.files[filepath.ToSlash(filepath.Join(relative, name))] = true
		}
	}
	if len(source) == 0 {
		t.Fatalf("no warning source packages for %v", patterns)
	}
	fset := token.NewFileSet()
	conf := types.Config{
		Sizes: types.SizesFor("gc", arch),
		Importer: importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
			if file := exports[path]; file != "" {
				return os.Open(file)
			}
			return nil, fmt.Errorf("go list supplied no export data for %s", path)
		}),
	}
	for _, pkg := range source {
		dir, err := filepath.Rel(root, pkg.Dir)
		if err != nil {
			t.Fatalf("locate selected package %s: %v", pkg.ImportPath, err)
		}
		if !slices.ContainsFunc(pkg.GoFiles, func(name string) bool {
			return !inventory.scanned[filepath.ToSlash(filepath.Join(dir, name))]
		}) {
			continue
		}
		var parsed []*ast.File
		for _, name := range pkg.GoFiles {
			path := filepath.Join(pkg.Dir, name)
			relative := filepath.ToSlash(filepath.Join(dir, name))
			file, err := parser.ParseFile(fset, relative, readWarningSource(t, path), parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			parsed = append(parsed, file)
		}
		scanWarningCalls(t, fset, conf, pkg.ImportPath, parsed, inventory)
	}
}

func readWarningSource(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func scanWarningCalls(t *testing.T, fset *token.FileSet, conf types.Config, pkg string, parsed []*ast.File, inventory *warningInventory) {
	t.Helper()
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	if _, err := conf.Check(pkg, fset, parsed, info); err != nil {
		t.Fatalf("type-check %s: %v", pkg, err)
	}
	for _, file := range parsed {
		filename := fset.File(file.Pos()).Name()
		if strings.HasSuffix(filename, "_test.go") || inventory.scanned[filename] {
			continue
		}
		inventory.files[filename] = true
		inventory.scanned[filename] = true
		visit := func(scope string, body ast.Node) {
			ast.Inspect(body, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.Ident:
					if access := sharedWarningAccess(info.Uses[node]); access != "" {
						inventory.calls[filename+"\t"+scope+"\t"+"access "+access]++
					}
				case *ast.CallExpr:
					if kind := warningFallbackKind(info, node); kind != "" {
						inventory.calls[filename+"\t"+scope+"\t"+kind+" in "+warningCalleeName(warningCallObject(info, node.Fun))]++
					}
				}
				return true
			})
		}
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if decl.Body != nil {
					visit(warningCalleeName(info.Defs[decl.Name]), decl.Body)
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					if value, ok := spec.(*ast.ValueSpec); ok && len(value.Values) > 0 {
						var names []string
						for _, name := range value.Names {
							names = append(names, name.Name)
						}
						visit(strings.TrimPrefix(pkg, warningModule+"/")+"."+strings.Join(names, ","), value)
					}
				}
			}
		}
	}
}

func sharedWarningAccess(obj types.Object) string {
	if obj == nil || obj.Pkg() == nil || obj.Parent() != obj.Pkg().Scope() {
		return ""
	}
	pkg, name := obj.Pkg().Path(), obj.Name()
	switch obj.(type) {
	case *types.Func:
		if (pkg == warningAdaptersPkg || pkg == warningEmitPkg) && (name == "DefaultNotes" || name == "Warner" || name == "SetWarner" || name == "SetAsideNotes") {
			return warningCalleeName(obj)
		}
	case *types.Var:
		if pkg == warningEmitPkg && (name == "legacyNotes" || name == "warner" || name == "capabilityWarnState" || name == "coverageNoteState") {
			return strings.TrimPrefix(pkg, warningModule+"/") + "." + name
		}
	}
	return ""
}

func warningFallbackKind(info *types.Info, call *ast.CallExpr) string {
	callType := info.TypeOf(call.Fun)
	if callType == nil {
		return ""
	}
	sig, ok := callType.Underlying().(*types.Signature)
	if !ok {
		return ""
	}
	if selector, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		if selection := info.Selections[selector]; selection != nil && selection.Kind() == types.MethodVal && notesPointer(selection.Recv()) && explicitWarningNil(info, selector.X) {
			return "nil Notes receiver"
		}
	}
	params := sig.Params()
	argCount := len(call.Args)
	if argCount == 1 {
		if fn, ok := warningCallObject(info, call.Fun).(*types.Func); ok && fn.Name() == "FirstNotes" && fn.Pkg().Path() == warningEmitPkg && fn.Parent() == fn.Pkg().Scope() {
			if explicitWarningNil(info, call.Args[0]) {
				return "nil Notes collector"
			}
			if emptyWarningNotesSlice(info, call.Args[0]) {
				return "omitted Notes collector"
			}
		}
		if tuple, ok := info.TypeOf(call.Args[0]).(*types.Tuple); ok {
			if sig.Variadic() && tuple.Len() == params.Len()-1 && notesSlice(params.At(params.Len()-1).Type()) {
				return "omitted Notes collector"
			}
			return ""
		}
	}
	fixed := params.Len()
	if sig.Variadic() {
		fixed--
		if notesSlice(params.At(fixed).Type()) {
			if argCount == fixed {
				return "omitted Notes collector"
			}
			if argCount > fixed && explicitWarningNil(info, call.Args[fixed]) {
				return "nil Notes collector"
			}
			if call.Ellipsis.IsValid() && argCount > fixed && emptyWarningNotesSlice(info, call.Args[fixed]) {
				return "omitted Notes collector"
			}
		}
	}
	if argCount < fixed {
		return ""
	}
	for i := range fixed {
		if notesPointer(params.At(i).Type()) && explicitWarningNil(info, call.Args[i]) {
			return "nil Notes collector"
		}
	}
	return ""
}

func emptyWarningNotesSlice(info *types.Info, expr ast.Expr) bool {
	literal, ok := ast.Unparen(expr).(*ast.CompositeLit)
	return ok && len(literal.Elts) == 0 && notesSlice(info.TypeOf(literal))
}

func notesSlice(typ types.Type) bool {
	slice, ok := typ.Underlying().(*types.Slice)
	return ok && notesPointer(slice.Elem())
}

func notesPointer(typ types.Type) bool {
	pointer, ok := types.Unalias(typ).(*types.Pointer)
	if !ok {
		return false
	}
	named, ok := types.Unalias(pointer.Elem()).(*types.Named)
	return ok && named.Obj().Name() == "Notes" && named.Obj().Pkg().Path() == warningEmitPkg
}

func explicitWarningNil(info *types.Info, expr ast.Expr) bool {
	switch expr := ast.Unparen(expr).(type) {
	case *ast.Ident:
		return info.Uses[expr] == types.Universe.Lookup("nil")
	case *ast.CallExpr:
		return len(expr.Args) == 1 && info.Types[expr.Fun].IsType() && explicitWarningNil(info, expr.Args[0])
	}
	return false
}

func warningCallObject(info *types.Info, expr ast.Expr) types.Object {
	switch expr := ast.Unparen(expr).(type) {
	case *ast.Ident:
		return info.Uses[expr]
	case *ast.SelectorExpr:
		return info.Uses[expr.Sel]
	case *ast.IndexExpr:
		return warningCallObject(info, expr.X)
	case *ast.IndexListExpr:
		return warningCallObject(info, expr.X)
	}
	return nil
}

func warningCalleeName(obj types.Object) string {
	if fn, ok := obj.(*types.Func); ok {
		return strings.ReplaceAll(fn.FullName(), warningModule+"/", "")
	}
	if obj != nil {
		return obj.Name()
	}
	return "function value"
}

type warningFixtureImports map[string]*types.Package

func (imports warningFixtureImports) Import(path string) (*types.Package, error) {
	if pkg := imports[path]; pkg != nil {
		return pkg, nil
	}
	return nil, fmt.Errorf("unexpected fixture import %s", path)
}

func TestSharedWarningScanner_UsesTypesAndProductionFiles(t *testing.T) {
	fset := token.NewFileSet()
	parse := func(name, source string) *ast.File {
		t.Helper()
		f, err := parser.ParseFile(fset, name, source, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	emitSource := parse("emit.go", `package emit
		type Notes struct { warnings, coverage int }
		var legacyNotes Notes
		var capabilityWarnState = &legacyNotes.warnings
		var coverageNoteState = &legacyNotes.coverage
		func useLegacyState() { _, _ = capabilityWarnState, coverageNoteState }
		func DefaultNotes() *Notes { return &legacyNotes }
		func SetAsideNotes() func() { return func() {} }
		func FirstNotes(notes []*Notes) *Notes { return nil }
		func Warn(label string, notes ...*Notes) {}
	`)
	var conf types.Config
	emitPkg, err := conf.Check(warningEmitPkg, fset, []*ast.File{emitSource}, nil)
	if err != nil {
		t.Fatal(err)
	}
	core := newWarningInventory()
	scanWarningCalls(t, fset, conf, warningEmitPkg, []*ast.File{emitSource}, core)
	wantCore := map[string]int{
		"emit.go\tinternal/adapters/internal/emit.DefaultNotes\taccess internal/adapters/internal/emit.legacyNotes":           1,
		"emit.go\tinternal/adapters/internal/emit.capabilityWarnState\taccess internal/adapters/internal/emit.legacyNotes":    1,
		"emit.go\tinternal/adapters/internal/emit.coverageNoteState\taccess internal/adapters/internal/emit.legacyNotes":      1,
		"emit.go\tinternal/adapters/internal/emit.useLegacyState\taccess internal/adapters/internal/emit.capabilityWarnState": 1,
		"emit.go\tinternal/adapters/internal/emit.useLegacyState\taccess internal/adapters/internal/emit.coverageNoteState":   1,
	}
	if !maps.Equal(core.calls, wantCore) {
		t.Errorf("core inventory = %v, want %v", core.calls, wantCore)
	}
	conf.Importer = warningFixtureImports{warningEmitPkg: emitPkg}
	file := parse("sample.go", `package sample
		import warnings "`+warningEmitPkg+`"
		type Notes struct{}
		type Collector = warnings.Notes
		var capabilityWarnState, coverageNoteState = 1, 2
		type sink struct{}
		func DefaultNotes() {}
		func SetWarner() {}
		func SetAsideNotes() {}
		func Warn(label string, notes ...*Notes) {}
		func (sink) Warn(label string, notes ...*Collector) {}
		func pair() (string, *Collector) { return "", new(Collector) }
		func probe() {
			// DefaultNotes and Warn("comment") do not count.
			DefaultNotes()
			SetWarner()
			SetAsideNotes()
			_, _ = capabilityWarnState, coverageNoteState
			defer warnings.SetAsideNotes()()
			Warn("unrelated Notes")
			_ = warnings.DefaultNotes()
			_ = warnings.DefaultNotes
			_ = warnings.FirstNotes(nil)
			_ = warnings.FirstNotes([]*Collector{})
			warnings.Warn("omitted")
			warnings.Warn("omitted again")
			warnings.Warn("empty slice", []*Collector{}...)
			warnings.Warn("filled slice", []*Collector{new(Collector)}...)
			warnings.Warn("nil", (*Collector)(nil))
			warnings.Warn("present", new(Collector))
			warnings.Warn(pair())
			sink{}.Warn("method uses an alias of the real collector")
		}
	`)
	testFile := parse("sample_test.go", `package sample
		import warning "`+warningEmitPkg+`"
		func fixture() {
			_ = warning.DefaultNotes()
			warning.Warn("test-only")
		}
	`)
	wasmFile := parse("sample_js.go", `package sample
		import warnings "`+warningEmitPkg+`"
		func wasmProbe() {
			probe()
			warnings.Warn("WebAssembly-only")
		}
	`)
	inventory := newWarningInventory()
	scanWarningCalls(t, fset, conf, warningModule+"/sample", []*ast.File{file, testFile}, inventory)
	scanWarningCalls(t, fset, conf, warningModule+"/sample", []*ast.File{file, wasmFile}, inventory)
	want := map[string]int{
		"sample.go\tsample.probe\taccess internal/adapters/internal/emit.DefaultNotes":                    2,
		"sample.go\tsample.probe\taccess internal/adapters/internal/emit.SetAsideNotes":                   1,
		"sample.go\tsample.probe\tnil Notes collector in internal/adapters/internal/emit.FirstNotes":      1,
		"sample.go\tsample.probe\tomitted Notes collector in internal/adapters/internal/emit.FirstNotes":  1,
		"sample.go\tsample.probe\tomitted Notes collector in internal/adapters/internal/emit.Warn":        3,
		"sample_js.go\tsample.wasmProbe\tomitted Notes collector in internal/adapters/internal/emit.Warn": 1,
		"sample.go\tsample.probe\tnil Notes collector in internal/adapters/internal/emit.Warn":            1,
		"sample.go\tsample.probe\tomitted Notes collector in (sample.sink).Warn":                          1,
	}
	if !maps.Equal(inventory.calls, want) {
		t.Errorf("inventory = %v, want %v", inventory.calls, want)
	}
	if wantFiles := (map[string]bool{"sample.go": true, "sample_js.go": true}); !maps.Equal(inventory.files, wantFiles) {
		t.Errorf("production files = %v, want %v", inventory.files, wantFiles)
	}
}
