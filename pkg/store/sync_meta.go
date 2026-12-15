package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// SyncMeta holds sync metadata for a project.
type SyncMeta struct {
	Project          string
	LastSyncTime     sql.NullString
	LastFullSync     sql.NullString
	IssuesTotal      sql.NullInt64
	IssuesSynced     sql.NullInt64
	LastSyncDuration sql.NullFloat64
	LastSyncError    sql.NullString
	LastIssueUpdated sql.NullString
}

// GetSyncMeta retrieves sync metadata for a project. Returns zero value if not found.
func (db *DB) GetSyncMeta(project string) (*SyncMeta, error) {
	m := &SyncMeta{Project: project}
	err := db.ReadDB().QueryRow(
		`SELECT project, last_sync_time, last_full_sync, issues_total, issues_synced, last_sync_duration, last_sync_error, last_issue_updated
		 FROM sync_metadata WHERE project = ?`,
		project,
	).Scan(&m.Project, &m.LastSyncTime, &m.LastFullSync, &m.IssuesTotal, &m.IssuesSynced, &m.LastSyncDuration, &m.LastSyncError, &m.LastIssueUpdated)
	if err == sql.ErrNoRows {
		return m, nil
	}
	return m, err
}

// UpdateSyncMeta upserts sync metadata for a project.
// hwm is the RFC3339 timestamp of the most recently updated issue seen in this sync run (empty to leave unchanged).
//
// last_issue_updated only ever moves forward: it is set to max(existing, hwm).
// A partial/interrupted sync must never drag the high-water mark backward — that
// would re-open an already-covered window and, worse, strand freshly-updated
// issues below a lowered mark. Timestamps are stored as RFC3339 UTC (see
// sync.normalizeDate), so lexicographic max() is chronological.
func (db *DB) UpdateSyncMeta(project string, duration float64, total, synced int, syncErr, hwm string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	var errVal interface{}
	if syncErr != "" {
		errVal = syncErr
	}
	var hwmVal interface{}
	if hwm != "" {
		hwmVal = hwm
	}
	_, err := db.Exec(upsertSyncMetaSQL, project, now, total, synced, duration, errVal, hwmVal)
	return err
}

const upsertSyncMetaSQL = `
	INSERT INTO sync_metadata (project, last_sync_time, issues_total, issues_synced, last_sync_duration, last_sync_error, last_issue_updated)
	VALUES (?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(project) DO UPDATE SET
		last_sync_time = excluded.last_sync_time,
		issues_total = excluded.issues_total,
		issues_synced = excluded.issues_synced,
		last_sync_duration = excluded.last_sync_duration,
		last_sync_error = excluded.last_sync_error,
		last_issue_updated = CASE
			WHEN excluded.last_issue_updated IS NULL THEN last_issue_updated
			WHEN last_issue_updated IS NULL THEN excluded.last_issue_updated
			ELSE max(last_issue_updated, excluded.last_issue_updated)
		END`

// SyncMetaUpdate holds parameters for a single project row in UpdateSyncMetaBatch.
type SyncMetaUpdate struct {
	Project  string
	Duration float64
	Total    int
	Synced   int
	SyncErr  string
	HWM      string
}

// UpdateSyncMetaBatch upserts multiple sync_metadata rows in a single transaction.
func (db *DB) UpdateSyncMetaBatch(updates []SyncMetaUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin sync_metadata batch tx: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(upsertSyncMetaSQL)
	if err != nil {
		return fmt.Errorf("prepare sync_metadata batch stmt: %w", err)
	}
	defer stmt.Close()

	now := time.Now().UTC().Format(time.RFC3339)
	for _, u := range updates {
		var errVal interface{}
		if u.SyncErr != "" {
			errVal = u.SyncErr
		}
		var hwmVal interface{}
		if u.HWM != "" {
			hwmVal = u.HWM
		}
		if _, err := stmt.Exec(u.Project, now, u.Total, u.Synced, u.Duration, errVal, hwmVal); err != nil {
			return fmt.Errorf("upsert sync_metadata %s: %w", u.Project, err)
		}
	}
	return tx.Commit()
}

