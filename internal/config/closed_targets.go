package config

import (
	"fmt"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

// closedTargets are the former targets whose vendor closed the tool. A name
// here gets its own message, so no command takes it for a typo.
var closedTargets = map[string]string{
	// https://jules.google/docs/changelog/#jules-turndown
	"jules": "Google closes Jules on December 31, 2026, so v0.108.0 removed the target",
}

// ClosedTarget says why target was removed, empty for any other name.
func ClosedTarget(target string) string {
	return closedTargets[target]
}

// ClosedTargetError explains that the tool behind target closed, nil for
// any other name. where leads the message and fix ends it; both may be empty.
func ClosedTargetError(where, target, fix string) error {
	message, closed := closedTargets[target]
	if !closed {
		return nil
	}
	if where != "" {
		message = where + ": " + message
	}
	if fix != "" {
		message += "; " + fix
	}
	return errs.Coded(errs.CodeSyncTargetUnknown, "%s", message)
}

// validateClosedTargets rejects a targets list that still selects a closed
// tool, naming the file whose list is in effect: a local list replaces the
// base list whole.
func validateClosedTargets(targets []string, files []*configFile) error {
	for _, target := range targets {
		path := files[0].path
		for _, f := range slices.Backward(files) {
			if values, err := f.yamlMap(); err == nil && values["targets"] != nil {
				path = f.path
				break
			}
		}
		if err := ClosedTargetError(path+": targets", target, fmt.Sprintf("remove %s from targets", target)); err != nil {
			return err
		}
	}
	return nil
}
