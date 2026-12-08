package factory

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const ReviewSkillName = "review-guidelines"
const ReviewFile = ".factory/skills/" + ReviewSkillName + "/SKILL.md"

func ReviewPath(cfg *config.Config) string {
	if cfg == nil {
		return ReviewFile
	}
	return emit.OutputReviewFile(cfg, target, ReviewFile)
}

func emitReviews(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	var reviews []spec.Entry
	var guidance []string
	var scoped int
	for _, entry := range b.Reviews {
		if entry.EffectiveScope() != "" {
			scoped++
			continue
		}
		if body := strings.TrimSpace(entry.BodyFor(target)); body != "" {
			reviews = append(reviews, entry)
			guidance = append(guidance, body)
		}
	}
	if scoped > 0 {
		sess.Notes().NoteTargetText(target, spec.KindReview, scoped,
			"Factory Droid CI reads one repository-wide review file. Sync skips scoped review guidance.")
	}
	if len(reviews) == 0 {
		return nil
	}
	path := ReviewPath(cfg)
	for _, skill := range b.Skills {
		dir := emit.OutputSkillsDir(cfg, target, defaultSkillsDir)
		if skill.Scope != "" {
			var err error
			dir, err = emit.ScopedSkillsDir(skill.Scope, emit.OutputSkillsDir(cfg, target, ".factory/skills"))
			if err != nil {
				return err
			}
		}
		if filepath.Join(dir, skill.Name, "SKILL.md") == filepath.Clean(path) {
			return fmt.Errorf("%s: Factory Droid CI review guidelines and skill %q share an output path", path, skill.Name)
		}
	}
	markdown := emit.SkillMarkdown(spec.Entry{
		Name: ReviewSkillName,
		Meta: map[string]any{"description": "Repository-specific rules for code review."},
		Body: strings.Join(guidance, "\n\n"),
	}, target)
	sess.RecordEntryDestination(path, reviews...)
	return sess.WriteGeneratedFile(path, emit.WithHeader(markdown, emit.FormatMarkdown), dryRun)
}
