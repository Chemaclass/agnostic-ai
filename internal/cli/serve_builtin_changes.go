package cli

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/chemaclass/agnostic-ai/internal/builtins"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filetxn"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/localhttp"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

const (
	builtinStatusPath  = "/api/changes/builtin"
	builtinPreviewPath = builtinStatusPath + "/preview"
	builtinApplyPath   = builtinStatusPath + "/apply"
	builtinUndoPath    = builtinStatusPath + "/undo"
	builtinCancelPath  = builtinStatusPath + "/cancel"
)

type builtinChangeView struct {
	SchemaVersion string           `json:"schemaVersion"`
	Status        string           `json:"status"`
	ID            string           `json:"id,omitempty"`
	Name          string           `json:"name,omitempty"`
	Key           string           `json:"key,omitempty"`
	Target        string           `json:"target,omitempty"`
	Title         string           `json:"title,omitempty"`
	Enabled       bool             `json:"enabled"`
	Reset         bool             `json:"reset,omitempty"`
	Audience      string           `json:"audience,omitempty"`
	Scope         string           `json:"scope,omitempty"`
	Config        string           `json:"config,omitempty"`
	Targets       []string         `json:"targets"`
	Changes       []filetxn.Change `json:"changes"`
	Findings      []string         `json:"findings"`
	UndoName      string           `json:"undoName,omitempty"`
	UndoID        string           `json:"undoId,omitempty"`
	UndoTitle     string           `json:"undoTitle,omitempty"`
	UndoAvailable bool             `json:"undoAvailable"`
	Supported     bool             `json:"supported"`
}

type builtinChangeHandler struct {
	root        string
	userLevel   bool
	mu          sync.Mutex
	plan        *builtinChangePlan
	last        *builtinChangeView
	applied     *builtinChangeView
	undo        filetxn.Journal
	after       *builtinProjectSnapshot
	beforeWrite func(string) error
}

func newBuiltinChangeHandler(root string, userLevel bool) *builtinChangeHandler {
	return &builtinChangeHandler{root: root, userLevel: userLevel}
}

type builtinChangeRequest struct {
	audienceFields
	Name    string `json:"name"`
	Enabled *bool  `json:"enabled"`
	Reset   bool   `json:"reset"`
	ID      string `json:"id"`
	Setting *struct {
		Path     string          `json:"path"`
		Key      string          `json:"key"`
		Target   string          `json:"target"`
		Value    json.RawMessage `json:"value"`
		Expected json.RawMessage `json:"expected"`
	} `json:"setting"`
}

func (h *builtinChangeHandler) readStatus(w http.ResponseWriter, r *http.Request) {
	gitquery.Reset()
	if r.Method != http.MethodGet {
		writeEditJSON(w, http.StatusMethodNotAllowed, editError{Error: "use POST"})
		return
	}
	if !localhttp.RequestAllowed(r) {
		writeEditJSON(w, http.StatusForbidden, editError{Error: "changes are served on loopback only"})
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	writeEditJSON(w, http.StatusOK, h.status())
}

func (h *builtinChangeHandler) proposalRoute(next func(http.ResponseWriter, builtinChangeRequest), idOnly bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// serve outlives one run, so a repository made since the last request must be seen.
		gitquery.Reset()
		if status, message := editRequestGuard(r); status != 0 {
			writeEditJSON(w, status, editError{Error: message})
			return
		}
		if h.userLevel {
			writeEditJSON(w, http.StatusBadRequest, editError{Error: "Built-in preview, apply, undo, and cancel are available for projects only"})
			return
		}
		var request builtinChangeRequest
		decoder := json.NewDecoder(io.LimitReader(r.Body, 8193))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			writeEditJSON(w, http.StatusBadRequest, editError{Error: "send one JSON object with the requested change"})
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			writeEditJSON(w, http.StatusBadRequest, editError{Error: "send exactly one JSON object"})
			return
		}
		if idOnly && (request.Name != "" || request.Enabled != nil || request.Reset || request.sent() || request.Setting != nil || request.ID == "") {
			writeEditJSON(w, http.StatusBadRequest, editError{Error: "apply, undo, and cancel require only a proposal id"})
			return
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		next(w, request)
	}
}

