package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestOpenCodeCatalog_ListsMetadataAndFollowsTheOpaqueCursor(t *testing.T) {
	dir := t.TempDir()
	rows, err := readOpenCodeCatalog(context.Background(), dir, testOpenCode(t, "pages"))
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ID != "one" || rows[0].Directory != canonical || rows[0].Title != "First chat" || rows[0].UpdatedAt != "2026-12-01T10:00:00Z" || rows[1].ID != "two" || rows[1].Title != "" {
		t.Errorf("catalog rows = %+v", rows)
	}
}
func TestOpenCodeCatalog_KeepsRowsWhenTheProjectDirectoryIsASymlink(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "linked-project")
	testutil.SymlinkOrSkip(t, dir, link)
	rows, err := readOpenCodeCatalog(context.Background(), link, testOpenCode(t, "pages"))
	if err != nil || len(rows) != 2 {
		t.Errorf("symlinked project rows = %+v, %v", rows, err)
	}
}

func TestOpenCodeCatalog_UnscopedReadOmitsDirectory(t *testing.T) {
	rows, err := readOpenCodeCatalog(context.Background(), "", testOpenCode(t, "unscoped"))
	if err != nil || len(rows) != 1 {
		t.Errorf("unscoped read = %v, %v", rows, err)
	}
}

func TestOpenCodeCatalog_FollowsAnEmptyOpaqueCursor(t *testing.T) {
	rows, err := readOpenCodeCatalog(context.Background(), t.TempDir(), testOpenCode(t, "empty-cursor"))
	if err != nil || len(rows) != 2 {
		t.Errorf("empty cursor: %d rows, %v", len(rows), err)
	}
}

func TestOpenCodeCatalog_UnsupportedAgentReceivesOnlyInitialize(t *testing.T) {
	_, err := readOpenCodeCatalog(context.Background(), t.TempDir(), testOpenCode(t, "unsupported"))
	if err == nil || err.Error() != "read OpenCode catalog: agent does not support ACP v1 session/list" {
		t.Errorf("got %v, want unsupported listing", err)
	}
}
func TestOpenCodeCatalog_StopsTheAgentOnCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	var agent *exec.Cmd
	_, err := readOpenCodeCatalog(ctx, t.TempDir(), func(ctx context.Context) *exec.Cmd {
		agent = testOpenCode(t, "wait")(ctx)
		return agent
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("catalog timeout = %v, want deadline exceeded", err)
	}
	if agent.ProcessState == nil {
		t.Error("catalog returned without reaping the agent")
	}
}
func TestOpenCodeCatalog_KeepsReadRowsWhenTheAgentDoesNotExit(t *testing.T) {
	started := time.Now()
	var agent *exec.Cmd
	rows, err := readOpenCodeCatalog(context.Background(), t.TempDir(), func(ctx context.Context) *exec.Cmd {
		agent = testOpenCode(t, "linger")(ctx)
		return agent
	})
	if err != nil || len(rows) != 2 {
		t.Errorf("lingering agent: %d rows, %v", len(rows), err)
	}
	if waited := time.Since(started); waited > 5*time.Second {
		t.Errorf("waited %s for the agent to exit", waited)
	}
	if agent.ProcessState == nil {
		t.Error("catalog returned without reaping the agent")
	}
}
func TestOpenCodeCatalog_RejectsRepeatedCursors(t *testing.T) {
	_, err := readOpenCodeCatalog(context.Background(), t.TempDir(), testOpenCode(t, "cycle"))
	if err == nil || !strings.Contains(err.Error(), "cursor") {
		t.Errorf("got %v, want a cursor error", err)
	}
}
func testOpenCode(t *testing.T, mode string) func(context.Context) *exec.Cmd {
	t.Helper()
	return func(ctx context.Context) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOpenCodeCatalogAgent$")
		cmd.Env = append(os.Environ(), "AGNOSTIC_TEST_ACP_AGENT="+mode)
		return cmd
	}
}
func TestOpenCodeCatalogAgent(t *testing.T) {
	mode := os.Getenv("AGNOSTIC_TEST_ACP_AGENT")
	if mode == "" {
		return
	}
	dir, err := os.Getwd()
	if err != nil {
		os.Exit(1)
	}
	dir, _ = filepath.EvalSymlinks(dir)
	decoder := json.NewDecoder(os.Stdin)
	for turn := 0; ; turn++ {
		var r struct {
			Version string         `json:"jsonrpc"`
			ID      int            `json:"id"`
			Method  string         `json:"method"`
			Params  map[string]any `json:"params"`
		}
		if decoder.Decode(&r) != nil {
			if mode == "linger" {
				time.Sleep(time.Minute)
				os.Exit(7)
			}
			os.Exit(0)
		}
		if mode == "wait" {
			time.Sleep(time.Minute)
			os.Exit(1)
		}
		if r.Version != "2.0" {
			os.Exit(2)
		}
		var result any
		switch {
		case turn == 0 && r.Method == "initialize" && r.Params["protocolVersion"] == 1.0:
			capabilities := map[string]any{}
			if mode != "unsupported" {
				capabilities["sessionCapabilities"] = map[string]any{"list": map[string]any{}}
			}
			result = map[string]any{"protocolVersion": 1, "agentCapabilities": capabilities}
		case mode == "unscoped" && r.Method == "session/list" && len(r.Params) == 0:
			result = map[string]any{"sessions": []any{map[string]any{"sessionId": "world", "cwd": dir}}}
		case mode != "unsupported" && r.Method == "session/list" && r.Params["cwd"] != nil:
			requested := r.Params["cwd"].(string)
			canonical, _ := filepath.EvalSymlinks(requested)
			if canonical != dir {
				os.Exit(3)
			}
			cursor := "opaque !/+ cursor"
			if mode == "empty-cursor" {
				cursor = ""
			}
			if turn == 1 && r.Params["cursor"] == nil {
				_, _ = fmt.Fprintln(os.Stdout, `{"jsonrpc":"2.0","method":"_progress","params":{}}`)
				result = map[string]any{"sessions": []any{map[string]any{"sessionId": "one", "cwd": dir, "title": "First chat", "updatedAt": "2026-12-01T10:00:00Z"}}, "nextCursor": cursor}
			} else if turn == 2 && r.Params["cursor"] == cursor {
				result = map[string]any{"sessions": []any{map[string]any{"sessionId": "one", "cwd": dir}, map[string]any{"sessionId": "two", "cwd": dir, "title": "Use password sample-value for the staging login"}, map[string]any{"sessionId": "outside", "cwd": filepath.Dir(dir)}}}
				if mode == "cycle" {
					result.(map[string]any)["nextCursor"] = "opaque !/+ cursor"
				}
			} else {
				os.Exit(4)
			}
		default:
			os.Exit(5)
		}
		if json.NewEncoder(os.Stdout).Encode(map[string]any{"jsonrpc": "2.0", "id": r.ID, "result": result}) != nil {
			os.Exit(6)
		}
	}
}
