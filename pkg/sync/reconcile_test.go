package sync

import (
	"context"
	"encoding/json"
	"errors"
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

func TestNormalizeRawAndEqual(t *testing.T) {
	tests := []struct {
		name string
		a, b string
		want bool
	}{
		{"identical strings", `"1|hy:"`, `"1|hy:"`, true},
		{"different strings", `"1|hy:"`, `"1|zz:"`, false},
		{"missing vs null", ``, `null`, true},
		{"missing vs empty string", ``, `""`, false},
		{"whitespace-insensitive object", `{"a":1, "b":2}`, `{"a":1,"b":2}`, true},
		{"present vs missing", `"x"`, ``, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := rawFieldEqual(json.RawMessage(tt.a), json.RawMessage(tt.b))
			if got != tt.want {
				t.Errorf("rawFieldEqual(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestParseIssueFields(t *testing.T) {
	raw := `{"key":"TEST-1","fields":{"customfield_10019":"1|abc:","summary":"hi"}}`
	fields := parseIssueFields(raw)
	if got := string(fields["customfield_10019"]); got != `"1|abc:"` {
		t.Errorf("rank field = %s, want \"1|abc:\"", got)
	}
	if parseIssueFields("") != nil {
		t.Error("empty input should return nil")
	}
	if parseIssueFields("not json") != nil {
		t.Error("invalid json should return nil")
	}
}

func TestReconcileFields_DetectsAndRefreshesRank(t *testing.T) {
	// Search server returns TEST-1 with a NEW rank; the DB holds the OLD rank.
	const newRank = "1|newrank:"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		issueFields := map[string]interface{}{
			"summary":           "An issue",
			"project":           map[string]string{"key": "TEST"},
			"updated":           "2026-06-01T00:00:00.000+0000",
			"customfield_10019": newRank,
		}
		fieldsBytes, _ := json.Marshal(issueFields)
		switch {
		case strings.HasPrefix(r.URL.Path, "/rest/api/3/search/jql"):
			resp := jira.SearchResponse{
				Issues: []*jira.Issue{{ID: "10001", Key: "TEST-1", Fields: fieldsBytes}},
			}
			json.NewEncoder(w).Encode(resp)
		case strings.HasPrefix(r.URL.Path, "/rest/api/3/issue/bulkfetch"):
			resp := jira.BulkFetchIssuesResult{
				Issues: []*jira.Issue{{ID: "10001", Key: "TEST-1", Fields: fieldsBytes}},
			}
			json.NewEncoder(w).Encode(resp)
		case strings.HasPrefix(r.URL.Path, "/rest/api/3/changelog/bulkfetch"):
			json.NewEncoder(w).Encode(jira.BulkChangelogResponse{})
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()

	// Register rank as a custom column and create it.
	if err := database.UpsertFieldMapping(&db.FieldMapping{
		JiraID: "customfield_10019", JiraName: "Rank", Name: "rank",
		Type: "text", IsCustom: true, IsColumn: false,
	}); err != nil {
		t.Fatalf("UpsertFieldMapping: %v", err)
	}
	if err := database.EnsureColumn("rank", "TEXT"); err != nil {
		t.Fatalf("EnsureColumn: %v", err)
	}
	if err := database.MarkFieldAsColumn("customfield_10019"); err != nil {
		t.Fatalf("MarkFieldAsColumn: %v", err)
	}

	// Seed the issue with the OLD rank in both the column and raw_json.
	oldRaw := `{"id":"10001","key":"TEST-1","fields":{"summary":"An issue","customfield_10019":"1|oldrank:"}}`
	issue := &db.Issue{ID: "10001", Key: "TEST-1", Project: "TEST", Summary: "An issue",
		Updated: "2026-06-01T00:00:00Z", RawJSON: oldRaw}
	if err := database.UpsertIssue(issue, map[string]interface{}{"rank": "1|oldrank:"}); err != nil {
		t.Fatalf("UpsertIssue: %v", err)
	}

	cfg := &config.Config{SyncSources: []config.SyncSource{{Name: "TEST", Projects: []string{"TEST"}}}}
	client := jira.New(srv.URL, "test@test.com", "token", 100)
	e := New(database, client, cfg)

	ch, err := e.ReconcileFields(context.Background(), "", []string{"rank"})
	if err != nil {
		t.Fatalf("ReconcileFields: %v", err)
	}
	var refetched int
	for p := range ch {
		if p.Done {
			if p.Err != nil {
				t.Fatalf("reconcile error: %v", p.Err)
			}
			refetched += p.Refetched
		}
	}
	if refetched != 1 {
		t.Errorf("refetched = %d, want 1", refetched)
	}

	var gotRank string
	if err := database.QueryRow(`SELECT rank FROM issues WHERE key = 'TEST-1'`).Scan(&gotRank); err != nil {
		t.Fatalf("querying rank: %v", err)
	}
	if gotRank != newRank {
		t.Errorf("stored rank = %q, want %q", gotRank, newRank)
	}
}

func TestReconcileFields_NoChangeNoRefetch(t *testing.T) {
	const rank = "1|samerank:"
	var refetchRequests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/rest/api/3/search/jql") {
			t.Errorf("unexpected request to %s", r.URL.Path)
			return
		}
		var body map[string]interface{}
		json.NewDecoder(r.Body).Decode(&body)
		jql, _ := body["jql"].(string)
		// The refetch phase issues a "key in (...)" query; the scan uses the source JQL.
		if strings.Contains(jql, "key in") {
			refetchRequests++
		}
		issueFields := map[string]interface{}{
			"summary":           "An issue",
			"customfield_10019": rank,
		}
		fieldsBytes, _ := json.Marshal(issueFields)
		resp := jira.SearchResponse{
			Issues: []*jira.Issue{{ID: "10001", Key: "TEST-1", Fields: fieldsBytes}},
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()

	if err := database.UpsertFieldMapping(&db.FieldMapping{
		JiraID: "customfield_10019", JiraName: "Rank", Name: "rank",
		Type: "text", IsCustom: true, IsColumn: false,
	}); err != nil {
		t.Fatalf("UpsertFieldMapping: %v", err)
	}
	if err := database.EnsureColumn("rank", "TEXT"); err != nil {
		t.Fatalf("EnsureColumn: %v", err)
	}
	_ = database.MarkFieldAsColumn("customfield_10019")

	// Stored raw_json already has the SAME rank — no drift.
	raw := `{"id":"10001","key":"TEST-1","fields":{"summary":"An issue","customfield_10019":"1|samerank:"}}`
	issue := &db.Issue{ID: "10001", Key: "TEST-1", Project: "TEST", Summary: "An issue",
		Updated: "2026-06-01T00:00:00Z", RawJSON: raw}
	if err := database.UpsertIssue(issue, map[string]interface{}{"rank": rank}); err != nil {
		t.Fatalf("UpsertIssue: %v", err)
	}

	cfg := &config.Config{SyncSources: []config.SyncSource{{Name: "TEST", Projects: []string{"TEST"}}}}
	client := jira.New(srv.URL, "test@test.com", "token", 100)
	e := New(database, client, cfg)

	ch, err := e.ReconcileFields(context.Background(), "", []string{"rank"})
	if err != nil {
		t.Fatalf("ReconcileFields: %v", err)
	}
	for p := range ch {
		if p.Done && p.Refetched != 0 {
			t.Errorf("refetched = %d, want 0 (no drift)", p.Refetched)
		}
	}
	if refetchRequests != 0 {
		t.Errorf("refetch requests = %d, want 0", refetchRequests)
	}
}

func TestReconcileFields_EmptyIsNoop(t *testing.T) {
	e := New(nil, nil, &config.Config{})
	ch, err := e.ReconcileFields(context.Background(), "", nil)
	if err != nil {
		t.Fatalf("ReconcileFields: %v", err)
	}
	for range ch {
		t.Error("expected no progress events for empty field list")
	}
}

func TestNormalizeRaw_CanonicalizesObjectKeyOrder(t *testing.T) {
	// Same object, different key order → must compare equal (no false drift).
	if !rawFieldEqual(json.RawMessage(`{"id":"1","name":"x"}`), json.RawMessage(`{"name":"x","id":"1"}`)) {
		t.Error("object fields with reordered keys should compare equal")
	}
	// Genuinely different values still differ.
	if rawFieldEqual(json.RawMessage(`{"id":"1"}`), json.RawMessage(`{"id":"2"}`)) {
		t.Error("object fields with different values should differ")
	}
}

// seedRankIssue registers rank as a custom column and inserts an issue with the
// given stored rank in both the column and raw_json.
func seedRankIssue(t *testing.T, database db.Store, key, storedRank string) {
	t.Helper()
	if err := database.UpsertFieldMapping(&db.FieldMapping{
		JiraID: "customfield_10019", JiraName: "Rank", Name: "rank",
		Type: "text", IsCustom: true, IsColumn: false,
	}); err != nil {
		t.Fatalf("UpsertFieldMapping: %v", err)
	}
	if err := database.EnsureColumn("rank", "TEXT"); err != nil {
		t.Fatalf("EnsureColumn: %v", err)
	}
	_ = database.MarkFieldAsColumn("customfield_10019")
	raw := `{"id":"` + key + `","key":"` + key + `","fields":{"summary":"An issue","customfield_10019":"` + storedRank + `"}}`
	issue := &db.Issue{ID: key, Key: key, Project: "TEST", Summary: "An issue",
		Updated: "2026-06-01T00:00:00Z", RawJSON: raw}
	if err := database.UpsertIssue(issue, map[string]interface{}{"rank": storedRank}); err != nil {
		t.Fatalf("UpsertIssue: %v", err)
	}
}

// Above the full-refetch cap the pass no longer bails: it applies the fresh
// field values captured during the scan directly to each drifted issue, with no
// extra API round-trip. This is what lets a whole-project LexoRank rebalance
// self-heal on a plain incremental sync instead of demanding a full sync.
func TestReconcileFields_CapExceededAppliesDirectly(t *testing.T) {
	orig := maxReconcileRefetch
	maxReconcileRefetch = 1
	defer func() { maxReconcileRefetch = orig }()

	var refetchRequests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/rest/api/3/search/jql") {
			t.Errorf("unexpected request to %s", r.URL.Path)
			return
		}
		var body map[string]interface{}
		json.NewDecoder(r.Body).Decode(&body)
		if jql, _ := body["jql"].(string); strings.Contains(jql, "key in") {
			refetchRequests++ // a full re-fetch would use "key in (...)"
		}
		// Two issues, both drifted (fresh rank differs from stored). With the cap
		// at 1, this 2-issue change set exceeds it and must be applied directly.
		mk := func(key string) *jira.Issue {
			f, _ := json.Marshal(map[string]interface{}{"summary": "x", "customfield_10019": "1|fresh:"})
			return &jira.Issue{ID: jira.FlexID(key), Key: key, Fields: f}
		}
		json.NewEncoder(w).Encode(jira.SearchResponse{Issues: []*jira.Issue{mk("TEST-1"), mk("TEST-2")}})
	}))
	defer srv.Close()

	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()
	seedRankIssue(t, database, "TEST-1", "1|old1:")
	seedRankIssue(t, database, "TEST-2", "1|old2:")

	cfg := &config.Config{SyncSources: []config.SyncSource{{Name: "TEST", Projects: []string{"TEST"}}}}
	e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), cfg)

	ch, err := e.ReconcileFields(context.Background(), "", []string{"rank"})
	if err != nil {
		t.Fatalf("ReconcileFields: %v", err)
	}
	var changed, refetched int
	var doneErr error
	for p := range ch {
		if p.Done {
			changed, refetched, doneErr = p.Changed, p.Refetched, p.Err
		}
	}
	if doneErr != nil {
		t.Fatalf("reconcile error: %v", doneErr)
	}
	if changed != 2 || refetched != 2 {
		t.Errorf("changed=%d refetched=%d, want 2 and 2 (both applied directly)", changed, refetched)
	}
	if refetchRequests != 0 {
		t.Errorf("refetch API requests = %d, want 0 (direct apply must not re-fetch)", refetchRequests)
	}
	// Both the rank column and raw_json must carry the fresh scan value.
	for _, key := range []string{"TEST-1", "TEST-2"} {
		var col, raw string
		if err := database.QueryRow(`SELECT i.rank, b.raw_json FROM issues i LEFT JOIN issue_blobs b ON b.issue_key = i.key WHERE i.key = '`+key+`'`).Scan(&col, &raw); err != nil {
			t.Fatalf("querying %s: %v", key, err)
		}
		if col != "1|fresh:" {
			t.Errorf("%s rank column = %q, want %q", key, col, "1|fresh:")
		}
		if got := string(parseIssueFields(raw)["customfield_10019"]); got != `"1|fresh:"` {
			t.Errorf("%s raw_json rank = %s, want \"1|fresh:\"", key, got)
		}
	}
}

