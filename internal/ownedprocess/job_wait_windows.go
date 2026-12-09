package ownedprocess

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var isProcessInJob = windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")

// beginJobExit requests termination of a private kill-on-close job. Its returned function waits and closes the job.
func beginJobExit(job windows.Handle) (func() error, error) {
	deadline := time.Now().Add(3 * time.Second)
	// An active member must not admit another child while we open the job's handles.
	limitErr := setJobLimit(job, windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE|windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS, 1)
	pids, listErr := jobProcessIDs(job, deadline)
	handles, captureErr := openJobMembers(job, pids, deadline)
	stopErr := terminateOwnedJob(job)
	reap := func() (err error) {
		if stopErr != nil {
			closeErr := closeJob(job)
			return errors.Join(closeErr, awaitJobMembers(handles, deadline))
		}
		defer func() { err = errors.Join(err, closeJob(job)) }()
		if err := awaitJobMembers(handles, deadline); err != nil {
			return err
		}
		return awaitLateJobMembers(job, deadline)
	}
	return reap, errors.Join(limitErr, listErr, captureErr, stopErr)
}

func closeJob(job windows.Handle) error {
	if err := windows.CloseHandle(job); err != nil {
		return fmt.Errorf("close owned job: %w", err)
	}
	return nil
}

func awaitLateJobMembers(job windows.Handle, deadline time.Time) error {
	var snapshotErr error
	for {
		pids, err := jobProcessIDs(job, deadline)
		if err != nil || len(pids) == 0 {
			return errors.Join(snapshotErr, err)
		}
		handles, captureErr := openJobMembers(job, pids, deadline)
		snapshotErr = errors.Join(snapshotErr, captureErr)
		stopErr := terminateOwnedJob(job)
		waitErr := awaitJobMembers(handles, deadline)
		if stopErr != nil || waitErr != nil || errors.Is(captureErr, context.DeadlineExceeded) {
			return errors.Join(snapshotErr, stopErr, waitErr)
		}
	}
}

type jobProcessListHeader struct {
	assigned, listed uint32
}

func jobProcessIDs(job windows.Handle, deadline time.Time) ([]uintptr, error) {
	const wordSize = int(unsafe.Sizeof(uintptr(0)))
	const headerWords = int(unsafe.Sizeof(jobProcessListHeader{})) / wordSize
	for slots := 16; ; slots *= 2 {
		if slots > (1<<31-1)/wordSize {
			return nil, errors.New("owned job process list is too large")
		}
		buffer := make([]uintptr, headerWords+slots)
		root := unsafe.Pointer(&buffer[0])
		err := windows.QueryInformationJobObject(job, windows.JobObjectBasicProcessIdList, uintptr(root), uint32(len(buffer)*wordSize), nil)
		if err != nil && !errors.Is(err, windows.ERROR_MORE_DATA) {
			return nil, fmt.Errorf("list owned job processes: %w", err)
		}
		header := (*jobProcessListHeader)(root)
		if err == nil && header.listed >= header.assigned && header.listed <= uint32(slots) {
			return buffer[headerWords : headerWords+int(header.listed)], nil
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("list owned job processes: %w", context.DeadlineExceeded)
		}
	}
}

func openJobMembers(job windows.Handle, pids []uintptr, deadline time.Time) ([]windows.Handle, error) {
	var handles []windows.Handle
	var captureErr error
	for _, pid := range pids {
		if !time.Now().Before(deadline) {
			return handles, errors.Join(captureErr, fmt.Errorf("open owned job processes: %w", context.DeadlineExceeded))
		}
		handle, err := openJobMember(job, uint32(pid))
		captureErr = errors.Join(captureErr, err)
		if handle != 0 {
			handles = append(handles, handle)
		}
	}
	return handles, captureErr
}

func awaitJobMembers(handles []windows.Handle, deadline time.Time) error {
	defer func() {
		for _, handle := range handles {
			_ = windows.CloseHandle(handle)
		}
	}()
	for _, handle := range handles {
		if err := waitJobMember(handle, deadline); err != nil {
			return err
		}
	}
	return nil
}

func openJobMember(job windows.Handle, pid uint32) (windows.Handle, error) {
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("open owned job process %d: %w", pid, err)
	}
	var member uint32
	ok, _, membershipErr := isProcessInJob.Call(uintptr(handle), uintptr(job), uintptr(unsafe.Pointer(&member)))
	if ok != 0 && member != 0 {
		return handle, nil
	}
	_ = windows.CloseHandle(handle)
	if ok == 0 {
		return 0, fmt.Errorf("verify owned job process %d: %w", pid, membershipErr)
	}
	return 0, nil
}

func terminateOwnedJob(job windows.Handle) error {
	if err := windows.TerminateJobObject(job, 1); err != nil {
		return fmt.Errorf("terminate owned job: %w", err)
	}
	return nil
}

func waitJobMember(handle windows.Handle, deadline time.Time) error {
	remaining := max(time.Until(deadline), 0)
	milliseconds := uint32((remaining + time.Millisecond - 1) / time.Millisecond)
	state, err := windows.WaitForSingleObject(handle, milliseconds)
	if err != nil {
		return fmt.Errorf("wait for owned job process: %w", err)
	}
	switch state {
	case windows.WAIT_OBJECT_0:
		return nil
	case uint32(windows.WAIT_TIMEOUT):
		return fmt.Errorf("owned job process did not stop: %w", context.DeadlineExceeded)
	default:
		return fmt.Errorf("wait for owned job process: unexpected wait status %d", state)
	}
}
