package sync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sthadka/jai/v8/pkg/config"
	"github.com/sthadka/jai/v8/pkg/jira"
	db "github.com/sthadka/jai/v8/pkg/store"
)

type rawJSONCountingStore struct {
	db.Store
	rawJSONCalls atomic.Int32
}

func (s *rawJSONCountingStore) GetIssuesRawJSON(keys []string) (map[string]string, error) {
	s.rawJSONCalls.Add(1)
	return s.Store.GetIssuesRawJSON(keys)
}

func TestReconcileScanPromotedTextFastPathAndNonPromotedFallback(t *testing.T) {
	baseDB, err := db.Open(filepath.Join(t.TempDir(), "reconcile.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer baseDB.Close()

	// Promoted "text" column (rank) and non-promoted custom field (IsColumn=false).
	if err := baseDB.UpsertFieldMapping(&db.FieldMapping{
		JiraID: "customfield_10019", JiraName: "Rank", Name: "rank", Type: "text", IsCustom: true, IsColumn: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := baseDB.EnsureColumn("rank", "TEXT"); err != nil {
		t.Fatal(err)
	}
	if err := baseDB.UpsertFieldMapping(&db.FieldMapping{
		JiraID: "customfield_20001", JiraName: "Notes", Name: "notes", Type: "text", IsCustom: true, IsColumn: false,
	}); err != nil {
		t.Fatal(err)
	}

	raw := `{"id":"1","key":"P3B-1","fields":{"summary":"S","customfield_10019":"0|aaa:","customfield_20001":"old-note"}}`
	if err := baseDB.UpsertIssue(&db.Issue{
		ID: "1", Key: "P3B-1", Project: "P3B", Summary: "S", Status: "Open", RawJSON: raw,
	}, map[string]any{"rank": "0|aaa:"}); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/3/search/jql":
			_ = json.NewEncoder(w).Encode(jira.SearchResponse{
				Issues: []*jira.Issue{{
					ID:     jira.FlexID("1"),
					Key:    "P3B-1",
					Fields: json.RawMessage(`{"summary":"S","customfield_10019":"0|bbb:","customfield_20001":"new-note"}`),
				}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	counting := &rawJSONCountingStore{Store: baseDB}
	cfg := &config.Config{}
	eng := New(counting, jira.NewWithClient(srv.URL, srv.Client(), 100), cfg)

	// 1) Promoted "text" column (rank): must take column fast path (0 GetIssuesRawJSON calls) and detect drift.
	ch, err := eng.ReconcileScoped(context.Background(), "src:rank", "project = P3B", "0", []string{"rank"})
	if err != nil {
		t.Fatalf("ReconcileScoped(rank): %v", err)
	}
	var last ReconcileProgress
	for p := range ch {
		last = p
	}
	if last.Changed != 1 {
		t.Fatalf("promoted rank Changed = %d, want 1", last.Changed)
	}
	if got := counting.rawJSONCalls.Load(); got != 0 {
		t.Fatalf("promoted text column called GetIssuesRawJSON %d times, want 0", got)
	}

	// 2) Non-promoted field (!IsColumn): must fall back to GetIssuesRawJSON and preserve drift detection.
	ch2, err := eng.ReconcileScoped(context.Background(), "src:notes", "project = P3B", "0", []string{"notes"})
	if err != nil {
		t.Fatalf("ReconcileScoped(notes): %v", err)
	}
	var last2 ReconcileProgress
	for p := range ch2 {
		last2 = p
	}
	if last2.Changed != 1 {
		t.Fatalf("non-promoted notes Changed = %d, want 1", last2.Changed)
	}
	if got := counting.rawJSONCalls.Load(); got == 0 {
		t.Fatalf("non-promoted field did not fall back to GetIssuesRawJSON")
	}
}

func TestSyncChangelogsStreamsPagesWithoutBuffering(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "stream.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	if err := database.UpsertIssue(&db.Issue{
		ID: "1001", Key: "STR-1", Project: "STR", Summary: "Stream", Status: "Open",
	}, nil); err != nil {
		t.Fatal(err)
	}

	page1Stored := make(chan struct{})
	var page1Once sync.Once
	var pageCalls atomic.Int32
	var persistedBeforeLastPage atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := pageCalls.Add(1)
		if n == 3 {
			// Wait briefly for page 1's SQLite commit; if SyncChangelogsWithOptions
			// buffered all pages before writing, page1Stored would never close here.
			select {
			case <-page1Stored:
				persistedBeforeLastPage.Store(true)
			case <-time.After(2 * time.Second):
			}
		}
		next := ""
		if n < 3 {
			next = "tok-" + string(rune('1'+n))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"nextPageToken": next,
			"issueChangeLogs": []map[string]any{{
				"issueId": "1001",
				"changeHistories": []map[string]any{{
					"id":      string(rune('0' + n)),
					"created": 1700000000000 + int64(n)*1000,
					"items":   []map[string]any{{"field": "status", "fromString": "Open", "toString": "Done"}},
				}},
			}},
		})
	}))
	defer srv.Close()

	notifyStore := &changelogNotifyStore{
		Store: database,
		onInsert: func() {
			page1Once.Do(func() { close(page1Stored) })
		},
	}
	cfg := &config.Config{Sync: config.SyncConfig{Concurrency: 1}}
	eng := New(notifyStore, jira.NewWithClient(srv.URL, srv.Client(), 100), cfg)
	ch, err := eng.SyncChangelogsWithOptions(context.Background(), "", ChangelogSyncOptions{Force: true})
	if err != nil {
		t.Fatalf("SyncChangelogsWithOptions: %v", err)
	}
	var final ChangelogProgress
	for p := range ch {
		final = p
	}
	if final.Error != nil {
		t.Fatalf("SyncChangelogsWithOptions err: %v", final.Error)
	}
	if pageCalls.Load() != 3 {
		t.Fatalf("pageCalls = %d, want 3", pageCalls.Load())
	}
	if !persistedBeforeLastPage.Load() {
		t.Fatalf("page 1 was not persisted to SQLite before page 3 completed (buffering regression)")
	}
}

type changelogNotifyStore struct {
	db.Store
	onInsert func()
}

func (s *changelogNotifyStore) InsertChangelogBatch(entries []*db.ChangelogEntry) error {
	err := s.Store.InsertChangelogBatch(entries)
	if err == nil && len(entries) > 0 && s.onInsert != nil {
		s.onInsert()
	}
	return err
}
