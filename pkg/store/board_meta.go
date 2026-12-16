package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// BoardQuickFilter represents a row in board_quick_filters.
type BoardQuickFilter struct {
	BoardID     int
	FilterID    int
	Name        string
	JQL         string
	Description string
	Position    int
}

// BoardProject represents a row in board_projects.
type BoardProject struct {
	BoardID     int
	ProjectKey  string
	ProjectID   string
	ProjectName string
}

// BoardEpic represents a row in board_epics.
type BoardEpic struct {
	BoardID  int
	EpicID   int
	EpicKey  string
	Name     string
	Summary  string
	ColorKey string
	Done     bool
}

// BoardFeature represents a row in board_features.
type BoardFeature struct {
	BoardID      int
	FeatureKey   string
	FeatureType  string
	State        string
	ToggleLocked bool
}

// BoardMetadataStore is an optional capability interface implemented by *DB
// for board configuration metadata and sub-resource tables without breaking
// existing store.Store consumers.
type BoardMetadataStore interface {
	UpsertBoardConfigMeta(ctx context.Context, boardID int, name, boardType, projectKey, locationType, filterID string) error
	ReplaceBoardQuickFilters(ctx context.Context, boardID int, filters []BoardQuickFilter) error
	ListBoardQuickFilters(ctx context.Context, boardID int) ([]BoardQuickFilter, error)
	ReplaceBoardProjects(ctx context.Context, boardID int, projects []BoardProject) error
	ListBoardProjects(ctx context.Context, boardID int) ([]BoardProject, error)
	ReplaceBoardEpics(ctx context.Context, boardID int, epics []BoardEpic) error
	ListBoardEpics(ctx context.Context, boardID int) ([]BoardEpic, error)
	ReplaceBoardFeatures(ctx context.Context, boardID int, features []BoardFeature) error
	ListBoardFeatures(ctx context.Context, boardID int) ([]BoardFeature, error)
}

// BoardMembershipStore is an optional capability interface implemented by *DB
// for authoritative board and backlog issue membership (board_issues).
type BoardMembershipStore interface {
	ReplaceBoardMembership(ctx context.Context, boardID int, inBacklog bool, issueKeys []string) error
	ListBoardMembership(ctx context.Context, boardID int, inBacklog bool) ([]string, error)
}

var (
	_ BoardMetadataStore   = (*DB)(nil)
	_ BoardMembershipStore = (*DB)(nil)
)

const boardReplaceChunkSize = 450

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// UpsertBoardConfigMeta updates a board's configuration-derived fields (name,
// type, project_key, location_type, filter_id) without clobbering user flags
// (favourite, is_private, can_edit) or existing non-empty values when omitted.
func (db *DB) UpsertBoardConfigMeta(ctx context.Context, boardID int, name, boardType, projectKey, locationType, filterID string) error {
	locType := strings.TrimSpace(locationType)
	fid := strings.TrimSpace(filterID)
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := db.ExecContext(ctx, upsertBoardConfigMetaSQL,
		boardID, name, boardType, projectKey, locType, fid, now,
		locType, locType,
		locType, locType,
	)
	return err
}

