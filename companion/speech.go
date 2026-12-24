package main

import (
	"encoding/json"
	"fmt"
)

// spoken is a sentence the page in front gives to the screen reader.
type spoken struct {
	Sentence string `json:"sentence"`
	// Page is "list" while the list is open, else "circle".
	Page string `json:"page"`
}

// say has a screen reader read one sentence aloud. Where the system
// takes none from an app, the page in front gets it.
func (s *shell) say(sentence string) {
	if s.sayAloud != nil && s.sayAloud(sentence) {
		return
	}
	s.mu.Lock()
	page := "circle"
	if s.panelAsked {
		page = "list"
	}
	s.mu.Unlock()
	s.bubble.EmitEvent(eventSpoken, spoken{Sentence: sentence, Page: page})
}

// sayAsking says which conversations ask for an answer now.
func (s *shell) sayAsking(titles []string) {
	switch {
	case len(titles) == 0 || s.presenceNow() == hidden:
	case len(titles) == 1:
		s.say(titles[0] + " waits for you")
	default:
		s.say(fmt.Sprintf("%d chats wait for you", len(titles)))
	}
}

// sayAnswered says that the answer the page sent to a held request
// arrived.
func (s *shell) sayAnswered(body []byte) {
	var answer struct {
		ID       string `json:"id"`
		Decision string `json:"decision"`
	}
	said := map[string]string{"approve": "Approved", "deny": "Denied", "release": "Left for the terminal"}
	if json.Unmarshal(body, &answer) != nil || said[answer.Decision] == "" {
		return
	}
	title := ""
	s.placing.Lock()
	for _, ask := range s.waitingSeen.asks {
		if ask.request == answer.ID {
			title = ": " + ask.title
		}
	}
	s.placing.Unlock()
	s.say(said[answer.Decision] + title)
}