// UpdateFullSyncMeta records the last full sync time.
func (db *DB) UpdateFullSyncMeta(project string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := db.Exec(`
		INSERT INTO sync_metadata (project, last_full_sync)
		VALUES (?, ?)
		ON CONFLICT(project) DO UPDATE SET last_full_sync = excluded.last_full_sync`,
		project, now,
	)
	return err
}

// GetLastReconcile returns the RFC3339 timestamp of the last reconcile pass for
// a source, or "" if it has never been reconciled.
func (db *DB) GetLastReconcile(source string) (string, error) {
	var ts sql.NullString
	err := db.ReadDB().QueryRow(`SELECT last_reconcile FROM sync_metadata WHERE project = ?`, source).Scan(&ts)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return ts.String, nil
}

// UpdateReconcileMeta records that a reconcile pass just completed for a source.
func (db *DB) UpdateReconcileMeta(source string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := db.Exec(`
		INSERT INTO sync_metadata (project, last_reconcile)
		VALUES (?, ?)
		ON CONFLICT(project) DO UPDATE SET last_reconcile = excluded.last_reconcile`,
		source, now,
	)
	return err
}

// GetResumeCursor returns the stored resume cursor for a sync source (empty if none).
func (db *DB) GetResumeCursor(source string) (string, error) {
	var cursor sql.NullString
	err := db.ReadDB().QueryRow(`SELECT resume_cursor FROM sync_metadata WHERE project = ?`, source).Scan(&cursor)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return cursor.String, nil
}

// SetResumeCursor stores a resume cursor for a sync source.
func (db *DB) SetResumeCursor(source, cursor string) error {
	_, err := db.Exec(`
		INSERT INTO sync_metadata (project, resume_cursor)
		VALUES (?, ?)
		ON CONFLICT(project) DO UPDATE SET resume_cursor = excluded.resume_cursor`,
		source, cursor,
	)
	return err
}

// ClearResumeCursor removes the resume cursor for a sync source.
func (db *DB) ClearResumeCursor(source string) error {
	_, err := db.Exec(`UPDATE sync_metadata SET resume_cursor = NULL WHERE project = ?`, source)
	return err
}

