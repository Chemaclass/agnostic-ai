package conversations

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"time"
)

type OpenCodeCatalogView struct {
	Sessions []OpenCodeSession `json:"sessions"`
	Note     string            `json:"note,omitempty"`
	Loading  bool              `json:"loading,omitempty"`
}

type OpenCodeSession struct {
	ID        string `json:"sessionId"`
	Directory string `json:"cwd"`
	Title     string `json:"title,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

func OpenCodeCatalog(ctx context.Context, directory string) ([]OpenCodeSession, error) {
	return readOpenCodeCatalog(ctx, directory, func(ctx context.Context) *exec.Cmd {
		cmd := exec.CommandContext(ctx, "opencode", "--pure", "acp", "--hostname", "127.0.0.1", "--port", "0", "--mdns=false")
		cmd.Env = append(cmd.Environ(), "OPENCODE_DISABLE_AUTOUPDATE=1", "OPENCODE_DISABLE_MODELS_FETCH=1")
		return cmd
	})
}

func readOpenCodeCatalog(parent context.Context, directory string, command func(context.Context) *exec.Cmd) ([]OpenCodeSession, error) {
	if directory != "" {
		resolved, err := filepath.EvalSymlinks(directory)
		if err != nil {
			return nil, fmt.Errorf("resolve OpenCode project %s: %w", directory, err)
		}
		directory = resolved
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	cmd := command(ctx)
	cmd.Dir = directory
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("open OpenCode ACP input: %w", err)
	}
	defer func() { _ = in.Close() }()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("open OpenCode ACP output: %w", err)
	}
	defer func() { _ = out.Close() }()
	reap, err := startConversationProcess(ctx, cmd)
	if err != nil {
		return nil, fmt.Errorf("start opencode acp: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { _ = out.Close(); _ = in.Close() })
	defer stop()

	lines := bufio.NewScanner(io.LimitReader(out, 64<<20))
	lines.Buffer(make([]byte, 4096), 4<<20)
	rpc := catalogRPC{in: json.NewEncoder(in), out: lines}
	rows, readErr := rpc.sessions(directory)
	// The rows are complete once read, so the agent is stopped instead of
	// awaited, and how it exits does not change them.
	_ = in.Close()
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	reapErr := reap()
	if readErr != nil && ctx.Err() != nil {
		readErr = ctx.Err()
	}
	if reapErr != nil {
		readErr = errors.Join(readErr, reapErr)
	}
	if readErr != nil {
		return nil, fmt.Errorf("read OpenCode catalog: %w", readErr)
	}
	return rows, nil
}

type catalogRPC struct {
	in  *json.Encoder
	out *bufio.Scanner
	id  int
}

func (r *catalogRPC) request(method string, params any, result any) error {
	r.id++
	err := r.in.Encode(struct {
		Version string `json:"jsonrpc"`
		ID      int    `json:"id"`
		Method  string `json:"method"`
		Params  any    `json:"params"`
	}{"2.0", r.id, method, params})
	if err != nil {
		return fmt.Errorf("send %s: %w", method, err)
	}
	for r.out.Scan() {
		var reply struct {
			Version string `json:"jsonrpc"`
			ID      *int   `json:"id"`
			Method  string `json:"method"`
			Error   *struct {
				Code int `json:"code"`
			} `json:"error"`
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(r.out.Bytes(), &reply); err != nil {
			return fmt.Errorf("parse %s response: %w", method, err)
		}
		if reply.Version == "2.0" && reply.Method != "" && reply.ID == nil {
			continue
		}
		if reply.Version != "2.0" || reply.Method != "" || reply.ID == nil || *reply.ID != r.id {
			return fmt.Errorf("%s: unexpected ACP message", method)
		}
		if reply.Error != nil {
			return fmt.Errorf("%s: ACP error %d", method, reply.Error.Code)
		}
		if err := json.Unmarshal(reply.Result, result); err != nil {
			return fmt.Errorf("parse %s result: %w", method, err)
		}
		return nil
	}
	if err := r.out.Err(); err != nil {
		return fmt.Errorf("read %s: %w", method, err)
	}
	return fmt.Errorf("read %s: %w", method, io.ErrUnexpectedEOF)
}

func (r *catalogRPC) sessions(directory string) ([]OpenCodeSession, error) {
	var init struct {
		Version      int `json:"protocolVersion"`
		Capabilities struct {
			Session struct {
				List *struct{} `json:"list"`
			} `json:"sessionCapabilities"`
		} `json:"agentCapabilities"`
	}
	if err := r.request("initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": struct{}{}}, &init); err != nil {
		return nil, err
	}
	if init.Version != 1 || init.Capabilities.Session.List == nil {
		return nil, errors.New("agent does not support ACP v1 session/list")
	}
	rows := []OpenCodeSession{}
	seenCursors := map[string]bool{}
	positions := map[string]int{}
	params := map[string]string{}
	if directory != "" {
		params["cwd"] = directory
	}
	for {
		var page struct {
			Sessions []OpenCodeSession `json:"sessions"`
			Next     *string           `json:"nextCursor"`
		}
		if err := r.request("session/list", params, &page); err != nil {
			return nil, err
		}
		if page.Sessions == nil {
			return nil, errors.New("session/list: missing sessions array")
		}
		for _, row := range page.Sessions {
			if row.ID == "" || !filepath.IsAbs(row.Directory) {
				return nil, errors.New("session/list: session needs an ID and an absolute directory")
			}
			if directory != "" && !inAnyRoot(row.Directory, []string{directory}) {
				continue
			}
			if row.UpdatedAt != "" {
				if _, err := time.Parse(time.RFC3339Nano, row.UpdatedAt); err != nil {
					return nil, fmt.Errorf("parse session/list updatedAt: %w", err)
				}
			}
			row.Title = showTexts(texts{title: row.Title}).title
			if i, listed := positions[row.ID]; listed {
				if rows[i].Title == "" {
					rows[i].Title = row.Title
				}
				if rows[i].UpdatedAt == "" {
					rows[i].UpdatedAt = row.UpdatedAt
				}
				continue
			}
			positions[row.ID] = len(rows)
			rows = append(rows, row)
		}
		if page.Next == nil {
			return rows, nil
		}
		if seenCursors[*page.Next] {
			return nil, errors.New("session/list: repeated pagination cursor")
		}
		seenCursors[*page.Next] = true
		params["cursor"] = *page.Next
	}
}