func TestReconcileFields_RefetchFailureSurfacesError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/rest/api/3/search/jql"):
			f, _ := json.Marshal(map[string]interface{}{"summary": "x", "customfield_10019": "1|fresh:"})
			json.NewEncoder(w).Encode(jira.SearchResponse{Issues: []*jira.Issue{{ID: "TEST-1", Key: "TEST-1", Fields: f}}})
		case strings.HasPrefix(r.URL.Path, "/rest/api/3/issue/bulkfetch"):
			http.Error(w, `{"errorMessages":["boom"]}`, http.StatusInternalServerError)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()
	seedRankIssue(t, database, "TEST-1", "1|old:")

	cfg := &config.Config{SyncSources: []config.SyncSource{{Name: "TEST", Projects: []string{"TEST"}}}}
	e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), cfg)

	ch, err := e.ReconcileFields(context.Background(), "", []string{"rank"})
	if err != nil {
		t.Fatalf("ReconcileFields: %v", err)
	}
	var doneErr error
	var changed, refetched int
	for p := range ch {
		if p.Done {
			doneErr = p.Err
			changed = p.Changed
			refetched = p.Refetched
		}
	}
	if doneErr == nil {
		t.Error("expected reconcile Done event to carry the refetch error")
	}
	if changed != 1 || refetched != 0 {
		t.Errorf("changed=%d refetched=%d, want 1 and 0", changed, refetched)
	}
}

