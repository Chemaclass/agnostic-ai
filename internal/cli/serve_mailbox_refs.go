package cli

import (
	"net/http"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/conversations"
	"github.com/chemaclass/agnostic-ai/internal/mailbox"
)

func (h *conversationsHandler) readMailboxRefs(w http.ResponseWriter, r *http.Request, _ mailbox.Store) {
	var req struct {
		conversations.Ref
		Base string `json:"base"`
	}
	if refusal := readMailboxFields(w, r, &req, "tool", "id", "base"); refusal != nil {
		writeMailboxError(w, refusal)
		return
	}
	if refusal := mailbox.ValidateRef(req.Ref); refusal != nil {
		writeMailboxError(w, refusal)
		return
	}
	row, found := h.scanner.Find(r.Context(), req.Tool, req.ID, h.scanOptions(""))
	if !found || !mailbox.CanUse(row) {
		writeMailboxError(w, mailbox.NewRefusal("unknown-session"))
		return
	}
	if !filepath.IsAbs(row.Folder) {
		writeMailboxError(w, mailbox.NewRefusal("refs"))
		return
	}
	refs, err := mailbox.ResolveReviewRefs(r.Context(), row.Folder, req.Base, "")
	if err != nil {
		writeMailboxError(w, err)
		return
	}
	writeEditJSON(w, http.StatusOK, refs)
}

func mailboxReviewEcho(fields []mailbox.Field) bool {
	if !mailbox.HasKind(fields, mailbox.ReviewRequest) {
		return false
	}
	if !mailbox.KeysAllowed(fields, "from", "to", "type", "thread", "refs", "models") {
		return true
	}
	for _, field := range fields {
		nested := mailbox.Fields(field.Raw)
		if nested == nil {
			continue // the strict decoder handles invalid field types
		}
		switch field.Key {
		case "from", "to":
			if !mailbox.KeysAllowed(nested, "tool", "id") {
				return true
			}
		case "refs":
			if !mailbox.KeysAllowed(nested, "worktree", "base", "commit", "paths") {
				return true
			}
		case "models":
			if !mailbox.KeysAllowed(nested, "from", "to") {
				return true
			}
		}
	}
	return false
}