func (h *builtinChangeHandler) preview(w http.ResponseWriter, request builtinChangeRequest) {
	if request.Name == config.ApprovalsBuiltin && request.Enabled != nil && *request.Enabled {
		writeEditJSON(w, http.StatusBadRequest, editError{Error: "approvals is read only from the home config; add it to builtins there and run sync --scope user"})
		return
	}
	toggle := slices.Contains(builtins.Names(), request.Name) && request.Enabled != nil && !request.Reset && request.Setting == nil
	reset := request.Reset && request.Name == "" && request.Enabled == nil && request.Setting == nil
	setting := request.Setting != nil && request.Name == "" && request.Enabled == nil && !request.Reset
	if !setting && toggle == reset || request.ID != "" {
		writeEditJSON(w, http.StatusBadRequest, editError{Error: "preview requires a known built-in name and an enabled boolean, reset alone, or a setting"})
		return
	}
	change := projectChange{builtin: builtinRequest{name: request.Name, enabled: toggle && *request.Enabled, reset: reset}}
	if setting {
		if (request.Setting.Key != "model" && request.Setting.Key != "effort") || len(request.Setting.Value) == 0 {
			writeEditJSON(w, http.StatusBadRequest, editError{Error: "a setting preview requires key model or effort and a value (null clears it)"})
			return
		}
		change.setting = &settingRequest{path: request.Setting.Path, addr: newFieldAddress(request.Setting.Key, request.Setting.Target), value: request.Setting.Value, expected: request.Setting.Expected}
	}
	audience, audienceErr := request.audience()
	if audienceErr != nil {
		writeEditJSON(w, http.StatusBadRequest, editError{Error: audienceErr.Error()})
		return
	}
	var view builtinChangeView
	plan, err := planProjectChange(h.root, change, audience)
	if err == nil {
		var token [24]byte
		if _, err = rand.Read(token[:]); err == nil {
			plan.view.ID = hex.EncodeToString(token[:])
			plan.view.Supported = true
			h.plan = plan
			view = plan.view
			h.last = &view
		}
	}
	h.writeChange(w, view, err, "")
}

func (h *builtinChangeHandler) changeRoute(change func(string) (builtinChangeView, error), clearsConflict bool) http.HandlerFunc {
	return h.proposalRoute(func(w http.ResponseWriter, request builtinChangeRequest) {
		view, err := change(request.ID)
		var applyID string
		if clearsConflict {
			applyID = request.ID
		}
		h.writeChange(w, view, err, applyID)
	}, true)
}

func unknownBuiltinChange(w http.ResponseWriter, _ builtinChangeRequest) {
	writeEditJSON(w, http.StatusNotFound, editError{Error: "unknown change action"})
}

func (h *builtinChangeHandler) writeChange(w http.ResponseWriter, view builtinChangeView, err error, applyID string) {
	if err != nil {
		code := http.StatusUnprocessableEntity
		if _, ok := errors.AsType[*builtinConflict](err); ok {
			code = http.StatusConflict
			if applyID != "" && h.plan != nil && h.plan.view.ID == applyID {
				h.plan, h.last = nil, h.applied
			}
		}
		writeEditJSON(w, code, editError{Error: err.Error()})
		return
	}
	if h.applied != nil {
		view.UndoAvailable, view.UndoID, view.UndoName, view.UndoTitle = h.after != nil, h.applied.ID, h.applied.Name, h.applied.Title
	}
	writeEditJSON(w, http.StatusOK, view)
}

func (h *builtinChangeHandler) status() builtinChangeView {
	view := builtinChangeView{SchemaVersion: "builtin-change/v1", Status: "idle", Name: "caveman", Supported: !h.userLevel, Changes: []filetxn.Change{}, Findings: []string{}, Targets: []string{}}
	if h.last != nil {
		view = *h.last
	}
	view.UndoAvailable = h.after != nil
	if h.applied != nil {
		view.UndoID, view.UndoName, view.UndoTitle = h.applied.ID, h.applied.Name, h.applied.Title
	}
	return view
}

