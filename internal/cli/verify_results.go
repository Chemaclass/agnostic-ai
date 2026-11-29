package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/preview"
)

type verifyRun struct {
	Version    int                  `json:"version"`
	StartedAt  time.Time            `json:"started_at"`
	Evaluation string               `json:"evaluation"`
	Verifier   string               `json:"verifier_identity"`
	Targets    []verifyTargetResult `json:"targets"`
}

type verifyTargetResult struct {
	verifyContext
	ElapsedNS int64  `json:"elapsed_ns"`
	Outcome   string `json:"outcome"`
	ExitCode  *int   `json:"exit_code,omitempty"`
}

func validateVerifyRecording(path, evaluation string, overwrite bool) error {
	if path == "" {
		if evaluation != "" || overwrite {
			return errors.New("--evaluation and --overwrite require --record")
		}
		return nil
	}
	if strings.TrimSpace(evaluation) == "" {
		return errors.New("--record requires --evaluation with a suite and dataset revision")
	}
	if preview.RedactText(evaluation) != evaluation {
		return errors.New("--evaluation must be an identifier without credentials")
	}
	info, err := os.Lstat(path)
	if err == nil {
		if !overwrite {
			return fmt.Errorf("%s: result already exists; use --overwrite to replace it", path)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s: result destination must be a regular file", path)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s: %w", path, err)
	}
	return checkVerifyRecordFolder(filepath.Dir(path))
}

// checkVerifyRecordFolder proves the result folder takes a new file before
// any verifier starts, so a long run is not lost to a bad --record path. It
// probes with the same temporary file name writeVerifyRun uses later.
func checkVerifyRecordFolder(dir string) error {
	info, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s: result folder does not exist; create it before recording", dir)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s: result folder is not a folder", dir)
	}
	probe, err := os.CreateTemp(dir, ".verify-result-*")
	if err != nil {
		return fmt.Errorf("%s: cannot write a result in this folder: %w", dir, err)
	}
	name := probe.Name()
	closeErr := probe.Close()
	if err := os.Remove(name); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if closeErr != nil {
		return fmt.Errorf("%s: %w", name, closeErr)
	}
	return nil
}

// linkVerifyResult is a variable so a test can stand in for a file system
// without hard links.
var linkVerifyResult = os.Link

func verifierIdentity(argv []string) string {
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return ""
	}
	for _, arg := range argv {
		writeFingerprintPart(hash, "arg", arg)
	}

	script, comparable := verifierEntryScript(path, argv[1:])
	if !comparable {
		return ""
	}
	if script != "" {
		file, err := os.Open(script)
		if err != nil {
			return ""
		}
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			_ = file.Close()
			return ""
		}
		_, prefixErr := fmt.Fprintf(hash, "%d:%s%d:", len("script"), "script", info.Size())
		copied, copyErr := io.Copy(hash, file)
		closeErr := file.Close()
		if prefixErr != nil || copyErr != nil || closeErr != nil || copied != info.Size() {
			return ""
		}
	}

	return "sha256:" + hex.EncodeToString(hash.Sum(nil))
}

func verifierEntryScript(executable string, args []string) (string, bool) {
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(executable)), ".exe")
	interpreter := slices.Contains([]string{"sh", "bash", "dash", "ash", "ksh", "zsh", "node", "nodejs", "ruby", "perl", "lua", "luajit", "php", "pwsh", "powershell", "cmd", "cscript", "wscript"}, name)
	if version, python := strings.CutPrefix(name, "python"); python {
		interpreter = version == "" || version[0] >= '0' && version[0] <= '9' && strings.Trim(version, "0123456789.") == ""
	}
	if !interpreter {
		return "", true
	}
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "-") || strings.HasPrefix(args[0], "/") && (name == "cmd" || name == "cscript" || name == "wscript") {
		return "", false
	}
	return args[0], true
}

func writeVerifyRun(path string, run verifyRun, overwrite bool) error {
	data, err := json.MarshalIndent(redactVerifyRun(run), "", "  ")
	if err != nil {
		return fmt.Errorf("%s: encode result: %w", path, err)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".verify-result-*")
	if err != nil {
		return fmt.Errorf("%s: create result: %w", path, err)
	}
	name := temp.Name()
	defer func() { _ = os.Remove(name) }()
	_, err = temp.Write(append(data, '\n'))
	if err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		if overwrite {
			err = os.Rename(name, path)
		} else if err = linkVerifyResult(name, path); err != nil && !errors.Is(err, os.ErrExist) {
			// Some file systems have no hard links. An exclusive create
			// keeps the promise that an existing result is never replaced.
			err = createVerifyResultExclusively(path, data)
		}
	}
	if err != nil {
		return fmt.Errorf("%s: save result: %w", path, err)
	}
	return nil
}

func createVerifyResultExclusively(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(append(data, '\n'))
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		// The file is ours: the exclusive create made it.
		_ = os.Remove(path)
	}
	return err
}

