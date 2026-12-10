package mailbox

import (
	"context"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/conversations"
)

var sessionTools = [...]conversations.Tool{conversations.ToolClaude, conversations.ToolCodex}

func Serves(tool conversations.Tool) bool {
	return slices.Contains(sessionTools[:], tool)
}

func CanUse(c conversations.Conversation) bool {
	return Serves(c.Tool) &&
		c.App != conversations.AppCloud && c.App != conversations.AppChat && c.App != conversations.AppCowork
}

// Participants is the unknown-session guard the server and the
// command line share: both sessions must be local terminal sessions the
// scanner lists. A bare target ID resolves to the one tool that has it.
func Participants(ctx context.Context, scanner *conversations.Scanner, opts conversations.ScanOptions, from, to conversations.Ref, thread string) (conversations.Conversation, conversations.Ref, *Refusal) {
	candidates := []conversations.Ref{to}
	if to.Tool == "" {
		candidates = make([]conversations.Ref, 0, len(sessionTools))
		for _, tool := range sessionTools {
			candidates = append(candidates, conversations.Ref{Tool: tool, ID: to.ID})
		}
	}
	found := scanner.FindRefs(ctx, opts, append(candidates, from)...)
	source := found[from]
	if !CanUse(source) || thread == "" && source.Parent != nil {
		return conversations.Conversation{}, conversations.Ref{}, NewRefusal("unknown-session")
	}
	var destination conversations.Ref
	for _, candidate := range candidates {
		if !CanUse(found[candidate]) {
			continue
		}
		if destination.ID != "" {
			refusal := NewRefusal("unknown-session")
			refusal.Reason = "Two local sessions use that ID."
			refusal.Next = "Choose a session row to specify its tool."
			return conversations.Conversation{}, conversations.Ref{}, refusal
		}
		destination = candidate
	}
	if destination.ID == "" {
		return conversations.Conversation{}, conversations.Ref{}, NewRefusal("unknown-session")
	}
	return source, destination, nil
}
