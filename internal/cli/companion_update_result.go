package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
)

const envCompanionUpdateResult = "AGNOSTIC_AI_COMPANION_UPDATE_RESULT"

type companionUpdateRecord struct {
	Version string `json:"version"`
	Install string `json:"install"`
	Step    string `json:"step"`
	Outcome string `json:"outcome"`
}

type companionUpdateResult struct {
	path string
	last companionUpdateRecord
}

func companionUpdateResultPath() string {
	path := os.Getenv(envCompanionUpdateResult)
	name := filepath.Base(path)
	if !filepath.IsAbs(path) || !strings.HasPrefix(name, "companion-update-result-") || !strings.HasSuffix(name, ".json") {
		return ""
	}
	return path
}

func beginCompanionUpdate(install, version, step string) *companionUpdateResult {
	path := companionUpdateResultPath()
	if path == "" {
		return nil
	}
	result := &companionUpdateResult{path: path, last: companionUpdateRecord{Version: version, Install: install}}
	result.write(step, "running")
	return result
}

func (r *companionUpdateResult) write(step, outcome string) {
	if r == nil || r.last.Step == step && r.last.Outcome == outcome {
		return
	}
	r.last.Step, r.last.Outcome = step, outcome
	data, _ := json.Marshal(r.last)
	if err := atomicfile.Replace(r.path, data, 0o600); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Write Companion update result: %v\n", err)
	}
}

func (r *companionUpdateResult) finish(err error) {
	if r != nil && r.last.Outcome == "running" {
		r.write(r.last.Step, companionOutcome(err))
	}
}

func readCompanionUpdateRecord(path string) (record companionUpdateRecord, ok bool) {
	if path == "" {
		return record, false
	}
	file, err := atomicfile.OpenShared(path)
	if err != nil {
		return record, false
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil || len(data) > 4096 || json.Unmarshal(data, &record) != nil {
		return record, false
	}
	version, valid := stableReleaseVersion(record.Version)
	return record, valid && version == record.Version
}

type companionUpdateKey struct{}

func trackCompanionUpdate(ctx context.Context, result *companionUpdateResult) context.Context {
	if result == nil {
		return ctx
	}
	return context.WithValue(ctx, companionUpdateKey{}, result)
}

func trackedCompanionUpdate(ctx context.Context) *companionUpdateResult {
	result, _ := ctx.Value(companionUpdateKey{}).(*companionUpdateResult)
	return result
}

func trackTerminalCompanionInstall(ctx context.Context) context.Context {
	path := companionUpdateResultPath()
	record, ok := readCompanionUpdateRecord(path)
	if !ok || record.Install != "terminal" || record.Step != "upgrading" || record.Outcome != "running" {
		return ctx
	}
	return trackCompanionUpdate(ctx, &companionUpdateResult{path: path, last: record})
}

type companionUpdateError struct {
	err     error
	outcome string
}

func (e companionUpdateError) Error() string { return e.err.Error() }
func (e companionUpdateError) Unwrap() error { return e.err }

func updateError(outcome string, err error) error {
	return companionUpdateError{err: err, outcome: outcome}
}

func companionOutcome(err error) string {
	if err == nil {
		return "success"
	}
	if outcome, ok := errors.AsType[companionUpdateError](err); ok {
		return outcome.outcome
	}
	if errors.Is(err, errProvenanceFailed) {
		return "provenance-invalid"
	}
	if _, ok := errors.AsType[cliNotYetPublished](err); ok {
		return "package-not-published"
	}
	return "failed"
}

func (r *companionUpdateResult) finishTerminal(err error) {
	if r == nil {
		return
	}
	if last, ok := readCompanionUpdateRecord(r.path); ok && last.Version == r.last.Version && last.Install == r.last.Install {
		r.last = last
	}
	outcome := companionOutcome(err)
	if err != nil && r.last.Outcome != "running" && r.last.Outcome != "success" {
		outcome = r.last.Outcome
	}
	if err != nil && r.last.Step == "restarting" {
		switch r.last.Outcome {
		case "replacement-kept", "restore-failed", "updated-app-restored", "earlier-app-start-failed":
			return
		}
	}
	if failure, ok := errors.AsType[*companionUpgradeError](err); ok {
		switch {
		case outcome == "updated-app-start-failed" && failure.cliCurrent:
			outcome = "current-cli-companion-start-failed"
		case outcome == "updated-app-start-failed":
			outcome = "cli-upgraded-companion-start-failed"
		case !failure.cliCurrent && (outcome == "failed" || outcome == "install-failed"):
			outcome = "cli-upgraded-companion-failed"
		}
	}
	r.write(r.last.Step, outcome)
}
