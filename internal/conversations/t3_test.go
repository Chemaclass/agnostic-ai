package conversations

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const t3EnvironmentFixture = "04c5c1a3-e29f-45ef-bdfa-2a572d8fde68"

func withT3(t *testing.T, environmentID string, environments map[int][]string, err error) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("T3CODE_HOME", home)
	if environmentID != "" {
		write(t, filepath.Join(home, "userdata", "environment-id"), environmentID+"\n")
	}
	saved := t3Environments
	t3Environments = func([]int) (map[int][]string, error) { return environments, err }
	t.Cleanup(func() { t3Environments = saved })
}

func t3Row(tool Tool, pid int) Conversation {
	c := Conversation{Tool: tool, App: AppDesktop, ID: idSafari, Folder: "/tmp/app", Open: t3Route, t3: &t3Thread{}}
	c.t3.process.PID = pid
	return c
}

func TestOpen_LinksTheT3CodeThreadARunningSessionNames(t *testing.T) {
	withT3(t, t3EnvironmentFixture, map[int][]string{4242: {"T3CODE_THREAD_ID=thread:a%b"}}, nil)
	launcher := &fakeLauncher{}

	reply := Open(context.Background(), t3Row(ToolClaude, 4242), fakeProcesses{alive: map[int]bool{4242: true}}, launcher)

	want := "link t3code://threads/" + t3EnvironmentFixture + "/thread:a%25b"
	if !reply.Opened || reply.Message != "Opened in T3 Code." || !slices.Equal(launcher.calls, []string{want}) {
		t.Errorf("reply %s calls %v, want the call %q", asJSON(t, reply), launcher.calls, want)
	}
}

func TestOpen_RepliesWithoutALinkWhenNoT3CodeThreadIsNamed(t *testing.T) {
	running := fakeProcesses{alive: map[int]bool{4242: true}}
	named := map[int][]string{4242: {"T3CODE_THREAD_ID=thread-1"}}
	for name, tc := range map[string]struct {
		row           Conversation
		processes     fakeProcesses
		environmentID string
		environments  map[int][]string
		err           error
	}{
		"ended session":                {t3Row(ToolClaude, 0), running, t3EnvironmentFixture, named, nil},
		"process that ended":           {t3Row(ToolClaude, 4242), fakeProcesses{}, t3EnvironmentFixture, named, nil},
		"Codex thread":                 {t3Row(ToolCodex, 0), running, t3EnvironmentFixture, named, nil},
		"no thread in its environment": {t3Row(ToolClaude, 4242), running, t3EnvironmentFixture, map[int][]string{4242: nil}, nil},
		"unreadable environment":       {t3Row(ToolClaude, 4242), running, t3EnvironmentFixture, nil, errors.New("denied")},
		"no environment id":            {t3Row(ToolClaude, 4242), running, "", named, nil},
	} {
		t.Run(name, func(t *testing.T) {
			withT3(t, tc.environmentID, tc.environments, tc.err)
			launcher := &fakeLauncher{}

			reply := Open(context.Background(), tc.row, tc.processes, launcher)

			if reply.Opened || reply.Message != t3Unlinked || reply.Command != "" || len(launcher.calls) != 0 {
				t.Errorf("reply %s calls %v", asJSON(t, reply), launcher.calls)
			}
		})
	}
}

func TestKeptEntries_KeepsTheT3CodeThread(t *testing.T) {
	if kept := keptEntries([]string{"T3CODE_THREAD_ID=thread-1", "API_KEY=secret"}); !slices.Equal(kept, []string{"T3CODE_THREAD_ID=thread-1"}) {
		t.Errorf("kept = %v", kept)
	}
}

func TestScan_ClosesAT3CodeSessionOnceItsProcessEnds(t *testing.T) {
	scanner, stores := testScanner(t, noSQLite, fakeProcesses{alive: map[int]bool{4242: true}})
	project := filepath.Join(stores.ClaudeDir, "projects", "-tmp-app")
	for _, id := range []string{idSafari, idCache} {
		write(t, filepath.Join(project, id+".jsonl"), lines(
			obj{"type": "user", "cwd": "/tmp/app", "entrypoint": "t3-code", "timestamp": "2026-11-07T08:00:00.000Z", "message": obj{"role": "user", "content": "Fix the build"}},
		))
	}
	write(t, filepath.Join(stores.ClaudeDir, "sessions", "4242.json"), `{"pid":4242,"sessionId":"`+idSafari+`","kind":"interactive","entrypoint":"t3-code"}`)
	write(t, filepath.Join(stores.ClaudeDir, "sessions", "999.json"), `{"pid":999,"sessionId":"`+idCache+`","kind":"interactive","entrypoint":"t3-code"}`)
	scanner.Now = func() time.Time { return time.Date(2026, 11, 7, 9, 0, 0, 0, time.UTC) }

	view := scanner.Scan(context.Background(), ScanOptions{})

	running, ended := byID(t, view, idSafari), byID(t, view, idCache)
	if running.App != AppDesktop || running.State != StateActive || running.Open != t3Route || running.t3 == nil || running.t3.process.PID != 4242 {
		t.Errorf("running T3 Code session = %s", asJSON(t, running))
	}
	if ended.State != StateDormant || ended.t3 == nil || ended.t3.process.PID != 0 {
		t.Errorf("ended T3 Code session = %s", asJSON(t, ended))
	}
	if scanner.wouldResume(running) {
		t.Error("opening a T3 Code session resumes nothing, so it must not wait for a read")
	}
}
