package cli

import (
	"io"
	"runtime"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func buildUserWrites(home, source string, targets []string, intro []byte, b spec.Bundle, old userState, warn io.Writer, onUnsupported string, notes *adapters.Notes) ([]userWrite, userState, error) {
	return buildUserWritesForPlatform(home, source, targets, intro, b, old, nil, warn, onUnsupported, runtime.GOOS, notes)
}
func buildUserWritesForPlatform(home, source string, targets []string, intro []byte, b spec.Bundle, old userState, agentErr func(string, error) error, warn io.Writer, onUnsupported, platform string, notes *adapters.Notes) ([]userWrite, userState, error) {
	p, err := runUserPlan(home, source, targets, nil, nil, intro, b, old, agentErr, warn, onUnsupported, platform, notes)
	switch {
	case p == nil:
		return nil, userState{}, err
	case err != nil:
		return nil, p.next, err
	}
	return p.writes, p.next, nil
}
