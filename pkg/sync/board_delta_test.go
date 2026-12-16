package sync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sthadka/jai/v8/pkg/config"
	"github.com/sthadka/jai/v8/pkg/jira"
	db "github.com/sthadka/jai/v8/pkg/store"
)

func makeBoardDeltaIssue(id, key, summary, status, updated string) *jira.Issue {
	fields, _ := json.Marshal(map[string]any{
		"project":   map[string]any{"key": "ENG"},
		"issuetype": map[string]any{"name": "Task"},
		"summary":   summary,
		"status": map[string]any{
			"name":           status,
			"statusCategory": map[string]any{"name": status},
		},
		"created": "2026-01-01T00:00:00.000+0000",
		"updated": updated,
	})
	return &jira.Issue{
		ID:     jira.FlexID(id),
		Key:    key,
		Fields: fields,
	}
}

func TestDeltaBoard_ColdStartIncrementalWatermarkAnd403FilterResilience(t *testing.T) {
	nyLoc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}

	var mode atomic.Int32 // 0=cold, 1=incremental-ok, 2=incremental-fail-page2
	var receivedJQL []string
	var filterCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/rest/api/3/filter") {
			filterCalls.Add(1)
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"errorMessages":["forbidden"]}`))
			return
		}
		if r.URL.Path != "/rest/software/1.0/board/42/issue" {
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}

		tok := r.URL.Query().Get("nextPageToken")
		if tok == "" {
			receivedJQL = append(receivedJQL, r.URL.Query().Get("jql"))
		}

		switch mode.Load() {
		case 0: // Cold start: 2 pages
			if tok == "" {
				_ = json.NewEncoder(w).Encode(jira.SoftwareIssuePage{
					NextPageToken: "p2",
					IsLast:        false,
					Issues: []*jira.Issue{
						makeBoardDeltaIssue("1001", "ENG-1", "Open old item", "In Progress", "2026-06-10T14:00:00.000+0000"),
					},
				})
			} else {
				_ = json.NewEncoder(w).Encode(jira.SoftwareIssuePage{
					IsLast: true,
					Issues: []*jira.Issue{
						makeBoardDeltaIssue("1002", "ENG-2", "Recent done item", "Done", "2026-06-15T18:30:00.000+0000"),
					},
				})
			}
		case 1: // Incremental success: only ENG-1 updated
			_ = json.NewEncoder(w).Encode(jira.SoftwareIssuePage{
				IsLast: true,
				Issues: []*jira.Issue{
					makeBoardDeltaIssue("1001", "ENG-1", "Open item updated", "In Progress", "2026-06-16T12:00:00.000+0000"),
				},
			})
		case 2: // Incremental failure on page 2 (must NOT advance watermark)
			if tok == "" {
				_ = json.NewEncoder(w).Encode(jira.SoftwareIssuePage{
					NextPageToken: "fail-p2",
					IsLast:        false,
					Issues: []*jira.Issue{
						makeBoardDeltaIssue("1001", "ENG-1", "Partial page 1", "In Progress", "2026-06-17T09:00:00.000+0000"),
					},
				})
			} else {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"errorMessages":["broken page 2"]}`))
			}
		}
	}))
	defer srv.Close()

	database, err := db.Open(filepath.Join(t.TempDir(), "board_delta.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()

	e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), &config.Config{})
	e.SetTimezone(nyLoc)
	ctx := context.Background()

	// 1. Cold start with WindowDays=30 (Open Work Is Sacred).
	res1, err := e.DeltaBoard(ctx, BoardDeltaOptions{
		BoardID:    42,
		WindowDays: 30,
		SlimFields: true,
	})
	if err != nil {
		t.Fatalf("DeltaBoard(cold): %v", err)
	}
	if !res1.ColdStart || res1.Scope != "board-delta:42" || res1.Scanned != 2 || len(res1.SyncedKeys) != 2 {
		t.Fatalf("cold result = %+v", res1)
	}
	if wantColdJQL := "statusCategory != Done OR updated >= -30d"; receivedJQL[0] != wantColdJQL {
		t.Errorf("cold JQL = %q, want %q", receivedJQL[0], wantColdJQL)
	}
	if filterCalls.Load() != 0 {
		t.Errorf("filterCalls = %d, want 0 (DeltaBoard must never call /rest/api/3/filter)", filterCalls.Load())
	}

	// Verify both issues persisted and authoritative board_issues(in_backlog=0) captured.
	members, err := database.ListBoardMembership(ctx, 42, false)
	if err != nil || !reflect.DeepEqual(members, []string{"ENG-1", "ENG-2"}) {
		t.Fatalf("board_issues after cold start = (%v, %v), want [ENG-1 ENG-2]", members, err)
	}
	meta1, err := database.GetSyncMeta(BoardDeltaScopeKey(42))
	if err != nil || meta1.LastIssueUpdated.String != "2026-06-15T18:30:00Z" {
		t.Fatalf("sync_metadata after cold start = (%+v, %v), want HWM 2026-06-15T18:30:00Z", meta1, err)
	}

	// 2. Incremental pass: uses America/New_York (EDT = UTC-4 in June -> 14:28 after 2m lookback).
	mode.Store(1)
	res2, err := e.DeltaBoard(ctx, BoardDeltaOptions{
		BoardID:    42,
		SlimFields: true,
	})
	if err != nil {
		t.Fatalf("DeltaBoard(incremental): %v", err)
	}
	if res2.ColdStart || res2.Scanned != 1 || !reflect.DeepEqual(res2.SyncedKeys, []string{"ENG-1"}) {
		t.Fatalf("incremental result = %+v", res2)
	}
	wantIncJQL := `updated >= "2026-06-15 14:28" ORDER BY updated ASC`
	if receivedJQL[1] != wantIncJQL {
		t.Errorf("incremental JQL = %q, want %q", receivedJQL[1], wantIncJQL)
	}

	// Incremental partial-update pass must NOT drop existing board_issues membership!
	membersAfterInc, err := database.ListBoardMembership(ctx, 42, false)
	if err != nil || !reflect.DeepEqual(membersAfterInc, []string{"ENG-1", "ENG-2"}) {
		t.Fatalf("board_issues after incremental = (%v, %v), want [ENG-1 ENG-2] preserved", membersAfterInc, err)
	}

	// Verify ENG-1 summary updated and watermark advanced.
	var summary string
	if err := database.ReadDB().QueryRow(`SELECT summary FROM issues WHERE key = 'ENG-1'`).Scan(&summary); err != nil || summary != "Open item updated" {
		t.Fatalf("ENG-1 summary = (%q, %v), want Open item updated", summary, err)
	}
	meta2, err := database.GetSyncMeta(BoardDeltaScopeKey(42))
	if err != nil || meta2.LastIssueUpdated.String != "2026-06-16T12:00:00Z" {
		t.Fatalf("sync_metadata after incremental = (%+v, %v), want HWM 2026-06-16T12:00:00Z", meta2, err)
	}

	// 3. Mid-stream error on incremental pass: watermark MUST NOT advance past 2026-06-16T12:00:00Z.
	mode.Store(2)
	if _, err := e.DeltaBoard(ctx, BoardDeltaOptions{BoardID: 42}); err == nil {
		t.Fatal("expected error on page 2 failure")
	}
	meta3, err := database.GetSyncMeta(BoardDeltaScopeKey(42))
	if err != nil {
		t.Fatalf("GetSyncMeta after failure: %v", err)
	}
	if meta3.LastIssueUpdated.String != "2026-06-16T12:00:00Z" {
		t.Errorf("HWM advanced on mid-stream error: got %q, want 2026-06-16T12:00:00Z", meta3.LastIssueUpdated.String)
	}
	if !meta3.LastSyncError.Valid || meta3.LastSyncError.String == "" {
		t.Errorf("expected LastSyncError recorded after incremental failure, got %+v", meta3)
	}
}

