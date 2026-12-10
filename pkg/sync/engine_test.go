package sync

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sthadka/jai/v8/pkg/config"
	"github.com/sthadka/jai/v8/pkg/jira"
	db "github.com/sthadka/jai/v8/pkg/store"
)

func newTestEngine(t *testing.T, srvURL string) *Engine {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	client := jira.New(srvURL, "test@test.com", "token", 100)
	return New(database, client, &config.Config{})
}

func TestSyncPriorities(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/api/3/priority" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]string{
			{"id": "1", "name": "Highest"},
			{"id": "2", "name": "High"},
			{"id": "3", "name": "Low"},
		})
	}))
	defer srv.Close()

	e := newTestEngine(t, srv.URL)
	if err := e.SyncPriorities(context.Background()); err != nil {
		t.Fatalf("SyncPriorities: %v", err)
	}

	rows, err := e.db.Query(`SELECT name FROM priorities ORDER BY rank`)
	if err != nil {
		t.Fatalf("query priorities: %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got = append(got, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	want := []string{"Highest", "High", "Low"}
	if len(got) != len(want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// TestSyncPrioritiesEmptyResponsePreservesExisting proves an empty priority
// list from Jira (e.g. a transient/misconfigured endpoint returning HTTP 200
// []) never wipes the previously synced priorities table.
func TestSyncPrioritiesEmptyResponsePreservesExisting(t *testing.T) {
	mode := "full"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/api/3/priority" {
			http.NotFound(w, r)
			return
		}
		if mode == "empty" {
			_ = json.NewEncoder(w).Encode([]map[string]string{})
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]string{
			{"id": "1", "name": "Highest"},
			{"id": "2", "name": "High"},
		})
	}))
	defer srv.Close()

	e := newTestEngine(t, srv.URL)
	if err := e.SyncPriorities(context.Background()); err != nil {
		t.Fatalf("initial SyncPriorities: %v", err)
	}

	mode = "empty"
	if err := e.SyncPriorities(context.Background()); err == nil {
		t.Fatal("expected error for empty priority list, got nil")
	}

	var n int
	if err := e.db.QueryRow(`SELECT count(*) FROM priorities`).Scan(&n); err != nil {
		t.Fatalf("count priorities: %v", err)
	}
	if n != 2 {
		t.Fatalf("priorities wiped by empty response: got %d rows, want 2", n)
	}
}

func TestVerifyAuth_OK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jira.MySelf{DisplayName: "Test User"})
	}))
	defer srv.Close()

	e := newTestEngine(t, srv.URL)
	if err := e.VerifyAuth(context.Background()); err != nil {
		t.Fatalf("VerifyAuth: %v", err)
	}
}

