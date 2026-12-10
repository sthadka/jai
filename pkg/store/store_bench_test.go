package store

import (
	"fmt"
	"path/filepath"
	"strconv"
	"testing"
)

func openBenchDB(b *testing.B) *DB {
	b.Helper()
	db, err := Open(filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatalf("Open: %v", err)
	}
	b.Cleanup(func() { _ = db.Close() })
	return db
}

func makeBenchBundles(n int) []*IssueBundle {
	bundles := make([]*IssueBundle, n)
	for i := range n {
		key := fmt.Sprintf("ENG-%d", i+1)
		bundles[i] = &IssueBundle{
			Issue: &Issue{
				ID:             strconv.Itoa(100000 + i),
				Key:            key,
				Project:        "ENG",
				Type:           "Story",
				Summary:        "Benchmark issue " + key,
				Description:    "Synthetic description for benchmark testing.",
				Status:         "In Progress",
				StatusCategory: "In Progress",
				Priority:       "High",
				Assignee:       "Jane Doe",
				Created:        "2025-01-01T00:00:00Z",
				Updated:        "2025-02-01T00:00:00Z",
				Labels:         `["perf","bench"]`,
				RawJSON:        `{"id":"` + strconv.Itoa(100000+i) + `","key":"` + key + `"}`,
			},
			Extra: map[string]any{
				"custom_fields": `{"customfield_10100":"alpha","customfield_10101":"beta"}`,
			},
			Comments: []*Comment{
				{ID: key + "-c1", IssueKey: key, Author: "Jane Doe", Body: "First comment body", Created: "2025-01-05T00:00:00Z", Updated: "2025-01-05T00:00:00Z"},
			},
			UpdateCommentsText: true,
			Attachments: []*Attachment{
				{ID: 500000 + i, IssueKey: key, Filename: "trace.out", Size: 1024, MimeType: "text/plain"},
			},
			UpdateAttachments: true,
		}
	}
	return bundles
}

func BenchmarkUpsertIssueBundleTx(b *testing.B) {
	db := openBenchDB(b)
	bundles := makeBenchBundles(100)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := db.UpsertIssueBundleTx(bundles); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkGetIssuesSummaryByIDs(b *testing.B) {
	db := openBenchDB(b)
	if err := db.UpsertFieldMapping(&FieldMapping{JiraID: "customfield_10100", JiraName: "Alpha", Name: "alpha", Type: "text", IsCustom: true}); err != nil {
		b.Fatal(err)
	}
	if err := db.UpsertFieldMapping(&FieldMapping{JiraID: "customfield_10101", JiraName: "Beta", Name: "beta", Type: "text", IsCustom: true}); err != nil {
		b.Fatal(err)
	}
	bundles := makeBenchBundles(500)
	if err := db.UpsertIssueBundleTx(bundles); err != nil {
		b.Fatal(err)
	}
	ids := make([]string, len(bundles))
	for i, bnd := range bundles {
		ids[i] = bnd.Issue.ID
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		got, err := db.GetIssuesSummaryByIDs(ids)
		if err != nil {
			b.Fatal(err)
		}
		if len(got) != len(ids) {
			b.Fatalf("got %d summaries, want %d", len(got), len(ids))
		}
	}
}

func BenchmarkDeleteIssuesTx(b *testing.B) {
	db := openBenchDB(b)
	// Seed 2,000 issues and 6,000 fact_field_interval rows so DeleteIssuesTx
	// exercises fact-table deletion cost.
	const total = 2000
	bundles := makeBenchBundles(total)
	if err := db.UpsertIssueBundleTx(bundles); err != nil {
		b.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		b.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO metrics_generation (generation, fingerprint, built_at, issue_count) VALUES (1, 'fp', '2025-02-01T00:00:00Z', ?)`, total); err != nil {
		b.Fatal(err)
	}
	stmt, err := tx.Prepare(`INSERT INTO fact_field_interval (generation, issue_key, project, field, seq, value, stage, entered_at) VALUES (1, ?, 'ENG', 'status', ?, 'In Progress', 'active', '2025-01-01T00:00:00Z')`)
	if err != nil {
		b.Fatal(err)
	}
	for i := range total {
		key := fmt.Sprintf("ENG-%d", i+1)
		for seq := range 3 {
			if _, err := stmt.Exec(key, seq); err != nil {
				b.Fatal(err)
			}
		}
	}
	stmt.Close()
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}

	keys := []string{"ENG-999999", "ENG-999998"} // non-existent keys still exercise full scan vs PK seek
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := db.DeleteIssuesTx(keys); err != nil {
			b.Fatal(err)
		}
	}
}
