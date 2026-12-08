package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// ChangelogEntry represents a row from the changelog table.
type ChangelogEntry struct {
	ID         string
	IssueKey   string
	Author     string
	Field      string
	FieldType  string
	FromValue  string
	FromString string
	ToValue    string
	ToString   string
	ChangedAt  string
}

// InsertChangelog inserts a changelog entry, skipping duplicates by primary key.
func (db *DB) InsertChangelog(e *ChangelogEntry) error {
	_, err := db.Exec(`
		INSERT OR IGNORE INTO changelog
			(id, issue_key, author, field, field_type, from_value, from_string, to_value, to_string, changed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.IssueKey, e.Author, e.Field, e.FieldType,
		e.FromValue, e.FromString, e.ToValue, e.ToString, e.ChangedAt,
	)
	return err
}

const changelogInsertPrefix = `INSERT OR IGNORE INTO changelog
	(id, issue_key, author, field, field_type, from_value, from_string, to_value, to_string, changed_at)
	VALUES `

// changelogBatchRows caps multi-row INSERT statements at 90 rows (900 bind
// parameters <= SQLite's 999-parameter floor).
const changelogBatchRows = 90

func buildChangelogMultiInsertSQL(rows int) string {
	var b strings.Builder
	b.Grow(len(changelogInsertPrefix) + rows*32)
	b.WriteString(changelogInsertPrefix)
	for i := range rows {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString("(?,?,?,?,?,?,?,?,?,?)")
	}
	return b.String()
}

// InsertChangelogBatch inserts multiple changelog entries in a single transaction
// using multi-row INSERT OR IGNORE batches.
func (db *DB) InsertChangelogBatch(entries []*ChangelogEntry) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var fullStmt *sql.Stmt
	if len(entries) >= changelogBatchRows {
		fullStmt, err = tx.Prepare(buildChangelogMultiInsertSQL(changelogBatchRows))
		if err != nil {
			return err
		}
		defer fullStmt.Close()
	}

	args := make([]any, 0, min(len(entries), changelogBatchRows)*10)
	for i := 0; i < len(entries); i += changelogBatchRows {
		end := min(i+changelogBatchRows, len(entries))
		chunk := entries[i:end]
		args = args[:0]
		for _, e := range chunk {
			args = append(args,
				e.ID, e.IssueKey, e.Author, e.Field, e.FieldType,
				e.FromValue, e.FromString, e.ToValue, e.ToString, e.ChangedAt,
			)
		}
		if len(chunk) == changelogBatchRows {
			if _, err := fullStmt.Exec(args...); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(buildChangelogMultiInsertSQL(len(chunk)), args...); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// GetIssueIDToKeyMap returns a map of Jira numeric issue ID to issue key
// for all issues that have a populated id.
func (db *DB) GetIssueIDToKeyMap() (map[string]string, error) {
	sqlRows, err := db.ReadDB().Query(`SELECT id, key FROM issues WHERE id IS NOT NULL AND id != ''`)
	if err != nil {
		return nil, err
	}
	defer sqlRows.Close()

	m := make(map[string]string)
	for sqlRows.Next() {
		var id, key string
		if sqlRows.Scan(&id, &key) == nil {
			m[id] = key
		}
	}
	return m, nil
}

// GetChangelogSyncCandidates returns issue keys that need changelog sync.
// An issue needs sync if its changelog has never been checked, or if its
// updated timestamp is newer than the last time its changelog was checked.
// projectFilter limits to the given projects; an empty slice means all projects.
func (db *DB) GetChangelogSyncCandidates(projectFilter []string) ([]string, error) {
	query := `
		SELECT key FROM issues
		WHERE (changelog_synced_at IS NULL OR updated > changelog_synced_at)`

	var args []any
	if len(projectFilter) > 0 {
		placeholders := make([]string, len(projectFilter))
		for i, p := range projectFilter {
			placeholders[i] = "?"
			args = append(args, p)
		}
		query += fmt.Sprintf(` AND project IN (%s)`, strings.Join(placeholders, ", "))
	}
	query += ` ORDER BY key`

	sqlRows, err := db.ReadDB().Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer sqlRows.Close()

	var keys []string
	for sqlRows.Next() {
		var key string
		if sqlRows.Scan(&key) == nil {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

// MarkChangelogSynced stamps changelog_synced_at for the given issue keys in
// a single transaction.
func (db *DB) MarkChangelogSynced(keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := time.Now().UTC().Format(time.RFC3339)

	// Batch in chunks of 500 to stay under SQLite variable limit.
	const chunkSize = 500
	for i := 0; i < len(keys); i += chunkSize {
		end := i + chunkSize
		if end > len(keys) {
			end = len(keys)
		}
		chunk := keys[i:end]

		placeholders := make([]string, len(chunk))
		args := make([]any, len(chunk)+1)
		args[0] = now
		for j, k := range chunk {
			placeholders[j] = "?"
			args[j+1] = k
		}

		_, err := tx.Exec(
			fmt.Sprintf(`UPDATE issues SET changelog_synced_at = ? WHERE key IN (%s)`,
				strings.Join(placeholders, ", ")),
			args...,
		)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// MarkChangelogFullSynced stamps both changelog_full_synced_at and
// changelog_synced_at for the given issue keys in a single transaction
// (full history is a strict superset of tracked-field history).
func (db *DB) MarkChangelogFullSynced(keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := time.Now().UTC().Format(time.RFC3339)

	const chunkSize = 500
	for i := 0; i < len(keys); i += chunkSize {
		end := i + chunkSize
		if end > len(keys) {
			end = len(keys)
		}
		chunk := keys[i:end]

		placeholders := make([]string, len(chunk))
		args := make([]any, len(chunk)+2)
		args[0] = now
		args[1] = now
		for j, k := range chunk {
			placeholders[j] = "?"
			args[j+2] = k
		}

		_, err := tx.Exec(
			fmt.Sprintf(`UPDATE issues SET changelog_full_synced_at = ?, changelog_synced_at = ? WHERE key IN (%s)`,
				strings.Join(placeholders, ", ")),
			args...,
		)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ResetChangelogSyncTimestamps clears changelog_synced_at and
// changelog_full_synced_at on all issues, allowing a full re-sync of changelog data.
func (db *DB) ResetChangelogSyncTimestamps() (int64, error) {
	result, err := db.Exec(`UPDATE issues SET changelog_synced_at = NULL, changelog_full_synced_at = NULL WHERE changelog_synced_at IS NOT NULL OR changelog_full_synced_at IS NOT NULL`)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

// GetIssueIDToKeyMapForKeys returns id→key mappings for the given keys, chunked
// to stay safely under SQLite's bind-variable limit.
func (db *DB) GetIssueIDToKeyMapForKeys(keys []string) (map[string]string, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	m := make(map[string]string, len(keys))
	const chunkSize = 500
	for i := 0; i < len(keys); i += chunkSize {
		end := i + chunkSize
		if end > len(keys) {
			end = len(keys)
		}
		chunk := keys[i:end]
		placeholders := make([]string, len(chunk))
		args := make([]any, len(chunk))
		for j, k := range chunk {
			placeholders[j] = "?"
			args[j] = k
		}
		query := fmt.Sprintf(
			`SELECT id, key FROM issues WHERE key IN (%s) AND id IS NOT NULL AND id != ''`,
			strings.Join(placeholders, ", "),
		)
		sqlRows, err := db.ReadDB().Query(query, args...)
		if err != nil {
			return nil, err
		}
		for sqlRows.Next() {
			var id, key string
			if sqlRows.Scan(&id, &key) == nil {
				m[id] = key
			}
		}
		if err := sqlRows.Err(); err != nil {
			sqlRows.Close()
			return nil, err
		}
		sqlRows.Close()
	}
	return m, nil
}
