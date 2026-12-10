package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// User represents a row in the users lookup table (mapping Jira account_id
// to display_name and email for fast O(1) entity-ID resolution).
type User struct {
	AccountID   string
	DisplayName string
	Email       string
}

// UserBatchStore is an optional capability interface implemented by *DB for
// single-transaction user upserts.
type UserBatchStore interface {
	UpsertUsersBatch(ctx context.Context, users []User) error
}

var _ UserBatchStore = (*DB)(nil)

const upsertUserSQL = `
	INSERT INTO users (account_id, display_name, email, updated_at)
	VALUES (?, ?, ?, ?)
	ON CONFLICT(account_id) DO UPDATE SET
		display_name = excluded.display_name,
		email        = COALESCE(NULLIF(excluded.email, ''), users.email),
		updated_at   = excluded.updated_at`

// UpsertUsersBatch upserts all given users in a single SQLite transaction.
func (db *DB) UpsertUsersBatch(ctx context.Context, users []User) error {
	if len(users) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin users batch tx: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, upsertUserSQL)
	if err != nil {
		return fmt.Errorf("prepare users batch stmt: %w", err)
	}
	defer stmt.Close()

	now := time.Now().UTC().Format(time.RFC3339)
	for _, u := range users {
		if u.AccountID == "" || u.DisplayName == "" {
			continue
		}
		if _, err := stmt.ExecContext(ctx, u.AccountID, u.DisplayName, u.Email, now); err != nil {
			return fmt.Errorf("upsert user %s: %w", u.AccountID, err)
		}
	}
	return tx.Commit()
}


// UpsertUser upserts a single user row by delegating to UpsertUsersBatch.
func (db *DB) UpsertUser(ctx context.Context, u User) error {
	return db.UpsertUsersBatch(ctx, []User{u})
}
// GetUserDisplayName resolves a Jira account_id to its cached display name.
func (db *DB) GetUserDisplayName(accountID string) (string, bool, error) {
	if accountID == "" {
		return "", false, nil
	}
	var name string
	err := db.ReadDB().QueryRow(`SELECT display_name FROM users WHERE account_id = ?`, accountID).Scan(&name)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return name, name != "", nil
}