func TestReconcileFields_UnknownFieldSkipped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("no Jira request expected for an unknown field, got %s", r.URL.Path)
	}))
	defer srv.Close()

	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()

	cfg := &config.Config{SyncSources: []config.SyncSource{{Name: "TEST", Projects: []string{"TEST"}}}}
	e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), cfg)

	ch, err := e.ReconcileFields(context.Background(), "", []string{"does_not_exist"})
	if err != nil {
		t.Fatalf("ReconcileFields: %v", err)
	}
	for p := range ch {
		t.Errorf("expected no progress events for an unknown field, got %+v", p)
	}
}

func TestFullSyncOverdue(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()

	old := time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
	recent := time.Now().Add(-1 * time.Hour).UTC().Format(time.RFC3339)
	// ORPHAN has no configured source; it must never be reported even though its
	// last_full_sync is stale — a source removed from config must stop warning.
	if _, err := database.Exec(
		`INSERT INTO sync_metadata (project, last_full_sync) VALUES ('STALE', ?), ('FRESH', ?), ('NEVER', NULL), ('ORPHAN', ?)`,
		old, recent, old); err != nil {
		t.Fatalf("seeding sync_metadata: %v", err)
	}

	cfg := &config.Config{
		Sync: config.SyncConfig{FullSyncWarningAge: "24h"},
		SyncSources: []config.SyncSource{
			{Name: "STALE"}, {Name: "FRESH"}, {Name: "NEVER"},
		},
	}
	e := New(database, nil, cfg)

	stale := e.FullSyncOverdue("")
	got := map[string]bool{}
	for _, s := range stale {
		got[s] = true
	}
	if !got["STALE"] || !got["NEVER"] {
		t.Errorf("expected STALE and NEVER overdue, got %v", stale)
	}
	if got["FRESH"] {
		t.Errorf("FRESH should not be overdue, got %v", stale)
	}
	if got["ORPHAN"] {
		t.Errorf("ORPHAN is not a configured source; must not be overdue, got %v", stale)
	}

	// Source filter restricts the check.
	if filtered := e.FullSyncOverdue("FRESH"); len(filtered) != 0 {
		t.Errorf("FullSyncOverdue(FRESH) = %v, want empty", filtered)
	}
}

