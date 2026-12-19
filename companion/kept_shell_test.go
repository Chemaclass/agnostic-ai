package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestSettings_KeptShellsRoundTripThroughTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "companion.json")
	wake := time.Date(2026, 11, 22, 10, 30, 0, 0, time.UTC)
	written := settings{Shortcut: "Cmd+Shift+K", KeptShells: []keptShell{{Tool: "claude", ID: "a", PID: 531, ProcStart: "Sun Nov 22 08:00:00 2026", WakeAt: wake, Keeps: 2}}}

	if err := writeSettings(path, written); err != nil {
		t.Fatal(err)
	}
	read, err := readSettings(path)
	if err != nil {
		t.Fatal(err)
	}

	if len(read.KeptShells) != 1 || read.KeptShells[0] != written.KeptShells[0] {
		t.Errorf("kept shells = %+v; want %+v", read.KeptShells, written.KeptShells)
	}
}

func TestSettings_AFileWithoutKeptShellsStillLoads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "companion.json")
	if err := os.WriteFile(path, []byte(`{"shortcut":"Cmd+Shift+K"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	read, err := readSettings(path)
	if err != nil {
		t.Fatal(err)
	}

	if len(read.KeptShells) != 0 || read.Shortcut != "Cmd+Shift+K" {
		t.Errorf("read %+v", read)
	}
}

const shellOnlyList = `{"needsYou":1,"conversations":[{"tool":"claude","id":"a","state":"blocked","live":true,"waiting":{"for":"shell"},"stuckShells":[{"pid":531,"procStart":"start-531"}]}]}`

func TestWaitingIn_SkipsARowWhoseShellsAreAllKept(t *testing.T) {
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	kept := []keptShell{{Tool: "claude", ID: "a", PID: 531, ProcStart: "start-531", WakeAt: now.Add(30 * time.Minute), Keeps: 1}}

	got, ok := waitingIn([]byte(shellOnlyList), kept, now)

	if !ok || len(got.ids) != 0 {
		t.Errorf("waitingIn = %+v, %v; want the kept row skipped", got, ok)
	}
}

func TestWaitingIn_CountsARowWhoseKeepIsDue(t *testing.T) {
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	kept := []keptShell{{Tool: "claude", ID: "a", PID: 531, ProcStart: "start-531", WakeAt: now, Keeps: 1}}

	got, ok := waitingIn([]byte(shellOnlyList), kept, now)

	if !ok || got.ids["claude:a"] != "claude" {
		t.Errorf("waitingIn = %+v, %v; want the due row counted", got, ok)
	}
}

func TestWaitingIn_CountsARowWhenTheKeptShellStartedAtAnotherTime(t *testing.T) {
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	kept := []keptShell{{Tool: "claude", ID: "a", PID: 531, ProcStart: "another start", WakeAt: now.Add(time.Hour), Keeps: 1}}

	got, _ := waitingIn([]byte(shellOnlyList), kept, now)

	if got.ids["claude:a"] != "claude" {
		t.Errorf("waitingIn = %+v; a reused PID matched an old record", got)
	}
}

func keptShellsOf(t *testing.T, rec *httptest.ResponseRecorder) []keptShell {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Shells []keptShell `json:"shells"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Shells
}

func TestKeptShellRoutes_KeepReadAndAskAgain(t *testing.T) {
	s := shellWith(t, &fakeShortcuts{})
	var told [][]keptShell
	s.tellKeptShells = func(kept []keptShell) { told = append(told, kept) }
	routes := s.routes(&inbox{}, fstest.MapFS{})
	wake := time.Now().Add(30 * time.Minute).UTC().Truncate(time.Second)
	serve := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}

	kept := keptShellsOf(t, serve(http.MethodPost, "/api/kept-shells/keep", `{"tool":"claude","id":"a","pid":531,"procStart":"start-531","wakeAt":"`+wake.Format(time.RFC3339)+`","keeps":1}`))
	if len(kept) != 1 || kept[0].PID != 531 || !kept[0].WakeAt.Equal(wake) || kept[0].Keeps != 1 {
		t.Fatalf("after keep = %+v", kept)
	}
	later := wake.Add(30 * time.Minute)
	kept = keptShellsOf(t, serve(http.MethodPost, "/api/kept-shells/keep", `{"tool":"claude","id":"a","pid":531,"procStart":"start-531","wakeAt":"`+later.Format(time.RFC3339)+`","keeps":2}`))
	if len(kept) != 1 || kept[0].Keeps != 2 || !kept[0].WakeAt.Equal(later) {
		t.Fatalf("a second keep of the same shell = %+v; want it replaced", kept)
	}
	saved, err := readSettings(s.settingsPath)
	if err != nil || len(saved.KeptShells) != 1 {
		t.Fatalf("saved = %+v, %v", saved.KeptShells, err)
	}
	if read := keptShellsOf(t, serve(http.MethodGet, "/api/kept-shells", "")); len(read) != 1 {
		t.Errorf("read = %+v", read)
	}

	kept = keptShellsOf(t, serve(http.MethodPost, "/api/kept-shells/forget", `{"shells":[{"pid":531,"procStart":"start-531"}]}`))
	if len(kept) != 0 {
		t.Errorf("after ask again = %+v", kept)
	}
	if len(told) != 3 || len(told[2]) != 0 {
		t.Errorf("the pages were told %+v", told)
	}
}

