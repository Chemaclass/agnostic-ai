package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"text/scanner"
)

func TestPreview_MatchesShellAPIRoutes(t *testing.T) {
	t.Parallel()
	shell := shellAPIRoutes(t)
	preview := previewAPIRoutes(t)
	for _, route := range slices.Sorted(maps.Keys(shell)) {
		if !preview[route] {
			t.Errorf("%s is missing from preview.mjs", route)
		}
	}
	for _, route := range slices.Sorted(maps.Keys(preview)) {
		if !shell[route] {
			t.Errorf("%s is missing from (*shell).routes", route)
		}
	}
}

func shellAPIRoutes(t *testing.T) map[string]bool {
	t.Helper()
	files := token.NewFileSet()
	mainFile, err := parser.ParseFile(files, "main.go", nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	inboxFile, err := parser.ParseFile(files, "inbox.go", nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	constants := routeConstants(mainFile, inboxFile)
	for _, decl := range mainFile.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name.Name != "routes" {
			continue
		}
		receiver, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		if name, ok := receiver.X.(*ast.Ident); ok && name.Name == "shell" {
			return shellRoutePatterns(t, files, fn.Body, constants)
		}
	}
	t.Fatal("(*shell).routes is missing from main.go")
	return nil
}

func shellRoutePatterns(t *testing.T, files *token.FileSet, body *ast.BlockStmt, constants map[string]ast.Expr) map[string]bool {
	t.Helper()
	routes := make(map[string]bool)
	ast.Inspect(body, func(node ast.Node) bool {
		if _, ok := node.(*ast.FuncLit); ok {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		method, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || method.Sel.Name != "HandleFunc" {
			return true
		}
		pattern, err := routeString(call.Args[0], constants)
		if err != nil {
			t.Fatalf("%s: %v", files.Position(call.Pos()), err)
		}
		if isAPIRoute(pattern) {
			routes[pattern] = true
		}
		return false
	})
	return routes
}

func routeConstants(files ...*ast.File) map[string]ast.Expr {
	constants := make(map[string]ast.Expr)
	for _, file := range files {
		for _, decl := range file.Decls {
			group, ok := decl.(*ast.GenDecl)
			if !ok || group.Tok != token.CONST {
				continue
			}
			for _, spec := range group.Specs {
				values := spec.(*ast.ValueSpec)
				for i, value := range values.Values {
					constants[values.Names[i].Name] = value
				}
			}
		}
	}
	return constants
}

func routeString(expr ast.Expr, constants map[string]ast.Expr) (string, error) {
	switch expr := expr.(type) {
	case *ast.BasicLit:
		if expr.Kind == token.STRING {
			return strconv.Unquote(expr.Value)
		}
	case *ast.Ident:
		value, ok := constants[expr.Name]
		if !ok {
			return "", fmt.Errorf("cannot find route constant %s", expr.Name)
		}
		return routeString(value, constants)
	case *ast.BinaryExpr:
		if expr.Op == token.ADD {
			left, err := routeString(expr.X, constants)
			if err != nil {
				return "", err
			}
			right, err := routeString(expr.Y, constants)
			return left + right, err
		}
	case *ast.ParenExpr:
		return routeString(expr.X, constants)
	}
	return "", fmt.Errorf("cannot read route pattern %T", expr)
}

func previewAPIRoutes(t *testing.T) map[string]bool {
	t.Helper()
	path := filepath.Join("dev", "preview.mjs")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, table, found := strings.Cut(string(src), "\n  const routes = {")
	if !found {
		t.Fatalf("%s: cannot find the routes table", path)
	}
	var source scanner.Scanner
	source.Init(strings.NewReader(table))
	source.Mode = scanner.ScanStrings | scanner.ScanRawStrings | scanner.ScanChars | scanner.ScanComments | scanner.SkipComments
	// JavaScript uses single quotes for strings; Go's scanner still returns the whole token.
	source.Error = func(*scanner.Scanner, string) {}
	routes := make(map[string]bool)
	depth := 1
	var key string
	for tok := source.Scan(); tok != scanner.EOF; tok = source.Scan() {
		if key != "" && tok == ':' {
			routes[key] = true
		}
		key = ""
		switch tok {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return routes
			}
		case scanner.String, scanner.Char:
			literal := source.TokenText()
			if depth == 1 && len(literal) > 2 && isAPIRoute(literal[1:len(literal)-1]) {
				key = literal[1 : len(literal)-1]
			}
		}
	}
	t.Fatalf("%s: routes table has no closing brace", path)
	return nil
}

func isAPIRoute(pattern string) bool {
	method, path, _ := strings.Cut(pattern, " ")
	return method != "" && strings.HasPrefix(path, "/api/")
}
