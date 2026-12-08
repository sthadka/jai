package metrics

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sthadka/jai/v7/pkg/config"
	db "github.com/sthadka/jai/v7/pkg/store"
)

func TestEnsureBuilt_CoalescesConcurrentCallers(t *testing.T) {
	database, store := newFactStore(t)
	upIssue(t, database, "C-1", "PC", "Story", "In Progress", "In Progress", "2024-01-01T00:00:00Z", "", "", true)

	pol := factPolicy()
	var buildCount atomic.Int32

	const workers = 8
	start := make(chan struct{})
	results := make([]*BuildResult, workers)
	errs := make([]error, workers)

	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			b := NewBuilder(store, pol)
			b.afterRead = func() {
				buildCount.Add(1)
				time.Sleep(40 * time.Millisecond)
			}
			<-start
			results[idx], errs[idx] = b.EnsureBuilt(asOf, nil)
		}(i)
	}
	close(start)
	wg.Wait()

	if got := buildCount.Load(); got != 1 {
		t.Fatalf("concurrent EnsureBuilt triggered %d builds, want 1", got)
	}
	var wantGen int64
	for i := range workers {
		if errs[i] != nil {
			t.Fatalf("worker %d err: %v", i, errs[i])
		}
		if results[i] == nil {
			t.Fatalf("worker %d nil result", i)
		}
		if i == 0 {
			wantGen = results[i].Generation
		} else if results[i].Generation != wantGen {
			t.Errorf("worker %d generation = %d, want %d", i, results[i].Generation, wantGen)
		}
	}
	if n := genCount(t, database); n != 1 {
		t.Errorf("metrics_generation rows = %d, want 1", n)
	}
}

func TestEnsureBuilt_ReusesMatchingGeneration(t *testing.T) {
	database, store := newFactStore(t)
	upIssue(t, database, "R-1", "PR", "Story", "Backlog", "To Do", "2024-01-01T00:00:00Z", "", "", true)

	b := NewBuilder(store, factPolicy())
	first, err := b.EnsureBuilt(asOf, []string{"PR", "PX"})
	if err != nil {
		t.Fatalf("first EnsureBuilt: %v", err)
	}
	if first.Reused {
		t.Errorf("first EnsureBuilt should not be marked Reused")
	}

	// Reversed/duplicated scope with same policy must reuse without rebuilding.
	second, err := b.EnsureBuilt(asOf, []string{"PX", " PR ", "PX"})
	if err != nil {
		t.Fatalf("second EnsureBuilt: %v", err)
	}
	if !second.Reused || second.Generation != first.Generation {
		t.Errorf("second EnsureBuilt = (gen=%d, reused=%v), want (gen=%d, reused=true)", second.Generation, second.Reused, first.Generation)
	}

	// Different policy fingerprint must trigger a fresh build.
	altPol := CompilePolicy(&config.MetricsConfig{
		StatusStages: map[string][]string{"todo": {"Backlog", "Open"}, "active": {"In Progress"}},
		WIPStages:    []string{"active"},
	})
	third, err := NewBuilder(store, altPol).EnsureBuilt(asOf, []string{"PR", "PX"})
	if err != nil {
		t.Fatalf("third EnsureBuilt: %v", err)
	}
	if third.Reused || third.Generation <= first.Generation {
		t.Errorf("third EnsureBuilt = (gen=%d, reused=%v), want new generation", third.Generation, third.Reused)
	}
}

