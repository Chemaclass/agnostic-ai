package conversations

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/chemaclass/agnostic-ai/internal/conversations/terminal"
)

type PromptReply struct {
	Sent      bool   `json:"sent"`
	Uncertain bool   `json:"uncertain,omitempty"`
	Message   string `json:"message"`
}

func (s *Scanner) codexSocket() string {
	if s.Stores.CodexDir == "" {
		return ""
	}
	path := filepath.Join(s.Stores.CodexDir, "app-server-control", "app-server-control.sock")
	if info, err := os.Stat(path); err == nil && info.Mode()&os.ModeSocket != 0 {
		return path
	}
	return ""
}

func (s *Scanner) MarkPromptReady(view *View) {
	socket := s.codexSocket()
	for i, c := range view.Conversations {
		view.Conversations[i].PromptReady = c.acceptsPrompt(socket)
	}
}

func (c Conversation) acceptsPrompt(socket string) bool {
	if !c.Live || c.App != AppCLI || c.Open.Kind != RouteFocus || c.subagent != "" || c.ID == "" ||
		(c.State != StateActive && c.State != StateUnread && c.State != StateWorking) ||
		(c.Activity != idleActivity[c.Tool] && c.Activity != ActivityWorking) || c.shellOnly || c.HeldWait || c.Waiting != nil ||
		(c.Approvals != nil && len(c.Approvals.Pending) > 0) {
		return false
	}
	if c.Tool == ToolCodex {
		return socket != ""
	}
	p := c.placed
	return c.Tool == ToolClaude && p != nil && c.process != nil && p.process.PID == c.process.PID &&
		!p.claudeBackground && len(p.ttys) == 0 && p.host.TTY != "" && terminal.SupportsPrompt(p.host.App)
}

type promptLauncher interface {
	SubmitPrompt(context.Context, string, string, string, int) (bool, error)
}

func (s *Scanner) SubmitPrompt(ctx context.Context, c Conversation, text string, launcher Launcher) PromptReply {
	socket := s.codexSocket()
	if !c.acceptsPrompt(socket) || ctx.Err() != nil {
		return PromptReply{Message: "This chat is no longer ready."}
	}
	if len(text) > MaxSendBytes || strings.TrimSpace(text) == "" || CleanSendText(text) != strings.TrimRightFunc(text, unicode.IsSpace) {
		return PromptReply{Message: "Check the prompt length and remove control characters."}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if c.Tool == ToolCodex {
		return submitCodexPrompt(ctx, socket, c.ID, text)
	}
	driver, ok := launcher.(promptLauncher)
	p := c.placed
	group, held := foregroundGroup(s.Processes, p.process, p.host.TTY)
	// A shell that shares the foreground group could receive Enter after Claude exits.
	if !ok || !held || group <= 1 || group != p.process.PID {
		return PromptReply{Message: "Could not verify the foreground Claude Code session."}
	}
	sent, err := driver.SubmitPrompt(ctx, p.host.App, p.host.TTY, text, group)
	if errors.Is(err, terminal.ErrAutomationDenied) {
		return PromptReply{Message: "Allow control of Ghostty in macOS Automation settings."}
	}
	if err != nil {
		return PromptReply{Uncertain: true, Message: "Check the Ghostty tab before sending again."}
	}
	if !sent {
		return PromptReply{Message: "The Ghostty tab changed before sending."}
	}
	return PromptReply{Sent: true, Message: "Submitted to Ghostty."}
}
