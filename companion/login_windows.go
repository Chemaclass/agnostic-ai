package main

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"
)

// runValueName is the name Wails gives the login entry, made from appName.
const runValueName = "agnostic-companion"

const startupApprovalKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`

// approvedAutostart adds the switch Windows keeps for each program that
// starts at login. Settings and the Task Manager turn an entry off there
// and leave the entry itself, so Windows does not start it.
type approvedAutostart struct {
	autostart
	approvals string
}

func systemAutostart(entry autostart) autostart {
	return approvedAutostart{entry, startupApprovalKey}
}

func (a approvedAutostart) IsEnabled() (bool, error) {
	enabled, err := a.autostart.IsEnabled()
	if err != nil || !enabled {
		return false, err
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, a.approvals, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the Windows startup switch: %w", err)
	}
	defer func() { _ = key.Close() }()
	mark, _, err := key.GetBinaryValue(runValueName)
	if errors.Is(err, registry.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the Windows startup switch: %w", err)
	}
	// An odd first byte is off; the time it was turned off follows.
	return len(mark) == 0 || mark[0]%2 == 0, nil
}

// Enable also removes an earlier off in Windows, which would keep the
// new entry from starting.
func (a approvedAutostart) Enable() error {
	if err := a.autostart.Enable(); err != nil {
		return err
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, a.approvals, registry.SET_VALUE)
	if err == nil {
		defer func() { _ = key.Close() }()
		err = key.DeleteValue(runValueName)
	}
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("turn on the Windows startup switch: %w", err)
	}
	return nil
}
