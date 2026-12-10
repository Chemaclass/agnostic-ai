package cli

import (
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// countLedgerReads counts the reads of the working directory's ledger.
func countLedgerReads(t *testing.T) *int {
	t.Helper()
	reads := 0
	want := filepath.Clean(ledger.StateFilePath("."))
	original := readStateBytes
	readStateBytes = func(path string, files projectfs.Access) ([]byte, error) {
		if filepath.Clean(path) == want {
			reads++
		}
		return original(path, files)
	}
	t.Cleanup(func() { readStateBytes = original })
	return &reads
}

func syncedFixture(t *testing.T) {
	t.Helper()
	testutil.Chdir(t, setupFixture(t))
	silence(t)
	if out, err := runCLI(t, "sync", "--all"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
}

func TestSync_ReadsLedgerOnce(t *testing.T) {
	for _, args := range [][]string{{"sync"}, {"sync", "--json"}, {"sync", "--dry-run"}, {"sync", "--plan"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			syncedFixture(t)
			reads := countLedgerReads(t)

			if out, err := runCLI(t, args...); err != nil {
				t.Fatalf("%v: %v\n%s", args, err, out)
			}

			if *reads != 1 {
				t.Errorf("%v read the ledger %d times, want 1", args, *reads)
			}
		})
	}
}

func TestSyncCheck_ReadsLedgerOnce(t *testing.T) {
	syncedFixture(t)
	reads := countLedgerReads(t)

	if out, err := runCLI(t, "sync", "--check"); err != nil {
		t.Fatalf("sync --check: %v\n%s", err, out)
	}

	if *reads != 1 {
		t.Errorf("sync --check read the ledger %d times, want 1", *reads)
	}
}

func lintLedgerFixture(t *testing.T, specs int) string {
	t.Helper()
	dir := testutil.TempCwd(t)
	writeBenchProject(t, dir, specs)
	silence(t)
	if err := runSyncOnce(".", nil, false, false, "off", 0); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLint_ReadsLedgerOnceAndPreservesOutput(t *testing.T) {
	lintLedgerFixture(t, 10)
	scope, err := loadCheckScope(false)
	if err != nil {
		t.Fatal(err)
	}
	findings, _, err := collectLintScopeReport(scope)
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	baseline := newLintCmd()
	baseline.SetOut(&want)
	wantErr := printLintJSON(baseline, "lint", findings, false)

	reads := countLedgerReads(t)
	var got bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&got)
	root.SetErr(io.Discard)
	_, gotErr := Execute(t.Context(), root, []string{"lint", "--json"})
	if fmt.Sprint(gotErr) != fmt.Sprint(wantErr) {
		t.Errorf("lint exit error = %v, want %v", gotErr, wantErr)
	}
	if !bytes.Equal(got.Bytes(), want.Bytes()) {
		t.Errorf("lint output changed\ngot:\n%s\nwant:\n%s", &got, &want)
	}
	if *reads != 1 {
		t.Errorf("lint read the ledger %d times, want 1", *reads)
	}
}

func TestLintCallers_ReadLedgerOnceForProjection(t *testing.T) {
	dir := lintLedgerFixture(t, 1)
	for _, caller := range []struct {
		name string
		run  func(*testing.T) error
	}{
		{"doctor spec health", func(t *testing.T) error {
			t.Helper()
			scope, err := loadCheckScope(false)
			if err != nil {
				return err
			}
			cmd := newDoctorCmd()
			cmd.SetOut(io.Discard)
			_, err = reportSpecHealth(cmd, scope)
			return err
		}},
		{"hook guard after-edit", func(t *testing.T) error {
			t.Helper()
			rel := filepath.Join(".agnostic-ai", "rules", "rule-0000.md")
			_, err := runHookGuard(t, editPayload(dir, rel), "after-edit", "-t", "claude")
			return err
		}},
		{"why", func(t *testing.T) error {
			t.Helper()
			_, err := runCLI(t, "why", "AGENTS.md", "--json")
			return err
		}},
	} {
		t.Run(caller.name, func(t *testing.T) {
			reads := countLedgerReads(t)
			if err := caller.run(t); err != nil {
				t.Fatal(err)
			}
			if *reads != 1 {
				t.Errorf("read the ledger for projection %d times, want 1", *reads)
			}
		})
	}
}

func TestWhy_LastSyncTimestampPreservesLedgerDecodingRules(t *testing.T) {
	const stamp = "2026-11-12T00:00:00Z"
	for _, tc := range []struct {
		name, ledger, want string
	}{
		{"legacy", `{"synced_at":"2026-11-12T01:00:00+01:00"}`, stamp},
		{"newer", `{"version":99,"synced_at":"` + stamp + `"}`, stamp},
		{"malformed newer", `{"version":99,"synced_at":"` + stamp + `","outputs":[{"path":"a"}]}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, ledger.StateFilePath(dir), tc.ledger)
			got := lastSyncTimestamp(readLedger(dir))
			if tc.want == "" {
				if got != nil {
					t.Errorf("last sync = %q, want nil", *got)
				}
				return
			}
			if got == nil || *got != tc.want {
				t.Errorf("last sync = %v, want %q", got, tc.want)
			}
		})
	}
}

func TestSync_ReadsATruncatedLedgerOnceAndWarnsOnce(t *testing.T) {
	truncateLedger(t)
	reads := countLedgerReads(t)

	var err error
	stderr := captureStderr(t, func() {
		_, err = runCLI(t, "sync", "-t", "claude")
	})

	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if *reads != 1 {
		t.Errorf("sync read the ledger %d times, want 1", *reads)
	}
	warning := "! .agnostic-ai/.sync-state does not parse ("
	suffix := "; treating the ledger as missing until a sync writes a new one\n"
	if strings.Count(stderr, warning) != 1 || !strings.Contains(stderr, suffix) {
		t.Errorf("want one warning %q...%q, stderr:\n%s", warning, suffix, stderr)
	}
}

func TestSyncCheck_ReadsATruncatedLedgerOnceAndFails(t *testing.T) {
	truncateLedger(t)
	reads := countLedgerReads(t)

	_, err := runCLI(t, "sync", "-t", "claude", "--check")

	if *reads != 1 {
		t.Errorf("sync --check read the ledger %d times, want 1", *reads)
	}
	if err == nil {
		t.Fatal("check passed on a truncated ledger")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, ".agnostic-ai/.sync-state does not parse (") || !strings.HasSuffix(msg, "); run agnostic-ai sync to rebuild the ledger") {
		t.Errorf("error = %q", msg)
	}
}