func TestKeptShellRoutes_RefuseAKeepWithoutAShell(t *testing.T) {
	s := shellWith(t, &fakeShortcuts{})
	routes := s.routes(&inbox{}, fstest.MapFS{})
	wake := time.Now().Add(30 * time.Minute).Format(time.RFC3339)
	for _, body := range []string{
		`{}`,
		`{"tool":"claude","id":"a","procStart":"s","wakeAt":"` + wake + `","keeps":1}`,
		`{"tool":"claude","id":"a","pid":531,"wakeAt":"` + wake + `","keeps":1}`,
		`{"tool":"claude","id":"a","pid":531,"procStart":"s","keeps":1}`,
		`{"tool":"claude","id":"a","pid":531,"procStart":"s","wakeAt":"` + wake + `"}`,
		`{"tool":"claude","id":"a","pid":531,"procStart":"s","wakeAt":"` + time.Now().Add(-time.Minute).Format(time.RFC3339) + `","keeps":1}`,
		`{"tool":"claude","id":"a","pid":531,"procStart":"s","wakeAt":"` + time.Now().Add(5*time.Hour).Format(time.RFC3339) + `","keeps":1}`,
	} {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/kept-shells/keep", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d %s", body, rec.Code, rec.Body)
		}
	}
}

func TestNextKeptWake_IsTheFirstWakeAfterNow(t *testing.T) {
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	kept := []keptShell{{WakeAt: now.Add(-time.Minute)}, {WakeAt: now.Add(2 * time.Hour)}, {WakeAt: now.Add(30 * time.Minute)}}

	wait, ok := nextKeptWake(kept, now)

	if !ok || wait != 30*time.Minute {
		t.Errorf("nextKeptWake = %v, %v; want 30m", wait, ok)
	}
	if _, ok := nextKeptWake(kept[:1], now); ok {
		t.Error("a past wake time armed a wake")
	}
}

func TestKeptShellRoutes_DropRecordsADayPastTheirWakeTime(t *testing.T) {
	s := shellWith(t, &fakeShortcuts{})
	s.settings.KeptShells = []keptShell{{Tool: "claude", ID: "old", PID: 7, ProcStart: "old", WakeAt: time.Now().Add(-25 * time.Hour), Keeps: 1}}
	routes := s.routes(&inbox{}, fstest.MapFS{})
	wake := time.Now().Add(30 * time.Minute).Format(time.RFC3339)

	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/kept-shells/keep", strings.NewReader(`{"tool":"claude","id":"a","pid":531,"procStart":"s","wakeAt":"`+wake+`","keeps":1}`)))

	if kept := keptShellsOf(t, rec); len(kept) != 1 || kept[0].PID != 531 {
		t.Errorf("kept = %+v; want only the new record", kept)
	}
}

