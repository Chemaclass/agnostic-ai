package companionapp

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

const UpdateResultEnv = "AGNOSTIC_AI_COMPANION_UPDATE_RESULT"

type UpdateRecord struct {
	Version string `json:"version"`
	Install string `json:"install"`
	Step    string `json:"step"`
	Outcome string `json:"outcome"`
}

// UpdateResult keeps the record the result file holds in last and the
// newest record asked for in want. They differ while a write has failed.
type UpdateResult struct {
	path string
	last UpdateRecord
	want UpdateRecord
}

func companionUpdateResultPath() string {
	path := os.Getenv(UpdateResultEnv)
	name := filepath.Base(path)
	if !filepath.IsAbs(path) || !strings.HasPrefix(name, "companion-update-result-") || !strings.HasSuffix(name, ".json") {
		return ""
	}
	return path
}

func BeginUpdate(install, version, step string) *UpdateResult {
	path := companionUpdateResultPath()
	if path == "" {
		return nil
	}
	record := UpdateRecord{Version: version, Install: install}
	result := &UpdateResult{path: path, last: record, want: record}
	result.write(step, "running")
	return result
}

func (r *UpdateResult) write(step, outcome string) {
	if r == nil {
		return
	}
	r.want.Step, r.want.Outcome = step, outcome
	if r.want == r.last {
		return
	}
	data, _ := json.Marshal(r.want)
	if err := atomicfile.Replace(r.path, data, 0o600); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Write Companion update result: %v\n", err)
		return
	}
	r.last = r.want
}

// finish records how the update ended. It also retries an outcome whose write failed.
func (r *UpdateResult) finish(err error) {
	if r == nil {
		return
	}
	outcome := r.want.Outcome
	if outcome == "running" {
		outcome = companionOutcome(err)
	}
	r.write(r.want.Step, outcome)
}

func ReadUpdateRecord(path string) (record UpdateRecord, ok bool) {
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
	version, valid := StableReleaseVersion(record.Version)
	return record, valid && version == record.Version
}

type companionUpdateKey struct{}

func trackCompanionUpdate(ctx context.Context, result *UpdateResult) context.Context {
	if result == nil {
		return ctx
	}
	return context.WithValue(ctx, companionUpdateKey{}, result)
}

func trackedCompanionUpdate(ctx context.Context) *UpdateResult {
	result, _ := ctx.Value(companionUpdateKey{}).(*UpdateResult)
	return result
}

func trackTerminalCompanionInstall(ctx context.Context) context.Context {
	path := companionUpdateResultPath()
	record, ok := ReadUpdateRecord(path)
	if !ok || record.Install != "terminal" || record.Step != "upgrading" || record.Outcome != "running" {
		return ctx
	}
	return trackCompanionUpdate(ctx, &UpdateResult{path: path, last: record, want: record})
}

type companionUpdateError struct {
	err     error
	outcome string
}

func (e companionUpdateError) Error() string { return e.err.Error() }
func (e companionUpdateError) Unwrap() error { return e.err }

func UpdateError(outcome string, err error) error {
	return companionUpdateError{err: err, outcome: outcome}
}

func companionFolderLocked(folder string) error {
	return UpdateError("update-running", fmt.Errorf("another install or update of the companion in %s is running; wait for it to finish", folder))
}

func companionOutcome(err error) string {
	return updateOutcome(err, false)
}

func updateOutcome(err error, packageNotPublished bool) string {
	if err == nil {
		return "success"
	}
	if outcome, ok := errors.AsType[companionUpdateError](err); ok {
		return outcome.outcome
	}
	if errors.Is(err, errProvenanceFailed) {
		return "provenance-invalid"
	}
	if packageNotPublished {
		return "package-not-published"
	}
	return "failed"
}

type TerminalFailure struct {
	PackageNotPublished bool
	CompanionUpgrade    bool
	CLICurrent          bool
}

func (r *UpdateResult) FinishTerminal(err error, failure TerminalFailure) {
	if r == nil {
		return
	}
	// The companion install this upgrade started writes to the same file.
	if last, ok := ReadUpdateRecord(r.path); ok && last.Version == r.last.Version && last.Install == r.last.Install {
		r.last, r.want = last, last
	}
	outcome := updateOutcome(err, failure.PackageNotPublished)
	if err != nil && r.want.Outcome != "running" && r.want.Outcome != "success" {
		outcome = r.want.Outcome
	}
	if err != nil && r.want.Step == "restarting" {
		switch r.want.Outcome {
		case "replacement-kept", "restore-failed", "updated-app-restored", "earlier-app-start-failed":
			return
		}
	}
	if failure.CompanionUpgrade {
		switch {
		case outcome == "updated-app-start-failed" && failure.CLICurrent:
			outcome = "current-cli-companion-start-failed"
		case outcome == "updated-app-start-failed":
			outcome = "cli-upgraded-companion-start-failed"
		case !failure.CLICurrent && (outcome == "failed" || outcome == "install-failed"):
			outcome = "cli-upgraded-companion-failed"
		}
	}
	r.write(r.want.Step, outcome)
}
