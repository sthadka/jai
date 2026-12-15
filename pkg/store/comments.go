package store

import (
	"context"
	"fmt"
	"time"
)

const upsertCommentSQL = `INSERT INTO comments (id, issue_key, author, author_email, body, created, updated)
	VALUES (?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET
		issue_key    = excluded.issue_key,
		author       = excluded.author,
		author_email = excluded.author_email,
		body         = excluded.body,
		created      = excluded.created,
		updated      = excluded.updated
	WHERE comments.issue_key IS NOT excluded.issue_key
	   OR comments.author IS NOT excluded.author
	   OR comments.author_email IS NOT excluded.author_email
	   OR comments.body IS NOT excluded.body
	   OR comments.created IS NOT excluded.created
	   OR comments.updated IS NOT excluded.updated`

// Comment represents a row from the comments table.
type Comment struct {
	ID          string
	IssueKey    string
	Author      string
	AuthorEmail string
	Body        string
	Created     string
	Updated     string
}

// CommentBatchStore is an optional capability interface implemented by *DB for
// single-transaction comment upserts without breaking v7 store.Store consumers.
type CommentBatchStore interface {
	UpsertCommentsBatch(ctx context.Context, comments []*Comment) error
}

var _ CommentBatchStore = (*DB)(nil)

// UpsertComment inserts or updates a comment row in place, preserving rowid.
func (db *DB) UpsertComment(c *Comment) error {
	_, err := db.Exec(upsertCommentSQL, c.ID, c.IssueKey, c.Author, c.AuthorEmail, c.Body, c.Created, c.Updated)
	return err
}

// UpsertCommentsBatch upserts all given comments in a single SQLite transaction
// using ON CONFLICT(id) DO UPDATE to preserve rowid stability.
func (db *DB) UpsertCommentsBatch(ctx context.Context, comments []*Comment) error {
	if len(comments) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin comments batch tx: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, upsertCommentSQL)
	if err != nil {
		return fmt.Errorf("prepare comments batch stmt: %w", err)
	}
	defer stmt.Close()

	for _, c := range comments {
		if c == nil {
			continue
		}
		if _, err := stmt.ExecContext(ctx, c.ID, c.IssueKey, c.Author, c.AuthorEmail, c.Body, c.Created, c.Updated); err != nil {
			return fmt.Errorf("upsert comment %s: %w", c.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit comments batch tx: %w", err)
	}
	return nil
}

// GetComments returns all comments for an issue, ordered by created time.
func (db *DB) GetComments(issueKey string) ([]*Comment, error) {
	// Use CAST(... AS TEXT) to bypass go-sqlite3's automatic DATETIME→time.Time
	// conversion. Without this, Jira's "+0000" timezone format (no colon) fails
	// go-sqlite3's timestamp parsers and the column scans as time.Time{} (zero),
	// which then formats as "0001-01-01T00:00:00Z" and displays as "Jan 01, 0001".
	rows, err := db.ReadDB().Query(
		`SELECT id, issue_key, author, author_email, body,
		 CAST(created AS TEXT), CAST(updated AS TEXT)
		 FROM comments WHERE issue_key = ? ORDER BY created`,
		issueKey,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var comments []*Comment
	for rows.Next() {
		c := &Comment{}
		if err := rows.Scan(&c.ID, &c.IssueKey, &c.Author, &c.AuthorEmail, &c.Body, &c.Created, &c.Updated); err != nil {
			return nil, err
		}
		comments = append(comments, c)
	}
	return comments, rows.Err()
}

// UpdateIssueCommentsText updates issue_blobs.comments_text (which triggers FTS5
// update) and stamps issues.synced_at inside one transaction.
func (db *DB) UpdateIssueCommentsText(issueKey string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`
		INSERT INTO issue_blobs (issue_key, comments_text)
		VALUES (?, (SELECT GROUP_CONCAT(body, ' ') FROM comments WHERE issue_key = ?))
		ON CONFLICT(issue_key) DO UPDATE SET comments_text = excluded.comments_text
		WHERE issue_blobs.comments_text IS NOT excluded.comments_text`,
		issueKey, issueKey,
	); err != nil {

		return err
	}
	if _, err := tx.Exec(
		`UPDATE issues SET synced_at = ? WHERE key = ?`,
		time.Now().UTC().Format("2006-01-02T15:04:05Z"), issueKey,
	); err != nil {
		return err
	}
	return tx.Commit()
}
