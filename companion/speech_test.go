package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// listeningShell is a shell with both windows, and what a screen reader heard so far.
func listeningShell(t *testing.T) (*shell, *[]string) {
	t.Helper()
	s, _ := placedShell(t)
	heard := []string{}
	s.sayAloud = func(sentence string) bool {
		heard = append(heard, sentence)
		return true
	}
	return s, &heard
}

func listOf(rows ...string) []byte {
	return []byte(`{"conversations":[` + strings.Join(rows, ",") + `]}`)
}

const (
	buildWorks   = `{"tool":"claude","id":"build","title":"Clean the build folder","state":"working"}`
	buildWaits   = `{"tool":"claude","id":"build","title":"Clean the build folder","state":"blocked"}`
	buildAsks    = `{"tool":"claude","id":"build","title":"Clean the build folder","state":"blocked","approvals":{"pending":[{"id":"r1"}]}}`
	buildAsksTwo = `{"tool":"claude","id":"build","title":"Clean the build folder","state":"blocked","approvals":{"pending":[{"id":"r2"}]}}`
	docsAsk      = `{"tool":"codex","id":"docs","title":"Write the docs","state":"blocked","approvals":{"pending":[{"id":"r9"}]}}`
	docsUnread   = `{"tool":"codex","id":"docs","title":"Write the docs","state":"unread"}`
)

func TestListRead_AScreenReaderHearsEachRequestOnce(t *testing.T) {
	const waits = "Clean the build folder waits for you"
	for name, tc := range map[string]struct {
		lists [][]byte
		want  []string
	}{
		"a request arrives, and the list is read again": {[][]byte{listOf(buildWorks), listOf(buildAsks), listOf(buildAsks), listOf(buildAsks)}, []string{waits}},
		"a wait only the terminal can answer":           {[][]byte{listOf(buildWorks), listOf(buildWaits), listOf(buildWaits)}, []string{waits}},
		"what waited before the companion started":      {[][]byte{listOf(buildAsks), listOf(buildAsks)}, nil},
		"the next request of the same conversation":     {[][]byte{listOf(buildAsks), listOf(buildAsksTwo)}, []string{waits}},
		"the next request after a list without one":     {[][]byte{listOf(buildAsks), listOf(buildWaits), listOf(buildAsksTwo)}, []string{waits}},
		"the request ends and the row waits on":         {[][]byte{listOf(buildAsks), listOf(buildWaits)}, nil},
		"a request on a row that was only unread":       {[][]byte{listOf(docsUnread), listOf(docsAsk)}, []string{"Write the docs waits for you"}},
		"an unread reply":                               {[][]byte{listOf(), listOf(docsUnread)}, nil},
		"two at once":                                   {[][]byte{listOf(), listOf(buildAsks, docsAsk)}, []string{"2 chats wait for you"}},
		"a row without a title":                         {[][]byte{listOf(), listOf(`{"tool":"claude","id":"a","title":"","state":"blocked"}`)}, []string{"Untitled conversation waits for you"}},
		"a path another conversation claims too":        {[][]byte{listOf(buildWorks), listOf(`{"tool":"claude","id":"build","title":"Clean the build folder","state":"working","claimConflicts":[{"path":"a.go"}]}`)}, []string{waits}},
		"a wait shown once the marks can be read again": {[][]byte{[]byte(`{"marksNote":"locked","conversations":[]}`), listOf(buildWaits)}, nil},
		"a request while the marks can be read again":   {[][]byte{[]byte(`{"marksNote":"locked","conversations":[]}`), listOf(buildAsks)}, []string{waits}},
	} {
		t.Run(name, func(t *testing.T) {
			s, heard := listeningShell(t)
			for _, list := range tc.lists {
				s.listRead(list)
			}
			if !slices.Equal(*heard, tc.want) {
				t.Errorf("heard %q; want %q", *heard, tc.want)
			}
		})
	}
}