// registerRankColumn registers "rank" (customfield_10019) as a custom column so
// ReconcileFields can resolve it. Shared by the scope/cadence tests.
func registerRankColumn(t *testing.T, database db.Store) {
	t.Helper()
	if err := database.UpsertFieldMapping(&db.FieldMapping{
		JiraID: "customfield_10019", JiraName: "Rank", Name: "rank",
		Type: "text", IsCustom: true, IsColumn: false,
	}); err != nil {
		t.Fatalf("UpsertFieldMapping: %v", err)
	}
	if err := database.EnsureColumn("rank", "TEXT"); err != nil {
		t.Fatalf("EnsureColumn: %v", err)
	}
	if err := database.MarkFieldAsColumn("customfield_10019"); err != nil {
		t.Fatalf("MarkFieldAsColumn: %v", err)
	}
}

func TestReconcileFields_ScopeAppliedToJQL(t *testing.T) {
	var gotJQL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/rest/api/3/search/jql") {
			t.Errorf("unexpected request to %s", r.URL.Path)
			return
		}
		var body struct {
			JQL string `json:"jql"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotJQL = body.JQL
		json.NewEncoder(w).Encode(jira.SearchResponse{}) // empty page ends the scan
	}))
	defer srv.Close()

	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()
	registerRankColumn(t, database)

	cfg := &config.Config{
		Sync:        config.SyncConfig{ReconcileScope: "statusCategory != Done"},
		SyncSources: []config.SyncSource{{Name: "TEST", Projects: []string{"TEST"}}},
	}
	e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), cfg)

	ch, err := e.ReconcileFields(context.Background(), "", []string{"rank"})
	if err != nil {
		t.Fatalf("ReconcileFields: %v", err)
	}
	for range ch {
	}
	if !strings.Contains(gotJQL, "statusCategory != Done") {
		t.Errorf("scan JQL = %q, want it to include the configured scope", gotJQL)
	}
	if !strings.Contains(gotJQL, `project in ("TEST")`) {
		t.Errorf("scan JQL = %q, want it to retain the source scope", gotJQL)
	}
}

func TestReconcileFields_CadenceSkipsRecent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("no Jira request expected: source reconciled within interval, got %s", r.URL.Path)
	}))
	defer srv.Close()

	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()
	registerRankColumn(t, database)

	// Stamp a reconcile that just happened: the cadence gate must skip the scan.
	if err := database.UpdateReconcileMeta("TEST"); err != nil {
		t.Fatalf("UpdateReconcileMeta: %v", err)
	}

	cfg := &config.Config{
		Sync:        config.SyncConfig{ReconcileInterval: "24h"},
		SyncSources: []config.SyncSource{{Name: "TEST", Projects: []string{"TEST"}}},
	}
	e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), cfg)

	ch, err := e.ReconcileFields(context.Background(), "", []string{"rank"})
	if err != nil {
		t.Fatalf("ReconcileFields: %v", err)
	}
	var skipped, scanned int
	for p := range ch {
		if p.Done {
			if !p.CadenceSkipped {
				t.Errorf("expected CadenceSkipped on Done event, got %+v", p)
			}
			skipped++
		}
		scanned += p.Scanned
	}
	if skipped != 1 {
		t.Errorf("expected 1 skipped Done event, got %d", skipped)
	}
	if scanned != 0 {
		t.Errorf("expected 0 issues scanned when skipped, got %d", scanned)
	}
}

// A failed re-fetch must leave the previously stored rank intact: the pass
// fetches every drifted issue before writing, so a mid-fetch failure never
// overwrites the last-known-good ordering with partial data.
func TestReconcileFields_RefetchFailurePreservesStoredRank(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/rest/api/3/search/jql"):
			f, _ := json.Marshal(map[string]interface{}{"summary": "x", "customfield_10019": "1|fresh:"})
			json.NewEncoder(w).Encode(jira.SearchResponse{Issues: []*jira.Issue{{ID: "TEST-1", Key: "TEST-1", Fields: f}}})
		case strings.HasPrefix(r.URL.Path, "/rest/api/3/issue/bulkfetch"):
			http.Error(w, `{"errorMessages":["boom"]}`, http.StatusInternalServerError)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()
	seedRankIssue(t, database, "TEST-1", "1|old:")

	cfg := &config.Config{SyncSources: []config.SyncSource{{Name: "TEST", Projects: []string{"TEST"}}}}
	e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), cfg)

	ch, err := e.ReconcileFields(context.Background(), "", []string{"rank"})
	if err != nil {
		t.Fatalf("ReconcileFields: %v", err)
	}
	var doneErr error
	for p := range ch {
		if p.Done {
			doneErr = p.Err
		}
	}
	if doneErr == nil {
		t.Error("expected reconcile to surface the re-fetch error")
	}
	var gotRank string
	if err := database.QueryRow(`SELECT rank FROM issues WHERE key = 'TEST-1'`).Scan(&gotRank); err != nil {
		t.Fatalf("querying rank: %v", err)
	}
	if gotRank != "1|old:" {
		t.Errorf("stored rank = %q, want %q (prior snapshot preserved on failure)", gotRank, "1|old:")
	}
}

// ReconcileBoard resolves a board's filter JQL and reconciles only that subset,
// stamping freshness under "board:<id>" — never under a sync source.
func TestReconcileBoard_RefreshesScopeAndStampsBoardKey(t *testing.T) {
	const newRank = "1|fresh:"
	var scanJQL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/agile/1.0/board/7/configuration":
			json.NewEncoder(w).Encode(jira.BoardConfiguration{Filter: jira.BoardFilterRef{ID: "100"}})
		case r.URL.Path == "/rest/api/3/filter/100":
			json.NewEncoder(w).Encode(jira.Filter{JQL: `project = "TEST"`})
		case strings.HasPrefix(r.URL.Path, "/rest/api/3/search/jql"):
			var body struct {
				JQL string `json:"jql"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			scanJQL = body.JQL
			f, _ := json.Marshal(map[string]interface{}{"summary": "x", "customfield_10019": newRank})
			json.NewEncoder(w).Encode(jira.SearchResponse{Issues: []*jira.Issue{{ID: "TEST-1", Key: "TEST-1", Fields: f}}})
		case strings.HasPrefix(r.URL.Path, "/rest/api/3/issue/bulkfetch"):
			f, _ := json.Marshal(map[string]interface{}{"summary": "x", "customfield_10019": newRank})
			json.NewEncoder(w).Encode(jira.BulkFetchIssuesResult{Issues: []*jira.Issue{{ID: "TEST-1", Key: "TEST-1", Fields: f}}})
		case strings.HasPrefix(r.URL.Path, "/rest/api/3/changelog/bulkfetch"):
			json.NewEncoder(w).Encode(jira.BulkChangelogResponse{})
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()
	seedRankIssue(t, database, "TEST-1", "1|old:")

	cfg := &config.Config{SyncSources: []config.SyncSource{{Name: "TEST", Projects: []string{"TEST"}}}}
	e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), cfg)

	ch, err := e.ReconcileBoard(context.Background(), 7, "0", []string{"rank"})
	if err != nil {
		t.Fatalf("ReconcileBoard: %v", err)
	}
	var refetched int
	for p := range ch {
		if p.Done {
			if p.Err != nil {
				t.Fatalf("reconcile error: %v", p.Err)
			}
			refetched += p.Refetched
		}
	}
	if refetched != 1 {
		t.Errorf("refetched = %d, want 1", refetched)
	}
	if !strings.Contains(scanJQL, `project = "TEST"`) {
		t.Errorf("scan JQL = %q, want it to use the board filter JQL", scanJQL)
	}

	var gotRank string
	if err := database.QueryRow(`SELECT rank FROM issues WHERE key = 'TEST-1'`).Scan(&gotRank); err != nil {
		t.Fatalf("querying rank: %v", err)
	}
	if gotRank != newRank {
		t.Errorf("stored rank = %q, want %q", gotRank, newRank)
	}

	// Freshness is stamped under the board key, not any source.
	if ts, _ := database.GetLastReconcile(BoardReconcileKey(7)); ts == "" {
		t.Error("expected last_reconcile stamped under board:7")
	}
	if ts, _ := database.GetLastReconcile("TEST"); ts != "" {
		t.Errorf("source TEST must NOT be marked reconciled by a board pass, got %q", ts)
	}
}

