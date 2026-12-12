package conversations

import (
	"context"
	"net"
	"net/http"
	"os"
	"runtime"
	"testing"

	"golang.org/x/net/websocket"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestPromptReady_RequiresAnIdleLocalChat(t *testing.T) {
	c := Conversation{Tool: ToolCodex, App: AppCLI, ID: "target", Live: true, Open: Route{Kind: RouteFocus}, State: StateUnread}
	if !c.acceptsPrompt("socket") || c.acceptsPrompt("") {
		t.Error("idle Codex requires a socket")
	}
	for name, change := range map[string]func(*Conversation){
		"working":    func(c *Conversation) { c.State = StateWorking },
		"permission": func(c *Conversation) { c.Approvals = &ApprovalsNote{Pending: []PendingRequest{{}}} },
		"waiting":    func(c *Conversation) { c.Activity = ActivityWaiting },
		"cloud":      func(c *Conversation) { c.App = AppCloud },
		"closed":     func(c *Conversation) { c.Live = false },
		"completed":  func(c *Conversation) { c.State = StateCompleted },
		"helper":     func(c *Conversation) { c.subagent = "helper" },
		"unknown":    func(c *Conversation) { c.Tool = ToolCursor },
	} {
		changed := c
		change(&changed)
		if changed.acceptsPrompt("socket") {
			t.Errorf("%s chat accepted", name)
		}
	}
}

func TestCodexPrompt_SubmitsOnceOnlyToTheRequestedIdleThread(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix domain socket fixture")
	}
	for _, tc := range []struct {
		name, id, state string
		send, uncertain bool
	}{
		{"idle", "target", "idle", true, false},
		{"working", "target", "active", false, false},
		{"unloaded", "target", "notLoaded", false, false},
		{"different thread", "other", "idle", false, false},
		{"lost reply", "target", "idle", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.TempCwd(t)
			if err := os.Mkdir("app-server-control", 0700); err != nil {
				t.Fatal(err)
			}
			ln, err := net.Listen("unix", "app-server-control/app-server-control.sock")
			if err != nil {
				t.Fatal(err)
			}
			const prompt = "one\ntwo"
			done := make(chan int, 1)
			srv := http.Server{Handler: websocket.Handler(func(ws *websocket.Conn) {
				sent := 0
				defer func() { done <- sent }()
				for {
					var req struct {
						ID     int
						Method string
						Params struct {
							ThreadID string
							Input    []struct{ Type, Text string }
						}
					}
					if websocket.JSON.Receive(ws, &req) != nil {
						return
					}
					var result any = struct{}{}
					switch req.Method {
					case "initialize":
					case "initialized":
						continue
					case "thread/read":
						if req.Params.ThreadID != "target" {
							t.Error("wrong thread read")
						}
						result = map[string]any{"thread": map[string]any{"id": tc.id, "status": map[string]string{"type": tc.state}}}
					case "turn/start":
						sent++
						if req.Params.ThreadID != "target" || len(req.Params.Input) != 1 || req.Params.Input[0].Text != prompt || req.Params.Input[0].Type != "text" {
							t.Errorf("wrong turn: %+v", req.Params)
						}
						if tc.uncertain {
							return
						}
						result = map[string]any{"turn": map[string]string{"id": "turn", "status": "inProgress"}}
					default:
						t.Errorf("unexpected method %s", req.Method)
						return
					}
					if websocket.JSON.Send(ws, map[string]any{"id": req.ID, "result": result}) != nil {
						return
					}
				}
			})}
			go func() { _ = srv.Serve(ln) }()
			defer func() { _ = srv.Close() }()
			scanner := Scanner{Stores: Stores{CodexDir: "."}}
			view := View{Conversations: []Conversation{{Tool: ToolCodex, App: AppCLI, ID: "target", Live: true, Open: Route{Kind: RouteFocus}, State: StateActive}}}
			scanner.MarkPromptReady(&view)
			if !view.Conversations[0].PromptReady {
				t.Fatal("idle thread unavailable")
			}
			got := scanner.SubmitPrompt(t.Context(), view.Conversations[0], prompt, nil)
			if got.Sent != (tc.send && !tc.uncertain) || got.Uncertain != tc.uncertain {
				t.Fatalf("reply %+v", got)
			}
			if count := <-done; count > 1 || (count == 1) != tc.send {
				t.Errorf("%d submissions", count)
			}
		})
	}
}

type promptSpy struct {
	Launcher
	pid int
}

func (s *promptSpy) SubmitPrompt(_ context.Context, _, _, _ string, pid int) (bool, error) {
	s.pid = pid
	return true, nil
}

func TestPrompt_ClaudeMustLeadItsForegroundGroup(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Ghostty uses macOS automation")
	}
	agent := liveProcess{PID: 45}
	host := terminalHost{App: "Ghostty", TTY: "/dev/ttys003"}
	c := Conversation{Tool: ToolClaude, App: AppCLI, ID: "chat", Live: true, Activity: ActivityIdle, State: StateActive, Open: Route{Kind: RouteFocus}, process: &agent, placed: &placement{host: host, process: agent}}
	table := []ProcessInfo{{PID: 45, PGID: 44, TTY: host.TTY, Stat: "S+"}}
	scanner := Scanner{Processes: fakeProcesses{alive: map[int]bool{45: true}, table: table}}
	spy := &promptSpy{}
	if got := scanner.SubmitPrompt(t.Context(), c, "hello", spy); got.Sent || spy.pid != 0 {
		t.Error("shared shell group received a prompt")
	}
	table[0].PGID = 45
	if got := scanner.SubmitPrompt(t.Context(), c, "hello", spy); !got.Sent || spy.pid != 45 {
		t.Errorf("foreground agent: %+v, pid %d", got, spy.pid)
	}
}
