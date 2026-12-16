package sync

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/sthadka/jai/v8/pkg/jira"
	db "github.com/sthadka/jai/v8/pkg/store"
)

// BoardDeltaScopeKey returns the default sync_metadata scope key for an
// incremental board-scoped delta pass, distinct from configured sync sources
// and reconcile keys.
func BoardDeltaScopeKey(boardID int) string {
	return fmt.Sprintf("board-delta:%d", boardID)
}

// BoardDeltaOptions configures Engine.DeltaBoard, an incremental board-scoped
// delta sync backed by GET /rest/software/1.0/board/{boardId}/issue.
type BoardDeltaOptions struct {
	// BoardID is the Jira Agile board ID to sync. Must be positive.
	BoardID int

	// ScopeName identifies the sync_metadata row used to track the board delta
	// high-water mark. Defaults to BoardDeltaScopeKey(BoardID).
	ScopeName string

	// Lookback is the overlap duration subtracted from the high-water mark on
	// incremental runs. Zero defaults to defaultDeltaLookback (2 minutes).
	// Negative disables overlap (exact high-water mark).
	Lookback time.Duration

	// WindowDays sets the cold-start horizon for Done issues while keeping all
	// open work included (statusCategory != Done OR updated >= -<WindowDays>d).
	// Zero or negative fetches all issues on the board on cold start.
	WindowDays int

	// Fields explicitly sets the Jira field list requested from the Software 1.0
	// board endpoint. When empty, SlimFields (or cfg.Sync.FieldProjection=="slim")
	// selects ExpandFieldsSlim; otherwise ExpandFieldsFull is used.
	Fields []string

	// SlimFields selects ExpandFieldsSlim when Fields is empty.
	SlimFields bool

	// SyncChangelogs fetches changelogs for newly upserted issues after all
	// board pages commit.
	SyncChangelogs bool

	// ChangelogFieldIDs optionally limits changelog/bulkfetch to <=10 Jira field IDs.
	ChangelogFieldIDs []string
}

// BoardDeltaResult summarizes a completed Engine.DeltaBoard run.
type BoardDeltaResult struct {
	BoardID       int
	Scope         string
	JQL           string
	ColdStart     bool
	Scanned       int
	SyncedKeys    []string
	HighWaterMark string // max RFC3339 updated seen across synced pages
}

func openWorkWindowJQL(windowDays int) string {
	if windowDays <= 0 {
		return ""
	}
	return fmt.Sprintf("statusCategory != Done OR updated >= -%dd", windowDays)
}

