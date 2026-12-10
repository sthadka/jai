package store

import (
	"path/filepath"
	"strings"
	"testing"
)

func explainPlan(t *testing.T, db *DB, query string) string {
	t.Helper()
	rows, err := db.ReadDB().Query("EXPLAIN QUERY PLAN " + query)
	if err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN %q: %v", query, err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatalf("scan plan: %v", err)
		}
		lines = append(lines, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows.Err: %v", err)
	}
	return strings.Join(lines, "\n")
}

// TestExplainQueryPlanHotPaths guards index utilization on core SQLite queries
// against a freshly migrated schema.
func TestExplainQueryPlanHotPaths(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "eqp.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	cases := []struct {
		name        string
		query       string
		wantContain string
		forbid      string
	}{
		{
			name:        "issues lookup by key PK",
			query:       `SELECT key, summary FROM issues WHERE key = 'ENG-1'`,
			wantContain: "SEARCH issues USING INDEX sqlite_autoindex_issues_1",
		},
		{
			name:        "issues lookup by stable numeric id",
			query:       `SELECT key FROM issues WHERE id = '10001'`,
			wantContain: "SEARCH issues USING INDEX idx_issues_id",
		},
		{
			name:        "JQL project lower ordered by updated DESC",
			query:       `SELECT key FROM issues WHERE LOWER(project) = 'eng' ORDER BY updated DESC`,
			wantContain: "SEARCH issues USING INDEX idx_issues_project_lower_updated",
			forbid:      "USE TEMP B-TREE FOR ORDER BY",
		},
		{
			name:        "JQL assignee lower ordered by updated DESC",
			query:       `SELECT key FROM issues WHERE LOWER(assignee) = 'jane' ORDER BY updated DESC`,
			wantContain: "SEARCH issues USING INDEX idx_issues_assignee_lower_updated",
			forbid:      "USE TEMP B-TREE FOR ORDER BY",
		},
		{
			name:        "per-issue changelog timeline ordered DESC",
			query:       `SELECT id, changed_at FROM changelog WHERE issue_key = 'ENG-1' ORDER BY changed_at DESC, id DESC`,
			wantContain: "SEARCH changelog USING COVERING INDEX idx_changelog_issue_time_desc",
			forbid:      "USE TEMP B-TREE FOR ORDER BY",
		},
		{
			name:        "per-issue comments ordered DESC",
			query:       `SELECT id, created FROM comments WHERE issue_key = 'ENG-1' ORDER BY created DESC, id DESC`,
			wantContain: "SEARCH comments USING COVERING INDEX idx_comments_issue_created_desc",
			forbid:      "USE TEMP B-TREE FOR ORDER BY",
		},
		{
			name:        "fact_field_interval generation + issue_key PK seek",
			query:       `DELETE FROM fact_field_interval WHERE generation IN (1) AND issue_key IN ('ENG-1', 'ENG-2')`,
			wantContain: "SEARCH fact_field_interval USING",
			forbid:      "SCAN fact_field_interval",
		},
		{
			name:        "JQL priority lower ordered by updated DESC (v28)",
			query:       `SELECT key FROM issues WHERE LOWER(priority) = 'high' ORDER BY updated DESC`,
			wantContain: "SEARCH issues USING INDEX idx_issues_priority_lower",
			forbid:      "USE TEMP B-TREE FOR ORDER BY",
		},
		{
			name:        "JQL ORDER BY priority rank covering index (v28)",
			query:       `SELECT MIN(p.rank) FROM priorities p WHERE p.name = 'High'`,
			wantContain: "SEARCH p USING COVERING INDEX idx_priorities_name",
		},
		{
			name:        "users table PK lookup (v28)",
			query:       `SELECT display_name FROM users WHERE account_id = '5f8a1234'`,
			wantContain: "SEARCH users USING INDEX sqlite_autoindex_users_1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan := explainPlan(t, db, tc.query)
			if tc.wantContain != "" && !strings.Contains(plan, tc.wantContain) {
				t.Errorf("plan missing %q:\n%s", tc.wantContain, plan)
			}
			if tc.forbid != "" && strings.Contains(plan, tc.forbid) {
				t.Errorf("plan contains forbidden %q:\n%s", tc.forbid, plan)
			}
		})
	}
}
