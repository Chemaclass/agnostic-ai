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

func TestPromptReady_AllowsIdleAndWorkingLocalChats(t *testing.T) {
	c := Conversation{Tool: ToolCodex, App: AppCLI, ID: "target", Live: true, Open: Route{Kind: RouteFocus}, State: StateUnread}
	if !c.acceptsPrompt("socket") || c.acceptsPrompt("") {
		t.Error("idle Codex requires a socket")
	}
	c.State, c.Activity = StateWorking, ActivityWorking
	if !c.acceptsPrompt("socket") {
		t.Error("working Codex unavailable")
	}
	for name, change := range map[string]func(*Conversation){
		"blocked":    func(c *Conversation) { c.State = StateBlocked },
		"shell":      func(c *Conversation) { c.shellOnly = true },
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

func TestCodexPrompt_SubmitsOnceOnlyToTheRequestedThread(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix domain socket fixture")
	}
	for _, tc := range []struct {
		name, id, state string
		method          string
		sent, uncertain bool
	}{
		{"idle", "target", "idle", "turn/start", true, false},
		{"working", "target", "active", "turn/steer", true, false},
		{"approval", "target", "active", "", false, false},
		{"question", "target", "active", "", false, false},
		{"turn ended", "target", "active", "", false, false},
		{"turn rejected", "target", "active", "turn/steer", false, false},
		{"turn changed", "target", "active", "turn/steer", false, true},
		{"lost steer reply", "target", "active", "turn/steer", false, true},
		{"unloaded", "target", "notLoaded", "", false, false},
		{"different thread", "other", "idle", "", false, false},
		{"lost reply", "target", "idle", "turn/start", false, true},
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
							ThreadID       string
							ExpectedTurnID string
							Limit          int
							ItemsView      string
							Input          []struct{ Type, Text string }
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
						flags := []string{}
						if tc.name == "approval" {
							flags = append(flags, "waitingOnApproval")
						}
						if tc.name == "question" {
							flags = append(flags, "waitingOnUserInput")
						}
						result = map[string]any{"thread": map[string]any{"id": tc.id, "status": map[string]any{"type": tc.state, "activeFlags": flags}}}
					case "thread/turns/list":
						if req.Params.ThreadID != "target" || req.Params.Limit != 1 || req.Params.ItemsView != "notLoaded" {
							t.Errorf("unexpected page: %+v", req.Params)
						}
						status := "inProgress"
						if tc.name == "turn ended" {
							status = "completed"
						}
						result = map[string]any{"data": []any{map[string]string{"id": "current", "status": status}}}
					case "turn/steer":
						sent++
						if req.Method != tc.method || req.Params.ThreadID != "target" || req.Params.ExpectedTurnID != "current" ||
							len(req.Params.Input) != 1 || req.Params.Input[0].Text != prompt || req.Params.Input[0].Type != "text" {
							t.Errorf("wrong steer: %+v", req.Params)
						}
						if tc.name == "turn rejected" {
							_ = websocket.JSON.Send(ws, map[string]any{"id": req.ID, "error": map[string]any{"code": -32600, "message": "no active turn to steer"}})
							return
						}
						if tc.name == "lost steer reply" {
							return
						}
						if tc.name == "turn changed" {
							result = map[string]string{"turnId": "other"}
						} else {
							result = map[string]string{"turnId": "current"}
						}
					case "turn/start":
						sent++
						if req.Method != tc.method || req.Params.ThreadID != "target" || len(req.Params.Input) != 1 || req.Params.Input[0].Text != prompt || req.Params.Input[0].Type != "text" {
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
			if tc.state == "active" {
				view.Conversations[0].State, view.Conversations[0].Activity = StateWorking, ActivityWorking
			}
			scanner.MarkPromptReady(&view)
			if !view.Conversations[0].PromptReady {
				t.Fatal("thread unavailable")
			}
			got := scanner.SubmitPrompt(t.Context(), view.Conversations[0], prompt, nil)
			if got.Sent != tc.sent || got.Uncertain != tc.uncertain {
				t.Fatalf("reply %+v", got)
			}
			if count := <-done; count > 1 || (count == 1) != (tc.method != "") {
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
	c.State, c.Activity = StateWorking, ActivityWorking
	spy.pid = 0
	c.HeldWait = true
	if got := scanner.SubmitPrompt(t.Context(), c, "follow up", spy); got.Sent || spy.pid != 0 {
		t.Error("submitted a prompt while the approval hook was deciding")
	}
	c.HeldWait = false
	if got := scanner.SubmitPrompt(t.Context(), c, "follow up", spy); !got.Sent || spy.pid != 45 {
		t.Errorf("working agent: %+v, pid %d", got, spy.pid)
	}
}
