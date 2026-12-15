package store

import (
	"strings"
	"testing"
)

func TestDeleteIssuesTx_RemovesAllGenerationsAndHandlesEmptyGenerations(t *testing.T) {
	db := openTestDB(t)

	// 1. Empty metrics_generation table: DeleteIssuesTx must succeed without error.
	if err := db.UpsertIssue(&Issue{ID: "1", Key: "ENG-1", Project: "ENG", Summary: "S1"}, nil); err != nil {
		t.Fatalf("UpsertIssue ENG-1: %v", err)
	}
	n, err := db.DeleteIssuesTx([]string{"ENG-1"})
	if err != nil {
		t.Fatalf("DeleteIssuesTx with empty metrics_generation: %v", err)
	}
	if n != 1 {
		t.Fatalf("deleted = %d, want 1", n)
	}

	// 2. Active (gen 2) + obsolete (gen 1) generations: deleting ENG-2 must
	// remove its rows across BOTH generations while preserving ENG-3.
	for _, iss := range []*Issue{
		{ID: "2", Key: "ENG-2", Project: "ENG", Summary: "S2"},
		{ID: "3", Key: "ENG-3", Project: "ENG", Summary: "S3"},
	} {
		if err := db.UpsertIssue(iss, nil); err != nil {
			t.Fatalf("UpsertIssue %s: %v", iss.Key, err)
		}
	}
	for _, stmt := range []string{
		`INSERT INTO metrics_generation (generation, fingerprint, built_at, issue_count) VALUES (1, 'fp1', '2025-01-01T00:00:00Z', 2)`,
		`INSERT INTO metrics_generation (generation, fingerprint, built_at, issue_count) VALUES (2, 'fp2', '2025-02-01T00:00:00Z', 2)`,
		`UPDATE metrics_active_generation SET generation = 2 WHERE id = 1`,
		`INSERT INTO fact_field_interval (generation, issue_key, project, field, seq, value, stage, entered_at) VALUES (1, 'ENG-2', 'ENG', 'status', 0, 'Open', 'todo', '2025-01-01T00:00:00Z')`,
		`INSERT INTO fact_field_interval (generation, issue_key, project, field, seq, value, stage, entered_at) VALUES (2, 'ENG-2', 'ENG', 'status', 0, 'Open', 'todo', '2025-01-01T00:00:00Z')`,
		`INSERT INTO fact_field_interval (generation, issue_key, project, field, seq, value, stage, entered_at) VALUES (2, 'ENG-3', 'ENG', 'status', 0, 'Open', 'todo', '2025-01-01T00:00:00Z')`,
		`INSERT INTO fact_issue_flow (generation, issue_key, project) VALUES (1, 'ENG-2', 'ENG')`,
		`INSERT INTO fact_issue_flow (generation, issue_key, project) VALUES (2, 'ENG-2', 'ENG')`,
		`INSERT INTO fact_issue_flow (generation, issue_key, project) VALUES (2, 'ENG-3', 'ENG')`,
		`INSERT INTO fact_issue_membership (generation, issue_key, project, dimension, seq, member_name, entered_at) VALUES (1, 'ENG-2', 'ENG', 'labels', 0, 'perf', '2025-01-01T00:00:00Z')`,
		`INSERT INTO fact_issue_membership (generation, issue_key, project, dimension, seq, member_name, entered_at) VALUES (2, 'ENG-2', 'ENG', 'labels', 0, 'perf', '2025-01-01T00:00:00Z')`,
		`INSERT INTO fact_issue_membership (generation, issue_key, project, dimension, seq, member_name, entered_at) VALUES (2, 'ENG-3', 'ENG', 'labels', 0, 'perf', '2025-01-01T00:00:00Z')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed %q: %v", stmt, err)
		}
	}

	if _, err := db.DeleteIssuesTx([]string{"ENG-2"}); err != nil {
		t.Fatalf("DeleteIssuesTx ENG-2: %v", err)
	}

	for _, tbl := range []string{"fact_field_interval", "fact_issue_flow", "fact_issue_membership"} {
		var eng2Cnt, eng3Cnt int
		if err := db.ReadDB().QueryRow(`SELECT COUNT(*) FROM ` + tbl + ` WHERE issue_key = 'ENG-2'`).Scan(&eng2Cnt); err != nil {
			t.Fatalf("count %s ENG-2: %v", tbl, err)
		}
		if err := db.ReadDB().QueryRow(`SELECT COUNT(*) FROM ` + tbl + ` WHERE issue_key = 'ENG-3'`).Scan(&eng3Cnt); err != nil {
			t.Fatalf("count %s ENG-3: %v", tbl, err)
		}
		if eng2Cnt != 0 {
			t.Errorf("%s still has %d rows for deleted ENG-2 across generations", tbl, eng2Cnt)
		}
		if eng3Cnt != 1 {
			t.Errorf("%s has %d rows for surviving ENG-3, want 1", tbl, eng3Cnt)
		}
	}
}

func TestGetIssuesSummaryByIDs_MatchesGetIssueSummaryCustomFields(t *testing.T) {
	db := openTestDB(t)
	if err := db.UpsertFieldMapping(&FieldMapping{JiraID: "customfield_20001", JiraName: "Promoted", Name: "promoted_col", Type: "text", IsCustom: true}); err != nil {
		t.Fatalf("UpsertFieldMapping promoted: %v", err)
	}
	if err := db.PromoteField("customfield_20001", "promoted_col", "TEXT"); err != nil {
		t.Fatalf("PromoteField: %v", err)
	}
	if err := db.UpsertFieldMapping(&FieldMapping{JiraID: "customfield_20002", JiraName: "Sparse", Name: "sparse_field", Type: "text", IsCustom: true}); err != nil {
		t.Fatalf("UpsertFieldMapping sparse: %v", err)
	}

	if err := db.UpsertIssue(
		&Issue{ID: "9001", Key: "ENG-9001", Project: "ENG", Summary: "Custom fields test"},
		map[string]any{
			"promoted_col":  "p-val",
			"custom_fields": `{"customfield_20002":"s-val"}`,
		},
	); err != nil {
		t.Fatalf("UpsertIssue: %v", err)
	}

	single, err := db.GetIssueSummary("ENG-9001")
	if err != nil {
		t.Fatalf("GetIssueSummary: %v", err)
	}
	batch, err := db.GetIssuesSummaryByIDs([]string{"9001"})
	if err != nil {
		t.Fatalf("GetIssuesSummaryByIDs: %v", err)
	}
	got := batch["9001"]
	if got == nil {
		t.Fatal("missing 9001 from GetIssuesSummaryByIDs")
	}
	for _, field := range []string{"promoted_col", "sparse_field"} {
		if got[field] != single[field] {
			t.Errorf("field %q: batch=%v single=%v", field, got[field], single[field])
		}
	}
	if _, hasRaw := got["custom_fields"]; hasRaw {
		t.Error("custom_fields raw JSON key must be stripped")
	}
}

func TestUsersUpsertBatchAndLookup(t *testing.T) {
	db := openTestDB(t)
	users := []User{
		{AccountID: "acc-1", DisplayName: "Alice Smith", Email: "alice@example.com"},
		{AccountID: "acc-2", DisplayName: "Bob Jones"},
	}
	if err := db.UpsertUsersBatch(t.Context(), users); err != nil {
		t.Fatalf("UpsertUsersBatch: %v", err)
	}
	name, ok, err := db.GetUserDisplayName("acc-1")
	if err != nil || !ok || name != "Alice Smith" {
		t.Fatalf("GetUserDisplayName(acc-1) = (%q, %v, %v), want (Alice Smith, true, nil)", name, ok, err)
	}
	if _, ok, err := db.GetUserDisplayName("missing"); err != nil || ok {
		t.Fatalf("GetUserDisplayName(missing) = (_, %v, %v), want (_, false, nil)", ok, err)
	}
}

func TestMigration28IndexesAndUsers(t *testing.T) {
	db := openTestDB(t)
	// Re-running Migrate on a fresh DB must be idempotent.
	if err := db.Migrate(); err != nil {
		t.Fatalf("second Migrate (fresh): %v", err)
	}

	// Simulate an upgraded v27 DB containing the 5 legacy indexes and an issue_blobs row.
	if err := db.UpsertIssue(&Issue{ID: "28", Key: "ENG-28", Project: "ENG", Summary: "S28", RawJSON: `{"accountId":"acc-blob"}`}, nil); err != nil {
		t.Fatalf("UpsertIssue: %v", err)
	}
	for _, stmt := range []string{
		`CREATE INDEX IF NOT EXISTS idx_issues_project ON issues(project)`,
		`CREATE INDEX IF NOT EXISTS idx_comments_issue ON comments(issue_key)`,
		`CREATE INDEX IF NOT EXISTS idx_changelog_issue ON changelog(issue_key)`,
		`CREATE INDEX IF NOT EXISTS idx_ffi_gen_issue ON fact_field_interval(generation, issue_key)`,
		`CREATE INDEX IF NOT EXISTS idx_fim_gen_issue ON fact_issue_membership(generation, issue_key)`,
		`DELETE FROM schema_version WHERE version >= 28`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("setup v27 %q: %v", stmt, err)
		}
	}
	if err := db.Migrate(); err != nil {
		t.Fatalf("Migrate (v27->v28 upgrade): %v", err)
	}

	hasIndex := func(name string) bool {
		var cnt int
		if err := db.ReadDB().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?`, name).Scan(&cnt); err != nil {
			t.Fatalf("query index %s: %v", name, err)
		}
		return cnt > 0
	}
	for _, dropped := range []string{
		"idx_issues_project", "idx_comments_issue", "idx_changelog_issue",
		"idx_ffi_gen_issue", "idx_fim_gen_issue",
	} {
		if hasIndex(dropped) {
			t.Errorf("redundant index %s should have been dropped by migration v28", dropped)
		}
	}
	for _, created := range []string{
		"idx_issues_priority_lower", "idx_issues_resolved", "idx_priorities_name",
		"idx_changelog_field_to_value", "idx_users_display_name",
	} {
		if !hasIndex(created) {
			t.Errorf("expected index %s from migration v28", created)
		}
	}
	// Verify idx_issues_resolved is a partial index.
	var idxSQL string
	if err := db.ReadDB().QueryRow(`SELECT sql FROM sqlite_master WHERE type='index' AND name='idx_issues_resolved'`).Scan(&idxSQL); err != nil {
		t.Fatalf("query idx_issues_resolved sql: %v", err)
	}
	if !strings.Contains(idxSQL, "WHERE resolved IS NOT NULL") {
		t.Errorf("idx_issues_resolved must be a partial index, got: %s", idxSQL)
	}
	// Verify migration v28 did not scan/backfill from issue_blobs.
	var userCnt int
	if err := db.ReadDB().QueryRow(`SELECT COUNT(*) FROM users`).Scan(&userCnt); err != nil {
		t.Fatalf("count users: %v", err)
	}
	if userCnt != 0 {
		t.Errorf("users count after v28 migration = %d, want 0 (must not scan issue_blobs)", userCnt)
	}
}