// A scope reconciled within its interval is skipped without any Jira request.
func TestReconcileScoped_CadenceSkipsByKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("no Jira request expected: scope reconciled within interval, got %s", r.URL.Path)
	}))
	defer srv.Close()

	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()
	registerRankColumn(t, database)
	if err := database.UpdateReconcileMeta(BoardReconcileKey(7)); err != nil {
		t.Fatalf("UpdateReconcileMeta: %v", err)
	}

	cfg := &config.Config{}
	e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), cfg)

	ch, err := e.ReconcileScoped(context.Background(), BoardReconcileKey(7), `project = "TEST"`, "24h", []string{"rank"})
	if err != nil {
		t.Fatalf("ReconcileScoped: %v", err)
	}
	var skipped int
	for p := range ch {
		if p.Done && p.CadenceSkipped {
			skipped++
		}
	}
	if skipped != 1 {
		t.Errorf("expected 1 cadence-skipped Done event, got %d", skipped)
	}
}

func TestAppendJQLClause_PreservesOrderBy(t *testing.T) {
	tests := []struct {
		name   string
		base   string
		clause string
		want   string
	}{
		{
			name:   "trailing ORDER BY stays outside parens",
			base:   `project = ENG ORDER BY Rank ASC`,
			clause: `fixVersion is EMPTY`,
			want:   `(project = ENG) AND (fixVersion is EMPTY) ORDER BY Rank ASC`,
		},
		{
			name:   "order by inside quotes is ignored",
			base:   `summary ~ "order by date" ORDER BY updated DESC`,
			clause: `statusCategory != Done`,
			want:   `(summary ~ "order by date") AND (statusCategory != Done) ORDER BY updated DESC`,
		},
		{
			name:   "order by only base JQL",
			base:   `ORDER BY Rank ASC`,
			clause: `status != Done`,
			want:   `(status != Done) ORDER BY Rank ASC`,
		},
		{
			name:   "no order by",
			base:   `project = ENG`,
			clause: `statusCategory != Done`,
			want:   `(project = ENG) AND (statusCategory != Done)`,
		},
		{
			name:   "utf-8 multi-byte characters shrinking on uppercase do not panic or mis-slice",
			base:   "summary ~ \"İstanbul ııı\" ORDER BY Rank ASC",
			clause: `fixVersion is EMPTY`,
			want:   "(summary ~ \"İstanbul ııı\") AND (fixVersion is EMPTY) ORDER BY Rank ASC",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := appendJQLClause(tc.base, tc.clause); got != tc.want {
				t.Errorf("appendJQLClause(%q, %q) = %q, want %q", tc.base, tc.clause, got, tc.want)
			}
		})
	}
}

