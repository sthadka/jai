package sync

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/sthadka/jai/v7/pkg/jira"
)

const (
	defaultBackgroundVerifyTTL       = 15 * time.Minute
	defaultBackgroundFieldRefreshTTL = time.Hour
)

// BackgroundWorker runs Engine.Sync() on a ticker interval in the background.
// Extracted from internal/tui/sync.go goroutine pattern.
type BackgroundWorker struct {
	engine             *Engine
	interval           time.Duration
	mu                 sync.Mutex
	lastSync           time.Time
	lastFieldDiscovery time.Time
	lastPrioritySync   time.Time
	syncing            bool
	cancel             context.CancelFunc
}

// NewBackgroundWorker creates a new background sync worker.
func NewBackgroundWorker(engine *Engine, interval time.Duration) *BackgroundWorker {
	return &BackgroundWorker{engine: engine, interval: interval}
}

// Start begins the background sync loop.
func (w *BackgroundWorker) Start(ctx context.Context) {
	ctx, w.cancel = context.WithCancel(ctx)
	go w.loop(ctx)
}

// Stop stops the background sync loop.
func (w *BackgroundWorker) Stop() {
	if w.cancel != nil {
		w.cancel()
	}
}

// SyncAge returns the duration since the last successful sync.
// Returns -1 if never synced.
func (w *BackgroundWorker) SyncAge() time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.lastSync.IsZero() {
		return -1
	}
	return time.Since(w.lastSync)
}

// IsSyncing returns true if a sync is currently in progress.
func (w *BackgroundWorker) IsSyncing() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.syncing
}

func (w *BackgroundWorker) loop(ctx context.Context) {
	// Run immediately on start
	w.runSync(ctx)

	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.runSync(ctx)
		}
	}
}

func (w *BackgroundWorker) verifyTTL() time.Duration {
	if w.engine != nil && w.engine.cfg != nil && w.engine.cfg.Sync.VerifyAuthTTL != "" {
		if d, err := time.ParseDuration(w.engine.cfg.Sync.VerifyAuthTTL); err == nil && d >= 0 {
			return d
		}
	}
	return defaultBackgroundVerifyTTL
}

func (w *BackgroundWorker) runSync(ctx context.Context) {
	w.mu.Lock()
	w.syncing = true
	lastDiscover := w.lastFieldDiscovery
	lastPrio := w.lastPrioritySync
	w.mu.Unlock()

	err := w.engine.VerifyAuthIfStale(ctx, w.verifyTTL())
	var ch <-chan Progress
	if err == nil {
		// Refresh field definitions on first run, after prior failure, or once
		// per hour — avoiding redundant /rest/api/3/field downloads every tick.
		if lastDiscover.IsZero() || time.Since(lastDiscover) >= defaultBackgroundFieldRefreshTTL {
			if derr := w.engine.DiscoverFields(ctx, w.engine.cfg.Fields.Overrides); derr != nil {
				w.engine.warnf("warning: background field discovery failed: %v\n", derr)
			} else {
				w.mu.Lock()
				w.lastFieldDiscovery = time.Now()
				w.mu.Unlock()
			}
		}
		// Priority ranks drive JQL ORDER BY priority and the dashboard; refresh
		// on first run, after prior failure, or once per hour.
		if lastPrio.IsZero() || time.Since(lastPrio) >= defaultBackgroundFieldRefreshTTL {
			if perr := w.engine.SyncPriorities(ctx); perr != nil {
				w.engine.warnf("warning: background priority sync failed: %v\n", perr)
			} else {
				w.mu.Lock()
				w.lastPrioritySync = time.Now()
				w.mu.Unlock()
			}
		}
		ch, err = w.engine.Sync(ctx, false, false, "")
	}
	if err == nil {
		for p := range ch {
			if p.Error != nil {
				var authErr *jira.AuthError
				if errors.As(p.Error, &authErr) {
					w.engine.InvalidateAuth()
				}
			}
		}
	}

	w.mu.Lock()
	w.syncing = false
	w.lastSync = time.Now()
	w.mu.Unlock()
}