// ReplaceBoardQuickFilters atomically replaces all quick filters for boardID
// inside a single transaction by deleting stale rows and upserting current rows.
func (db *DB) ReplaceBoardQuickFilters(ctx context.Context, boardID int, filters []BoardQuickFilter) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin replace board quick filters tx: %w", err)
	}
	defer tx.Rollback()

	keep := make(map[int]struct{}, len(filters))
	for _, f := range filters {
		keep[f.FilterID] = struct{}{}
	}

	rows, err := tx.QueryContext(ctx, `SELECT filter_id FROM board_quick_filters WHERE board_id = ?`, boardID)
	if err != nil {
		return fmt.Errorf("query existing quick filters for board %d: %w", boardID, err)
	}
	var stale []any
	for rows.Next() {
		var fid int
		if err := rows.Scan(&fid); err != nil {
			rows.Close()
			return err
		}
		if _, ok := keep[fid]; !ok {
			stale = append(stale, fid)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if err := deleteBoardChunked(ctx, tx, "board_quick_filters", "filter_id", boardID, nil, stale); err != nil {
		return err
	}

	if len(filters) > 0 {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO board_quick_filters (board_id, filter_id, name, jql, description, position, synced_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(board_id, filter_id) DO UPDATE SET
				name = excluded.name,
				jql = excluded.jql,
				description = excluded.description,
				position = excluded.position,
				synced_at = excluded.synced_at
			WHERE board_quick_filters.name IS NOT excluded.name
			   OR board_quick_filters.jql IS NOT excluded.jql
			   OR board_quick_filters.description IS NOT excluded.description
			   OR board_quick_filters.position IS NOT excluded.position`)
		if err != nil {
			return fmt.Errorf("prepare quick filters upsert: %w", err)
		}
		defer stmt.Close()

		now := time.Now().UTC().Format(time.RFC3339)
		for _, f := range filters {
			if _, err := stmt.ExecContext(ctx, boardID, f.FilterID, f.Name, f.JQL, f.Description, f.Position, now); err != nil {
				return fmt.Errorf("upsert quick filter %d for board %d: %w", f.FilterID, boardID, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit replace board quick filters tx: %w", err)
	}
	return nil
}

// ListBoardQuickFilters returns all quick filters for boardID ordered by position.
func (db *DB) ListBoardQuickFilters(ctx context.Context, boardID int) ([]BoardQuickFilter, error) {
	rows, err := db.ReadDB().QueryContext(ctx, `
		SELECT board_id, filter_id, name, jql, description, position
		FROM board_quick_filters
		WHERE board_id = ?
		ORDER BY position ASC, filter_id ASC`, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []BoardQuickFilter
	for rows.Next() {
		var f BoardQuickFilter
		if err := rows.Scan(&f.BoardID, &f.FilterID, &f.Name, &f.JQL, &f.Description, &f.Position); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// ReplaceBoardProjects atomically replaces all associated projects for boardID.
func (db *DB) ReplaceBoardProjects(ctx context.Context, boardID int, projects []BoardProject) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin replace board projects tx: %w", err)
	}
	defer tx.Rollback()

	keep := make(map[string]struct{}, len(projects))
	for _, p := range projects {
		keep[p.ProjectKey] = struct{}{}
	}

	rows, err := tx.QueryContext(ctx, `SELECT project_key FROM board_projects WHERE board_id = ?`, boardID)
	if err != nil {
		return fmt.Errorf("query existing projects for board %d: %w", boardID, err)
	}
	var stale []any
	for rows.Next() {
		var pk string
		if err := rows.Scan(&pk); err != nil {
			rows.Close()
			return err
		}
		if _, ok := keep[pk]; !ok {
			stale = append(stale, pk)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if err := deleteBoardChunked(ctx, tx, "board_projects", "project_key", boardID, nil, stale); err != nil {
		return err
	}

	if len(projects) > 0 {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO board_projects (board_id, project_key, project_id, project_name, synced_at)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(board_id, project_key) DO UPDATE SET
				project_id = excluded.project_id,
				project_name = excluded.project_name,
				synced_at = excluded.synced_at
			WHERE board_projects.project_id IS NOT excluded.project_id
			   OR board_projects.project_name IS NOT excluded.project_name`)
		if err != nil {
			return fmt.Errorf("prepare board projects upsert: %w", err)
		}
		defer stmt.Close()

		now := time.Now().UTC().Format(time.RFC3339)
		for _, p := range projects {
			if _, err := stmt.ExecContext(ctx, boardID, p.ProjectKey, p.ProjectID, p.ProjectName, now); err != nil {
				return fmt.Errorf("upsert project %s for board %d: %w", p.ProjectKey, boardID, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit replace board projects tx: %w", err)
	}
	return nil
}

// ListBoardProjects returns all projects associated with boardID ordered by key.
func (db *DB) ListBoardProjects(ctx context.Context, boardID int) ([]BoardProject, error) {
	rows, err := db.ReadDB().QueryContext(ctx, `
		SELECT board_id, project_key, project_id, project_name
		FROM board_projects
		WHERE board_id = ?
		ORDER BY project_key ASC`, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []BoardProject
	for rows.Next() {
		var p BoardProject
		if err := rows.Scan(&p.BoardID, &p.ProjectKey, &p.ProjectID, &p.ProjectName); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ReplaceBoardEpics atomically replaces all epics associated with boardID.
func (db *DB) ReplaceBoardEpics(ctx context.Context, boardID int, epics []BoardEpic) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin replace board epics tx: %w", err)
	}
	defer tx.Rollback()

	keep := make(map[int]struct{}, len(epics))
	for _, e := range epics {
		keep[e.EpicID] = struct{}{}
	}

	rows, err := tx.QueryContext(ctx, `SELECT epic_id FROM board_epics WHERE board_id = ?`, boardID)
	if err != nil {
		return fmt.Errorf("query existing epics for board %d: %w", boardID, err)
	}
	var stale []any
	for rows.Next() {
		var eid int
		if err := rows.Scan(&eid); err != nil {
			rows.Close()
			return err
		}
		if _, ok := keep[eid]; !ok {
			stale = append(stale, eid)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if err := deleteBoardChunked(ctx, tx, "board_epics", "epic_id", boardID, nil, stale); err != nil {
		return err
	}

	if len(epics) > 0 {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO board_epics (board_id, epic_id, epic_key, name, summary, color_key, done, synced_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(board_id, epic_id) DO UPDATE SET
				epic_key = excluded.epic_key,
				name = excluded.name,
				summary = excluded.summary,
				color_key = excluded.color_key,
				done = excluded.done,
				synced_at = excluded.synced_at
			WHERE board_epics.epic_key IS NOT excluded.epic_key
			   OR board_epics.name IS NOT excluded.name
			   OR board_epics.summary IS NOT excluded.summary
			   OR board_epics.color_key IS NOT excluded.color_key
			   OR board_epics.done IS NOT excluded.done`)
		if err != nil {
			return fmt.Errorf("prepare board epics upsert: %w", err)
		}
		defer stmt.Close()

		now := time.Now().UTC().Format(time.RFC3339)
		for _, e := range epics {
			if _, err := stmt.ExecContext(ctx, boardID, e.EpicID, e.EpicKey, e.Name, e.Summary, e.ColorKey, boolToInt(e.Done), now); err != nil {
				return fmt.Errorf("upsert epic %d for board %d: %w", e.EpicID, boardID, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit replace board epics tx: %w", err)
	}
	return nil
}

// ListBoardEpics returns all epics for boardID ordered by epic_id.
func (db *DB) ListBoardEpics(ctx context.Context, boardID int) ([]BoardEpic, error) {
	rows, err := db.ReadDB().QueryContext(ctx, `
		SELECT board_id, epic_id, epic_key, name, summary, color_key, done
		FROM board_epics
		WHERE board_id = ?
		ORDER BY epic_id ASC`, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []BoardEpic
	for rows.Next() {
		var e BoardEpic
		var done int
		if err := rows.Scan(&e.BoardID, &e.EpicID, &e.EpicKey, &e.Name, &e.Summary, &e.ColorKey, &done); err != nil {
			return nil, err
		}
		e.Done = done != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

// ReplaceBoardFeatures atomically replaces all feature flags for boardID.
func (db *DB) ReplaceBoardFeatures(ctx context.Context, boardID int, features []BoardFeature) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin replace board features tx: %w", err)
	}
	defer tx.Rollback()

	keep := make(map[string]struct{}, len(features))
	for _, f := range features {
		keep[f.FeatureKey] = struct{}{}
	}

	rows, err := tx.QueryContext(ctx, `SELECT feature_key FROM board_features WHERE board_id = ?`, boardID)
	if err != nil {
		return fmt.Errorf("query existing features for board %d: %w", boardID, err)
	}
	var stale []any
	for rows.Next() {
		var fk string
		if err := rows.Scan(&fk); err != nil {
			rows.Close()
			return err
		}
		if _, ok := keep[fk]; !ok {
			stale = append(stale, fk)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if err := deleteBoardChunked(ctx, tx, "board_features", "feature_key", boardID, nil, stale); err != nil {
		return err
	}

	if len(features) > 0 {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO board_features (board_id, feature_key, feature_type, state, toggle_locked, synced_at)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(board_id, feature_key) DO UPDATE SET
				feature_type = excluded.feature_type,
				state = excluded.state,
				toggle_locked = excluded.toggle_locked,
				synced_at = excluded.synced_at
			WHERE board_features.feature_type IS NOT excluded.feature_type
			   OR board_features.state IS NOT excluded.state
			   OR board_features.toggle_locked IS NOT excluded.toggle_locked`)
		if err != nil {
			return fmt.Errorf("prepare board features upsert: %w", err)
		}
		defer stmt.Close()

		now := time.Now().UTC().Format(time.RFC3339)
		for _, f := range features {
			if _, err := stmt.ExecContext(ctx, boardID, f.FeatureKey, f.FeatureType, f.State, boolToInt(f.ToggleLocked), now); err != nil {
				return fmt.Errorf("upsert feature %s for board %d: %w", f.FeatureKey, boardID, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit replace board features tx: %w", err)
	}
	return nil
}

// ListBoardFeatures returns all features for boardID ordered by feature_key.
func (db *DB) ListBoardFeatures(ctx context.Context, boardID int) ([]BoardFeature, error) {
	rows, err := db.ReadDB().QueryContext(ctx, `
		SELECT board_id, feature_key, feature_type, state, toggle_locked
		FROM board_features
		WHERE board_id = ?
		ORDER BY feature_key ASC`, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []BoardFeature
	for rows.Next() {
		var f BoardFeature
		var locked int
		if err := rows.Scan(&f.BoardID, &f.FeatureKey, &f.FeatureType, &f.State, &locked); err != nil {
			return nil, err
		}
		f.ToggleLocked = locked != 0
		out = append(out, f)
	}
	return out, rows.Err()
}

// ReplaceBoardMembership atomically replaces ordered issue membership for
// (boardID, inBacklog) inside a single transaction, deduplicating keys while
// preserving 0-based board_rank and chunking stale deletes under SQLite's bind limit.
func (db *DB) ReplaceBoardMembership(ctx context.Context, boardID int, inBacklog bool, issueKeys []string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin replace board membership tx: %w", err)
	}
	defer tx.Rollback()

	mode := boolToInt(inBacklog)
	deduped := make([]string, 0, len(issueKeys))
	keep := make(map[string]struct{}, len(issueKeys))
	for _, k := range issueKeys {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if _, dup := keep[k]; dup {
			continue
		}
		keep[k] = struct{}{}
		deduped = append(deduped, k)
	}

	rows, err := tx.QueryContext(ctx, `SELECT issue_key FROM board_issues WHERE board_id = ? AND in_backlog = ?`, boardID, mode)
	if err != nil {
		return fmt.Errorf("query existing membership for board %d (in_backlog=%d): %w", boardID, mode, err)
	}
	var stale []any
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return err
		}
		if _, ok := keep[k]; !ok {
			stale = append(stale, k)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if err := deleteBoardChunked(ctx, tx, "board_issues", "issue_key", boardID, &mode, stale); err != nil {
		return err
	}

	if len(deduped) > 0 {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO board_issues (board_id, issue_key, in_backlog, board_rank, synced_at)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(board_id, issue_key, in_backlog) DO UPDATE SET
				board_rank = excluded.board_rank,
				synced_at = excluded.synced_at
			WHERE board_issues.board_rank IS NOT excluded.board_rank`)
		if err != nil {
			return fmt.Errorf("prepare board membership upsert: %w", err)
		}
		defer stmt.Close()

		now := time.Now().UTC().Format(time.RFC3339)
		for rank, key := range deduped {
			if _, err := stmt.ExecContext(ctx, boardID, key, mode, rank, now); err != nil {
				return fmt.Errorf("upsert membership %s for board %d: %w", key, boardID, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit replace board membership tx: %w", err)
	}
	return nil
}

// ListBoardMembership returns issue keys for (boardID, inBacklog) ordered by
// board_rank via db.ReadDB().
func (db *DB) ListBoardMembership(ctx context.Context, boardID int, inBacklog bool) ([]string, error) {
	rows, err := db.ReadDB().QueryContext(ctx, `
		SELECT issue_key
		FROM board_issues
		WHERE board_id = ? AND in_backlog = ?
		ORDER BY board_rank ASC, issue_key ASC`, boardID, boolToInt(inBacklog))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

// deleteBoardChunked deletes stale rows for boardID (and optional in_backlog mode)
// in chunks bounded well below SQLite's bind parameter limit.
func deleteBoardChunked(ctx context.Context, tx *sql.Tx, table, keyCol string, boardID int, inBacklog *int, stale []any) error {
	if len(stale) == 0 {
		return nil
	}
	for i := 0; i < len(stale); i += boardReplaceChunkSize {
		end := min(i+boardReplaceChunkSize, len(stale))
		chunk := stale[i:end]

		placeholders := make([]string, len(chunk))
		var args []any
		var prefix string
		if inBacklog != nil {
			prefix = fmt.Sprintf("DELETE FROM %s WHERE board_id = ? AND in_backlog = ? AND %s IN (", table, keyCol)
			args = make([]any, 0, len(chunk)+2)
			args = append(args, boardID, *inBacklog)
		} else {
			prefix = fmt.Sprintf("DELETE FROM %s WHERE board_id = ? AND %s IN (", table, keyCol)
			args = make([]any, 0, len(chunk)+1)
			args = append(args, boardID)
		}
		for j, v := range chunk {
			placeholders[j] = "?"
			args = append(args, v)
		}
		q := prefix + strings.Join(placeholders, ", ") + ")"
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("delete stale %s for board %d: %w", table, boardID, err)
		}
	}
	return nil
}
