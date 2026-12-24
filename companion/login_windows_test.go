package main

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

func TestSystemAutostart_FollowsTheSwitchInWindows(t *testing.T) {
	path := fmt.Sprintf(`Software\agnostic-ai-test-%d`, time.Now().UnixNano())
	login := approvedAutostart{&fakeAutostart{enabled: true}, path}
	if on, err := login.IsEnabled(); err != nil || !on {
		t.Errorf("before Windows keeps a switch: on %v, %v; want on", on, err)
	}
	if err := login.Enable(); err != nil {
		t.Errorf("turn on before Windows keeps a switch: %v", err)
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = key.Close()
		_ = registry.DeleteKey(registry.CURRENT_USER, path)
	})
	for _, tc := range []struct {
		first byte
		on    bool
	}{{0, true}, {2, true}, {3, false}, {6, true}, {7, false}} {
		mark := make([]byte, 12)
		mark[0] = tc.first
		if err := key.SetBinaryValue(runValueName, mark); err != nil {
			t.Fatal(err)
		}

		if on, err := login.IsEnabled(); err != nil || on != tc.on {
			t.Errorf("mark %d: on %v, %v; want %v", tc.first, on, err, tc.on)
		}
	}

	if err := login.Enable(); err != nil {
		t.Fatal(err)
	}

	if on, err := login.IsEnabled(); err != nil || !on {
		t.Errorf("turned on again: on %v, %v; want on", on, err)
	}
	if _, _, err := key.GetBinaryValue(runValueName); !errors.Is(err, registry.ErrNotExist) {
		t.Errorf("the earlier off stays: %v", err)
	}
	if err := login.Disable(); err != nil {
		t.Fatal(err)
	}
	if on, err := login.IsEnabled(); err != nil || on {
		t.Errorf("without an entry: on %v, %v; want off", on, err)
	}
}
