package conversations

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
)

var (
	pullLink     = regexp.MustCompile(`(?i)^https://github\.com/([a-z0-9_.-]+/[a-z0-9_.-]+)/pull/([1-9][0-9]*)(?:[/?#][^\s]*)?$`)
	pullShort    = regexp.MustCompile(`(?i)^([a-z0-9_.-]+/[a-z0-9_.-]+)#([1-9][0-9]*)$`)
	branchSearch = regexp.MustCompile(`^branch:([^\s\x00-\x1f\x7f]+)$`)
)

type workSearch struct {
	repo    string
	branch  string
	needle  string
	mention *regexp.Regexp
}

func parseWorkSearch(query string) (workSearch, bool) {
	if m := branchSearch.FindStringSubmatch(query); m != nil {
		branch := m[1]
		return workSearch{branch: branch, needle: branch}, true
	}
	m := pullLink.FindStringSubmatch(query)
	if m == nil {
		m = pullShort.FindStringSubmatch(query)
	}
	if m == nil {
		return workSearch{}, false
	}
	repo := regexp.QuoteMeta(m[1])
	return workSearch{repo: strings.ToLower(m[1]), needle: m[2], mention: regexp.MustCompile(`(?i)(?:^|[^\pL\pN\pM_./+@#…-])(?:https://github\.com/` + repo + `/pull/|` + repo + `#)` + m[2] + `(?:$|[^\pL\pN\pM_…-])`)}, true
}

func (q workSearch) mentions(text string) bool {
	if q.branch == "" {
		return q.mention.MatchString(text)
	}
	for word := range strings.FieldsSeq(text) {
		label, _, _ := strings.Cut(word, "](")
		if word == q.branch || strings.Trim(label, "\"'`()[]{}<>.,:;!?*") == q.branch {
			return true
		}
	}
	return false
}

func (q workSearch) reason(c Conversation) string {
	if q.branch != "" && c.Branch == q.branch {
		return "branch"
	}
	if q.mentions(asShown(c.Title)) || q.mentions(asShown(c.Prompt)) || q.mentions(c.Reply) {
		return q.mentionReason()
	}
	return ""
}

func (q workSearch) mentionReason() string {
	if q.branch != "" {
		return "branchMention"
	}
	return "prMention"
}

func (q workSearch) inPrompt(text string) bool {
	if !strings.Contains(text, q.needle) {
		return false
	}
	typed := typedText(text)
	return q.mentions(typed) && !mayHoldCredential(typedLayout(text)) && !mayHoldCredential(typed)
}

func (q workSearch) inReply(text, question string) bool {
	text, question = withoutMailbox(text), withoutMailbox(question)
	return (q.mentions(text) || q.mentions(question)) &&
		!replyMayHoldCredential(text) && !replyMayHoldCredential(question)
}

const historyChatsPerTool = 64

func (s *Scanner) searchWork(ctx context.Context, all []Conversation, q workSearch) []Conversation {
	var pending []Conversation
	all = slices.DeleteFunc(all, func(c Conversation) bool {
		if c.pending == nil && c.pendingReply == nil {
			return false
		}
		pending = append(pending, c)
		return true
	})
	all = append(all, s.searchAll(ctx, pending, queryWords(q.needle))...)
	sortNewestFirst(all)
	var ids []string
	var claude int
	for i := range all {
		if ctx.Err() != nil {
			return nil
		}
		c := &all[i]
		c.SearchMatch = q.reason(*c)
		if c.SearchMatch != "" || c.App == AppCloud {
			continue
		}
		switch c.Tool {
		case ToolCodex:
			if len(ids) < historyChatsPerTool && sessionIDPattern.MatchString(c.ID) {
				ids = append(ids, c.ID)
			}
		case ToolClaude:
			if claude < historyChatsPerTool && c.file != "" {
				claude++
				if q.inClaudeTail(c.file) {
					c.SearchMatch = q.mentionReason()
				}
			}
		}
	}
	hits := s.codexWorkMentions(ctx, ids, q)
	var matches []Conversation
	for _, c := range all {
		if c.Tool == ToolCodex && c.App != AppCloud && hits[c.ID] {
			c.SearchMatch = q.mentionReason()
		}
		if c.SearchMatch != "" {
			matches = append(matches, c)
		}
	}
	return matches
}

