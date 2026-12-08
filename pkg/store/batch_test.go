package store

import (
	"context"
	"fmt"
	"testing"

	sqlite3 "github.com/mattn/go-sqlite3"
)

// withCommitCounter attaches a SQLite commit hook to the single writer
// connection of db and returns a function that reads the total commits observed
// during fn.
func countCommits(t *testing.T, db *DB, fn func()) int {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("db.Conn: %v", err)
	}
	var commits int
	if err := conn.Raw(func(driverConn any) error {
		sc, ok := driverConn.(*sqlite3.SQLiteConn)
		if !ok {
			return fmt.Errorf("unexpected driver conn %T", driverConn)
		}
		sc.RegisterCommitHook(func() int {
			commits++
			return 0
		})
		return nil
	}); err != nil {
		conn.Close()
		t.Fatalf("RegisterCommitHook: %v", err)
	}
	// Release conn back to the 1-conn writer pool so db.BeginTx reuses the hooked connection.
	conn.Close()

	defer func() {
		c2, err := db.Conn(ctx)
		if err != nil {
			return
		}
		_ = c2.Raw(func(driverConn any) error {
			if sc, ok := driverConn.(*sqlite3.SQLiteConn); ok {
				sc.RegisterCommitHook(nil)
			}
			return nil
		})
		c2.Close()
	}()

	fn()
	return commits
}

