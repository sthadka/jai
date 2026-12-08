package store

import (
	"context"
	"fmt"
)

const upsertProjectSQL = `INSERT INTO projects (key, name) VALUES (?, ?)
	ON CONFLICT(key) DO UPDATE SET name = excluded.name`

// Project represents a Jira project key and display name for batched upserts.
type Project struct {
	Key  string
	Name string
}

// ProjectBatchStore is an optional capability interface implemented by *DB for
// single-transaction project upserts without breaking v7 store.Store consumers.
type ProjectBatchStore interface {
	UpsertProjectsBatch(ctx context.Context, projects []Project) error
}

var _ ProjectBatchStore = (*DB)(nil)

// UpsertProject stores a project's display name.
func (db *DB) UpsertProject(key, name string) error {
	_, err := db.Exec(upsertProjectSQL, key, name)
	return err
}

// UpsertProjectsBatch upserts all given projects in a single SQLite transaction.
func (db *DB) UpsertProjectsBatch(ctx context.Context, projects []Project) error {
	if len(projects) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin projects batch tx: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, upsertProjectSQL)
	if err != nil {
		return fmt.Errorf("prepare projects batch stmt: %w", err)
	}
	defer stmt.Close()

	for _, p := range projects {
		if _, err := stmt.ExecContext(ctx, p.Key, p.Name); err != nil {
			return fmt.Errorf("upsert project %s: %w", p.Key, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit projects batch tx: %w", err)
	}
	return nil
}

// GetProjectName returns the display name for a project key, or the key itself if not found.
func (db *DB) GetProjectName(key string) string {
	var name string
	if err := db.ReadDB().QueryRow(`SELECT name FROM projects WHERE key = ?`, key).Scan(&name); err != nil || name == "" {
		return key
	}
	return name
}
