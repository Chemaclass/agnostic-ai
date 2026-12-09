package ownedprocess

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"

	"golang.org/x/sys/windows"
)

type windowsTree struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	job      windows.Handle
	assigned bool
	closed   bool
	stopping bool
	stopErr  error
	finish   func() error
}

func start(ctx context.Context, cmd *exec.Cmd, keepNaturalExit bool) (*Tree, error) {
	if cmd.Err != nil {
		return nil, cmd.Start()
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		cmd.Err = fmt.Errorf("create owned process job: %w", err)
		return nil, cmd.Start()
	}
	if err := setOwnedJobLimit(job, windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE); err != nil {
		_ = closeJob(job)
		cmd.Err = err
		return nil, cmd.Start()
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED
	state := &windowsTree{cmd: cmd, job: job, finish: func() error { return closeJob(job) }}
	tree := &Tree{stop: state.stop, release: state.release}
	if cmd.Cancel != nil {
		cmd.Cancel = func() error {
			killed, err := state.cancel(keepNaturalExit)
			if killed {
				tree.canceled.Store(true)
			}
			return err
		}
	}
	state.mu.Lock()
	if err = cmd.Start(); err != nil {
		state.mu.Unlock()
		_ = closeJob(job)
		return nil, err
	}
	if err = assignOwnedProcess(job, cmd.Process); err == nil {
		state.assigned = true
		err = ctx.Err()
	}
	if err == nil {
		err = resumeOwnedProcess(cmd.Process)
	}
	if err != nil {
		state.beginStop()
	}
	state.mu.Unlock()
	if err != nil {
		cleanupErr := tree.Stop()
		startErr := errors.Join(err, cmd.Wait())
		if cleanupErr != nil {
			return nil, &StartError{Err: startErr, Cleanup: cleanupErr}
		}
		return nil, startErr
	}
	return tree, nil
}

func assignOwnedProcess(job windows.Handle, process *os.Process) error {
	var assignErr error
	handleErr := process.WithHandle(func(handle uintptr) {
		assignErr = windows.AssignProcessToJobObject(job, windows.Handle(handle))
	})
	if err := errors.Join(handleErr, assignErr); err != nil {
		return fmt.Errorf("assign suspended owned process: %w", err)
	}
	return nil
}

func (s *windowsTree) cancel(keepNaturalExit bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.stopping {
		return false, os.ErrProcessDone
	}
	if !keepNaturalExit {
		err := s.beginStop()
		return err == nil, err
	}
	leaderErr := s.cmd.Process.Kill()
	jobErr := s.beginStop()
	if leaderErr != nil {
		if errors.Is(leaderErr, os.ErrProcessDone) && jobErr == nil {
			return false, os.ErrProcessDone
		}
		return false, errors.Join(leaderErr, jobErr)
	}
	return true, jobErr
}

func (s *windowsTree) beginStop() error {
	if s.stopping {
		return s.stopErr
	}
	s.stopping = true
	if s.assigned {
		s.finish, s.stopErr = beginJobExit(s.job)
		if s.stopErr == nil {
			return nil
		}
	}
	if err := s.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		s.stopErr = errors.Join(s.stopErr, err)
	}
	return s.stopErr
}

func (s *windowsTree) stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	return s.stopLocked()
}

func (s *windowsTree) stopLocked() error {
	stopErr := s.beginStop()
	s.closed = true
	return errors.Join(stopErr, s.finish())
}

func (s *windowsTree) release() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	if s.stopping {
		return s.stopLocked()
	}
	if err := setOwnedJobLimit(s.job, 0); err != nil {
		return errors.Join(err, s.stopLocked())
	}
	s.closed = true
	return closeJob(s.job)
}