// Cancel names its proposal so a stale tab cannot discard a newer preview.
func (h *builtinChangeHandler) cancel(id string) (builtinChangeView, error) {
	if h.plan == nil || h.plan.view.ID != id {
		return builtinChangeView{}, builtinChanged(errors.New("this preview was already replaced or closed; reload the change state"))
	}
	h.plan, h.last = nil, h.applied
	return h.status(), nil
}

type builtinConflict struct{ err error }

func (e *builtinConflict) Error() string { return e.err.Error() }
func (e *builtinConflict) Unwrap() error { return e.err }
func builtinChanged(err error) error     { return &builtinConflict{err: err} }

// Reuse the CLI's OS lock without changing ignore files or lock metadata.
// A project that was never synced gets the lock sync would create; its
// ignore entries are part of the previewed changes.
func lockBuiltinChange(root string) (lock *os.File, created bool, err error) {
	path := filepath.Join(root, ".agnostic-ai", projectLockName)
	if err := filetxn.CheckDirectories(root, path); err != nil {
		return nil, false, err
	}
	missing, err := builtinLockMissing(path)
	if err != nil {
		return nil, false, err
	}
	if missing {
		file, err := openProjectLock(root, "ui")
		if err != nil {
			return nil, false, err
		}
		if err := builtinSameLock(root, path, file); err != nil {
			_ = file.Close()
			return nil, false, err
		}
		return file, true, nil
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", path, err)
	}
	if err := builtinSameLock(root, path, file); err != nil {
		_ = file.Close()
		return nil, false, err
	}
	if err := tryLockProjectFile(file); err != nil {
		_ = file.Close()
		return nil, false, fmt.Errorf("%s: another command is changing this project; retry when it finishes: %w", path, err)
	}
	return file, false, nil
}

func builtinSameLock(root, path string, file *os.File) error {
	if err := filetxn.CheckDirectories(root, path); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("%s: project lock changed", path)
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return fmt.Errorf("%s: project lock changed", path)
	}
	return nil
}

func (h *builtinChangeHandler) apply(id string) (builtinChangeView, error) {
	if h.plan == nil || id == "" || h.plan.view.ID != id {
		return builtinChangeView{}, builtinChanged(errors.New("proposal is no longer available; preview again"))
	}
	plan := h.plan
	lock, created, err := lockBuiltinChange(h.root)
	if err != nil {
		return builtinChangeView{}, builtinChanged(err)
	}
	defer func() { _ = lock.Close() }()
	// A nested project's CLI sync takes another project lock but the same
	// info/exclude, so hold its lock through revalidation and rollback.
	guard, err := lockProjectGitExclude(h.root)
	if err != nil {
		return builtinChangeView{}, builtinChanged(err)
	}
	if guard != nil {
		defer guard.Release()
	}
	if created {
		if err := plan.inputs.adoptLockDir(h.root); err != nil {
			return builtinChangeView{}, builtinChanged(err)
		}
	}
	if err := plan.inputs.check(h.root); err != nil {
		return builtinChangeView{}, builtinChanged(err)
	}
	if _, err := planProjectChangeLocked(h.root, plan.change, plan.audience, guard); err != nil {
		return builtinChangeView{}, err
	}
	if err := plan.inputs.check(h.root); err != nil {
		return builtinChangeView{}, builtinChanged(err)
	}
	for _, path := range slices.Sorted(maps.Keys(plan.excludeBase)) {
		current, err := os.ReadFile(filepath.Join(h.root, filepath.FromSlash(path)))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return builtinChangeView{}, fmt.Errorf("%s: %w", path, err)
		}
		if !bytes.Equal(current, plan.excludeBase[path]) {
			return builtinChangeView{}, builtinChanged(fmt.Errorf("%s: changed since preview; preview again", path))
		}
	}
	journal, err := filetxn.Apply(h.root, plan.changes, h.beforeWrite)
	var after builtinProjectSnapshot
	if err == nil {
		after, err = plan.inputs.afterWrites(h.root, journal)
	}
	if err == nil {
		var reports []driftReport
		reports, err = collectDrift(plan.view.Targets)
		if err == nil {
			for _, report := range reports {
				if report.hasDrift() {
					err = fmt.Errorf("%s: generated files still differ after apply", report.Target)
					break
				}
			}
		}
	}
	if err != nil {
		h.plan = nil
		h.last = h.applied
		restored, rollback := journal.Rollback(h.root)
		if rollback != nil {
			return builtinChangeView{}, fmt.Errorf("apply failed: %w; rollback could not restore all files: %w; keep the current files and run agnostic-ai doctor before retrying", err, rollback)
		}
		h.refreshUndoAfterRollback(restored)
		return builtinChangeView{}, fmt.Errorf("apply failed and its file changes were restored: %w", err)
	}

	h.undo, h.after, h.plan = journal, &after, nil
	view := plan.view
	view.Status, view.UndoAvailable, view.UndoID, view.UndoName, view.UndoTitle = "applied", true, view.ID, view.Name, view.Title
	h.last, h.applied = &view, &view
	return view, nil
}