func TestReconcileBoard_KanbanSubQueryAndOrderBy(t *testing.T) {
	var scanJQL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/agile/1.0/board/15/configuration":
			_ = json.NewEncoder(w).Encode(jira.BoardConfiguration{
				ID:       15,
				Type:     "kanban",
				Filter:   jira.BoardFilterRef{ID: "200"},
				SubQuery: &jira.BoardSubQuery{Query: "fixVersion in unreleasedVersions() OR fixVersion is EMPTY"},
			})
		case "/rest/api/3/filter/200":
			_ = json.NewEncoder(w).Encode(jira.Filter{
				ID:  "200",
				JQL: `project = "TEST" ORDER BY Rank ASC`,
			})
		case "/rest/api/3/search/jql":
			var body struct {
				JQL string `json:"jql"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			scanJQL = body.JQL
			_ = json.NewEncoder(w).Encode(jira.SearchResponse{})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	database, err := db.Open(filepath.Join(t.TempDir(), "kanban.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()
	registerRankColumn(t, database)

	cfg := &config.Config{}
	cfg.Sync.ReconcileScope = `statusCategory != Done`
	e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), cfg)

	ch, err := e.ReconcileBoard(context.Background(), 15, "0", []string{"rank"})
	if err != nil {
		t.Fatalf("ReconcileBoard: %v", err)
	}
	for p := range ch {
		if p.Err != nil {
			t.Fatalf("progress err: %v", p.Err)
		}
	}

	want := `((project = "TEST") AND (fixVersion in unreleasedVersions() OR fixVersion is EMPTY)) AND (statusCategory != Done) ORDER BY Rank ASC`
	if scanJQL != want {
		t.Errorf("scanJQL = %q, want %q", scanJQL, want)
	}
}

func TestReconcileBoard_Filter403FallbackAnd401NoFallback(t *testing.T) {
	t.Run("403 on filter falls back to Software 1.0 board endpoint and captures board_issues", func(t *testing.T) {
		const newRank = "1|fresh:"
		var boardEndpointCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/rest/agile/1.0/board/7/configuration":
				_ = json.NewEncoder(w).Encode(jira.BoardConfiguration{
					ID:     7,
					Filter: jira.BoardFilterRef{ID: "100"},
				})
			case "/rest/api/3/filter/100":
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"errorMessages":["filter private"]}`))
			case "/rest/software/1.0/board/7/issue":
				boardEndpointCalls.Add(1)
				f1, _ := json.Marshal(map[string]any{"summary": "one", "customfield_10019": newRank})
				f2, _ := json.Marshal(map[string]any{"summary": "two", "customfield_10019": "1|same:"})
				_ = json.NewEncoder(w).Encode(jira.SoftwareIssuePage{
					IsLast: true,
					Issues: []*jira.Issue{
						{ID: "1001", Key: "TEST-1", Fields: f1},
						{ID: "1002", Key: "TEST-2", Fields: f2},
					},
				})
			case "/rest/api/3/issue/bulkfetch":
				f1, _ := json.Marshal(map[string]any{"summary": "one", "customfield_10019": newRank})
				_ = json.NewEncoder(w).Encode(jira.BulkFetchIssuesResult{
					Issues: []*jira.Issue{{ID: "1001", Key: "TEST-1", Fields: f1}},
				})
			case "/rest/api/3/changelog/bulkfetch":
				_ = json.NewEncoder(w).Encode(jira.BulkChangelogResponse{})
			default:
				t.Errorf("unexpected request %s", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		database, err := db.Open(filepath.Join(t.TempDir(), "fallback.db"))
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer database.Close()
		seedRankIssue(t, database, "TEST-1", "1|old:")
		seedRankIssue(t, database, "TEST-2", "1|same:")

		e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), &config.Config{})
		ch, err := e.ReconcileBoard(context.Background(), 7, "0", []string{"rank"})
		if err != nil {
			t.Fatalf("ReconcileBoard: %v", err)
		}
		for p := range ch {
			if p.Err != nil {
				t.Fatalf("reconcile err: %v", p.Err)
			}
		}

		if boardEndpointCalls.Load() != 1 {
			t.Errorf("board endpoint calls = %d, want 1", boardEndpointCalls.Load())
		}
		var gotRank string
		if err := database.QueryRow(`SELECT rank FROM issues WHERE key = 'TEST-1'`).Scan(&gotRank); err != nil {
			t.Fatalf("query rank: %v", err)
		}
		if gotRank != newRank {
			t.Errorf("TEST-1 rank = %q, want %q", gotRank, newRank)
		}
		members, err := database.ListBoardMembership(context.Background(), 7, false)
		if err != nil {
			t.Fatalf("ListBoardMembership: %v", err)
		}
		if !reflect.DeepEqual(members, []string{"TEST-1", "TEST-2"}) {
			t.Errorf("board_issues = %v, want [TEST-1 TEST-2]", members)
		}
		if ts, _ := database.GetLastReconcile(BoardReconcileKey(7)); ts == "" {
			t.Error("expected last_reconcile stamped under board:7")
		}
	})

	t.Run("401 on filter does NOT fall back to board endpoint", func(t *testing.T) {
		var boardEndpointCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/rest/agile/1.0/board/7/configuration":
				_ = json.NewEncoder(w).Encode(jira.BoardConfiguration{
					ID:     7,
					Filter: jira.BoardFilterRef{ID: "100"},
				})
			case "/rest/api/3/filter/100":
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"errorMessages":["unauthorized"]}`))
			case "/rest/software/1.0/board/7/issue":
				boardEndpointCalls.Add(1)
				_ = json.NewEncoder(w).Encode(jira.SoftwareIssuePage{IsLast: true})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		database, err := db.Open(filepath.Join(t.TempDir(), "auth401.db"))
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer database.Close()
		registerRankColumn(t, database)

		e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), &config.Config{})
		_, err = e.ReconcileBoard(context.Background(), 7, "0", []string{"rank"})
		var authErr *jira.AuthError
		if !errors.As(err, &authErr) || authErr.StatusCode != http.StatusUnauthorized {
			t.Fatalf("err = %v, want *jira.AuthError(401)", err)
		}
		if boardEndpointCalls.Load() != 0 {
			t.Errorf("boardEndpointCalls = %d, want 0 (401 must not fall back)", boardEndpointCalls.Load())
		}
	})

	t.Run("UseBoardEndpoint preserves board_issues and cadence on mid-stream error", func(t *testing.T) {
		var failPage2 atomic.Bool
		failPage2.Store(true)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/rest/software/1.0/board/9/issue" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if r.URL.Query().Get("nextPageToken") == "" {
				f, _ := json.Marshal(map[string]any{"customfield_10019": "1|same:"})
				_ = json.NewEncoder(w).Encode(jira.SoftwareIssuePage{
					NextPageToken: "p2",
					IsLast:        false,
					Issues:        []*jira.Issue{{ID: "1", Key: "TEST-1", Fields: f}},
				})
				return
			}
			if failPage2.Load() {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"errorMessages":["page 2 failed"]}`))
				return
			}
			f, _ := json.Marshal(map[string]any{"customfield_10019": "1|same:"})
			_ = json.NewEncoder(w).Encode(jira.SoftwareIssuePage{
				IsLast: true,
				Issues: []*jira.Issue{{ID: "2", Key: "TEST-2", Fields: f}},
			})
		}))
		defer srv.Close()

		database, err := db.Open(filepath.Join(t.TempDir(), "midstream.db"))
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer database.Close()
		seedRankIssue(t, database, "TEST-1", "1|same:")
		seedRankIssue(t, database, "TEST-2", "1|same:")
		if err := database.ReplaceBoardMembership(context.Background(), 9, false, []string{"OLD-1"}); err != nil {
			t.Fatalf("seed membership: %v", err)
		}

		e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), &config.Config{})
		ch, err := e.ReconcileBoardWithOptions(context.Background(), 9, "0", []string{"rank"}, ReconcileBoardOptions{
			UseBoardEndpoint: true,
		})
		if err != nil {
			t.Fatalf("ReconcileBoardWithOptions: %v", err)
		}
		var sawErr error
		for p := range ch {
			if p.Err != nil {
				sawErr = p.Err
			}
		}
		if sawErr == nil {
			t.Fatal("expected stream error on page 2")
		}
		members, err := database.ListBoardMembership(context.Background(), 9, false)
		if err != nil || !reflect.DeepEqual(members, []string{"OLD-1"}) {
			t.Fatalf("board_issues after mid-stream error = (%v, %v), want [OLD-1] preserved", members, err)
		}
		if ts, _ := database.GetLastReconcile(BoardReconcileKey(9)); ts != "" {
			t.Fatalf("last_reconcile stamped %q despite mid-stream error", ts)
		}

		// Clean second run persists full membership and stamps cadence.
		failPage2.Store(false)
		ch2, err := e.ReconcileBoardWithOptions(context.Background(), 9, "0", []string{"rank"}, ReconcileBoardOptions{
			UseBoardEndpoint: true,
		})
		if err != nil {
			t.Fatalf("ReconcileBoardWithOptions(clean): %v", err)
		}
		for p := range ch2 {
			if p.Err != nil {
				t.Fatalf("unexpected clean err: %v", p.Err)
			}
		}
		members2, err := database.ListBoardMembership(context.Background(), 9, false)
		if err != nil || !reflect.DeepEqual(members2, []string{"TEST-1", "TEST-2"}) {
			t.Fatalf("board_issues after clean run = (%v, %v), want [TEST-1 TEST-2]", members2, err)
		}
		if ts, _ := database.GetLastReconcile(BoardReconcileKey(9)); ts == "" {
			t.Fatal("expected last_reconcile stamped after clean run")
		}
	})
}
