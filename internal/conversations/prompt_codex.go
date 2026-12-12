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
			Status struct {
				Type        string
				ActiveFlags []string
			}
		}
	}
	if !codexCall(ws, 2, "thread/read", map[string]string{"threadId": id}, &read) || read.Thread.ID != id || ctx.Err() != nil {
		return PromptReply{Message: "Codex could not confirm the loaded chat."}
	}
	params := map[string]any{"threadId": id, "input": []any{map[string]any{"type": "text", "text": text, "text_elements": []any{}}}}
	switch read.Thread.Status.Type {
	case "active":
		if len(read.Thread.Status.ActiveFlags) != 0 {
			return PromptReply{Message: "Codex needs your input."}
		}
		return steerCodexPrompt(ctx, ws, params)
	case "idle":
	default:
		return PromptReply{Message: "This Codex chat is unavailable."}
	}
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

func steerCodexPrompt(ctx context.Context, ws *websocket.Conn, params map[string]any) PromptReply {
	var turns struct {
		Data []struct{ ID, Status string }
	}
	page := map[string]any{"threadId": params["threadId"], "limit": 1, "itemsView": "notLoaded"}
	if !codexCall(ws, 3, "thread/turns/list", page, &turns) || len(turns.Data) != 1 ||
		turns.Data[0].Status != "inProgress" || turns.Data[0].ID == "" || ctx.Err() != nil {
		return PromptReply{Message: "Codex could not confirm the active turn."}
	}
	// Never fall back to starting another turn if the active one changes.
	params["expectedTurnId"] = turns.Data[0].ID
	var steered struct{ TurnID string }
	reply := codexRequest(ws, 4, "turn/steer", params)
	if reply.Error != nil && reply.Error.Code == -32600 {
		return PromptReply{Message: "Codex refused the follow-up. Check the current turn."}
	}
	if reply.Error != nil || json.Unmarshal(reply.Result, &steered) != nil || steered.TurnID != turns.Data[0].ID {
		return PromptReply{Uncertain: true, Message: "Check the Codex chat before sending again."}
	}
	return PromptReply{Sent: true, Message: "Codex accepted the follow-up."}
}

func codexCall(ws *websocket.Conn, id int, method string, params, result any) bool {
	reply := codexRequest(ws, id, method, params)
	return reply.Error == nil && json.Unmarshal(reply.Result, result) == nil
}

func codexRequest(ws *websocket.Conn, id int, method string, params any) codexRPCReply {
	if websocket.JSON.Send(ws, codexRPCRequest{ID: id, Method: method, Params: params}) != nil {
		return codexRPCReply{}
	}
	for {
		var reply codexRPCReply
		if websocket.JSON.Receive(ws, &reply) != nil {
			return codexRPCReply{}
		}
		if reply.ID != nil && string(*reply.ID) == strconv.Itoa(id) {
			return reply
		}
	}
}