func TestUpsertIssueBundleTx_PreservesFTSAndAttachmentCount(t *testing.T) {
	db := openTestDB(t)
	b := &IssueBundle{
		Issue: &Issue{
			ID: "777", Key: "FTS-1", Project: "FTS",
			Summary: "AlphaSummaryToken", Description: "BetaDescToken",
			Labels: `["GammaLabelToken"]`, RawJSON: `{"key":"FTS-1"}`,
		},
		Comments: []*Comment{
			{ID: "c1", IssueKey: "FTS-1", Body: "DeltaCommentToken"},
			{ID: "c2", IssueKey: "FTS-1", Body: "EpsilonCommentToken"},
		},
		UpdateCommentsText: true,
		Attachments: []*Attachment{
			{ID: 1, IssueKey: "FTS-1", Filename: "a.txt"},
			{ID: 2, IssueKey: "FTS-1", Filename: "b.txt"},
		},
		UpdateAttachments: true,
	}
	if err := db.UpsertIssueBundleTx([]*IssueBundle{b}); err != nil {
		t.Fatalf("UpsertIssueBundleTx: %v", err)
	}
	for _, tok := range []string{"AlphaSummaryToken", "BetaDescToken", "GammaLabelToken", "DeltaCommentToken", "EpsilonCommentToken"} {
		var key string
		if err := db.ReadDB().QueryRow(`SELECT key FROM issues_fts WHERE issues_fts MATCH ?`, tok).Scan(&key); err != nil || key != "FTS-1" {
			t.Errorf("FTS5 match %q = (%q, %v), want (FTS-1, nil)", tok, key, err)
		}
	}
	var attCount int
	if err := db.ReadDB().QueryRow(`SELECT attachment_count FROM issues WHERE key = 'FTS-1'`).Scan(&attCount); err != nil || attCount != 2 {
		t.Errorf("attachment_count = (%d, %v), want (2, nil)", attCount, err)
	}
}

