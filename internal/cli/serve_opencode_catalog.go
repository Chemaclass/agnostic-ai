package cli

import (
	"context"
	"crypto/rand"
	"strings"
	"sync"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/conversations"
)

type openCodeCatalogCache struct {
	instance string
	lifetime context.Context
	read     func(context.Context, string) ([]conversations.OpenCodeSession, error)
	mu       sync.Mutex
	minute   time.Time
	value    conversations.OpenCodeCatalogView
	reading  chan struct{}
}

func newOpenCodeCatalogCache(ctx context.Context) *openCodeCatalogCache {
	return &openCodeCatalogCache{instance: rand.Text(), lifetime: ctx, read: conversations.OpenCodeCatalog}
}

func (c *openCodeCatalogCache) list(ctx context.Context, directory string, minute time.Time, search string) *conversations.OpenCodeCatalogView {
	for {
		if ctx.Err() != nil {
			return nil
		}
		c.mu.Lock()
		if !c.minute.Before(minute) && c.value.Sessions != nil {
			view := c.value
			c.mu.Unlock()
			if words := strings.Fields(strings.ToLower(search)); len(words) > 0 {
				view.Sessions = matchingOpenCodeSessions(view.Sessions, words)
			}
			return &view
		}
		if wait := c.reading; wait != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil
			case <-wait:
				continue
			}
		}
		c.reading = make(chan struct{})
		c.mu.Unlock()

		readCtx, cancel := context.WithCancel(ctx)
		if c.lifetime != nil {
			stop := context.AfterFunc(c.lifetime, cancel)
			defer stop()
		}
		rows, err := c.read(readCtx, directory)
		cancel()
		if rows == nil {
			rows = []conversations.OpenCodeSession{}
		}
		view := conversations.OpenCodeCatalogView{Sessions: rows}
		if err != nil {
			view.Note = "Could not list OpenCode sessions: " + err.Error()
		}
		c.mu.Lock()
		if ctx.Err() != nil {
			view.Note = "OpenCode listing was interrupted. Try again in a minute."
		}
		c.value, c.minute = view, minute
		close(c.reading)
		c.reading = nil
		c.mu.Unlock()
		if ctx.Err() != nil {
			return nil
		}
	}
}

func matchingOpenCodeSessions(rows []conversations.OpenCodeSession, words []string) []conversations.OpenCodeSession {
	matches := []conversations.OpenCodeSession{}
	for _, row := range rows {
		text := strings.ToLower(strings.Join([]string{row.ID, row.Directory, row.Title, "OpenCode"}, "\n"))
		match := true
		for _, word := range words {
			if !strings.Contains(text, word) {
				match = false
				break
			}
		}
		if match {
			matches = append(matches, row)
		}
	}
	return matches
}
