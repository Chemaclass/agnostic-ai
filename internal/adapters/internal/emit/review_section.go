package emit

import (
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// Codex code review reads a `## Code Review Rules` section from the root
// AGENTS.md and the one nearest each changed file
// (learn.chatgpt.com/docs/third-party/github). The markers let import
// read the section back and strip it from the AGNOSTIC_AI.md mirror.
const (
	ReviewsStartMarker = "<!-- agnostic-ai:reviews:start -->"
	ReviewsEndMarker   = "<!-- agnostic-ai:reviews:end -->"
	ReviewsHeading     = "Code Review Rules"
)

// reviewSectionTarget is the target whose review specs fill the section.
// Every AGENTS.md reader writes the same bytes, so the section follows
// that target's view of the specs, not the writer's.
const reviewSectionTarget = "codex"

// RenderReviewSection renders the marked section for reviews sharing one
// scope, bodies concatenated like a BUGBOT.md. "" when reviews is empty.
func RenderReviewSection(reviews []spec.Entry) string {
	if len(reviews) == 0 {
		return ""
	}
	bodies := make([]string, 0, len(reviews))
	for _, r := range reviews {
		bodies = append(bodies, strings.Trim(r.Body, "\n"))
	}
	return ReviewsStartMarker + "\n\n## " + ReviewsHeading + "\n\n" + strings.Join(bodies, "\n\n") + "\n\n" + ReviewsEndMarker + "\n"
}

// AppendReviewSection returns body with section after one blank line,
// replacing a section already there.
func AppendReviewSection(body, section string) string {
	if section == "" {
		return body
	}
	body = stripAuthoredBlock(body, ReviewsStartMarker, ReviewsEndMarker)
	return strings.TrimRight(body, "\n") + "\n\n" + section
}

// StripReviewSection removes the marked review section from body.
func StripReviewSection(body string) string {
	return stripMarkedBlock(body, ReviewsStartMarker, ReviewsEndMarker)
}

// ReviewSectionsInto returns the review section per scope, keyed by the
// scope ("" for the root), when the project syncs codex. requested adds
// the targets a partial run names. It records its notes into n.
func ReviewSectionsInto(n *Notes, b spec.Bundle, cfg *config.Config, requested ...string) map[string]string {
	return ReviewSectionsWithDestinations(n, b, cfg, requested, nil)
}

// ReviewSectionsWithDestinations also reports the review destinations the
// Codex target writes.
func ReviewSectionsWithDestinations(n *Notes, b spec.Bundle, cfg *config.Config, requested []string, record func(string, ...spec.Entry)) map[string]string {
	byScope := reviewsByScope(b, cfg, requested)
	if len(byScope) == 0 {
		return nil
	}
	out := make(map[string]string, len(byScope))
	for scope, reviews := range byScope {
		out[scope] = RenderReviewSection(expandSharedReviews(n, cfg, scope, reviews, record))
	}
	return out
}

// RootReviewSectionInto is ReviewSectionsInto for the root scope alone,
// recording only the root section's notes into n. "" when no review
// lands in the root AGENTS.md.
func RootReviewSectionInto(n *Notes, b spec.Bundle, cfg *config.Config, requested ...string) string {
	reviews := reviewsByScope(b, cfg, requested)[""]
	if len(reviews) == 0 {
		return ""
	}
	return RenderReviewSection(expandSharedReviews(n, cfg, "", reviews, nil))
}

// NoteReviewSections records into n the notes ReviewSectionsInto raises
// for the given scopes alone, for a writer that plans every section but
// writes only some.
func NoteReviewSections(n *Notes, b spec.Bundle, cfg *config.Config, scopes []string, requested ...string) {
	if !n.Records() {
		return
	}
	for scope, reviews := range reviewsByScope(b, cfg, requested) {
		if slices.Contains(scopes, scope) {
			expandSharedReviews(n, cfg, scope, reviews, nil)
		}
	}
}

// reviewsByScope groups the Codex reviews by the scope whose AGENTS.md
// carries them, nil unless the project, or this run, syncs codex.
func reviewsByScope(b spec.Bundle, cfg *config.Config, requested []string) map[string][]spec.Entry {
	if cfg == nil || !slices.Contains(cfg.Targets, reviewSectionTarget) && !slices.Contains(requested, reviewSectionTarget) {
		return nil
	}
	byScope := map[string][]spec.Entry{}
	for _, r := range b.For(reviewSectionTarget).Reviews {
		scope := filepath.ToSlash(r.EffectiveScope())
		if scope != "" {
			// Keyed like a rule scope, so `./svc` and `svc` meet in one file.
			if scope = path.Clean(scope); scope == "." {
				scope = ""
			}
		}
		if ScopeEscapesRoot(scope) {
			continue
		}
		byScope[scope] = append(byScope[scope], r)
	}
	return byScope
}

// expandSharedReviews expands the variables in reviews that every reader
// of the AGENTS.md for scope resolves to one path, and notes the rest.
func expandSharedReviews(n *Notes, cfg *config.Config, scope string, reviews []spec.Entry, record func(string, ...spec.Entry)) []spec.Entry {
	path := EntryPointPath(cfg, reviewSectionTarget)
	readers := EntryPointReaders(cfg, reviewSectionTarget)
	writes := path != "" && path != AgnosticEntryPointPath && !LegacyRulesFileOwnsEntryPoint(cfg, reviewSectionTarget)
	if scope != "" {
		path = filepath.Join(scope, "AGENTS.md")
		readers = ScopeDocumentReaders(cfg, reviewSectionTarget, "AGENTS.md")
		writes = !HasLegacyRulesFile(cfg, reviewSectionTarget)
	}
	if record != nil && writes {
		record(path, reviews...)
	}
	vals, contested := SharedVars(cfg, readers)
	bodies := make([]string, len(reviews))
	out := slices.Clone(reviews)
	for i := range out {
		bodies[i] = out[i].Body
		out[i].Body, _ = ExpandVars(out[i].Body, vals)
	}
	if !cfg.IsUnmanaged(path) {
		n.SharedVars(path, readers, spec.KindReview, bodies, vals, contested)
	}
	return out
}