func TestKeptShellRoutes_KeepAtMostMaxKeptShells(t *testing.T) {
	s := shellWith(t, &fakeShortcuts{})
	now := time.Now()
	for i := range maxKeptShells {
		s.settings.KeptShells = append(s.settings.KeptShells, keptShell{Tool: "claude", ID: "a", PID: 1000 + i, ProcStart: "s", WakeAt: now.Add(time.Duration(i+1) * time.Minute), Keeps: 1})
	}
	routes := s.routes(&inbox{}, fstest.MapFS{})
	wake := now.Add(3 * time.Hour).Format(time.RFC3339)

	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/kept-shells/keep", strings.NewReader(`{"tool":"claude","id":"a","pid":531,"procStart":"s","wakeAt":"`+wake+`","keeps":1}`)))

	kept := keptShellsOf(t, rec)
	if len(kept) != maxKeptShells || kept[len(kept)-1].PID != 531 || slices.ContainsFunc(kept, func(k keptShell) bool { return k.PID == 1000 }) {
		t.Errorf("kept %d records; want %d, the first to wake gone and the new one kept", len(kept), maxKeptShells)
	}
}

func TestKeptWake_ArmsTheNextWakeAfterFiring(t *testing.T) {
	s := shellWith(t, &fakeShortcuts{})
	s.inbox = &inbox{}
	now := time.Now()
	s.settings.KeptShells = []keptShell{{PID: 1, ProcStart: "s", WakeAt: now.Add(50 * time.Millisecond)}, {PID: 2, ProcStart: "s", WakeAt: now.Add(time.Hour)}}
	s.armKeptWake()
	first := s.keptWakeTimer()

	deadline := time.Now().Add(5 * time.Second)
	for s.keptWakeTimer() == first && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}

	if s.keptWakeTimer() == first {
		t.Fatal("the timer was not armed again after it fired")
	}
	s.keptWakeTimer().Stop()
}

func (s *shell) keptWakeTimer() *time.Timer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keptWake
}

func TestSettings_AnUntilEndRecordRoundTripsWithoutAWakeTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "companion.json")
	written := settings{KeptShells: []keptShell{{Tool: "claude", ID: "a", PID: 531, ProcStart: "Sun Nov 22 08:00:00 2026", UntilEnd: true, Keeps: 1}}}

	if err := writeSettings(path, written); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	read, err := readSettings(path)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(raw), "wakeAt") || !strings.Contains(string(raw), `"untilEnd": true`) {
		t.Errorf("file = %s; want untilEnd and no wakeAt", raw)
	}
	if len(read.KeptShells) != 1 || read.KeptShells[0] != written.KeptShells[0] {
		t.Errorf("kept shells = %+v; want %+v", read.KeptShells, written.KeptShells)
	}
}

func TestWaitingIn_SkipsARowWhoseShellIsKeptUntilItEnds(t *testing.T) {
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	kept := []keptShell{{Tool: "claude", ID: "a", PID: 531, ProcStart: "start-531", UntilEnd: true, Keeps: 1}}

	got, ok := waitingIn([]byte(shellOnlyList), kept, now.Add(30*24*time.Hour))

	if !ok || len(got.ids) != 0 {
		t.Errorf("waitingIn = %+v, %v; want the kept row skipped", got, ok)
	}
	if _, armed := nextKeptWake(kept, now); armed {
		t.Error("an until-end record armed a wake")
	}
}

func TestKeptShellRoutes_KeepUntilTheShellEnds(t *testing.T) {
	s := shellWith(t, &fakeShortcuts{})
	routes := s.routes(&inbox{}, fstest.MapFS{})

	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/kept-shells/keep", strings.NewReader(`{"tool":"claude","id":"a","pid":531,"procStart":"s","untilEnd":true,"keeps":2}`)))

	if kept := keptShellsOf(t, rec); len(kept) != 1 || !kept[0].UntilEnd || !kept[0].WakeAt.IsZero() || kept[0].Keeps != 2 {
		t.Errorf("kept = %+v; want one until-end record", kept)
	}
}

