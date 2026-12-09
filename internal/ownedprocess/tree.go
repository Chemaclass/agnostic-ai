package ownedprocess

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"sync/atomic"
)

type StartOption uint8

// KeepNaturalExit preserves a leader's exit result when cancellation arrives after it has exited.
const KeepNaturalExit StartOption = 1

type Tree struct {
	stop, reap, release func() error
	canceled            atomic.Bool
}

// Start starts cmd in an owned process tree. The caller still owns cmd.Wait.
func Start(ctx context.Context, cmd *exec.Cmd, options ...StartOption) (*Tree, error) {
	return start(ctx, cmd, slices.Contains(options, KeepNaturalExit))
}

func (t *Tree) Stop() error {
	if t.stop == nil {
		return nil
	}
	return t.stop()
}

// Reap finishes cleanup after the caller has waited for the leader.
func (t *Tree) Reap() error {
	if t.reap != nil {
		return t.reap()
	}
	return t.Stop()
}

// Release relinquishes ownership after a successful command that may leave background work.
func (t *Tree) Release() error {
	if t.release == nil {
		return nil
	}
	return t.release()
}

func (t *Tree) CanceledLeader() bool { return t.canceled.Load() }

// StartError retains cleanup errors separately when a process started but could not be brought into service.
type StartError struct {
	Err     error
	Cleanup error
}

func (e *StartError) Error() string { return errors.Join(e.Err, e.Cleanup).Error() }

func (e *StartError) Unwrap() []error { return []error{e.Err, e.Cleanup} }