func TestAllFieldMappings_CachesAndInvalidates(t *testing.T) {
	db := openTestDB(t)
	if err := db.UpsertFieldMapping(&FieldMapping{
		JiraID: "customfield_1", JiraName: "Team", Name: "team", Type: "string", IsCustom: true,
	}); err != nil {
		t.Fatalf("UpsertFieldMapping: %v", err)
	}

	first, err := db.AllFieldMappings()
	if err != nil {
		t.Fatalf("AllFieldMappings(1): %v", err)
	}
	if len(first) == 0 {
		t.Fatalf("expected non-empty field mappings")
	}
	// Mutating the returned slice/struct must not corrupt the cache.
	first[0].Name = "mutated_name"

	second, err := db.AllFieldMappings()
	if err != nil {
		t.Fatalf("AllFieldMappings(2): %v", err)
	}
	if second[0].Name == "mutated_name" {
		t.Fatalf("AllFieldMappings returned aliased cached struct")
	}

	// Mutating via MarkFieldAsColumn must invalidate the cache.
	if err := db.MarkFieldAsColumn("customfield_1"); err != nil {
		t.Fatalf("MarkFieldAsColumn: %v", err)
	}
	third, err := db.AllFieldMappings()
	if err != nil {
		t.Fatalf("AllFieldMappings(3): %v", err)
	}
	var found bool
	for _, f := range third {
		if f.JiraID == "customfield_1" {
			found = true
			if !f.IsColumn {
				t.Errorf("expected IsColumn=true after MarkFieldAsColumn")
			}
		}
	}
	if !found {
		t.Errorf("customfield_1 missing after invalidation")
	}
}