func TestKeptShellRoutes_RefuseAnUntilEndKeepWithAWakeTimeOrABadPID(t *testing.T) {
	s := shellWith(t, &fakeShortcuts{})
	routes := s.routes(&inbox{}, fstest.MapFS{})
	wake := time.Now().Add(30 * time.Minute).Format(time.RFC3339)
	for _, body := range []string{
		`{"tool":"claude","id":"a","pid":531,"procStart":"s","untilEnd":true,"wakeAt":"` + wake + `","keeps":1}`,
		`{"tool":"claude","id":"a","pid":531,"procStart":"s","untilEnd":true}`,
		`{"tool":"claude","id":"a","pid":` + strconv.Itoa(highestShellPID()+1) + `,"procStart":"s","untilEnd":true,"keeps":1}`,
	} {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/kept-shells/keep", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d %s", body, rec.Code, rec.Body)
		}
	}
}

func TestKeptShellRoutes_KeepAnUntilEndRecordPastADay(t *testing.T) {
	s := shellWith(t, &fakeShortcuts{})
	s.settings.KeptShells = []keptShell{{Tool: "claude", ID: "dev", PID: 7, ProcStart: "s", UntilEnd: true, Keeps: 1}}
	routes := s.routes(&inbox{}, fstest.MapFS{})
	wake := time.Now().Add(30 * time.Minute).Format(time.RFC3339)

	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/kept-shells/keep", strings.NewReader(`{"tool":"claude","id":"a","pid":531,"procStart":"s","wakeAt":"`+wake+`","keeps":1}`)))

	if kept := keptShellsOf(t, rec); len(kept) != 2 || kept[0].PID != 7 {
		t.Errorf("kept = %+v; want the until-end record kept", kept)
	}
}

func TestKeptShellRoutes_EvictTimedRecordsBeforeUntilEndOnes(t *testing.T) {
	s := shellWith(t, &fakeShortcuts{})
	now := time.Now()
	s.settings.KeptShells = append(s.settings.KeptShells, keptShell{Tool: "claude", ID: "a", PID: 900, ProcStart: "s", UntilEnd: true, Keeps: 1})
	for i := range maxKeptShells - 1 {
		s.settings.KeptShells = append(s.settings.KeptShells, keptShell{Tool: "claude", ID: "a", PID: 1000 + i, ProcStart: "s", WakeAt: now.Add(time.Duration(i+1) * time.Minute), Keeps: 1})
	}
	routes := s.routes(&inbox{}, fstest.MapFS{})

	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/kept-shells/keep", strings.NewReader(`{"tool":"claude","id":"a","pid":531,"procStart":"s","untilEnd":true,"keeps":1}`)))

	kept := keptShellsOf(t, rec)
	has := func(pid int) bool { return slices.ContainsFunc(kept, func(k keptShell) bool { return k.PID == pid }) }
	if len(kept) != maxKeptShells || !has(900) || !has(531) || has(1000) {
		t.Errorf("kept %d records; want %d, the first timed one gone and both until-end ones kept", len(kept), maxKeptShells)
	}
}