func (h *builtinChangeHandler) restore(id string) (builtinChangeView, error) {
	if h.after == nil || h.applied == nil || h.applied.ID != id || id == "" {
		return builtinChangeView{}, builtinChanged(errors.New("undo is no longer available in this server session"))
	}
	lock, _, err := lockBuiltinChange(h.root)
	if err != nil {
		return builtinChangeView{}, builtinChanged(err)
	}
	defer func() { _ = lock.Close() }()
	// A nested project's CLI sync takes another project lock but the same
	// info/exclude, so hold its lock through revalidation and rollback.
	guard, err := lockProjectGitExclude(h.root)
	if err != nil {
		return builtinChangeView{}, builtinChanged(err)
	}
	if guard != nil {
		defer guard.Release()
	}
	if err := h.after.check(h.root); err != nil {
		return builtinChangeView{}, builtinChanged(err)
	}
	if err := h.undo.Check(h.root, projectfs.ReadWhole); err != nil {
		return builtinChangeView{}, builtinChanged(err)
	}
	journal, err := filetxn.Apply(h.root, h.undo.Reverse(), h.beforeWrite)
	if err == nil {
		_, err = h.after.afterWrites(h.root, journal)
	}
	if err != nil {
		restored, rollback := journal.Rollback(h.root)
		if rollback != nil {
			return builtinChangeView{}, fmt.Errorf("undo failed: %w; rollback could not restore all files: %w; run agnostic-ai doctor before retrying", err, rollback)
		}
		h.refreshUndoAfterRollback(restored)
		return builtinChangeView{}, fmt.Errorf("undo failed and the applied files were restored: %w", err)
	}
	cleanup := h.undo.RemoveCreatedDirectories(h.root)
	view := *h.applied
	view.UndoID, view.UndoName, view.UndoTitle = "", "", ""
	view.Status, view.UndoAvailable = "undone", false
	if cleanup != nil {
		view.Findings = append(view.Findings, "Files restored; directory cleanup: "+cleanup.Error())
	}
	h.last, h.applied, h.after, h.plan, h.undo = &view, nil, nil, nil, filetxn.Journal{}
	return view, nil
}

func (h *builtinChangeHandler) refreshUndoAfterRollback(restored filetxn.Journal) {
	if h.after == nil {
		return
	}
	for _, write := range restored.Writes() {
		before, exists := h.after.files[write.Path()]
		after := write.After()
		if !exists || (before.Info() == nil) != (after.Info() == nil) || !bytes.Equal(before.Data(), after.Data()) {
			return
		}
		if before.Info() != nil && before.Info().Mode() != after.Info().Mode() {
			return
		}
	}
	after, err := h.after.afterWrites(h.root, restored)
	if err != nil {
		return
	}
	h.after = &after
	h.undo.RefreshSnapshots(after.files)
}
