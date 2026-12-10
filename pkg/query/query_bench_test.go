package query

import (
	"fmt"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/sthadka/jai/v8/pkg/config"
	"github.com/sthadka/jai/v8/pkg/store"
)

func BenchmarkExecute_10k(b *testing.B) {
	db, err := store.Open(filepath.Join(b.TempDir(), "query_bench.db"))
	if err != nil {
		b.Fatalf("Open: %v", err)
	}
	defer db.Close()

	bundles := make([]*store.IssueBundle, 10000)
	for i := range bundles {
		key := fmt.Sprintf("ENG-%d", i+1)
		bundles[i] = &store.IssueBundle{
			Issue: &store.Issue{
				ID: strconv.Itoa(100000 + i), Key: key, Project: "ENG", Type: "Story",
				Summary: "Issue summary " + key, Status: "In Progress", Priority: "High",
				Assignee: "Jane Doe", Updated: "2025-02-01T00:00:00Z",
			},
		}
	}
	if err := db.UpsertIssueBundleTx(bundles); err != nil {
		b.Fatalf("UpsertIssueBundleTx: %v", err)
	}

	eng := New(db, config.Defaults())
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		res, err := eng.Execute(`SELECT key, summary, status, priority, assignee, updated FROM issues`)
		if err != nil {
			b.Fatal(err)
		}
		if len(res.Rows) != 10000 {
			b.Fatalf("got %d rows, want 10000", len(res.Rows))
		}
	}
}
