package terminal

import "testing"

func TestCheckLink_OpensT3CodeThreads(t *testing.T) {
	if err := CheckLink("t3code://threads/04c5c1a3-e29f-45ef-bdfa-2a572d8fde68/thread-1", nil); err != nil {
		t.Errorf("T3 Code link refused: %v", err)
	}
	if err := CheckLink("t3code-dev://threads/env/thread-1", nil); err == nil {
		t.Error("only the T3 Code scheme the server builds may open")
	}
}
