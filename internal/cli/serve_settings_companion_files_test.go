package cli

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/companionapp"
)

func TestCompanionFiles_MatchServeJSONFields(t *testing.T) {
	settings := readCompanionSource(t, "settings.go")
	settingFields := companionSourceJSONFields(t, companionSourceStruct(t, settings, "settings"), nil)
	for key, field := range companionSwitchFields {
		if settingFields[field] != 1 {
			t.Errorf("companion/settings.go: settings must have one JSON field %q for switch %q, found %d", field, key, settingFields[field])
		}
	}

	preferences := readCompanionSource(t, "preferences.go")
	watch := readCompanionSource(t, "settings_watch.go")
	stateFields := companionSourceJSONFields(t, companionSourceStruct(t, watch, "companionState"), map[string]*ast.StructType{
		"preferences": companionSourceStruct(t, preferences, "preferences"),
	})
	for field := range reflect.TypeFor[settingsCompanionLive]().Fields() {
		name := companionJSONFieldName(field.Tag, field.Name)
		if field.IsExported() && name != "" && stateFields[name] != 1 {
			t.Errorf("companion/settings_watch.go: companionState must have one JSON field %q for settingsCompanionLive.%s, found %d", name, field.Name, stateFields[name])
		}
	}
	if stateFields["pid"] != 1 {
		t.Errorf("companion/settings_watch.go: companionState must have one JSON field \"pid\", found %d", stateFields["pid"])
	}
	if got := companionSourceStateFile(t, watch); got != companionapp.StateFile {
		t.Errorf("companion/settings_watch.go: stateFile = %q, want companionapp.StateFile (%q)", got, companionapp.StateFile)
	}
}

func readCompanionSource(t *testing.T, name string) *ast.File {
	t.Helper()
	path := filepath.Join("..", "..", "companion", name)
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func companionSourceStruct(t *testing.T, file *ast.File, name string) *ast.StructType {
	t.Helper()
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, raw := range gen.Specs {
			spec := raw.(*ast.TypeSpec)
			if strct, ok := spec.Type.(*ast.StructType); ok && spec.Name.Name == name {
				return strct
			}
		}
	}
	t.Fatalf("no Companion struct named %s", name)
	return nil
}

func companionSourceJSONFields(t *testing.T, strct *ast.StructType, embedded map[string]*ast.StructType) map[string]int {
	t.Helper()
	direct := map[string]int{}
	promoted := map[string]int{}
	for _, field := range strct.Fields.List {
		var tag reflect.StructTag
		if field.Tag != nil {
			value, err := strconv.Unquote(field.Tag.Value)
			if err != nil {
				t.Fatal(err)
			}
			tag = reflect.StructTag(value)
		}
		if len(field.Names) == 0 {
			typ := field.Type
			if ptr, ok := typ.(*ast.StarExpr); ok {
				typ = ptr.X
			}
			if ref, ok := typ.(*ast.Ident); ok && embedded[ref.Name] != nil {
				if name, _, _ := strings.Cut(tag.Get("json"), ","); name == "" {
					for name, count := range companionSourceJSONFields(t, embedded[ref.Name], nil) {
						promoted[name] += count
					}
				} else if name := companionJSONFieldName(tag, ref.Name); name != "" {
					direct[name]++
				}
			}
		}
		for _, fieldName := range field.Names {
			name := companionJSONFieldName(tag, fieldName.Name)
			if fieldName.IsExported() && name != "" {
				direct[name]++
			}
		}
	}
	maps.Copy(promoted, direct)
	return promoted
}

func companionJSONFieldName(tag reflect.StructTag, field string) string {
	value := tag.Get("json")
	if value == "-" {
		return ""
	}
	if name, _, _ := strings.Cut(value, ","); name != "" {
		return name
	}
	return field
}

func companionSourceStateFile(t *testing.T, file *ast.File) string {
	t.Helper()
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, raw := range gen.Specs {
			spec := raw.(*ast.ValueSpec)
			for i, name := range spec.Names {
				if name.Name != "stateFile" || i >= len(spec.Values) {
					continue
				}
				if literal, ok := spec.Values[i].(*ast.BasicLit); ok && literal.Kind == token.STRING {
					value, err := strconv.Unquote(literal.Value)
					if err != nil {
						t.Fatal(err)
					}
					return value
				}
			}
		}
	}
	t.Fatal("companion/settings_watch.go: stateFile must be a string constant")
	return ""
}