func TestDeltaBoard_FailedColdStartPreservesColdRetryAndBoardIssues(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("nextPageToken") == "" {
			_ = json.NewEncoder(w).Encode(jira.SoftwareIssuePage{
				NextPageToken: "p2",
				IsLast:        false,
				Issues:        []*jira.Issue{makeBoardDeltaIssue("2001", "ENG-10", "First", "To Do", "2026-06-10T10:00:00.000+0000")},
			})
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errorMessages":["page 2 failed"]}`))
	}))
	defer srv.Close()

	database, err := db.Open(filepath.Join(t.TempDir(), "board_delta_cold_fail.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()

	// Seed prior board_issues to confirm failed cold start does not wipe them.
	if err := database.ReplaceBoardMembership(context.Background(), 99, false, []string{"PREV-1"}); err != nil {
		t.Fatalf("seed membership: %v", err)
	}

	e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), &config.Config{})
	e.SetTimezone(time.UTC)

	if _, err := e.DeltaBoard(context.Background(), BoardDeltaOptions{BoardID: 99}); err == nil {
		t.Fatal("expected cold-start page-2 error")
	}

	meta, err := database.GetSyncMeta(BoardDeltaScopeKey(99))
	if err != nil {
		t.Fatalf("GetSyncMeta: %v", err)
	}
	if meta.LastIssueUpdated.Valid || meta.LastSyncTime.Valid {
		t.Errorf("failed cold start must not stamp sync_metadata watermark: %+v", meta)
	}

	members, err := database.ListBoardMembership(context.Background(), 99, false)
	if err != nil || !reflect.DeepEqual(members, []string{"PREV-1"}) {
		t.Errorf("board_issues after failed cold start = (%v, %v), want [PREV-1]", members, err)
	}
}
