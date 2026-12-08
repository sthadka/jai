package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	synce "github.com/sthadka/jai/v7/pkg/sync"
)

// SyncMsg is sent when a background sync completes.
type SyncMsg struct {
	Results []synce.Progress
	Err     error
	// Warn carries non-fatal degradations (e.g. priority sync failed) for
	// display in the status bar.
	Warn string
}

// SyncTickMsg triggers a sync check.
type SyncTickMsg struct{}

// syncCmd starts a background incremental sync and sends a SyncMsg when done.
func syncCmd(engine *synce.Engine, interval time.Duration) tea.Cmd {
	return tea.Tick(interval, func(t time.Time) tea.Msg {
		return SyncTickMsg{}
	})
}

// doSync runs an incremental sync and returns a SyncMsg.
func doSync(engine *synce.Engine) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		// Verify auth first so an unauthenticated background sync surfaces the
		// error instead of silently pulling anonymous/empty Jira results.
		if err := engine.VerifyAuth(ctx); err != nil {
			return SyncMsg{Err: err}
		}

		// Keep priority ranks fresh for JQL ORDER BY priority — non-fatal.
		var warn string
		if err := engine.SyncPriorities(ctx); err != nil {
			warn = "priorities stale"
		}

		ch, err := engine.Sync(ctx, false, false, "")
		if err != nil {
			return SyncMsg{Err: err, Warn: warn}
		}

		var results []synce.Progress
		for p := range ch {
			results = append(results, p)
		}
		return SyncMsg{Results: results, Warn: warn}
	}
}
