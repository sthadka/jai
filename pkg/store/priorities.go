package store

// Priority is a row in the priorities table: Jira's instance-wide priority
// list, with Rank reflecting Jira's configured order (fetched from
// /rest/api/3/priority, which serves the list in rank order).
type Priority struct {
	JiraID      string
	Name        string
	Rank        int
	StatusColor string
}

// ReplacePriorities atomically replaces the priorities table contents with the
// given list. Called once per sync from the Jira priority API, so admin
// reorders and renames land on the next sync and deleted priorities are
// dropped.
func (db *DB) ReplacePriorities(ps []*Priority) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM priorities`); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO priorities (jira_id, name, rank, status_color) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, p := range ps {
		if _, err := stmt.Exec(p.JiraID, p.Name, p.Rank, p.StatusColor); err != nil {
			return err
		}
	}
	return tx.Commit()
}