func TestListRead_AHiddenCompanionSpeaksOnlyOnceItComesBack(t *testing.T) {
	s, heard := listeningShell(t)
	s.listRead(listOf(docsUnread))
	s.setPresence(hidden)

	s.listRead(listOf(docsAsk))
	if len(*heard) != 0 {
		t.Errorf("heard %q while the companion stayed hidden", *heard)
	}
	s.listRead(listOf(docsAsk, buildAsks))
	if want := []string{"Clean the build folder waits for you"}; s.presenceNow() != fadedBack || !slices.Equal(*heard, want) {
		t.Errorf("presence %q, heard %q; want the circle back and %q", s.presenceNow(), *heard, want)
	}
}

func TestDecide_AScreenReaderHearsTheAnswerThatArrived(t *testing.T) {
	for name, tc := range map[string]struct {
		body   string
		status int
		want   []string
	}{
		"approve":                       {`{"id":"r1","digest":"d","decision":"approve"}`, http.StatusOK, []string{"Approved: Clean the build folder"}},
		"deny":                          {`{"id":"r1","digest":"d","decision":"deny"}`, http.StatusOK, []string{"Denied: Clean the build folder"}},
		"left for the terminal":         {`{"id":"r1","digest":"d","decision":"release"}`, http.StatusOK, []string{"Left for the terminal: Clean the build folder"}},
		"a request no list holds":       {`{"id":"r7","digest":"d","decision":"approve"}`, http.StatusOK, []string{"Approved"}},
		"the request changed meanwhile": {`{"id":"r1","digest":"d","decision":"approve"}`, http.StatusConflict, nil},
	} {
		t.Run(name, func(t *testing.T) {
			s, heard := listeningShell(t)
			fake := &fakeAgnosticAI{answers: map[string]fakeAnswer{serverApprovalsDecidePath: {tc.status, `{}`}}}
			fake.list = listOfPosts(fake)
			in, _ := connected(t, fake)
			in.answered = s.sayAnswered
			s.listRead(listOf(buildAsks))

			req := httptest.NewRequest(http.MethodPost, serverApprovalsDecidePath, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			s.routes(in, fstest.MapFS{}).ServeHTTP(rec, req)

			if rec.Code != tc.status || !slices.Equal(*heard, tc.want) {
				t.Errorf("answer %d, heard %q; want %d and %q", rec.Code, *heard, tc.status, tc.want)
			}
		})
	}
}

func TestSay_ThePagesStaySilentWhereTheSystemReadsTheSentence(t *testing.T) {
	s, heard := listeningShell(t)
	s.say("One")
	if circle := s.bubble.(*fakeWindow); !slices.Equal(*heard, []string{"One"}) || len(circle.events) != 0 {
		t.Errorf("heard %q and the pages were told %q; want it read once", *heard, circle.events)
	}
}

func TestSay_ThePageInFrontGetsWhatTheSystemDoesNotRead(t *testing.T) {
	s, _ := placedShell(t)
	circle := s.bubble.(*fakeWindow)
	said := func() any {
		t.Helper()
		if len(circle.events) == 0 || circle.events[len(circle.events)-1] != eventSpoken {
			t.Fatalf("the pages were told %q; want a sentence", circle.events)
		}
		return circle.eventData[len(circle.eventData)-1][0]
	}

	s.say("One")
	if got, want := said(), (spoken{Sentence: "One", Page: "circle"}); got != want {
		t.Errorf("with the list closed: %+v; want %+v", got, want)
	}
	s.togglePanel()
	s.say("Two")
	if got, want := said(), (spoken{Sentence: "Two", Page: "list"}); got != want {
		t.Errorf("with the list open: %+v; want %+v", got, want)
	}
	s.hidePanel()
	s.say("Three")
	if got, want := said(), (spoken{Sentence: "Three", Page: "circle"}); got != want {
		t.Errorf("with the list closed again: %+v; want %+v", got, want)
	}
}