// IssueCountByProject returns a map of Jira project key → issue count.
func (db *DB) IssueCountByProject() (map[string]int, error) {
	rows, err := db.ReadDB().Query(`SELECT project, COUNT(*) FROM issues GROUP BY project`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := make(map[string]int)
	for rows.Next() {
		var proj string
		var n int
		if err := rows.Scan(&proj, &n); err != nil {
			return nil, err
		}
		counts[proj] = n
	}
	return counts, rows.Err()
}

// TotalIssueCount returns the total number of issues in the database.
func (db *DB) TotalIssueCount() (int, error) {
	var n int
	err := db.ReadDB().QueryRow(`SELECT COUNT(*) FROM issues`).Scan(&n)
	return n, err
}

// AllSyncMeta returns sync metadata for all projects.
func (db *DB) AllSyncMeta() ([]*SyncMeta, error) {
	rows, err := db.ReadDB().Query(
		`SELECT project, last_sync_time, last_full_sync, issues_total, issues_synced, last_sync_duration, last_sync_error, last_issue_updated
		 FROM sync_metadata ORDER BY project`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var metas []*SyncMeta
	for rows.Next() {
		m := &SyncMeta{}
		if err := rows.Scan(&m.Project, &m.LastSyncTime, &m.LastFullSync, &m.IssuesTotal, &m.IssuesSynced, &m.LastSyncDuration, &m.LastSyncError, &m.LastIssueUpdated); err != nil {
			return nil, err
		}
		metas = append(metas, m)
	}
	return metas, rows.Err()
}

// DeleteSyncMetadata removes sync_metadata rows for the given source names,
// returning the number of rows deleted. Names not present are ignored.
func (db *DB) DeleteSyncMetadata(sources []string) (int64, error) {
	if len(sources) == 0 {
		return 0, nil
	}
	placeholders := make([]string, len(sources))
	args := make([]any, len(sources))
	for i, s := range sources {
		placeholders[i] = "?"
		args[i] = s
	}
	res, err := db.Exec(
		`DELETE FROM sync_metadata WHERE project IN (`+strings.Join(placeholders, ",")+`)`,
		args...,
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteIssuesTx atomically deletes the given issue keys and all associated
// child and metrics-fact rows inside a single transaction, chunked in batches
// of 200 to stay well under SQLite's bind-variable limit. Returns the number
// of rows removed from issues.
func (db *DB) DeleteIssuesTx(keys []string) (int64, error) {
	if len(keys) == 0 {
		return 0, nil
	}

	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	const chunkSize = 200
	var totalDeleted int64

	childTables := []string{
		"changelog",
		"comments",
		"issue_links",
		"dev_links",
		"attachments",
		"issue_blobs",
		"pending_changes",
	}
	factTables := []string{
		"fact_field_interval",
		"fact_issue_flow",
		"fact_issue_membership",
	}

	// Load existing metrics_generation IDs once so fact-table deletes use
	// WHERE generation IN (...) AND issue_key IN (...) and hit the (generation, issue_key) PKs.
	var genArgs []any
	var genPlaceholders []string
	genRows, err := tx.Query(`SELECT generation FROM metrics_generation`)
	if err != nil {
		return 0, err
	}
	for genRows.Next() {
		var g int64
		if err := genRows.Scan(&g); err != nil {
			genRows.Close()
			return 0, err
		}
		genArgs = append(genArgs, g)
		genPlaceholders = append(genPlaceholders, "?")
	}
	if err := genRows.Err(); err != nil {
		genRows.Close()
		return 0, err
	}
	genRows.Close()
	genIn := strings.Join(genPlaceholders, ",")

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
		in := strings.Join(placeholders, ",")

		// Remove retired-key aliases matching either the key itself or the
		// stable Jira numeric id of any issue being deleted (must run before
		// DELETE FROM issues).
		aliasArgs := make([]any, 0, len(chunk)*2)
		aliasArgs = append(aliasArgs, args...)
		aliasArgs = append(aliasArgs, args...)
		if _, err := tx.Exec(
			`DELETE FROM issue_key_alias WHERE old_key IN (`+in+`) OR id IN (SELECT id FROM issues WHERE key IN (`+in+`) AND id IS NOT NULL AND id <> '')`,
			aliasArgs...,
		); err != nil {
			return 0, err
		}

		for _, table := range childTables {
			if _, err := tx.Exec(`DELETE FROM `+table+` WHERE issue_key IN (`+in+`)`, args...); err != nil {
				return 0, err
			}
		}
		if len(genArgs) > 0 {
			factArgs := make([]any, 0, len(genArgs)+len(args))
			factArgs = append(factArgs, genArgs...)
			factArgs = append(factArgs, args...)
			for _, table := range factTables {
				if _, err := tx.Exec(`DELETE FROM `+table+` WHERE generation IN (`+genIn+`) AND issue_key IN (`+in+`)`, factArgs...); err != nil {
					return 0, err
				}
			}
		} else {
			for _, table := range factTables {
				if _, err := tx.Exec(`DELETE FROM `+table+` WHERE issue_key IN (`+in+`)`, args...); err != nil {
					return 0, err
				}
			}
		}
		res, err := tx.Exec(`DELETE FROM issues WHERE key IN (`+in+`)`, args...)
		if err != nil {
			return 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		totalDeleted += n
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return totalDeleted, nil
}

// PruneProjects deletes all issues and associated child/metrics rows for the
// given Jira project keys in a single transaction, returning the number of
// issues removed. The issues_fts index is maintained by the delete trigger.
func (db *DB) PruneProjects(projects []string) (int64, error) {
	if len(projects) == 0 {
		return 0, nil
	}
	placeholders := make([]string, len(projects))
	args := make([]any, len(projects))
	for i, p := range projects {
		placeholders[i] = "?"
		args[i] = p
	}
	in := strings.Join(placeholders, ",")

	rows, err := db.ReadDB().Query(`SELECT key FROM issues WHERE project IN (`+in+`)`, args...)
	if err != nil {
		return 0, err
	}
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return 0, err
		}
		keys = append(keys, k)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()

	return db.DeleteIssuesTx(keys)
}