// Prefilter serialized history by both literal and JSON-escaped spellings.
func (q workSearch) encodedNeedle() string {
	encoded, _ := json.Marshal(q.needle)
	return string(encoded[1 : len(encoded)-1])
}

func (q workSearch) inClaudeTail(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	data, err := readTail(f, info.Size(), claudeReplyWindow)
	if err != nil || (!bytes.Contains(data, []byte(q.needle)) && !bytes.Contains(data, []byte(q.encodedNeedle()))) {
		return false
	}
	found := false
	eachClaudeLine(data, func(line claudeLine) {
		if found || line.Message == nil || line.IsSidechain || line.IsMeta || line.IsCompactSummary {
			return
		}
		switch line.Type {
		case "user":
			if line.fromPerson() {
				text, typed := claudeContentText(line.Message.Content)
				found = typed && q.inPrompt(text)
			}
		case "assistant":
			var reply claudeReplies
			reply.visit(line)
			found = q.inReply(reply.message, reply.asked)
		}
	})
	return found
}

func (s *Scanner) codexWorkMentions(ctx context.Context, ids []string, q workSearch) map[string]bool {
	if len(ids) == 0 {
		return nil
	}
	path := newestNumbered(s.Stores.CodexDir, codexHistoryPattern)
	if path == "" {
		return nil
	}
	contains := func(s string) string {
		return "instr(item_json,CAST(X'" + hex.EncodeToString([]byte(s)) + "' AS TEXT)) > 0"
	}
	filter := contains(q.needle)
	if encoded := q.encodedNeedle(); encoded != q.needle {
		filter = "(" + filter + " OR " + contains(encoded) + ")"
	}
	if q.repo != "" {
		filter = "(instr(lower(item_json),'" + q.repo + "/pull/" + q.needle + "') > 0 OR instr(lower(item_json),'" + q.repo + "#" + q.needle + "') > 0)"
	}
	hits := map[string]bool{}
	for batch := range slices.Chunk(ids, 16) {
		if ctx.Err() != nil {
			break
		}
		// Limit the indexed tail before testing message type or text. Branch names are hex encoded. IDs and PR references have restricted alphabets.
		sql := `WITH ids(id) AS (VALUES ('` + strings.Join(batch, "'),('") + `'))
SELECT ids.id AS id, i.item_type AS kind, i.item_json AS item
FROM ids CROSS JOIN thread_items i
WHERE i.rowid IN (
 SELECT rowid FROM (
  SELECT rowid, item_type, item_json FROM thread_items
  WHERE thread_id=ids.id ORDER BY rollout_ordinal DESC LIMIT 512
 ) WHERE item_type IN ('agentMessage','userMessage') AND length(item_json)<=16384
 AND ` + filter + ` LIMIT 8
)`
		rows, err := queryRows[struct{ ID, Kind, Item string }](ctx, s.SQLite, path, sql)
		if err != nil {
			break
		}
		for _, row := range rows {
			var item struct {
				Text      string
				Content   json.RawMessage
				Questions []struct{ Title string }
			}
			if hits[row.ID] || json.Unmarshal([]byte(row.Item), &item) != nil {
				continue
			}
			if row.Kind == "userMessage" {
				hits[row.ID] = q.inPrompt(codexContentText(item.Content))
				continue
			}
			var question string
			if len(item.Questions) > 0 {
				question = item.Questions[0].Title
			}
			hits[row.ID] = q.inReply(item.Text, question)
		}
	}
	return hits
}