func TestUpsertIssueBundleTx_DiffsChildRowsWithoutChurn(t *testing.T) {
	db := openTestDB(t)
	mkBundle := func(links []IssueLink, atts []*Attachment) *IssueBundle {
		return &IssueBundle{
			Issue: &Issue{
				ID: "888", Key: "DIFF-1", Project: "DIFF",
				Summary: "Diff test", RawJSON: `{"key":"DIFF-1"}`,
			},
			Comments: []*Comment{
				{ID: "c1", IssueKey: "DIFF-1", Author: "Alice", Body: "hello", Created: "2026-01-01T00:00:00Z", Updated: "2026-01-01T00:00:00Z"},
			},
			UpdateCommentsText: true,
			Links:              links,
			UpdateLinks:        true,
			Attachments:        atts,
			UpdateAttachments:  true,
		}
	}

	initial := mkBundle(
		[]IssueLink{
			{ID: "l1", IssueKey: "DIFF-1", LinkType: "Blocks", Direction: "outward", LinkedKey: "DIFF-2"},
			{ID: "l2", IssueKey: "DIFF-1", LinkType: "Relates", Direction: "inward", LinkedKey: "DIFF-3"},
		},
		[]*Attachment{
			{ID: 10, IssueKey: "DIFF-1", Filename: "a.txt", Size: 10},
			{ID: 11, IssueKey: "DIFF-1", Filename: "b.txt", Size: 20},
		},
	)
	if err := db.UpsertIssueBundleTx([]*IssueBundle{initial}); err != nil {
		t.Fatalf("initial UpsertIssueBundleTx: %v", err)
	}

	// Capture rowids and synced_at before unchanged re-upsert.
	var origAttSyncedAt string
	if err := db.ReadDB().QueryRow(`SELECT synced_at FROM attachments WHERE id = 10`).Scan(&origAttSyncedAt); err != nil {
		t.Fatalf("read attachment synced_at: %v", err)
	}

	// Re-upsert identical bundle: unchanged rows must not be deleted/rewritten.
	if err := db.UpsertIssueBundleTx([]*IssueBundle{initial}); err != nil {
		t.Fatalf("repeat UpsertIssueBundleTx: %v", err)
	}
	var afterAttSyncedAt string
	if err := db.ReadDB().QueryRow(`SELECT synced_at FROM attachments WHERE id = 10`).Scan(&afterAttSyncedAt); err != nil {
		t.Fatalf("read attachment synced_at after repeat: %v", err)
	}
	if afterAttSyncedAt != origAttSyncedAt {
		t.Errorf("unchanged attachment was rewritten: synced_at %q -> %q", origAttSyncedAt, afterAttSyncedAt)
	}

	// Remove l2 and attachment 11, keep l1 and attachment 10.
	updated := mkBundle(
		[]IssueLink{
			{ID: "l1", IssueKey: "DIFF-1", LinkType: "Blocks", Direction: "outward", LinkedKey: "DIFF-2"},
		},
		[]*Attachment{
			{ID: 10, IssueKey: "DIFF-1", Filename: "a.txt", Size: 10},
		},
	)
	if err := db.UpsertIssueBundleTx([]*IssueBundle{updated}); err != nil {
		t.Fatalf("updated UpsertIssueBundleTx: %v", err)
	}
	var linkCnt, attCnt int
	_ = db.ReadDB().QueryRow(`SELECT COUNT(*) FROM issue_links WHERE issue_key = 'DIFF-1'`).Scan(&linkCnt)
	_ = db.ReadDB().QueryRow(`SELECT COUNT(*) FROM attachments WHERE issue_key = 'DIFF-1'`).Scan(&attCnt)
	if linkCnt != 1 || attCnt != 1 {
		t.Errorf("after removal: links=%d, attachments=%d; want 1, 1", linkCnt, attCnt)
	}
}

func TestSchemaV29_TimeRangeIndexesExist(t *testing.T) {
	db := openTestDB(t)
	for _, idx := range []string{"idx_comments_created_id", "idx_changelog_changed_at_id"} {
		var name string
		err := db.ReadDB().QueryRow(`SELECT name FROM sqlite_master WHERE type = 'index' AND name = ?`, idx).Scan(&name)
		if err != nil || name != idx {
			t.Errorf("expected index %q to exist, got (%q, %v)", idx, name, err)
		}
	}
}
