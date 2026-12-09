package cli

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestUIContract_MatchesServeReplyJSONFields(t *testing.T) {
	path := filepath.Join("..", "..", "ui", "src", "contract.ts")
	pairs := map[reflect.Type][]string{
		reflect.TypeFor[settingsView]():          {"SettingsView"},
		reflect.TypeFor[settingsApprovals]():     {"SettingsView.approvals"},
		reflect.TypeFor[settingsOverrides]():     {"SettingsView.approvals.overrides"},
		reflect.TypeFor[approvalsToolStatus]():   {"ApprovalsToolStatus"},
		reflect.TypeFor[settingsMailbox]():       {"SettingsView.mailbox"},
		reflect.TypeFor[settingsSync]():          {"SettingsView.sync"},
		reflect.TypeFor[settingsCompanionApp]():  {"CompanionAppSettings"},
		reflect.TypeFor[settingsCompanionLive](): {"CompanionAppSettings.live"},
		reflect.TypeFor[settingsWriteReply]():    {"SettingsWriteReply"},
		reflect.TypeFor[settingsSyncPlan]():      {"SettingsSyncPlan"},
		reflect.TypeFor[settingsSyncFile]():      {"SettingsSyncFile"},
		reflect.TypeFor[settingsSyncReply]():     {"SettingsSyncReply"},
		reflect.TypeFor[contextView]():           {"ContextView"},
		reflect.TypeFor[explainContextOutput]():  {"ContextReport"},
		reflect.TypeFor[contextSize]():           {"ContextSize"},
		reflect.TypeFor[contextContribution]():   {"ContextContribution"},
		reflect.TypeFor[contextOpportunity]():    {"ContextOpportunity"},
		reflect.TypeFor[contextPassageSource]():  {"ContextOpportunity.sources"},
		reflect.TypeFor[permissionEditView]():    {"PermissionEditPreview"},
		reflect.TypeFor[protectedEditView]():     {"ProtectedEditPreview"},
		reflect.TypeFor[protectedBlock]():        {"ProtectedEditPreview.before", "ProtectedEditPreview.protected"},
		reflect.TypeFor[hookSpecPreview]():       {"HookSpecPreview"},
		reflect.TypeFor[mcpSpecPreview]():        {"MCPSpecPreview"},
		reflect.TypeFor[specMovePreview]():       {"SpecMovePreview"},
	}
	const applyOnly = "Only apply replies set this field. The browser checks the HTTP status."
	omissions := map[reflect.Type]map[string]string{
		reflect.TypeFor[permissionEditView]():   {"ok": applyOnly},
		reflect.TypeFor[protectedEditView]():    {"ok": applyOnly},
		reflect.TypeFor[hookSpecPreview]():      {"ok": applyOnly},
		reflect.TypeFor[mcpSpecPreview]():       {"ok": applyOnly},
		reflect.TypeFor[specMovePreview]():      {"ok": applyOnly},
		reflect.TypeFor[explainContextOutput](): {"file_note": "The CLI prints this file-scope note. The browser uses the file and its totals."},
	}
	testutil.CheckTypeScriptJSONFields(t, path, pairs, omissions)
}
