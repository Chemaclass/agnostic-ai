package adapters

import (
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

var updateOptionalInterfaces = flag.Bool("update", false, "rewrite the optional adapter interface golden table")

func TestOptionalInterfaces_Implementers(t *testing.T) {
	interfaces := []reflect.Type{
		reflect.TypeFor[AgentEffortSettings](),
		reflect.TypeFor[AgentEmitter](),
		reflect.TypeFor[CheckedUserMCPRenderer](),
		reflect.TypeFor[CommandEmitter](),
		reflect.TypeFor[HookAccepter](),
		reflect.TypeFor[HookEventSource](),
		reflect.TypeFor[HookFileProvider](),
		reflect.TypeFor[HookMatcherCoverer](),
		reflect.TypeFor[HookRunDocumentProvider](),
		reflect.TypeFor[HookRunHandlerProvider](),
		reflect.TypeFor[ManualOnlySkillReader](),
		reflect.TypeFor[NativeMemoryStorer](),
		reflect.TypeFor[RepoMemoryFiler](),
		reflect.TypeFor[SettingsEffortAccepter](),
		reflect.TypeFor[SkillRenderer](),
		reflect.TypeFor[SkillSidecarRenderer](),
		reflect.TypeFor[SpecFileRenderer](),
		reflect.TypeFor[UserHookArrayRenderer](),
		reflect.TypeFor[UserMCPArrayRenderer](),
		reflect.TypeFor[UserMCPRenderer](),
		reflect.TypeFor[UserMCPTableRenderer](),
		reflect.TypeFor[agentCapabilityTranslator](),
		reflect.TypeFor[agentCoverage](),
		reflect.TypeFor[agentMCPInliner](),
		reflect.TypeFor[agentWideningReporter](),
		reflect.TypeFor[alwaysOnRuler](),
		reflect.TypeFor[capabilityWidener](),
		reflect.TypeFor[claudeSyntaxDeclarer](),
		reflect.TypeFor[commandCoverage](),
		reflect.TypeFor[commandNamespacer](),
		reflect.TypeFor[entryPointPathDeclarer](),
		reflect.TypeFor[entryPointRuleImporter](),
		reflect.TypeFor[entryPointRuleInliner](),
		reflect.TypeFor[entryPointRuleReader](),
		reflect.TypeFor[fileImportReader](),
		reflect.TypeFor[foreignClaudeModelDeclarer](),
		reflect.TypeFor[gitignoreHinter](),
		reflect.TypeFor[hookHandlerKeyDeclarer](),
		reflect.TypeFor[hookPathDeclarer](),
		reflect.TypeFor[mcpCommandListAccepter](),
		reflect.TypeFor[mcpEnvRefDeclarer](),
		reflect.TypeFor[mcpLaunchViewer](),
		reflect.TypeFor[mcpReferenceRewriter](),
		reflect.TypeFor[mcpTransportDeclarer](),
		reflect.TypeFor[nativeOverviewer](),
		reflect.TypeFor[nativePersonalMemory](),
		reflect.TypeFor[pathRuleEntryPointDeclarer](),
		reflect.TypeFor[permissionCapabilityTranslator](),
		reflect.TypeFor[permissionContextTranslator](),
		reflect.TypeFor[protectedPathsCoverage](),
		reflect.TypeFor[referenceFormDeclarer](),
		reflect.TypeFor[rulesFileWriter](),
		reflect.TypeFor[scopeCapabilityDeclarer](),
		reflect.TypeFor[skillNotesRenderer](),
		reflect.TypeFor[skillRestrictionValidator](),
		reflect.TypeFor[skillToolTranslator](),
		reflect.TypeFor[skillValidator](),
		reflect.TypeFor[specRefuser](),
		reflect.TypeFor[specVariablePathDeclarer](),
		reflect.TypeFor[toolCapabilityProvider](),
		reflect.TypeFor[userArrayCanonicalizer](),
		reflect.TypeFor[userHookPlatformRenderer](),
		reflect.TypeFor[userMCPArrayIdentityValidator](),
	}
	slices.SortFunc(interfaces, func(a, b reflect.Type) int { return strings.Compare(a.Name(), b.Name()) })
	checkOptionalInterfaceInventory(t, interfaces)

	// Names lists the built-in registry. External adapters are discovered through PATH.
	var rows []string
	for _, target := range Names() {
		adapterType := reflect.TypeOf(registry[target])
		before := len(rows)
		for _, iface := range interfaces {
			if adapterType.Implements(iface) {
				rows = append(rows, target+" "+iface.Name())
			}
		}
		if len(rows) == before {
			rows = append(rows, target+" -")
		}
	}

	const golden = "testdata/optional_interfaces.golden"
	const regenerate = "go test ./internal/adapters -run '^TestOptionalInterfaces_Implementers$' -count=1 -args -update"
	got := strings.Join(rows, "\n") + "\n"
	if *updateOptionalInterfaces {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read %s: %v (regenerate with %s)", golden, err, regenerate)
	}
	if got == string(want) {
		return
	}
	prior := strings.Split(strings.TrimSuffix(string(want), "\n"), "\n")
	for _, row := range prior {
		if !slices.Contains(rows, row) {
			t.Errorf("missing target and interface pair %q", row)
		}
	}
	for _, row := range rows {
		if !slices.Contains(prior, row) {
			t.Errorf("unexpected target and interface pair %q", row)
		}
	}
	t.Errorf("%s differs from the registry. Regenerate with %s", golden, regenerate)
}

func checkOptionalInterfaceInventory(t *testing.T, interfaces []reflect.Type) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "optional.go", nil, 0)
	if err != nil {
		t.Fatalf("parse optional.go: %v", err)
	}
	var declared []string
	ast.Inspect(file, func(node ast.Node) bool {
		spec, ok := node.(*ast.TypeSpec)
		if ok {
			if _, ok := spec.Type.(*ast.InterfaceType); ok {
				declared = append(declared, spec.Name.Name)
			}
		}
		return true
	})
	slices.Sort(declared)
	var listed []string
	for _, iface := range interfaces {
		listed = append(listed, iface.Name())
	}
	if !slices.Equal(listed, declared) {
		t.Fatalf("optional interface inventory = %v, want the declarations in optional.go %v", listed, declared)
	}
}