// DeltaBoard syncs one Jira Agile board via GET /rest/software/1.0/board/{boardId}/issue.
// Jira evaluates the board's backing filter, Kanban sub-query, and mapped-status
// rules server-side, so this path works even when /rest/api/3/filter/{id} is
// inaccessible (HTTP 403) or uses Jira-only JQL functions.
//
//   - Cold start (no existing watermark for ScopeName): streams the board (with
//     an Open-Work-Is-Sacred JQL window when WindowDays > 0), commits each page
//     atomically via UpsertIssueBundleTx, and persists authoritative
//     board_issues(in_backlog=0) membership once the full stream succeeds.
//   - Incremental run (existing watermark): passes `updated >= "<floor>" ORDER BY updated ASC`
//     formatted in the Jira user's timezone, commits each page atomically, and
//     leaves existing board_issues membership intact.
//
// The sync_metadata high-water mark advances ONLY after all pages commit
// without error.
func (e *Engine) DeltaBoard(ctx context.Context, opts BoardDeltaOptions) (*BoardDeltaResult, error) {
	if opts.BoardID <= 0 {
		return nil, fmt.Errorf("board delta: BoardID must be positive, got %d", opts.BoardID)
	}
	sc, ok := e.client.(jira.BoardSoftwareClient)
	if !ok {
		return nil, fmt.Errorf("board delta %d: client does not implement BoardSoftwareClient", opts.BoardID)
	}

	jiraTZ := e.jiraTimezone()
	if jiraTZ == nil {
		return nil, fmt.Errorf("jira timezone is not initialized; call VerifyAuth or SetTimezone before DeltaBoard")
	}

	scopeName := strings.TrimSpace(opts.ScopeName)
	if scopeName == "" {
		scopeName = BoardDeltaScopeKey(opts.BoardID)
	}

	if err := e.ensurePromotedFields(); err != nil {
		return nil, fmt.Errorf("promoting configured fields: %w", err)
	}
	fieldMap, err := e.db.FieldMapByJiraID()
	if err != nil {
		return nil, fmt.Errorf("loading field map: %w", err)
	}

	meta, err := e.db.GetSyncMeta(scopeName)
	if err != nil {
		return nil, fmt.Errorf("loading sync meta for %s: %w", scopeName, err)
	}

	var hwm string
	if meta.LastIssueUpdated.Valid && strings.TrimSpace(meta.LastIssueUpdated.String) != "" {
		hwm = strings.TrimSpace(meta.LastIssueUpdated.String)
	} else if meta.LastSyncTime.Valid && strings.TrimSpace(meta.LastSyncTime.String) != "" &&
		(!meta.LastSyncError.Valid || strings.TrimSpace(meta.LastSyncError.String) == "") {
		hwm = strings.TrimSpace(meta.LastSyncTime.String)
	}

	coldStart := hwm == ""
	var jql string
	if coldStart {
		jql = openWorkWindowJQL(opts.WindowDays)
	} else {
		floor := hwm
		lookback := opts.Lookback
		if lookback == 0 {
			lookback = defaultDeltaLookback
		}
		if lookback > 0 {
			if t, perr := time.Parse(time.RFC3339, hwm); perr == nil {
				floor = t.Add(-lookback).UTC().Format(time.RFC3339)
			}
		}
		jql = fmt.Sprintf(`updated >= "%s" ORDER BY updated ASC`, cursorToJQL(floor, jiraTZ))
	}

	fields := opts.Fields
	if len(fields) == 0 {
		if opts.SlimFields || (e.cfg != nil && strings.EqualFold(e.cfg.Sync.FieldProjection, "slim")) {
			fields = ExpandFieldsSlim(fieldMap, e.configuredCustomFieldIDs(fieldMap))
		} else {
			fields = ExpandFieldsFull(fieldMap)
		}
	}

	start := e.now()
	res := &BoardDeltaResult{
		BoardID:   opts.BoardID,
		Scope:     scopeName,
		JQL:       jql,
		ColdStart: coldStart,
	}

	compiledFM := CompileFieldMap(fieldMap)
	seenUsers := make(map[string]db.User)
	var boardKeys []string
	var maxUpdated string

	recordFailure := func(syncErr error) {
		// On a failed cold start, leave sync_metadata untouched so a subsequent
		// retry stays a cold start rather than recording last_sync_time.
		// On a failed incremental pass, pass empty HWM so last_issue_updated never advances.
		if !coldStart {
			elapsed := e.now().Sub(start).Seconds()
			_ = e.db.UpdateSyncMeta(scopeName, elapsed, res.Scanned, len(res.SyncedKeys), syncErr.Error(), "")
		}
	}

	pageOpts := jira.SoftwareIssuePageOptions{
		JQL:    jql,
		Fields: fields,
	}

	for page, err := range sc.StreamBoardIssues(ctx, opts.BoardID, pageOpts) {
		if err != nil {
			recordFailure(err)
			return res, err
		}

		res.Scanned += len(page)
		bundles := make([]*db.IssueBundle, 0, len(page))
		var batchUsers []db.User

		for _, apiIssue := range page {
			if coldStart && apiIssue.Key != "" {
				boardKeys = append(boardKeys, apiIssue.Key)
			}
			b, users, derr := DenormalizeBundle(apiIssue, compiledFM)
			if derr != nil {
				recordFailure(derr)
				return res, fmt.Errorf("denormalizing board %d issue %s: %w", opts.BoardID, apiIssue.Key, derr)
			}
			for _, u := range users {
				if u.AccountID == "" || u.DisplayName == "" {
					continue
				}
				if prev, ok := seenUsers[u.AccountID]; ok && prev.DisplayName == u.DisplayName && (u.Email == "" || prev.Email == u.Email) {
					continue
				}
				if prev, ok := seenUsers[u.AccountID]; ok && u.Email == "" {
					u.Email = prev.Email
				}
				seenUsers[u.AccountID] = u
				batchUsers = append(batchUsers, u)
			}
			if b.Issue.Updated > maxUpdated {
				maxUpdated = b.Issue.Updated
			}
			bundles = append(bundles, b)
		}

		if us, ok := e.db.(db.UserBatchStore); ok && len(batchUsers) > 0 {
			_ = us.UpsertUsersBatch(ctx, batchUsers)
		}
		if len(bundles) > 0 {
			if err := e.db.UpsertIssueBundleTx(bundles); err != nil {
				recordFailure(err)
				return res, fmt.Errorf("committing board %d page: %w", opts.BoardID, err)
			}
			for _, b := range bundles {
				res.SyncedKeys = append(res.SyncedKeys, b.Issue.Key)
			}
		}
	}

	if coldStart {
		if ms, ok := e.db.(db.BoardMembershipStore); ok {
			if err := ms.ReplaceBoardMembership(ctx, opts.BoardID, false, boardKeys); err != nil {
				recordFailure(err)
				return res, fmt.Errorf("storing board %d membership: %w", opts.BoardID, err)
			}
		}
	}

	if opts.SyncChangelogs && len(res.SyncedKeys) > 0 {
		clFields := opts.ChangelogFieldIDs
		if len(clFields) == 0 && e.cfg != nil {
			clFields = e.cfg.Sync.ChangelogFields
		}
		e.syncChangelogsForKeysWithOptions(ctx, res.SyncedKeys, clFields)
	}

	if len(res.SyncedKeys) > 0 {
		if err := e.mw.refreshTouched(res.SyncedKeys); err != nil {
			e.warnf("warning: metric refresh for %s failed: %v\n", scopeName, err)
		}
	}

	nextHWM := maxUpdated
	if nextHWM == "" && coldStart {
		nextHWM = start.UTC().Format(time.RFC3339)
	}
	res.HighWaterMark = nextHWM

	elapsed := e.now().Sub(start).Seconds()
	if err := e.db.UpdateSyncMeta(scopeName, elapsed, res.Scanned, len(res.SyncedKeys), "", nextHWM); err != nil {
		return res, fmt.Errorf("updating sync meta for %s: %w", scopeName, err)
	}

	if len(res.SyncedKeys) > 0 {
		if e.db != nil {
			_ = e.db.Optimize()
		}
		e.emitChange(ChangeEvent{
			Source:  scopeName,
			Updated: len(res.SyncedKeys),
			Total:   res.Scanned,
		})
	}

	return res, nil
}
