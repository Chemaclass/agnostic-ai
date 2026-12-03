package integration

import (
	"cmp"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/authority"
	"github.com/chemaclass/agnostic-ai/internal/conversations"
	"github.com/chemaclass/agnostic-ai/internal/overview"
)

func TestUIContract_MatchesGoJSONFields(t *testing.T) {
	path := filepath.Join(repoRoot(t), "ui", "src", "contract.ts")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	types := readTypeScriptContract(string(source))
	pairs := uiContractPairs()
	for _, goType := range slices.SortedFunc(maps.Keys(pairs), func(a, b reflect.Type) int {
		return cmp.Compare(a.String(), b.String())
	}) {
		for _, path := range pairs[goType] {
			t.Run(goType.String()+"/"+path, func(t *testing.T) {
				fields, err := types.fieldsAt(path)
				if err != nil {
					t.Fatal(err)
				}
				names := jsonContractNames(goType)
				omitted := uiContractOmissions[goType]
				for _, field := range slices.Sorted(maps.Keys(omitted)) {
					_, declared := fields[field]
					if !names[field] || declared || omitted[field] == "" {
						t.Errorf("stale or unexplained omission for %s.%s", goType, field)
					}
				}
				for _, field := range slices.Sorted(maps.Keys(names)) {
					if _, declared := fields[field]; !declared && omitted[field] == "" {
						t.Errorf("Go JSON field %s.%s is missing from contract.ts %s", goType, field, path)
					}
				}
				for _, field := range slices.Sorted(maps.Keys(fields)) {
					if !names[field] {
						t.Errorf("contract.ts field %s.%s is missing from Go JSON type %s", path, field, goType)
					}
				}
			})
		}
	}
}