func redactVerifyRun(run verifyRun) verifyRun {
	run.Targets = slices.Clone(run.Targets)
	for i := range run.Targets {
		target := &run.Targets[i]
		target.ConfiguredModel = preview.RedactText(target.ConfiguredModel)
		if target.CLI != nil {
			identity := *target.CLI
			identity.Command = preview.RedactText(identity.Command)
			identity.Path = preview.RedactText(identity.Path)
			identity.Version = preview.RedactText(identity.Version)
			target.CLI = &identity
		}
	}
	return run
}

type verifyComparison struct {
	Version             int                      `json:"version"`
	Evaluation          string                   `json:"evaluation"`
	CandidateEvaluation string                   `json:"candidate_evaluation"`
	BaselineVerifier    string                   `json:"baseline_verifier_identity"`
	CandidateVerifier   string                   `json:"candidate_verifier_identity"`
	BaselineStartedAt   time.Time                `json:"baseline_started_at"`
	CandidateStartedAt  time.Time                `json:"candidate_started_at"`
	Targets             []verifyTargetComparison `json:"targets"`
}

type verifyTargetComparison struct {
	Target              string              `json:"target"`
	Status              string              `json:"status"`
	Reason              string              `json:"reason,omitempty"`
	Before              *verifyTargetResult `json:"before,omitempty"`
	After               *verifyTargetResult `json:"after,omitempty"`
	ElapsedDifferenceNS int64               `json:"elapsed_difference_ns"`
}

const verifyCompareLong = `Compare two runs saved with "verify --record". The first file is the
baseline and the second is the candidate.

Each target gets one status:

  regression       the baseline passed and the candidate failed
  recovery         the baseline failed and the candidate passed
  unchanged        both runs have the same outcome
  missing_target   the target is in only one file
  non_comparable   the verifier identity is unknown or changed, the
                   evaluation identifiers differ, or the target was skipped
  execution_error  the verifier did not run to an exit code in one of the runs

Exit codes: 0 when both files can be read, regressions included. 1 when a
file is missing, invalid or unsupported. To gate a script on the result,
read the statuses from --json.`

const verifyCompareExample = `  # Compare a run from before a change with one from after it
  agnostic-ai verify compare before.json after.json

  # Machine-readable
  agnostic-ai verify compare before.json after.json --json`

func newVerifyCompareCmd() *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{Use: "compare <baseline.json> <candidate.json>", Short: "Compare two explicitly recorded verification runs.", Long: verifyCompareLong, Example: verifyCompareExample, Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		baseline, err := readVerifyRun(args[0])
		if err != nil {
			return err
		}
		candidate, err := readVerifyRun(args[1])
		if err != nil {
			return err
		}
		result := compareVerifyRuns(baseline, candidate)
		if jsonOut {
			return writeIndentedJSON(cmd, result)
		}
		return writeVerifyComparisonText(cmd.OutOrStdout(), baseline, candidate, result)
	}}
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Output a versioned JSON comparison.")
	return cmd
}

// writeVerifyComparisonText prints the comparison for a person. It leaves out
// what a record does not hold, so a line never ends in an empty value.
func writeVerifyComparisonText(w io.Writer, baseline, candidate verifyRun, result verifyComparison) error {
	if _, err := fmt.Fprintf(w, "Baseline: %s, evaluation %s, verifier %s\nCandidate: %s, evaluation %s, verifier %s\n", baseline.StartedAt.Format(time.RFC3339), baseline.Evaluation, verifyVerifierLabel(baseline.Verifier), candidate.StartedAt.Format(time.RFC3339), candidate.Evaluation, verifyVerifierLabel(candidate.Verifier)); err != nil {
		return err
	}
	counts := map[string]int{}
	for _, target := range result.Targets {
		counts[target.Status]++
		elapsed := ""
		if target.Before != nil && target.After != nil {
			elapsed = fmt.Sprintf(" (elapsed difference %s)", time.Duration(target.ElapsedDifferenceNS))
		}
		if _, err := fmt.Fprintf(w, "%s: %s%s%s\n", target.Target, target.Status, elapsed, verifyComparisonReason(target.Reason)); err != nil {
			return err
		}
		for _, item := range []struct {
			label  string
			result *verifyTargetResult
		}{{"before", target.Before}, {"after", target.After}} {
			if item.result == nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "  %s: %s\n", item.label, verifyResultSummary(item.result)); err != nil {
				return err
			}
		}
	}
	if summary := verifyComparisonSummary(counts); summary != "" {
		if _, err := fmt.Fprintln(w, summary); err != nil {
			return err
		}
	}
	return nil
}

func verifyVerifierLabel(identity string) string {
	if identity == "" {
		return "unknown"
	}
	return identity
}

func verifyResultSummary(result *verifyTargetResult) string {
	parts := []string{result.Outcome, "elapsed " + time.Duration(result.ElapsedNS).String()}
	if result.CLI != nil {
		identity := result.CLI.Command
		if result.CLI.Version != "" {
			identity += " " + result.CLI.Version
		}
		if result.CLI.Path != "" {
			identity += " (" + result.CLI.Path + ")"
		}
		if identity != "" {
			parts = append(parts, "CLI "+identity)
		}
	}
	if result.ConfiguredModel != "" {
		parts = append(parts, fmt.Sprintf("configured model %q", result.ConfiguredModel))
	}
	if result.HarnessFingerprint != "" {
		parts = append(parts, "harness "+result.HarnessFingerprint)
	}
	return strings.Join(parts, ", ")
}

