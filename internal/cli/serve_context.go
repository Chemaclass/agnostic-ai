package cli

import (
	"net/http"
	"path/filepath"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/preview"
)

const contextViewPath = "/api/views/context"

type contextView struct {
	SchemaVersion string   `json:"schemaVersion"`
	Supported     bool     `json:"supported"`
	Reason        string   `json:"reason,omitempty"`
	Root          string   `json:"root,omitempty"`
	Targets       []string `json:"targets"`
	FileTargets   []string `json:"fileTargets"`
	Target        string   `json:"target"`
	// StartupWordBudget is lint.instructions-words, the words LINT011
	// allows one target to load every session.
	StartupWordBudget int                   `json:"startupWordBudget,omitempty"`
	Report            *explainContextOutput `json:"report,omitempty"`
}

// newContextHandler serves the explain --context report for one target.
// It reads the project on every request, so a refresh sees edited specs.
func newContextHandler(root string, userLevel bool, outputs ...runOutput) http.Handler {
	return newContextHandlerWithRequirements(root, userLevel, requirementOptions{}, outputs...)
}

func newContextHandlerWithRequirements(root string, userLevel bool, requirements requirementOptions, outputs ...runOutput) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowGetOnly(w, r) {
			return
		}
		view := contextView{SchemaVersion: "1", Targets: []string{}, FileTargets: []string{}}
		if userLevel {
			view.Reason = "Context size is reported for a project. Open a project to see it."
			writeEditJSON(w, http.StatusOK, view)
			return
		}
		cfg, b, err := loadProjectWithRequirements(".", requirements, outputs...)
		if err != nil {
			writeEditJSON(w, http.StatusInternalServerError, editError{Error: preview.RedactText(err.Error())})
			return
		}
		view.Target = r.URL.Query().Get("target")
		if view.Target == "" && len(cfg.Targets) > 0 {
			view.Target = cfg.Targets[0]
		}
		view.StartupWordBudget = cfg.Lint.InstructionsWordBudget()
		report, err := explainContext(cfg, b, view.Target, r.URL.Query().Get("file"))
		if err != nil {
			writeEditJSON(w, http.StatusBadRequest, editError{Error: preview.RedactText(err.Error())})
			return
		}
		view.Supported, view.Report, view.Targets = true, &report, append(view.Targets, cfg.Targets...)
		for _, t := range cfg.Targets {
			if slices.Contains(fileContextTargets, t) {
				view.FileTargets = append(view.FileTargets, t)
			}
		}
		if abs, err := filepath.Abs(root); err == nil {
			view.Root = abs
		}
		writeEditJSON(w, http.StatusOK, view)
	})
}