func TestIncremental_WatermarkMonotonic(t *testing.T) {
	database, store := newFactStore(t)
	if err := database.UpsertIssue(&db.Issue{
		Key: "W-NEW", Project: "PW", Type: "Story", Summary: "new",
		Status: "Backlog", StatusCategory: "To Do",
		Created: "2024-01-01T00:00:00Z", Updated: "2024-01-20T12:00:00Z", RawJSON: "{}",
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := database.UpsertIssue(&db.Issue{
		Key: "W-OLD", Project: "PW", Type: "Story", Summary: "old",
		Status: "Backlog", StatusCategory: "To Do",
		Created: "2024-01-01T00:00:00Z", Updated: "2024-01-05T00:00:00Z", RawJSON: "{}",
	}, nil); err != nil {
		t.Fatal(err)
	}

	b := NewBuilder(store, factPolicy())
	built, err := b.BuildAll(asOf, nil)
	if err != nil {
		t.Fatalf("BuildAll: %v", err)
	}
	if built.SourceWatermark == nil || !built.SourceWatermark.Equal(tm("2024-01-20T12:00:00Z")) {
		t.Fatalf("initial watermark = %v, want 2024-01-20T12:00:00Z", built.SourceWatermark)
	}

	// Incremental on W-OLD (older updated timestamp) must NOT regress source_watermark.
	inc, err := b.Incremental(asOf, []string{"W-OLD"})
	if err != nil {
		t.Fatalf("Incremental(W-OLD): %v", err)
	}
	if inc.SourceWatermark == nil || !inc.SourceWatermark.Equal(tm("2024-01-20T12:00:00Z")) {
		t.Fatalf("Incremental returned regressed watermark = %v, want 2024-01-20T12:00:00Z", inc.SourceWatermark)
	}
	active, err := store.ActiveGeneration()
	if err != nil || active == nil || active.SourceWatermark == nil {
		t.Fatalf("ActiveGeneration: %+v / %v", active, err)
	}
	if !active.SourceWatermark.Equal(tm("2024-01-20T12:00:00Z")) {
		t.Fatalf("persisted source_watermark regressed to %v, want 2024-01-20T12:00:00Z", active.SourceWatermark)
	}
}

func TestWriteStagedInTx_MultiRowBatches(t *testing.T) {
	cases := []int{0, 1, flowInsertBatchRows - 1, flowInsertBatchRows, flowInsertBatchRows + 1, intervalInsertBatchRows + 5, membershipInsertBatchRows*2 + 3}
	for _, n := range cases {
		t.Run(fmt.Sprintf("n=%d", n), func(t *testing.T) {
			database, _ := newFactStore(t)
			staged := &stagedFacts{
				intervals:   make([]stagedInterval, n),
				memberships: make([]stagedMembership, n),
				flows:       make([]FlowRow, n),
			}
			t0 := tm("2024-01-01T00:00:00Z")
			for i := range n {
				k := fmt.Sprintf("B-%d", i)
				staged.intervals[i] = stagedInterval{
					issueKey: k, project: "PB", field: "status", seq: 0,
					value: "Backlog", stage: "todo", provenance: "name", enteredAt: t0, open: true,
				}
				staged.memberships[i] = stagedMembership{
					issueKey: k, project: "PB", dimension: "label", seq: 0,
					memberName: "backend", enteredAt: t0, open: true,
				}
				staged.flows[i] = FlowRow{
					IssueKey: k, Project: "PB", Type: "Story", Created: &t0, CurrentStage: "todo",
				}
			}

			tx, err := database.Begin()
			if err != nil {
				t.Fatal(err)
			}
			if err := writeStagedInTx(tx, 1, staged); err != nil {
				_ = tx.Rollback()
				t.Fatalf("writeStagedInTx(%d): %v", n, err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}

			for _, table := range []string{"fact_field_interval", "fact_issue_membership", "fact_issue_flow"} {
				var count int
				if err := database.ReadDB().QueryRow(`SELECT COUNT(*) FROM ` + table + ` WHERE generation = 1`).Scan(&count); err != nil {
					t.Fatal(err)
				}
				if count != n {
					t.Errorf("%s count = %d, want %d", table, count, n)
				}
			}
		})
	}
}

func TestBuildAll_PrunesOrphanedAndObsoleteGenerations(t *testing.T) {
	database, store := newFactStore(t)
	upIssue(t, database, "P-1", "PP", "Story", "Backlog", "To Do", "2024-01-01T00:00:00Z", "", "", true)

	b := NewBuilder(store, factPolicy())
	first, err := b.BuildAll(asOf, nil)
	if err != nil {
		t.Fatalf("first BuildAll: %v", err)
	}

	// Simulate an interrupted/orphaned staged generation (gen 999) with rows in all fact_* tables.
	if _, err := database.Exec(`INSERT INTO fact_issue_flow (generation, issue_key, project) VALUES (999, 'ORPHAN-1', 'PP')`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO fact_field_interval (generation, issue_key, project, field, seq, entered_at) VALUES (999, 'ORPHAN-1', 'PP', 'status', 0, '2024-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO fact_issue_membership (generation, issue_key, project, dimension, seq, entered_at) VALUES (999, 'ORPHAN-1', 'PP', 'label', 0, '2024-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}

	second, err := b.BuildAll(asOf, nil)
	if err != nil {
		t.Fatalf("second BuildAll: %v", err)
	}
	if second.Generation == first.Generation {
		t.Fatalf("expected new generation id")
	}

	for _, table := range []string{"metrics_generation", "fact_issue_flow", "fact_field_interval", "fact_issue_membership"} {
		var dead int
		if err := database.ReadDB().QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE generation != ?`, second.Generation).Scan(&dead); err != nil {
			t.Fatal(err)
		}
		if dead != 0 {
			t.Errorf("%s has %d dead rows after BuildAll, want 0", table, dead)
		}
	}
}