func TestUpsertSprintsBatch(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.UpsertBoard(10, "Scrum Board", "scrum", "ENG"); err != nil {
		t.Fatalf("UpsertBoard: %v", err)
	}

	sprints := make([]Sprint, 50)
	for i := range sprints {
		sprints[i] = Sprint{
			ID:        100 + i,
			BoardID:   10,
			Name:      fmt.Sprintf("Sprint %d", i+1),
			State:     "closed",
			StartDate: "2026-01-01T00:00:00Z",
			EndDate:   "2026-01-14T00:00:00Z",
			Goal:      fmt.Sprintf("Goal %d", i+1),
		}
	}

	commits := countCommits(t, db, func() {
		if err := db.UpsertSprintsBatch(ctx, sprints); err != nil {
			t.Fatalf("UpsertSprintsBatch: %v", err)
		}
	})
	if commits != 1 {
		t.Fatalf("UpsertSprintsBatch(50) committed %d transactions, want 1", commits)
	}

	var count int
	if err := db.ReadDB().QueryRow(`SELECT COUNT(*) FROM sprints WHERE board_id = 10`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 50 {
		t.Fatalf("sprint count = %d, want 50", count)
	}

	// Re-upsert with updated fields: must be idempotent (ON CONFLICT(id) DO UPDATE).
	sprints[0].Name = "Sprint 1 Renamed"
	sprints[0].State = "active"
	sprints[0].Goal = "Updated Goal"
	if err := db.UpsertSprintsBatch(ctx, sprints[:5]); err != nil {
		t.Fatalf("UpsertSprintsBatch update: %v", err)
	}

	if err := db.ReadDB().QueryRow(`SELECT COUNT(*) FROM sprints WHERE board_id = 10`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 50 {
		t.Fatalf("sprint count after conflict update = %d, want 50", count)
	}

	var name, state, goal string
	if err := db.ReadDB().QueryRow(`SELECT name, state, goal FROM sprints WHERE id = 100`).Scan(&name, &state, &goal); err != nil {
		t.Fatal(err)
	}
	if name != "Sprint 1 Renamed" || state != "active" || goal != "Updated Goal" {
		t.Errorf("updated sprint = (%q, %q, %q), want (Sprint 1 Renamed, active, Updated Goal)", name, state, goal)
	}
}

func TestUpsertBoardsBatchAndUpdateIssuesSprintInfoBatch(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	boards := []Board{
		{ID: 1, Name: "Board A", Type: "scrum", ProjectKey: "ENG"},
		{ID: 2, Name: "Board B", Type: "kanban", ProjectKey: "ENG"},
	}
	commits := countCommits(t, db, func() {
		if err := db.UpsertBoardsBatch(ctx, boards); err != nil {
			t.Fatalf("UpsertBoardsBatch: %v", err)
		}
	})
	if commits != 1 {
		t.Fatalf("UpsertBoardsBatch committed %d transactions, want 1", commits)
	}

	for _, key := range []string{"ENG-1", "ENG-2", "ENG-3"} {
		if err := db.UpsertIssue(&Issue{Key: key, Project: "ENG", Summary: key, RawJSON: "{}"}, nil); err != nil {
			t.Fatal(err)
		}
	}

	commits = countCommits(t, db, func() {
		if err := db.UpdateIssuesSprintInfoBatch(ctx, 42, "Sprint 42", []string{"ENG-1", "ENG-2", "ENG-MISSING"}); err != nil {
			t.Fatalf("UpdateIssuesSprintInfoBatch: %v", err)
		}
	})
	if commits != 1 {
		t.Fatalf("UpdateIssuesSprintInfoBatch committed %d transactions, want 1", commits)
	}

	var sid int
	var sname string
	if err := db.ReadDB().QueryRow(`SELECT sprint_id, sprint_name FROM issues WHERE key = 'ENG-2'`).Scan(&sid, &sname); err != nil {
		t.Fatal(err)
	}
	if sid != 42 || sname != "Sprint 42" {
		t.Errorf("ENG-2 sprint = (%d, %q), want (42, Sprint 42)", sid, sname)
	}
}

func TestUpsertComment_PreservesRowID(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.UpsertIssue(&Issue{Key: "ENG-1", Project: "ENG", Summary: "s", RawJSON: "{}"}, nil); err != nil {
		t.Fatal(err)
	}

	orig := &Comment{
		ID:          "c-1",
		IssueKey:    "ENG-1",
		Author:      "Alice",
		AuthorEmail: "alice@example.com",
		Body:        "initial body",
		Created:     "2026-01-01T00:00:00Z",
		Updated:     "2026-01-01T00:00:00Z",
	}
	if err := db.UpsertComment(orig); err != nil {
		t.Fatalf("UpsertComment insert: %v", err)
	}

	var initialRowID int64
	if err := db.ReadDB().QueryRow(`SELECT rowid FROM comments WHERE id = 'c-1'`).Scan(&initialRowID); err != nil {
		t.Fatal(err)
	}

	// 1. Update via UpsertComment
	upd1 := *orig
	upd1.Body = "updated via UpsertComment"
	upd1.Updated = "2026-01-02T00:00:00Z"
	if err := db.UpsertComment(&upd1); err != nil {
		t.Fatalf("UpsertComment update: %v", err)
	}
	assertCommentRowIDAndBody(t, db, "c-1", initialRowID, "updated via UpsertComment")

	// 2. Update via UpsertCommentsBatch (plus new comment in 1 tx)
	upd2 := *orig
	upd2.Body = "updated via UpsertCommentsBatch"
	upd2.Author = "Alice B."
	commits := countCommits(t, db, func() {
		if err := db.UpsertCommentsBatch(ctx, []*Comment{
			&upd2,
			{ID: "c-2", IssueKey: "ENG-1", Author: "Bob", Body: "second", Created: "2026-01-02T00:00:00Z"},
		}); err != nil {
			t.Fatalf("UpsertCommentsBatch: %v", err)
		}
	})
	if commits != 1 {
		t.Fatalf("UpsertCommentsBatch committed %d transactions, want 1", commits)
	}
	assertCommentRowIDAndBody(t, db, "c-1", initialRowID, "updated via UpsertCommentsBatch")

	// 3. Update via UpsertIssueBundleTx
	upd3 := *orig
	upd3.Body = "updated via UpsertIssueBundleTx"
	if err := db.UpsertIssueBundleTx([]*IssueBundle{{
		Issue:    &Issue{Key: "ENG-1", Project: "ENG", Summary: "s", RawJSON: "{}"},
		Comments: []*Comment{&upd3},
	}}); err != nil {
		t.Fatalf("UpsertIssueBundleTx: %v", err)
	}
	assertCommentRowIDAndBody(t, db, "c-1", initialRowID, "updated via UpsertIssueBundleTx")
}

func assertCommentRowIDAndBody(t *testing.T, db *DB, id string, wantRowID int64, wantBody string) {
	t.Helper()
	var rowID int64
	var body string
	if err := db.ReadDB().QueryRow(`SELECT rowid, body FROM comments WHERE id = ?`, id).Scan(&rowID, &body); err != nil {
		t.Fatalf("select comment %s: %v", id, err)
	}
	if rowID != wantRowID {
		t.Errorf("comment %s rowid changed: got %d, want %d (DELETE+INSERT instead of ON CONFLICT DO UPDATE)", id, rowID, wantRowID)
	}
	if body != wantBody {
		t.Errorf("comment %s body = %q, want %q", id, body, wantBody)
	}
}

func TestInsertChangelogBatch_MultiRowBoundaries(t *testing.T) {
	for _, n := range []int{0, 1, changelogBatchRows - 1, changelogBatchRows, changelogBatchRows + 1, changelogBatchRows*2 + 5} {
		t.Run(fmt.Sprintf("n=%d", n), func(t *testing.T) {
			db := openTestDB(t)
			entries := make([]*ChangelogEntry, n)
			for i := range n {
				entries[i] = &ChangelogEntry{
					ID:         fmt.Sprintf("cl-%d", i),
					IssueKey:   "ENG-1",
					Author:     "Alice",
					Field:      "status",
					FromString: "Open",
					ToString:   "In Progress",
					ChangedAt:  "2026-01-01T00:00:00Z",
				}
			}

			commits := countCommits(t, db, func() {
				if err := db.InsertChangelogBatch(entries); err != nil {
					t.Fatalf("InsertChangelogBatch(%d): %v", n, err)
				}
			})
			wantCommits := 1
			if n == 0 {
				wantCommits = 0
			}
			if commits != wantCommits {
				t.Fatalf("InsertChangelogBatch(%d) commits = %d, want %d", n, commits, wantCommits)
			}

			// Re-insert same entries to verify INSERT OR IGNORE idempotency.
			if err := db.InsertChangelogBatch(entries); err != nil {
				t.Fatalf("InsertChangelogBatch duplicate(%d): %v", n, err)
			}

			var count int
			if err := db.ReadDB().QueryRow(`SELECT COUNT(*) FROM changelog`).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != n {
				t.Fatalf("changelog count = %d, want %d", count, n)
			}
		})
	}
}

func TestUpsertFieldMappingsProjectsAndDevLinksBatch(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	// Field mappings batch
	mappings := []*FieldMapping{
		{JiraID: "customfield_1001", JiraName: "Team", Name: "team", Type: "option", IsCustom: true},
		{JiraID: "customfield_1002", JiraName: "Epic Link", Name: "epic_link", Type: "text", IsCustom: true},
	}
	commits := countCommits(t, db, func() {
		if err := db.UpsertFieldMappingsBatch(ctx, mappings); err != nil {
			t.Fatalf("UpsertFieldMappingsBatch: %v", err)
		}
	})
	if commits != 1 {
		t.Fatalf("UpsertFieldMappingsBatch committed %d transactions, want 1", commits)
	}

	// Projects batch
	projects := []Project{
		{Key: "ENG", Name: "Engineering"},
		{Key: "OPS", Name: "Operations"},
	}
	commits = countCommits(t, db, func() {
		if err := db.UpsertProjectsBatch(ctx, projects); err != nil {
			t.Fatalf("UpsertProjectsBatch: %v", err)
		}
	})
	if commits != 1 {
		t.Fatalf("UpsertProjectsBatch committed %d transactions, want 1", commits)
	}
	if got := db.GetProjectName("ENG"); got != "Engineering" {
		t.Errorf("GetProjectName(ENG) = %q, want Engineering", got)
	}

	// DevLinks batch
	for _, k := range []string{"ENG-1", "ENG-2"} {
		if err := db.UpsertIssue(&Issue{Key: k, Project: "ENG", Summary: k, RawJSON: "{}"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	devItems := []DevLinksBatchItem{
		{IssueKey: "ENG-1", Links: []*DevLink{{IssueKey: "ENG-1", Type: "pullrequest", URL: "https://example.com/1", Title: "PR 1", Status: "OPEN"}}},
		{IssueKey: "ENG-2", Links: []*DevLink{{IssueKey: "ENG-2", Type: "branch", Title: "feat/x"}}},
	}
	commits = countCommits(t, db, func() {
		if err := db.UpsertDevLinksBatch(ctx, devItems); err != nil {
			t.Fatalf("UpsertDevLinksBatch: %v", err)
		}
	})
	if commits != 1 {
		t.Fatalf("UpsertDevLinksBatch committed %d transactions, want 1", commits)
	}
	var prCount, hasOpen int
	if err := db.ReadDB().QueryRow(`SELECT pr_count, has_open_pr FROM issues WHERE key = 'ENG-1'`).Scan(&prCount, &hasOpen); err != nil {
		t.Fatal(err)
	}
	if prCount != 1 || hasOpen != 1 {
		t.Errorf("ENG-1 dev link rollup = (%d, %d), want (1, 1)", prCount, hasOpen)
	}
}
