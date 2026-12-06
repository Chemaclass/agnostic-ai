package cli

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A spec skill that is its own clone, or a skills folder that is one,
// syncs without its history, and the dry run plans what the real run
// writes (#4766).
func TestUseDryRun_PlansASpecSkillCloneWithoutItsHistory(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{
			name:  "skill folder holding a Git folder",
			files: map[string]string{".agnostic-ai/skills/t/.git/HEAD": "ref: refs/heads/main\n", ".agnostic-ai/skills/t/.git/refs/heads/notes.md": "---\nname: notes\ndescription: a branch\n---\n"},
			want:  []string{".claude/skills/t/SKILL.md", ".claude/skills/t/run.sh"},
		},
		{
			name:  "skill folder holding a Git file",
			files: map[string]string{".agnostic-ai/skills/t/.git": "gitdir: /nowhere\n"},
			want:  []string{".claude/skills/t/SKILL.md", ".claude/skills/t/run.sh"},
		},
		{
			name:  "skills folder that is a clone",
			files: map[string]string{".agnostic-ai/skills/.git/HEAD": "ref: refs/heads/main\n", ".agnostic-ai/skills/.git/notes.md": "---\nname: notes\ndescription: a branch\n---\n"},
			want:  []string{".claude/skills/t/SKILL.md", ".claude/skills/t/run.sh"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, _ := useDryRunProject(t)
			writeFile(t, "AGENTS.md", "# Agents\n")
			writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# Project\n")
			writeFile(t, ".agnostic-ai/skills/t/SKILL.md", "---\nname: t\ndescription: a test skill\n---\n\nBody.\n")
			writeFile(t, ".agnostic-ai/skills/t/run.sh", "#!/bin/sh\n")
			for path, body := range tc.files {
				writeFile(t, path, body)
			}

			out := assertDryRunMatchesRealRun(t, dir, "claude")
			var skills []string
			for _, path := range plannedPaths(out) {
				if strings.HasPrefix(filepath.ToSlash(path), ".claude/skills/t/") || strings.HasPrefix(filepath.ToSlash(path), ".claude/skills/notes/") {
					skills = append(skills, filepath.ToSlash(path))
				}
			}
			slices.Sort(skills)
			if !slices.Equal(skills, tc.want) {
				t.Errorf("planned skill files %v, want %v\n%s", skills, tc.want, out)
			}
		})
	}
}
