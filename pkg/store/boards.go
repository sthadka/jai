package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const (
	upsertBoardSQL = `INSERT INTO boards (id, name, type, project_key, synced_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			type = excluded.type,
			project_key = excluded.project_key,
			synced_at = excluded.synced_at
		WHERE boards.name IS NOT excluded.name
		   OR boards.type IS NOT excluded.type
		   OR boards.project_key IS NOT excluded.project_key`

	upsertBoardBatchSQL = `INSERT INTO boards (id, name, type, project_key, location_type, filter_id, favourite, is_private, can_edit, synced_at)
		VALUES (?, ?, ?, ?, COALESCE(NULLIF(?, ''), 'project'), ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = CASE WHEN excluded.name <> '' THEN excluded.name ELSE boards.name END,
			type = CASE WHEN excluded.type <> '' THEN excluded.type ELSE boards.type END,
			project_key = CASE WHEN excluded.project_key <> '' THEN excluded.project_key ELSE boards.project_key END,
			location_type = CASE WHEN ? <> '' THEN ? ELSE boards.location_type END,
			filter_id = CASE WHEN excluded.filter_id <> '' THEN excluded.filter_id ELSE boards.filter_id END,
			favourite = excluded.favourite,
			is_private = excluded.is_private,
			can_edit = excluded.can_edit,
			synced_at = excluded.synced_at
		WHERE boards.name IS NOT (CASE WHEN excluded.name <> '' THEN excluded.name ELSE boards.name END)
		   OR boards.type IS NOT (CASE WHEN excluded.type <> '' THEN excluded.type ELSE boards.type END)
		   OR boards.project_key IS NOT (CASE WHEN excluded.project_key <> '' THEN excluded.project_key ELSE boards.project_key END)
		   OR boards.location_type IS NOT (CASE WHEN ? <> '' THEN ? ELSE boards.location_type END)
		   OR boards.filter_id IS NOT (CASE WHEN excluded.filter_id <> '' THEN excluded.filter_id ELSE boards.filter_id END)
		   OR boards.favourite IS NOT excluded.favourite
		   OR boards.is_private IS NOT excluded.is_private
		   OR boards.can_edit IS NOT excluded.can_edit`

	upsertBoardConfigMetaSQL = `INSERT INTO boards (id, name, type, project_key, location_type, filter_id, synced_at)
		VALUES (?, ?, ?, ?, COALESCE(NULLIF(?, ''), 'project'), ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = CASE WHEN excluded.name <> '' THEN excluded.name ELSE boards.name END,
			type = CASE WHEN excluded.type <> '' THEN excluded.type ELSE boards.type END,
			project_key = CASE WHEN excluded.project_key <> '' THEN excluded.project_key ELSE boards.project_key END,
			location_type = CASE WHEN ? <> '' THEN ? ELSE boards.location_type END,
			filter_id = CASE WHEN excluded.filter_id <> '' THEN excluded.filter_id ELSE boards.filter_id END,
			synced_at = excluded.synced_at
		WHERE boards.name IS NOT (CASE WHEN excluded.name <> '' THEN excluded.name ELSE boards.name END)
		   OR boards.type IS NOT (CASE WHEN excluded.type <> '' THEN excluded.type ELSE boards.type END)
		   OR boards.project_key IS NOT (CASE WHEN excluded.project_key <> '' THEN excluded.project_key ELSE boards.project_key END)
		   OR boards.location_type IS NOT (CASE WHEN ? <> '' THEN ? ELSE boards.location_type END)
		   OR boards.filter_id IS NOT (CASE WHEN excluded.filter_id <> '' THEN excluded.filter_id ELSE boards.filter_id END)`

	upsertSprintSQL = `INSERT INTO sprints (id, board_id, name, state, start_date, end_date, complete_date, goal, synced_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET board_id = excluded.board_id, name = excluded.name, state = excluded.state,
		  start_date = excluded.start_date, end_date = excluded.end_date, complete_date = excluded.complete_date, goal = excluded.goal, synced_at = excluded.synced_at`
)

// Board represents a Jira Agile board row for batched upserts.
type Board struct {
	ID           int
	Name         string
	Type         string
	ProjectKey   string
	LocationType string
	FilterID     string
	Favourite    bool
	IsPrivate    bool
	CanEdit      bool
}

// Sprint represents a Jira Agile sprint row for batched upserts.
type Sprint struct {
	ID           int
	BoardID      int
	Name         string
	State        string
	StartDate    string
	EndDate      string
	CompleteDate string
	Goal         string
}

// BoardBatchStore is an optional capability interface implemented by *DB for
// single-transaction board upserts without breaking v7 store.Store consumers.
type BoardBatchStore interface {
	UpsertBoardsBatch(ctx context.Context, boards []Board) error
}

