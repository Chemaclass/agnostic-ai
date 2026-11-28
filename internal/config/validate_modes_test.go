package config_test

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

func TestLoad_RejectsAMisspelledModeOrAnEmptyTarget(t *testing.T) {
	cases := map[string]struct{ body, want string }{
		"resolve-imports":         {"sync:\n  resolve-imports: in-line\n", `sync.resolve-imports: "in-line" is not one of passthrough, strip, inline`},
		"collision-policy":        {"sync:\n  collision-policy: bogus\n", `sync.collision-policy: "bogus" is not one of prompt, prefer-spec, fail`},
		"output collision-policy": {"outputs:\n  cursor:\n    collision-policy: prefer\n", `outputs.cursor.collision-policy: "prefer" is not one of`},
		"blank target":            {"targets: [claude, \"\"]\n", "targets: entry 2 is empty"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, "version: 1\n"+tc.body)
			_, err := config.Load(dir)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want an error holding %q, got %v", tc.want, err)
			}
		})
	}
}

func TestLoad_AcceptsEveryDocumentedMode(t *testing.T) {
	for _, mode := range config.ResolveImportsModes {
		for _, policy := range config.CollisionPolicies {
			dir := t.TempDir()
			writeConfig(t, dir, "version: 1\ntargets: [claude]\nsync:\n  resolve-imports: "+mode+"\n  collision-policy: "+policy+"\noutputs:\n  claude:\n    collision-policy: "+policy+"\n")
			if _, err := config.Load(dir); err != nil {
				t.Errorf("%s, %s: %v", mode, policy, err)
			}
		}
	}
}
