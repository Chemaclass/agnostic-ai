package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/filetxn"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

type editBaseline struct {
	original, last []byte
	existed        bool
}

// sameEditValues compares two config or spec texts by value. Outside the
// personal config an empty builtins list means the same as none; there
// it turns every team built-in off. A targets list that holds exactly
// defaultTargets means the same as none, so switching a default tool off
// and on again restores a config that never listed targets.
func sameEditValues(a, b []byte, emptyBuiltinsIsUnset bool, defaultTargets []string) bool {
	var left, right map[string]any
	if yaml.Unmarshal(a, &left) != nil || yaml.Unmarshal(b, &right) != nil {
		return false
	}
	if len(left) == 0 {
		left = map[string]any{}
	}
	if len(right) == 0 {
		right = map[string]any{}
	}
	if _, present := left["builtins"]; !present && emptyBuiltinsIsUnset {
		if list, ok := right["builtins"].([]any); ok && len(list) == 0 {
			delete(right, "builtins")
		}
	}
	if _, present := left["targets"]; !present && emptyBuiltinsIsUnset && len(defaultTargets) > 0 {
		if list, ok := right["targets"].([]any); ok {
			names := make([]string, 0, len(list))
			for _, item := range list {
				if name, ok := item.(string); ok {
					names = append(names, name)
				}
			}
			if len(names) == len(list) && sameBuiltins(names, defaultTargets) {
				delete(right, "targets")
			}
		}
	}
	return reflect.DeepEqual(left, right)
}

func (h *editHandler) applyValidated(file string, edit func([]byte) ([]byte, error), guards ...func() error) ([]string, error) {
	return h.applyValidatedWithPrepare(file, edit, nil, guards...)
}

func (h *editHandler) applyValidatedWithPrepare(file string, edit func([]byte) ([]byte, error), prepare func() (func(bool) error, error), guards ...func() error) ([]string, error) {
	// A home config edit reads and writes under the lock an approvals
	// change takes, so neither replaces the other's edit.
	if h.userLevel && !h.homeLocked && slices.ContainsFunc(userConfigPaths(h.root), func(path string) bool { return filepath.Clean(path) == filepath.Clean(file) }) {
		release, err := lockApprovalsWrites(h.root)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	before, beforeErr := h.validationProblems()
	if beforeErr != nil {
		return nil, fmt.Errorf("%s: cannot validate configuration before the edit: %w", file, beforeErr)
	}
	original, err := filetxn.ReadSnapshot(file, projectfs.ReadWhole)
	if err != nil {
		return nil, err
	}
	edited, err := edit(original.Data())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	baseline, tracked := h.baselines[file]
	if !tracked || !bytes.Equal(original.Data(), baseline.last) {
		baseline = editBaseline{original: slices.Clone(original.Data()), existed: original.Info() != nil}
	}
	_, localConfig := h.builtinsConfigFiles()
	restoreBaseline := sameEditValues(baseline.original, edited, file != localConfig, h.defaultTargets())
	if restoreBaseline {
		edited = slices.Clone(baseline.original)
	}
	checkSources := func() error {
		for _, guard := range guards {
			if err := guard(); err != nil {
				return err
			}
		}
		return nil
	}
	if err := checkSources(); err != nil {
		return nil, err
	}
	if err := original.Check(file, projectfs.ReadWhole); err != nil {
		return nil, err
	}
	var finish func(bool) error
	if prepare != nil {
		finish, err = prepare()
		if err != nil {
			return nil, err
		}
	}
	rollback := func(err error) error {
		if finish == nil {
			return err
		}
		if checkErr := original.Check(file, projectfs.ReadWhole); checkErr != nil {
			_ = finish(false)
			finish = nil
			return fmt.Errorf("%w; %s: kept the Git exclusion because the local file changed: %w", err, file, checkErr)
		}
		finishErr := finish(true)
		finish = nil
		if finishErr != nil {
			return fmt.Errorf("%w; %w", err, finishErr)
		}
		return err
	}
	defer func() {
		if finish != nil {
			_ = finish(false)
		}
	}()
	if bytes.Equal(original.Data(), edited) {
		if err := checkSources(); err != nil {
			return nil, rollback(err)
		}
		if err := original.Check(file, projectfs.ReadWhole); err != nil {
			return nil, rollback(err)
		}
		return nil, nil
	}
	var written filetxn.Snapshot
	if (restoreBaseline && !baseline.existed) || len(edited) == 0 {
		if err = original.Check(file, projectfs.ReadWhole); err == nil {
			if err = checkSources(); err == nil {
				err = os.Remove(file)
			}
		}
	} else {
		written, err = original.ReplaceGuarded(file, projectfs.ReadWhole, edited, checkSources)
	}
	if err != nil {
		return nil, rollback(err)
	}
	after, afterErr := h.validationProblems()
	var added []string
	if afterErr != nil {
		added = append(added, afterErr.Error())
	}
	for _, problem := range after {
		if !slices.Contains(before, problem) {
			added = append(added, problem)
		}
	}
	if len(added) == 0 {
		if err := written.Check(file, projectfs.ReadWhole); err != nil {
			return nil, err
		}
		if h.baselines == nil {
			h.baselines = map[string]editBaseline{}
		}
		baseline.last = slices.Clone(edited)
		h.baselines[file] = baseline
		return nil, nil
	}
	if err := written.Check(file, projectfs.ReadWhole); err != nil {
		return added, fmt.Errorf("the edit did not validate; could not restore the file: %w", err)
	}
	var restored filetxn.Snapshot
	if original.Info() == nil {
		err = os.Remove(file)
	} else {
		restored, err = written.Replace(file, projectfs.ReadWhole, original.Data(), original.Info().Mode().Perm())
	}
	if err != nil {
		return added, fmt.Errorf("the edit did not validate; could not restore the file: %w", err)
	}
	if finish != nil {
		if err := restored.Check(file, projectfs.ReadWhole); err != nil {
			return added, fmt.Errorf("the edit did not validate; kept the Git exclusion because the restored file changed: %w", err)
		}
		finishErr := finish(true)
		finish = nil
		if finishErr != nil {
			return added, fmt.Errorf("the edit did not validate; could not restore the Git exclusion: %w", finishErr)
		}
	}
	return added, fmt.Errorf("%s: the edit did not validate, so the file was restored", file)
}