func TestUIContract_AccountsForEveryExportedGoStruct(t *testing.T) {
	recorded := map[string]bool{}
	for goType := range uiContractPairs() {
		recorded[goType.String()] = true
	}
	for goType, reason := range uiContractExcludedTypes {
		name := goType.String()
		if recorded[name] || strings.TrimSpace(reason) == "" {
			t.Errorf("%s must have either a TypeScript shape or a reason for exclusion", name)
		}
		recorded[name] = true
	}
	root := repoRoot(t)
	for _, pkg := range []string{"authority", "conversations", "overview"} {
		path := filepath.Join(root, "internal", pkg, "types.go")
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range file.Decls {
			decl, ok := node.(*ast.GenDecl)
			if !ok || decl.Tok != token.TYPE {
				continue
			}
			for _, spec := range decl.Specs {
				typ := spec.(*ast.TypeSpec)
				if _, isStruct := typ.Type.(*ast.StructType); !isStruct || !typ.Name.IsExported() {
					continue
				}
				name := file.Name.Name + "." + typ.Name.Name
				if !recorded[name] {
					t.Errorf("%s is an exported struct with no TypeScript shape or reason for exclusion", name)
				}
				delete(recorded, name)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(recorded)) {
		t.Errorf("%s is mapped or excluded but is outside the three scoped Go files", name)
	}
}

func uiContractPairs() map[reflect.Type][]string {
	pairs := map[reflect.Type][]string{
		reflect.TypeFor[authority.View]():                {"AuthorityView"},
		reflect.TypeFor[overview.View]():                 {"OverviewView"},
		reflect.TypeFor[overview.FieldEdit]():            {"SettingField.editable"},
		reflect.TypeFor[overview.FieldEditSource]():      {"SettingField.editable.sources"},
		reflect.TypeFor[overview.FieldSource]():          {"SettingField.set"},
		reflect.TypeFor[overview.StageTarget]():          {"Stage.targets"},
		reflect.TypeFor[overview.ToolInfo]():             {"ToolListing.tools"},
		reflect.TypeFor[overview.SyncFile]():             {"TargetSync.files"},
		reflect.TypeFor[conversations.View]():            {"ConversationsView"},
		reflect.TypeFor[conversations.Source]():          {"ConversationSource"},
		reflect.TypeFor[conversations.Route]():           {"ConversationRoute"},
		reflect.TypeFor[conversations.ApprovalsNote]():   {"ConversationApprovals"},
		reflect.TypeFor[conversations.ThreadSummary]():   {"ConversationThreadSummary"},
		reflect.TypeFor[conversations.MailboxClaims]():   {"ConversationsView.mailboxClaims"},
		reflect.TypeFor[conversations.MailboxConflict](): {"ConversationMailboxConflict"},
		reflect.TypeFor[conversations.Ref](): {
			"Conversation.parent",
			"ConversationThreadSummary.with",
			"ConversationMailboxConflict.requester",
			"ConversationMailboxConflict.holder",
			"ConversationMailboxConflict.sender",
		},
		reflect.TypeFor[conversations.CloudRef]():  {"Conversation.cloud"},
		reflect.TypeFor[conversations.OpenReply](): {"ConversationOpenReply"},
	}
	for _, goType := range []reflect.Type{
		reflect.TypeFor[authority.Source](),
		reflect.TypeFor[authority.SpecRef](),
		reflect.TypeFor[authority.Project](),
		reflect.TypeFor[authority.Evidence](),
		reflect.TypeFor[authority.Snapshot](),
		reflect.TypeFor[authority.HarnessOption](),
		reflect.TypeFor[authority.ExecutionIdentity](),
		reflect.TypeFor[authority.InstalledFile](),
		reflect.TypeFor[authority.InstalledState](),
		reflect.TypeFor[authority.Harness](),
		reflect.TypeFor[authority.SubjectSummary](),
		reflect.TypeFor[authority.ToolScope](),
		reflect.TypeFor[authority.MCPScope](),
		reflect.TypeFor[authority.Subject](),
		reflect.TypeFor[authority.EffectCounts](),
		reflect.TypeFor[authority.Domain](),
		reflect.TypeFor[authority.Transport](),
		reflect.TypeFor[authority.Provider](),
		reflect.TypeFor[authority.Identity](),
		reflect.TypeFor[authority.Matches](),
		reflect.TypeFor[authority.Grant](),
		reflect.TypeFor[authority.Enforcement](),
		reflect.TypeFor[authority.RouteStatus](),
		reflect.TypeFor[authority.RouteCoverage](),
		reflect.TypeFor[authority.Operation](),
		reflect.TypeFor[authority.Resource](),
		reflect.TypeFor[authority.Edge](),
		reflect.TypeFor[authority.SecretRef](),
		reflect.TypeFor[authority.SecretRights](),
		reflect.TypeFor[authority.Secret](),
		reflect.TypeFor[authority.Uncertainty](),
		reflect.TypeFor[authority.SupportedAction](),
		reflect.TypeFor[authority.Explanations](),
		reflect.TypeFor[authority.Change](),
		reflect.TypeFor[authority.Proposal](),
		reflect.TypeFor[authority.EffectChange](),
		reflect.TypeFor[authority.ImpactSummary](),
		reflect.TypeFor[authority.FileDiff](),
		reflect.TypeFor[authority.ImpactResult](),

		reflect.TypeFor[overview.KindCount](),
		reflect.TypeFor[overview.KindSupport](),
		reflect.TypeFor[overview.ItemFinding](),
		reflect.TypeFor[overview.SectionItem](),
		reflect.TypeFor[overview.BuiltinAbout](),
		reflect.TypeFor[overview.ToolListing](),
		reflect.TypeFor[overview.Value](),
		reflect.TypeFor[overview.Stage](),
		reflect.TypeFor[overview.Section](),
		reflect.TypeFor[overview.NativeServer](),
		reflect.TypeFor[overview.NativeHolder](),
		reflect.TypeFor[overview.SettingField](),
		reflect.TypeFor[overview.ValueOrigin](),
		reflect.TypeFor[overview.TargetValue](),
		reflect.TypeFor[overview.TargetSync](),
		reflect.TypeFor[overview.TargetSupport](),
		reflect.TypeFor[overview.ToolChoice](),
		reflect.TypeFor[overview.ToolCatalog](),
		reflect.TypeFor[overview.Health](),
		reflect.TypeFor[overview.Improvements](),
		reflect.TypeFor[overview.Gap](),

		reflect.TypeFor[conversations.StuckShell](),
		reflect.TypeFor[conversations.Conversation](),
		reflect.TypeFor[conversations.ApprovedCall](),
	} {
		pairs[goType] = []string{goType.Name()}
	}
	return pairs
}

var uiContractExcludedTypes = map[reflect.Type]string{
	reflect.TypeFor[overview.Document]():                   "The CLI passes the source document into the Go overview builder.",
	reflect.TypeFor[overview.FieldNote]():                  "The Go overview builder receives this coverage note as input.",
	reflect.TypeFor[overview.Finding]():                    "The CLI passes raw results to the Go builder, which exposes ItemFinding.",
	reflect.TypeFor[conversations.PendingRequest]():        "Pending approval requests are stripped from the browser view.",
	reflect.TypeFor[conversations.PendingInput]():          "The input belongs to a pending approval request hidden from the browser.",
	reflect.TypeFor[conversations.MailboxWaitingMessage](): "The companion displays delivery status for the queued message.",
}

var uiContractOmissions = map[reflect.Type]map[string]string{
	reflect.TypeFor[authority.Grant](): {
		"redacted": "The server uses the flag to reject proposals. The browser has the marker in rule.",
	},
	reflect.TypeFor[conversations.ApprovalsNote](): {
		"pending": "The server strips held approval requests for callers without the companion secret.",
	},
	reflect.TypeFor[conversations.Source](): {
		"needs": "The companion uses the command name for prerequisite setup. The browser displays note.",
	},
	reflect.TypeFor[conversations.ThreadSummary](): {
		"waitingMessage": "The companion shows delivery status for the queued message.",
	},
}

type jsonContractField struct {
	depth     int
	tagged    bool
	ambiguous bool
}

func jsonContractNames(root reflect.Type) map[string]bool {
	fields := map[string]jsonContractField{}
	active := map[reflect.Type]bool{}
	var visit func(reflect.Type, int)
	visit = func(t reflect.Type, depth int) {
		if active[t] {
			return
		}
		active[t] = true
		defer delete(active, t)
		for f := range t.Fields() {
			typ := f.Type
			if typ.Kind() == reflect.Pointer {
				typ = typ.Elem()
			}
			embeddedStruct := f.Anonymous && typ.Kind() == reflect.Struct
			tag := f.Tag.Get("json")
			if tag == "-" || !f.IsExported() && !embeddedStruct {
				continue
			}
			name, _, _ := strings.Cut(tag, ",")
			if name == "" && embeddedStruct {
				visit(typ, depth+1)
				continue
			}
			tagged := name != ""
			if !tagged {
				name = f.Name
			}
			prior, ok := fields[name]
			switch {
			case !ok, depth < prior.depth, depth == prior.depth && tagged && !prior.tagged:
				fields[name] = jsonContractField{depth: depth, tagged: tagged}
			case depth == prior.depth && tagged == prior.tagged:
				prior.ambiguous = true
				fields[name] = prior
			}
		}
	}
	visit(root, 0)
	names := map[string]bool{}
	for name, f := range fields {
		if !f.ambiguous {
			names[name] = true
		}
	}
	return names
}

func TestUIContract_ReadsEmbeddedGoAndNestedTypeScriptFields(t *testing.T) {
	type summary struct {
		Promoted string `json:"promoted"`
		Skipped  string `json:"-"`
	}
	type reply struct {
		summary `json:",inline"`
		Child   summary `json:"child"`
		Default string
	}
	source := `
		export type Common = { promoted: string }
		export interface Reply extends Common {
		  readonly child?: { promoted: Record<string, { ignored: string }>; marker?: '}' }
		  /* Property-looking text inside a comment: ignored */
		  Default: string
		}
	`
	types := readTypeScriptContract(source)
	got, err := types.fieldsAt("Reply")
	if err != nil {
		t.Fatal(err)
	}
	want := slices.Sorted(maps.Keys(jsonContractNames(reflect.TypeFor[reply]())))
	if names := slices.Sorted(maps.Keys(got)); !slices.Equal(names, want) {
		t.Errorf("Reply fields = %v, want %v", names, want)
	}
	nested, err := types.fieldsAt("Reply.child")
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(nested)); !slices.Equal(got, []string{"marker", "promoted"}) {
		t.Errorf("Reply.child fields = %v, want marker and promoted", got)
	}
}