// SprintBatchStore is an optional capability interface implemented by *DB for
// single-transaction sprint upserts without breaking v7 store.Store consumers.
type SprintBatchStore interface {
	UpsertSprintsBatch(ctx context.Context, sprints []Sprint) error
}

// IssueSprintBatchStore is an optional capability interface implemented by *DB
// for single-transaction issue sprint updates without breaking v7 store.Store consumers.
type IssueSprintBatchStore interface {
	UpdateIssuesSprintInfoBatch(ctx context.Context, sprintID int, sprintName string, issueKeys []string) error
}

var (
	_ BoardBatchStore       = (*DB)(nil)
	_ SprintBatchStore      = (*DB)(nil)
	_ IssueSprintBatchStore = (*DB)(nil)
)

// UpsertBoard stores a board's metadata.
func (db *DB) UpsertBoard(id int, name, boardType, projectKey string) error {
	_, err := db.Exec(upsertBoardSQL, id, name, boardType, projectKey, time.Now().UTC().Format(time.RFC3339))
	return err
}

// UpsertBoardsBatch upserts all given boards in a single SQLite transaction.
func (db *DB) UpsertBoardsBatch(ctx context.Context, boards []Board) error {
	if len(boards) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin boards batch tx: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, upsertBoardBatchSQL)
	if err != nil {
		return fmt.Errorf("prepare boards batch stmt: %w", err)
	}
	defer stmt.Close()

	now := time.Now().UTC().Format(time.RFC3339)
	for _, b := range boards {
		locType := strings.TrimSpace(b.LocationType)
		filterID := strings.TrimSpace(b.FilterID)
		if _, err := stmt.ExecContext(ctx,
			b.ID, b.Name, b.Type, b.ProjectKey,
			locType, filterID, boolToInt(b.Favourite), boolToInt(b.IsPrivate), boolToInt(b.CanEdit), now,
			locType, locType,
			locType, locType,
		); err != nil {
			return fmt.Errorf("upsert board %d: %w", b.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit boards batch tx: %w", err)
	}
	return nil
}

// UpsertSprint stores a sprint's metadata.
func (db *DB) UpsertSprint(id, boardID int, name, state, startDate, endDate, completeDate, goal string) error {
	_, err := db.Exec(upsertSprintSQL, id, boardID, name, state, startDate, endDate, completeDate, goal, time.Now().UTC().Format(time.RFC3339))
	return err
}

// UpsertSprintsBatch upserts all given sprints in a single SQLite transaction.
func (db *DB) UpsertSprintsBatch(ctx context.Context, sprints []Sprint) error {
	if len(sprints) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin sprints batch tx: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, upsertSprintSQL)
	if err != nil {
		return fmt.Errorf("prepare sprints batch stmt: %w", err)
	}
	defer stmt.Close()

	now := time.Now().UTC().Format(time.RFC3339)
	for _, s := range sprints {
		if _, err := stmt.ExecContext(ctx, s.ID, s.BoardID, s.Name, s.State, s.StartDate, s.EndDate, s.CompleteDate, s.Goal, now); err != nil {
			return fmt.Errorf("upsert sprint %d: %w", s.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit sprints batch tx: %w", err)
	}
	return nil
}

// UpdateIssueSprintInfo updates the sprint_id and sprint_name columns for an issue.
func (db *DB) UpdateIssueSprintInfo(issueKey string, sprintID int, sprintName string) error {
	_, err := db.Exec(
		`UPDATE issues SET sprint_id = ?, sprint_name = ? WHERE key = ?`,
		sprintID, sprintName, issueKey,
	)
	return err
}

// UpdateIssuesSprintInfoBatch updates sprint_id and sprint_name for all given
// issue keys in a single transaction, chunked safely under SQLite's bind limit.
func (db *DB) UpdateIssuesSprintInfoBatch(ctx context.Context, sprintID int, sprintName string, issueKeys []string) error {
	if len(issueKeys) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin issue sprint info batch tx: %w", err)
	}
	defer tx.Rollback()

	const chunkSize = 500
	for i := 0; i < len(issueKeys); i += chunkSize {
		end := min(i+chunkSize, len(issueKeys))
		chunk := issueKeys[i:end]

		placeholders := make([]string, len(chunk))
		args := make([]any, len(chunk)+2)
		args[0] = sprintID
		args[1] = sprintName
		for j, k := range chunk {
			placeholders[j] = "?"
			args[j+2] = k
		}
		q := `UPDATE issues SET sprint_id = ?, sprint_name = ? WHERE key IN (` + strings.Join(placeholders, ", ") + `)`
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("update issue sprint info batch: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit issue sprint info batch tx: %w", err)
	}
	return nil
}
