package junie

import (
	"fmt"
	"unicode/utf8"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// ValidateSkillNames checks the shared project and user skill limit.
func ValidateSkillNames(skills []spec.Entry) error {
	const maxLength = 64
	for _, skill := range skills {
		if !skill.EmitsTo(target) {
			continue
		}
		if length := utf8.RuneCountInString(skill.Name); length > maxLength {
			return &emit.Refusal{Path: skill.Path, Err: fmt.Errorf("junie skill name has %d characters, limit is %d characters", length, maxLength)}
		}
	}
	return nil
}
