package cli

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/conversations"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

func newConversationsStatsCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "stats",
		Short: "Print the tokens each session used today.",
		Long: "Prints the tokens each Claude Code and Codex session on this computer used since local midnight, most first, and their total. " +
			"The counts are the ones the Conversations page shows: new input, cache reads, cache writes and output, read from the tools' own records. " +
			"Sessions that used no tokens today are left out. Other tools record no tokens.",
		Example: `  agnostic-ai conversations stats
  agnostic-ai conversations stats --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			scanner := conversations.NewScanner()
			scanner.Stores.ClaudeDirs = servedClaudeDirs(cmd.ErrOrStderr())
			return runConversationsStats(cmd.Context(), newRunEnv(cmd), scanner, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the tokens as one JSON object")
	return cmd
}

type conversationsStats struct {
	TokensSince      string                    `json:"tokensSince"`
	TokensTodayTotal conversations.TokenCounts `json:"tokensTodayTotal"`
	Sessions         []conversationsStatsRow   `json:"sessions"`
	// Tools are the Claude Code and Codex stores as the list API reports
	// them; one with needs, or not found though it exists, was not read.
	Tools     []conversations.Source `json:"tools"`
	MarksNote string                 `json:"marksNote,omitempty"`
	unread    []conversations.Source
}

type conversationsStatsRow struct {
	Tool        conversations.Tool        `json:"tool"`
	ID          string                    `json:"id"`
	Title       string                    `json:"title"`
	Folder      string                    `json:"folder"`
	TokensToday conversations.TokenCounts `json:"tokensToday"`
}

// runConversationsStats scans once and counts the tokens as the list API
// does. It keeps no read position, so it reads today's files in full,
// and it reads the marks without writing them.
func runConversationsStats(ctx context.Context, env runEnv, scanner *conversations.Scanner, asJSON bool) error {
	scanner.ReadOnly = true
	view := scanner.Scan(ctx, conversations.ScanOptions{})
	scanner.FillTokens(&view)
	stats := conversationsStatsOf(view, scanner.Now(), scanner.Stores)
	for _, source := range stats.unread {
		note := strings.TrimSuffix(source.Note, ".")
		if note == "" {
			note = "its store could not be read"
		}
		_, _ = fmt.Fprintf(env.Err, "%s was not read: %s. Its tokens are not in the total.\n", source.Label, note)
	}
	if stats.MarksNote != "" {
		_, _ = fmt.Fprintf(env.Err, "%s. Hidden sessions are counted.\n", strings.TrimSuffix(stats.MarksNote, "."))
	}
	if asJSON {
		return writeEscapedJSON(env.Out, stats)
	}
	return writeConversationsStatsTable(env, stats)
}

func conversationsStatsOf(view conversations.View, now time.Time, stores conversations.Stores) conversationsStats {
	stats := conversationsStats{
		TokensSince: view.TokensSince, Sessions: []conversationsStatsRow{},
		Tools: []conversations.Source{}, MarksNote: view.MarksNote,
	}
	if stats.TokensSince == "" {
		stats.TokensSince = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Format(time.RFC3339)
	}
	if view.TokensTodayTotal != nil {
		stats.TokensTodayTotal = *view.TokensTodayTotal
	}
	storeDirs := map[conversations.Tool][]string{conversations.ToolClaude: stores.ScannedClaudeDirs(), conversations.ToolCodex: {stores.CodexDir}}
	for _, source := range view.Tools {
		dirs, counts := storeDirs[source.Tool]
		if !counts {
			continue
		}
		stats.Tools = append(stats.Tools, source)
		if source.Needs != "" || !source.Found && slices.ContainsFunc(dirs, pathExists) {
			stats.unread = append(stats.unread, source)
		}
	}
	for _, row := range view.Conversations {
		if row.TokensToday == nil {
			continue
		}
		stats.Sessions = append(stats.Sessions, conversationsStatsRow{
			Tool: row.Tool, ID: row.ID, Title: row.Title, Folder: row.Folder, TokensToday: *row.TokensToday,
		})
	}
	sessions := stats.Sessions
	sort.Slice(sessions, func(i, j int) bool {
		a, b := sessions[i], sessions[j]
		if sumA, sumB := tokenSum(a.TokensToday), tokenSum(b.TokensToday); sumA != sumB {
			return sumA > sumB
		}
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		return a.Tool < b.Tool
	})
	return stats
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return path != "" && err == nil
}

func tokenSum(c conversations.TokenCounts) int64 {
	return c.Input + c.CacheRead + c.CacheWrite + c.Output
}

// The table fits 80 characters: tool, tokens and folder take 33.
const (
	statsFolderWidth = 16
	statsTitleWidth  = 80 - 6 - 1 - 6 - 2 - statsFolderWidth - 2
)

func writeConversationsStatsTable(env runEnv, stats conversationsStats) error {
	if len(stats.Sessions) == 0 && len(stats.unread) > 0 {
		_, err := fmt.Fprintf(env.Out, "No session in the stores read used tokens since %s.\n", stats.TokensSince)
		return err
	}
	if len(stats.Sessions) == 0 {
		_, err := fmt.Fprintf(env.Out, "No Claude Code or Codex session used tokens since %s.\n", stats.TokensSince)
		return err
	}
	_, _ = fmt.Fprintf(env.Out, "Tokens since %s\n", stats.TokensSince)
	_, _ = fmt.Fprintf(env.Out, "%-6s %6s  %-*s  %s\n", "TOOL", "TOKENS", statsFolderWidth, "FOLDER", "TITLE")
	for _, s := range stats.Sessions {
		folder := ""
		if s.Folder != "" {
			folder = shortenRunes(term.Printable(filepath.Base(s.Folder)), statsFolderWidth)
		}
		_, _ = fmt.Fprintf(env.Out, "%-6s %6s  %-*s  %s\n", s.Tool, compactCount(tokenSum(s.TokensToday)), statsFolderWidth, folder,
			shortenRunes(term.Printable(s.Title), statsTitleWidth))
	}
	_, err := fmt.Fprintf(env.Out, "%-6s %6s\n", "total", compactCount(tokenSum(stats.TokensTodayTotal)))
	return err
}

// shortenRunes cuts text to width runes, ending a cut text with "...".
func shortenRunes(text string, width int) string {
	runes := []rune(text)
	if len(runes) <= width {
		return text
	}
	return string(runes[:width-3]) + "..."
}

// compactCount writes a count as the web client does: 980, 12.3K, 458K,
// 12.4M.
func compactCount(value int64) string {
	units := []string{"", "K", "M", "B"}
	unit := 0
	scaled := float64(value)
	for unit < len(units)-1 && math.Round(scaled) >= 1000 {
		scaled /= 1000
		unit++
	}
	if unit == 0 {
		return strconv.FormatFloat(math.Round(scaled), 'f', 0, 64)
	}
	if scaled < 99.95 {
		shown := strconv.FormatFloat(scaled, 'f', 1, 64)
		if len(shown) > 2 && shown[len(shown)-2:] == ".0" {
			shown = shown[:len(shown)-2]
		}
		return shown + units[unit]
	}
	return strconv.FormatFloat(math.Round(scaled), 'f', 0, 64) + units[unit]
}