// verifyComparisonSummary counts the targets per status, in a fixed order.
func verifyComparisonSummary(counts map[string]int) string {
	var parts []string
	for _, status := range []struct{ name, one, many string }{
		{"regression", "regression", "regressions"},
		{"recovery", "recovery", "recoveries"},
		{"unchanged", "unchanged", "unchanged"},
		{"non_comparable", "not comparable", "not comparable"},
		{"missing_target", "missing target", "missing targets"},
		{"execution_error", "execution error", "execution errors"},
	} {
		switch count := counts[status.name]; count {
		case 0:
		case 1:
			parts = append(parts, "1 "+status.one)
		default:
			parts = append(parts, fmt.Sprintf("%d %s", count, status.many))
		}
	}
	return strings.Join(parts, ", ")
}

func verifyComparisonReason(reason string) string {
	if reason == "" {
		return ""
	}
	return ": " + reason
}

func readVerifyRun(path string) (verifyRun, error) {
	var run verifyRun
	data, err := os.ReadFile(path)
	if err != nil {
		return run, fmt.Errorf("%s: %w", path, err)
	}
	if err := json.Unmarshal(data, &run); err != nil {
		return run, fmt.Errorf("parse %s: %w", path, err)
	}
	if run.Version != 1 || strings.TrimSpace(run.Evaluation) == "" || run.StartedAt.IsZero() || len(run.Targets) == 0 {
		return run, fmt.Errorf("%s: unsupported or incomplete verification result", path)
	}
	seen := map[string]bool{}
	for _, target := range run.Targets {
		if target.Version != verifyContractVersion || target.Target == "" || seen[target.Target] || target.ElapsedNS < 0 {
			return run, fmt.Errorf("%s: invalid or duplicate target", path)
		}
		seen[target.Target] = true
		switch target.Outcome {
		case "passed":
			if target.HarnessFingerprint == "" || target.ExitCode == nil || *target.ExitCode != 0 {
				return run, fmt.Errorf("%s: invalid passing outcome", path)
			}
		case "failed":
			if target.HarnessFingerprint == "" || target.ExitCode == nil || *target.ExitCode <= 0 {
				return run, fmt.Errorf("%s: invalid failing outcome", path)
			}
		case "execution_error", "skipped":
			if target.ExitCode != nil {
				return run, fmt.Errorf("%s: invalid non-evaluation outcome", path)
			}
		default:
			return run, fmt.Errorf("%s: unknown outcome %q", path, target.Outcome)
		}
	}
	return redactVerifyRun(run), nil
}

func compareVerifyRuns(before, after verifyRun) verifyComparison {
	out := verifyComparison{Version: 1, Evaluation: before.Evaluation, CandidateEvaluation: after.Evaluation, BaselineVerifier: before.Verifier, CandidateVerifier: after.Verifier, BaselineStartedAt: before.StartedAt, CandidateStartedAt: after.StartedAt, Targets: []verifyTargetComparison{}}
	old := map[string]*verifyTargetResult{}
	next := map[string]*verifyTargetResult{}
	names := []string{}
	for i := range before.Targets {
		target := &before.Targets[i]
		old[target.Target] = target
		names = append(names, target.Target)
	}
	for i := range after.Targets {
		target := &after.Targets[i]
		next[target.Target] = target
		if old[target.Target] == nil {
			names = append(names, target.Target)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		row := verifyTargetComparison{Target: name, Before: old[name], After: next[name]}
		switch {
		case row.Before == nil || row.After == nil:
			row.Status = "missing_target"
		case before.Evaluation != after.Evaluation:
			row.Status = "non_comparable"
			row.Reason = "evaluation identity changed"
		case before.Verifier == "" || after.Verifier == "":
			row.Status = "non_comparable"
			row.Reason = "verifier identity unknown"
		case before.Verifier != after.Verifier:
			row.Status = "non_comparable"
			row.Reason = "verifier identity changed"
		case row.Before.Outcome == "skipped" || row.After.Outcome == "skipped":
			row.Status = "non_comparable"
			row.Reason = "target was skipped"
		case row.Before.Outcome == "execution_error" || row.After.Outcome == "execution_error":
			row.Status = "execution_error"
		case row.Before.Outcome == "passed" && row.After.Outcome == "failed":
			row.Status = "regression"
		case row.Before.Outcome == "failed" && row.After.Outcome == "passed":
			row.Status = "recovery"
		default:
			row.Status = "unchanged"
		}
		if row.Before != nil && row.After != nil {
			row.ElapsedDifferenceNS = row.After.ElapsedNS - row.Before.ElapsedNS
		}
		out.Targets = append(out.Targets, row)
	}
	return out
}
