package sync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sthadka/jai/v8/pkg/config"
	"github.com/sthadka/jai/v8/pkg/jira"
	db "github.com/sthadka/jai/v8/pkg/store"
)

// TestBackgroundRunSyncRefreshesPriorities proves the background worker calls
// SyncPriorities — serve.go promises "will retry in background" on startup
// failure, so a long-running daemon must pick up priority reorders and
// transient failures without a manual sync.
func TestBackgroundRunSyncRefreshesPriorities(t *testing.T) {
	priorityCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/api/3/myself":
			_ = json.NewEncoder(w).Encode(jira.MySelf{DisplayName: "User", TimeZone: "UTC"})
		case "/rest/api/3/field":
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case "/rest/api/3/priority":
			priorityCalls++
			_ = json.NewEncoder(w).Encode([]map[string]string{
				{"id": "1", "name": "Highest"},
				{"id": "2", "name": "High"},
			})
		default:
			// Sync's search endpoint: empty page, so the walk terminates.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issues":        []map[string]any{},
				"nextPageToken": nil,
				"isLast":        true,
			})
		}
	}))
	defer srv.Close()

	database, err := db.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	client := jira.New(srv.URL, "test@test.com", "token", 100)
	e := New(database, client, &config.Config{})

	w := NewBackgroundWorker(e, 0)
	w.runSync(context.Background())

	if priorityCalls == 0 {
		t.Fatal("runSync never called /rest/api/3/priority (SyncPriorities)")
	}
	var n int
	if err := database.QueryRow(`SELECT count(*) FROM priorities`).Scan(&n); err != nil {
		t.Fatalf("count priorities: %v", err)
	}
	if n != 2 {
		t.Fatalf("priorities not replaced by background sync: got %d rows, want 2", n)
	}
}
