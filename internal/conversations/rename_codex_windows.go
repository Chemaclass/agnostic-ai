package conversations

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"golang.org/x/sys/windows"

	"github.com/chemaclass/agnostic-ai/internal/ownedprocess"
)

func startConversationProcess(ctx context.Context, cmd *exec.Cmd) (func() error, error) {
	if cmd.Err != nil {
		return nil, cmd.Start()
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	if err := wrapConversationBatch(cmd); err != nil {
		return rejectConversationStart(cmd, err)
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return rejectConversationStart(cmd, fmt.Errorf("create conversation job: %w", err))
	}
	if err := ownedprocess.SetJobLimit(job, windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE); err != nil {
		_ = windows.CloseHandle(job)
		return rejectConversationStart(cmd, err)
	}
	// No child can start before its launcher belongs to the job.
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED
	var ownership sync.Mutex
	assigned := false
	stop := func() error {
		ownership.Lock()
		defer ownership.Unlock()
		var jobErr error
		if assigned {
			jobErr = windows.TerminateJobObject(job, 1)
			if jobErr == nil {
				return nil
			}
			jobErr = fmt.Errorf("terminate conversation job: %w", jobErr)
		}
		processErr := cmd.Process.Kill()
		if errors.Is(processErr, os.ErrProcessDone) {
			processErr = nil
		}
		return errors.Join(jobErr, processErr)
	}
	cmd.Cancel = stop
	ownership.Lock()
	if err := cmd.Start(); err != nil {
		ownership.Unlock()
		_ = windows.CloseHandle(job)
		return nil, err
	}
	err = assignConversationJob(job, cmd.Process)
	if err == nil {
		assigned = true
		err = ctx.Err()
	}
	if err == nil {
		err = ownedprocess.ResumeOwnedProcess(cmd.Process)
	}
	ownership.Unlock()

	closeJob := func() error {
		err := ownedprocess.AwaitJob(job)
		if closeErr := windows.CloseHandle(job); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close conversation job: %w", closeErr))
		}
		return err
	}
	if err != nil {
		stopErr := stop()
		return nil, errors.Join(err, stopErr, cmd.Wait(), closeJob())
	}
	return func() error {
		stopErr := stop()
		return errors.Join(stopErr, closeJob())
	}, nil
}

func rejectConversationStart(cmd *exec.Cmd, err error) (func() error, error) {
	// A refused Start closes the child ends of the pipes allocated by exec.
	cmd.Err = err
	return nil, cmd.Start()
}

func assignConversationJob(job windows.Handle, process *os.Process) error {
	var assignErr error
	err := process.WithHandle(func(handle uintptr) {
		assignErr = windows.AssignProcessToJobObject(job, windows.Handle(handle))
	})
	if err != nil || assignErr != nil {
		return fmt.Errorf("assign suspended conversation process: %w", errors.Join(err, assignErr))
	}
	return nil
}

func wrapConversationBatch(cmd *exec.Cmd) error {
	switch strings.ToLower(filepath.Ext(cmd.Path)) {
	case ".cmd", ".bat":
	default:
		return nil
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return fmt.Errorf("find Windows command interpreter: %w", err)
	}
	shim := cmd.Path
	if !filepath.IsAbs(shim) && cmd.Dir != "" {
		shim = filepath.Join(cmd.Dir, shim)
	}
	if strings.ContainsAny(shim, "\"\r\n") {
		return fmt.Errorf("invalid conversation launcher path %q", shim)
	}
	// Pass the path as data. A percent sign in a directory name must
	// survive cmd.exe's expansion, and delayed expansion is disabled.
	const shimEnv = "AGNOSTIC_AI_CONVERSATION_SHIM"
	args := []string{`"%` + shimEnv + `%"`}
	for _, arg := range cmd.Args[1:] {
		if strings.ContainsAny(arg, "\"%\r\n") {
			return fmt.Errorf("invalid argument for conversation launcher %s", shim)
		}
		args = append(args, `"`+arg+`"`)
	}
	cmd.Env = append(cmd.Environ(), shimEnv+"="+shim)
	cmd.Path = filepath.Join(system, "cmd.exe")
	cmd.SysProcAttr.CmdLine = syscall.EscapeArg(cmd.Path) + ` /d /s /v:off /c "` + strings.Join(args, " ") + `"`
	return nil
}
