package main

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"time"
)

// presence is how the companion sits on the screen. It is never saved:
// a restart starts shown.
type presence string

const (
	// shown is the circle at full color, as usual.
	shown presence = "shown"
	// hidden is no circle and no list. The companion keeps reading.
	hidden presence = "hidden"
	// fadedBack is the circle back on its own at 25%, with its count,
	// because something new waits for the person while it was hidden.
	fadedBack presence = "faded"
)

// waiting is what needs the person in one list: its blocked and unread
// conversations (the list holds every one of any age), and how well the
// list could read each place they come from.
type waiting struct {
	// ids holds each waiting conversation, by tool and id, with its source.
	ids map[string]string
	// asks holds the ones that wait for an answer, not only to be read.
	asks map[string]asking
	// health says, for each source, what could not be read there: a
	// tool's store, or the cloud sessions. Empty when all of it was read.
	health map[string]string
	// marks says why the marks could not be read; it changes every row.
	marks string
}

// asking is a conversation that waits for an answer.
type asking struct {
	title string
	// request is the request the approvals hook holds for it; empty when
	// it holds none.
	request string
}

// cloudSource is where cloud sessions come from, whatever their tool.
const cloudSource = "cloud"

// waitingIn reads what waits from a list as the server sent it. It
// reports false for a list it cannot read. A row that waits only on
// shells the person kept running, until their wake time, does not wait.
func waitingIn(list json.RawMessage, kept []keptShell, at time.Time) (waiting, bool) {
	var view struct {
		MarksNote string `json:"marksNote"`
		CloudNote string `json:"cloudNote"`
		Tools     []struct {
			Tool  string `json:"tool"`
			Found bool   `json:"found"`
			Note  string `json:"note"`
		} `json:"tools"`
		Conversations []struct {
			Tool    string `json:"tool"`
			App     string `json:"app"`
			ID      string `json:"id"`
			Title   string `json:"title"`
			State   string `json:"state"`
			Live    bool   `json:"live"`
			Waiting struct {
				For string `json:"for"`
			} `json:"waiting"`
			Approvals struct {
				Pending []struct {
					ID string `json:"id"`
				} `json:"pending"`
			} `json:"approvals"`
			StuckShells    []shellRef        `json:"stuckShells"`
			ClaimConflicts []json.RawMessage `json:"claimConflicts"`
		} `json:"conversations"`
	}
	if len(list) == 0 || json.Unmarshal(list, &view) != nil {
		return waiting{}, false
	}
	now := waiting{ids: map[string]string{}, asks: map[string]asking{}, health: map[string]string{cloudSource: view.CloudNote}, marks: view.MarksNote}
	for _, tool := range view.Tools {
		now.health[tool.Tool] = strconv.FormatBool(tool.Found) + ":" + tool.Note
	}
	for _, conversation := range view.Conversations {
		// A path conflict puts any row under Needs you, as the page draws it.
		if conversation.State != "blocked" && conversation.State != "unread" && len(conversation.ClaimConflicts) == 0 {
			continue
		}
		if conversation.State == "blocked" && conversation.Waiting.For == "shell" && conversation.Live && len(conversation.StuckShells) > 0 &&
			!slices.ContainsFunc(conversation.StuckShells, func(ref shellRef) bool { return !keptUntil(kept, ref.PID, ref.ProcStart, at) }) {
			continue
		}
		source := conversation.Tool
		if conversation.App == cloudSource {
			source = cloudSource
		}
		key := conversation.Tool + ":" + conversation.ID
		now.ids[key] = source
		if conversation.State != "blocked" && len(conversation.ClaimConflicts) == 0 {
			continue
		}
		ask := asking{title: cmp.Or(conversation.Title, "Untitled conversation")}
		if len(conversation.Approvals.Pending) > 0 {
			ask.request = conversation.Approvals.Pending[0].ID
		}
		now.asks[key] = ask
	}
	return now, true
}

// gained reports whether a conversation waits now that did not in
// before, even while another stopped waiting. A source read differently
// in the two lists is not compared: what it read more would look new.
func (w waiting) gained(before waiting) bool {
	for id := range w.ids {
		if _, was := before.ids[id]; !was && w.comparable(before, id) {
			return true
		}
	}
	return false
}

func (w waiting) comparable(before waiting, id string) bool {
	source := w.ids[id]
	return w.marks == before.marks && w.health[source] == before.health[source]
}

// newlyAsking names, in order, the conversations that ask for an answer
// they did not ask for in before. No mark hides a held request, so its
// ID alone says whether it is new.
func (w waiting) newlyAsking(before waiting) []string {
	var titles []string
	for id, ask := range w.asks {
		was, asked := before.asks[id]
		if asked && (ask.request == "" || ask.request == was.request) {
			continue
		}
		if ask.request != "" || w.comparable(before, id) {
			titles = append(titles, ask.title)
		}
	}
	slices.Sort(titles)
	return titles
}