func TestDropEndedKeeps_DropsAnUntilEndRecordWhoseProcessEnded(t *testing.T) {
	s := shellWith(t, &fakeShortcuts{})
	var told [][]keptShell
	s.tellKeptShells = func(kept []keptShell) { told = append(told, kept) }
	wake := time.Now().Add(time.Hour)
	s.settings.KeptShells = []keptShell{
		{Tool: "claude", ID: "a", PID: 1, ProcStart: "start-1", UntilEnd: true, Keeps: 1},
		{Tool: "claude", ID: "a", PID: 2, ProcStart: "start-2", UntilEnd: true, Keeps: 1},
		{Tool: "claude", ID: "a", PID: 3, ProcStart: "start-3", UntilEnd: true, Keeps: 1},
		{Tool: "claude", ID: "a", PID: 4, ProcStart: "start-4", WakeAt: wake, Keeps: 1},
	}
	var asked []int
	s.processStarts = func(pids []int) (map[int]string, error) {
		asked = pids
		return map[int]string{1: "start-1", 2: "a later start"}, nil
	}

	s.dropEndedKeeps()

	if !slices.Equal(asked, []int{1, 2, 3}) {
		t.Errorf("asked about %v; want only the until-end pids", asked)
	}
	pids := []int{}
	for _, k := range s.keptShells() {
		pids = append(pids, k.PID)
	}
	if !slices.Equal(pids, []int{1, 4}) || len(told) != 1 {
		t.Errorf("kept pids = %v, told %d times; want 1 and 4 kept, told once", pids, len(told))
	}
}

func TestDropEndedKeeps_KeepsARecordSavedWhilePsRan(t *testing.T) {
	s := shellWith(t, &fakeShortcuts{})
	s.settings.KeptShells = []keptShell{{Tool: "claude", ID: "a", PID: 1, ProcStart: "start-1", UntilEnd: true, Keeps: 1}}
	s.processStarts = func([]int) (map[int]string, error) {
		s.mu.Lock()
		s.settings.KeptShells = append(s.settings.KeptShells, keptShell{Tool: "claude", ID: "a", PID: 9, ProcStart: "start-9", UntilEnd: true, Keeps: 1})
		s.mu.Unlock()
		return map[int]string{}, nil
	}

	s.dropEndedKeeps()

	if kept := s.keptShells(); len(kept) != 1 || kept[0].PID != 9 {
		t.Errorf("kept = %+v; want only the record saved while ps ran", kept)
	}
}

func TestDropEndedKeeps_KeepsEverythingWhenTheProcessesCannotBeRead(t *testing.T) {
	s := shellWith(t, &fakeShortcuts{})
	s.settings.KeptShells = []keptShell{{Tool: "claude", ID: "a", PID: 1, ProcStart: "start-1", UntilEnd: true, Keeps: 1}}
	s.processStarts = func([]int) (map[int]string, error) { return nil, errors.New("ps failed") }

	s.dropEndedKeeps()

	if len(s.keptShells()) != 1 {
		t.Errorf("kept = %+v; want the record kept", s.keptShells())
	}
}

func TestDropEndedKeeps_AsksNothingWithoutAnUntilEndRecord(t *testing.T) {
	s := shellWith(t, &fakeShortcuts{})
	s.settings.KeptShells = []keptShell{{Tool: "claude", ID: "a", PID: 4, ProcStart: "s", WakeAt: time.Now().Add(time.Hour), Keeps: 1}}
	s.processStarts = func([]int) (map[int]string, error) {
		t.Error("read the processes with no until-end record")
		return nil, nil
	}

	s.dropEndedKeeps()
}

func TestPsStartsOf_ReadsEachPidAndItsStart(t *testing.T) {
	out := "    1 Fri Dec 18 19:05:21 2026    \n  531 Sat Dec  5 08:00:00 2026\nnot a line\n\n"

	got := psStartsOf(out)

	want := map[int]string{1: "Fri Dec 18 19:05:21 2026", 531: "Sat Dec  5 08:00:00 2026"}
	if len(got) != len(want) || got[1] != want[1] || got[531] != want[531] {
		t.Errorf("psStartsOf = %v; want %v", got, want)
	}
}

func TestReadProcessStarts_NamesThisProcessAsTheChatsDo(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("ps is read only on macOS and Linux")
	}
	pid := os.Getpid()

	started, err := readProcessStarts([]int{pid, highestShellPID()})

	if err != nil || len(started) != 1 || started[pid] == "" {
		t.Errorf("readProcessStarts = %v, %v; want this process alone", started, err)
	}
	if _, err := time.Parse("Mon Jan _2 15:04:05 2006", started[pid]); err != nil {
		t.Errorf("start %q is not ps lstart in the C locale: %v", started[pid], err)
	}
}
