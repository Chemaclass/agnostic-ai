package cli

import (
	"context"
	"crypto/rand"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/conversations"
)

const (
	openCodeCatalogRefresh   = 5 * time.Minute
	openCodeCatalogRetry     = 30 * time.Second
	openCodeCatalogFirstWait = 2 * time.Second
)

// openCodeCatalogCache answers from the last finished read and refreshes
// in the background, one read at a time, so a slow agent never holds the
// list. Reads run on the server's lifetime, not on a request.
type openCodeCatalogCache struct {
	instance  string
	lifetime  context.Context
	read      func(context.Context, string) ([]conversations.OpenCodeSession, error)
	now       func() time.Time
	firstWait time.Duration
	mu        sync.Mutex
	directory string
	value     *conversations.OpenCodeCatalogView
	fresh     time.Time
	version   int
	reading   chan struct{}
}

func newOpenCodeCatalogCache(ctx context.Context) *openCodeCatalogCache {
	return &openCodeCatalogCache{instance: rand.Text(), lifetime: ctx, read: conversations.OpenCodeCatalog, now: time.Now, firstWait: openCodeCatalogFirstWait}
}

// stamp names the catalog a list would show now, and starts a refresh
// when the last read is stale, so a client that keeps getting 304 still
// sees new sessions on a later request.
func (c *openCodeCatalogCache) stamp(directory string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refresh(directory)
	return c.instance + ":" + strconv.Itoa(c.version)
}

func (c *openCodeCatalogCache) list(ctx context.Context, directory string, search string) *conversations.OpenCodeCatalogView {
	c.mu.Lock()
	c.refresh(directory)
	value, wait := c.value, c.reading
	c.mu.Unlock()
	if value == nil && wait != nil {
		timer := time.NewTimer(c.firstWait)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		case <-wait:
		}
		c.mu.Lock()
		value = c.value
		c.mu.Unlock()
	}
	if value == nil {
		return &conversations.OpenCodeCatalogView{Sessions: []conversations.OpenCodeSession{}, Note: "Still listing OpenCode sessions. Refresh in a moment.", Loading: true}
	}
	view := *value
	if words := strings.Fields(strings.ToLower(search)); len(words) > 0 {
		view.Sessions = matchingOpenCodeSessions(view.Sessions, words)
	}
	return &view
}

func (c *openCodeCatalogCache) refresh(directory string) {
	if directory != c.directory {
		c.directory, c.value, c.fresh = directory, nil, time.Time{}
		c.version++
	}
	if c.reading != nil || c.lifetime.Err() != nil || (c.value != nil && c.now().Before(c.fresh)) {
		return
	}
	done := make(chan struct{})
	c.reading = done
	go func() {
		rows, err := c.read(c.lifetime, directory)
		if rows == nil {
			rows = []conversations.OpenCodeSession{}
		}
		view := conversations.OpenCodeCatalogView{Sessions: rows}
		if err != nil {
			view.Note = "Could not list OpenCode sessions: " + err.Error()
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.lifetime.Err() == nil && directory == c.directory {
			switch {
			case err == nil:
				c.value, c.fresh = &view, c.now().Add(openCodeCatalogRefresh)
				c.version++
			case c.value == nil || c.value.Note != "":
				c.value, c.fresh = &view, c.now().Add(openCodeCatalogRetry)
				c.version++
			default:
				c.fresh = c.now().Add(openCodeCatalogRetry)
			}
		}
		c.reading = nil
		close(done)
	}()
}

// wait gives a read in flight up to limit to end, so the agent it
// started is stopped before the server exits.
func (c *openCodeCatalogCache) wait(limit time.Duration) {
	c.mu.Lock()
	reading := c.reading
	c.mu.Unlock()
	if reading == nil {
		return
	}
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-reading:
	case <-timer.C:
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
