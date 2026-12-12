package conversations

import (
	"context"
	"encoding/json"
	"net"
	"strconv"

	"golang.org/x/net/websocket"
)

// Address the loaded thread itself. A terminal client can switch threads
// without changing its process or tab.
func submitCodexPrompt(ctx context.Context, socket, id, text string) PromptReply {
	offline := PromptReply{Message: "Could not reach the local Codex daemon."}
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
	if err != nil {
		return offline
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	cfg, err := websocket.NewConfig("ws://localhost/", "http://localhost/")
	if err != nil {
		return offline
	}
	ws, err := websocket.NewClient(cfg, conn)
	if err != nil {
		return offline
	}
	ws.MaxPayloadBytes = maxCodexLineBytes
	var init codexInitializeParams
	init.ClientInfo.Name, init.ClientInfo.Version = "agnostic-ai", "companion"
	if !codexCall(ws, 1, "initialize", init, new(struct{})) || websocket.JSON.Send(ws, codexRPCRequest{Method: "initialized"}) != nil {
		return offline
	}
	var read struct {
		Thread struct {
			ID     string
			Status struct{ Type string }
		}
	}
	if !codexCall(ws, 2, "thread/read", map[string]string{"threadId": id}, &read) || read.Thread.ID != id || read.Thread.Status.Type != "idle" || ctx.Err() != nil {
		return PromptReply{Message: "Codex could not confirm an idle, loaded chat."}
	}
	params := map[string]any{"threadId": id, "input": []any{map[string]any{"type": "text", "text": text, "text_elements": []any{}}}}
	var started struct {
		Turn struct {
			ID     string
			Status string
		}
	}
	if !codexCall(ws, 3, "turn/start", params, &started) || started.Turn.ID == "" || (started.Turn.Status != "inProgress" && started.Turn.Status != "completed") {
		return PromptReply{Uncertain: true, Message: "Check the Codex chat before sending again."}
	}
	return PromptReply{Sent: true, Message: "Codex accepted the prompt."}
}

func codexCall(ws *websocket.Conn, id int, method string, params, result any) bool {
	if websocket.JSON.Send(ws, codexRPCRequest{ID: id, Method: method, Params: params}) != nil {
		return false
	}
	for {
		var reply codexRPCReply
		if websocket.JSON.Receive(ws, &reply) != nil {
			return false
		}
		if reply.ID != nil && string(*reply.ID) == strconv.Itoa(id) {
			return reply.Error == nil && json.Unmarshal(reply.Result, result) == nil
		}
	}
}