func TestVerifyAuth_Unauthenticated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"errorMessages":["Unauthorized"]}`, http.StatusUnauthorized)
	}))
	defer srv.Close()

	e := newTestEngine(t, srv.URL)
	err := e.VerifyAuth(context.Background())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var authErr *jira.AuthError
	if !errors.As(err, &authErr) {
		t.Fatalf("expected wrapped *jira.AuthError, got %T: %v", err, err)
	}
}

func TestVerifyAuth_RefreshesJiraTimezone(t *testing.T) {
	zones := []string{"America/New_York", "Asia/Tokyo"}
	request := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jira.MySelf{TimeZone: zones[request]})
		request++
	}))
	defer srv.Close()

	e := newTestEngine(t, srv.URL)
	for _, want := range zones {
		if err := e.VerifyAuth(context.Background()); err != nil {
			t.Fatalf("VerifyAuth: %v", err)
		}
		if got := e.jiraTimezone().String(); got != want {
			t.Errorf("Jira timezone = %q, want %q", got, want)
		}
	}
}

func TestVerifyAuth_InvalidTimezoneWarnsAndFallsBackToUTC(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jira.MySelf{TimeZone: "Not/A_Timezone"})
	}))
	defer srv.Close()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("Pipe: %v", err)
	}
	t.Cleanup(func() {
		_ = reader.Close()
		_ = writer.Close()
	})
	previousStderr := os.Stderr
	os.Stderr = writer
	t.Cleanup(func() { os.Stderr = previousStderr })

	e := newTestEngine(t, srv.URL)
	if err := e.VerifyAuth(context.Background()); err != nil {
		t.Fatalf("VerifyAuth: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("closing stderr pipe: %v", err)
	}
	os.Stderr = previousStderr
	warning, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}

	if got := e.jiraTimezone(); got != time.UTC {
		t.Errorf("Jira timezone = %v, want UTC", got)
	}
	if !strings.Contains(string(warning), "falling back to UTC") {
		t.Errorf("warning = %q, want UTC fallback warning", warning)
	}
}

func TestSyncRequiresVerifyAuth(t *testing.T) {
	e := New(nil, nil, &config.Config{})
	_, err := e.Sync(context.Background(), false, false, "")
	if err == nil || !strings.Contains(err.Error(), "VerifyAuth") {
		t.Fatalf("Sync error = %v, want VerifyAuth requirement", err)
	}
}

func TestCursorToJQL(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}

	tests := []struct {
		name   string
		cursor string
		loc    *time.Location
		want   string
	}{
		{
			name:   "Jira timezone",
			cursor: "2026-08-10T00:15:59Z",
			loc:    loc,
			want:   "2026-08-09 20:15",
		},
		{
			name:   "nil location defaults to UTC",
			cursor: "2026-08-10T00:15:59Z",
			want:   "2026-08-10 00:15",
		},
		{
			name:   "malformed cursor is unchanged",
			cursor: "not-a-timestamp",
			loc:    loc,
			want:   "not-a-timestamp",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cursorToJQL(tt.cursor, tt.loc); got != tt.want {
				t.Errorf("cursorToJQL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestApplyLookback(t *testing.T) {
	tests := []struct {
		name   string
		hwm    string
		window string
		want   string
	}{
		{
			name:   "empty window uses default one hour",
			hwm:    "2026-09-15T12:00:00Z",
			window: "",
			want:   "2026-09-15T11:00:00Z",
		},
		{
			name:   "explicit window",
			hwm:    "2026-09-15T12:00:00Z",
			window: "24h",
			want:   "2026-09-14T12:00:00Z",
		},
		{
			name:   "unparseable window falls back to default rather than dropping overlap",
			hwm:    "2026-09-15T12:00:00Z",
			window: "bogus",
			want:   "2026-09-15T11:00:00Z",
		},
		{
			name:   "unparseable high-water mark is returned unchanged",
			hwm:    "not-a-timestamp",
			window: "1h",
			want:   "not-a-timestamp",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := applyLookback(tt.hwm, tt.window); got != tt.want {
				t.Errorf("applyLookback(%q, %q) = %q, want %q", tt.hwm, tt.window, got, tt.want)
			}
		})
	}
}

func TestEngineTimezoneConcurrentAuthAndSync(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jira.MySelf{
			DisplayName: "Test User",
			TimeZone:    "America/New_York",
		})
	}))
	defer srv.Close()

	client := jira.New(srv.URL, "test@test.com", "token", 100)
	e := New(nil, client, &config.Config{})
	if err := e.VerifyAuth(context.Background()); err != nil {
		t.Fatalf("VerifyAuth: %v", err)
	}

	const workers = 16
	start := make(chan struct{})
	errCh := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(verify bool) {
			defer wg.Done()
			<-start
			if verify {
				errCh <- e.VerifyAuth(context.Background())
				return
			}
			ch, err := e.Sync(context.Background(), false, false, "")
			if err == nil {
				for range ch {
				}
			}
			errCh <- err
		}(i%2 == 0)
	}
	close(start)
	wg.Wait()
	close(errCh)

	for err := range errCh {
		if err != nil {
			t.Errorf("concurrent operation failed: %v", err)
		}
	}
}

func TestJiraSchemaToType(t *testing.T) {
	cases := []struct {
		name   string
		schema *jira.FieldSchema
		want   string
	}{
		{"description", &jira.FieldSchema{Type: "string", System: "description"}, "richtext"},
		{"environment", &jira.FieldSchema{Type: "string", System: "environment"}, "richtext"},
		{"textarea custom", &jira.FieldSchema{Type: "string", Custom: "com.atlassian.jira.plugin.system.customfieldtypes:textarea"}, "richtext"},
		{"summary", &jira.FieldSchema{Type: "string", System: "summary"}, "text"},
		{"plain textfield", &jira.FieldSchema{Type: "string", Custom: "com.atlassian.jira.plugin.system.customfieldtypes:textfield"}, "text"},
		{"number", &jira.FieldSchema{Type: "number"}, "number"},
		{"array", &jira.FieldSchema{Type: "array", Items: "string"}, "array"},
	}
	for _, c := range cases {
		if got := jiraSchemaToType(c.schema); got != c.want {
			t.Errorf("jiraSchemaToType(%s) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestJiraSchemaItemType(t *testing.T) {
	cases := []struct {
		name   string
		schema *jira.FieldSchema
		want   string
	}{
		{"user array (contributors)", &jira.FieldSchema{Type: "array", Items: "user"}, "user"},
		{"component array", &jira.FieldSchema{Type: "array", Items: "component"}, "component"},
		{"string array (labels)", &jira.FieldSchema{Type: "array", Items: "string"}, "string"},
		{"non-array has no item type", &jira.FieldSchema{Type: "user"}, ""},
		{"nil schema", nil, ""},
	}
	for _, c := range cases {
		if got := jiraSchemaItemType(c.schema); got != c.want {
			t.Errorf("jiraSchemaItemType(%s) = %q, want %q", c.name, got, c.want)
		}
	}
}
