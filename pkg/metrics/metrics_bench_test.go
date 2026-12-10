package metrics

import (
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/sthadka/jai/v8/pkg/config"
	"github.com/sthadka/jai/v8/pkg/store"
)

func seedBenchMetricsDB(b *testing.B, n int) (*store.DB, *Store, *Policy, time.Time) {
	b.Helper()
	dbPath := filepath.Join(b.TempDir(), "metrics_bench.db")
	mdb, err := store.Open(dbPath)
	if err != nil {
		b.Fatalf("Open: %v", err)
	}
	b.Cleanup(func() { _ = mdb.Close() })

	baseDay := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)
	bundles := make([]*store.IssueBundle, 0, n)
	clEntries := make([]*store.ChangelogEntry, 0, n*2)
	for i := range n {
		key := "M-" + strconv.Itoa(i)
		created := baseDay.AddDate(0, 0, i%300).Format(time.RFC3339)
		activeAt := baseDay.AddDate(0, 0, (i%300)+10).Format(time.RFC3339)
		doneAt := baseDay.AddDate(0, 0, (i%300)+25).Format(time.RFC3339)
		iss := &store.Issue{
			ID: strconv.Itoa(10000 + i), Key: key, Project: "GA", Type: "Story",
			Summary: "Story " + key, Created: created, Updated: doneAt,
		}
		switch i % 3 {
		case 0:
			iss.Status, iss.StatusCategory = "Backlog", "To Do"
		case 1:
			iss.Status, iss.StatusCategory = "In Progress", "In Progress"
			clEntries = append(clEntries, &store.ChangelogEntry{
				ID: key + "-1", IssueKey: key, Field: "status",
				FromString: "Backlog", ToString: "In Progress", ChangedAt: activeAt,
			})
		case 2:
			iss.Status, iss.StatusCategory = "Closed", "Done"
			iss.Resolved, iss.Resolution = doneAt, "Done"
			clEntries = append(clEntries,
				&store.ChangelogEntry{ID: key + "-1", IssueKey: key, Field: "status", FromString: "Backlog", ToString: "In Progress", ChangedAt: activeAt},
				&store.ChangelogEntry{ID: key + "-2", IssueKey: key, Field: "status", FromString: "In Progress", ToString: "Closed", ChangedAt: doneAt},
			)
		}
		bundles = append(bundles, &store.IssueBundle{Issue: iss})
	}
	if err := mdb.UpsertIssueBundleTx(bundles); err != nil {
		b.Fatalf("UpsertIssueBundleTx: %v", err)
	}
	if err := mdb.InsertChangelogBatch(clEntries); err != nil {
		b.Fatalf("InsertChangelogBatch: %v", err)
	}

	pol := CompilePolicy(&config.MetricsConfig{})
	mstore := NewStore(mdb, dbPath)
	asOf := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := NewBuilder(mstore, pol).BuildAll(asOf, nil); err != nil {
		b.Fatalf("BuildAll: %v", err)
	}
	return mdb, mstore, pol, asOf
}

func BenchmarkBuildAll_3k(b *testing.B) {
	_, mstore, pol, asOf := seedBenchMetricsDB(b, 3000)
	builder := NewBuilder(mstore, pol)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := builder.BuildAll(asOf, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCFD_3k_365d(b *testing.B) {
	mdb, mstore, pol, asOf := seedBenchMetricsDB(b, 3000)
	svc := NewService(mdb, mstore, pol, nil)
	q := Query{Metric: MetricCFD, Range: &TimeRange{From: asOf.AddDate(0, 0, -365), To: asOf}, AsOf: asOf}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := svc.Compute(q); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWIP_3k_365d(b *testing.B) {
	mdb, mstore, pol, asOf := seedBenchMetricsDB(b, 3000)
	svc := NewService(mdb, mstore, pol, nil)
	q := Query{Metric: MetricWIP, Range: &TimeRange{From: asOf.AddDate(0, 0, -365), To: asOf}, AsOf: asOf}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := svc.Compute(q); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFlowOccupancy_3k(b *testing.B) {
	mdb, mstore, pol, asOf := seedBenchMetricsDB(b, 3000)
	svc := NewService(mdb, mstore, pol, nil)
	q := Query{Metric: MetricFlowOccupancy, AsOf: asOf}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := svc.Compute(q); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkExportDashboard_3k_365d(b *testing.B) {
	mdb, mstore, pol, asOf := seedBenchMetricsDB(b, 3000)
	svc := NewService(mdb, mstore, pol, nil)
	opts := DashboardOptions{AsOf: asOf, Range: &TimeRange{From: asOf.AddDate(0, 0, -365), To: asOf}}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := ExportDashboard(svc, opts); err != nil {
			b.Fatal(err)
		}
	}
}
