package jira

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestClient(srv *httptest.Server) *Client {
	return New(srv.URL, "test@example.com", "token123", 100)
}

func TestMySelf(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/api/3/myself" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(MySelf{
			DisplayName:  "Test User",
			EmailAddress: "test@example.com",
		})
	}))
	defer srv.Close()

	client := newTestClient(srv)
	me, err := client.MySelf(context.Background())
	if err != nil {
		t.Fatalf("MySelf: %v", err)
	}
	if me.DisplayName != "Test User" {
		t.Errorf("expected 'Test User', got %q", me.DisplayName)
	}
}

func TestMySelf_Unauthorized(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"errorMessages":["Unauthorized"]}`, code)
		}))

		client := newTestClient(srv)
		_, err := client.MySelf(context.Background())
		srv.Close()

		if err == nil {
			t.Fatalf("status %d: expected error, got nil", code)
		}
		var authErr *AuthError
		if !errors.As(err, &authErr) {
			t.Fatalf("status %d: expected *AuthError, got %T: %v", code, err, err)
		}
		if authErr.StatusCode != code {
			t.Errorf("status %d: AuthError.StatusCode = %d", code, authErr.StatusCode)
		}
	}
}

// TestSearchAll_Unauthorized confirms an auth failure mid-search surfaces an
// *AuthError rather than a swallowed empty result set.
func TestSearchAll_Unauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"errorMessages":["Unauthorized"]}`, http.StatusUnauthorized)
	}))
	defer srv.Close()

	client := newTestClient(srv)

	var gotErr error
	for _, err := range client.SearchAll(context.Background(), "project = TEST", []string{"summary"}) {
		if err != nil {
			gotErr = err
			break
		}
	}
	var authErr *AuthError
	if !errors.As(gotErr, &authErr) {
		t.Fatalf("expected *AuthError from SearchAll, got %T: %v", gotErr, gotErr)
	}
}

func TestFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fields := []*Field{
			{ID: "summary", Name: "Summary", Custom: false, Schema: &FieldSchema{Type: "string"}},
			{ID: "customfield_12345", Name: "Team", Custom: true, Schema: &FieldSchema{Type: "option"}},
		}
		json.NewEncoder(w).Encode(fields)
	}))
	defer srv.Close()

	client := newTestClient(srv)
	fields, err := client.Fields(context.Background())
	if err != nil {
		t.Fatalf("Fields: %v", err)
	}
	if len(fields) != 2 {
		t.Errorf("expected 2 fields, got %d", len(fields))
	}
}

// Priorities are served in rank order; Rank is derived from list position.
func TestPriorities(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/api/3/priority" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]string{
			{"id": "1", "name": "Highest", "statusColor": "#ff0000", "description": "drop everything"},
			{"id": "2", "name": "High", "statusColor": "#ff3300", "description": ""},
			{"id": "3", "name": "Low", "statusColor": "#00ff00", "description": ""},
		})
	}))
	defer srv.Close()

	client := newTestClient(srv)
	ps, err := client.Priorities(context.Background())
	if err != nil {
		t.Fatalf("Priorities: %v", err)
	}
	if len(ps) != 3 {
		t.Fatalf("expected 3 priorities, got %d", len(ps))
	}
	for i, w := range []string{"Highest", "High", "Low"} {
		if ps[i].Name != w {
			t.Errorf("ps[%d].Name = %q, want %q", i, ps[i].Name, w)
		}
		if ps[i].Rank != i {
			t.Errorf("ps[%d].Rank = %d, want %d (list position)", i, ps[i].Rank, i)
		}
	}
	if ps[0].StatusColor != "#ff0000" {
		t.Errorf("ps[0].StatusColor = %q, want #ff0000", ps[0].StatusColor)
	}
}

func TestSearchAll(t *testing.T) {
	callCount := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		resp := SearchResponse{
			Issues: []*Issue{
				{Key: "TEST-1", Fields: json.RawMessage(`{"summary":"Issue 1"}`)},
				{Key: "TEST-2", Fields: json.RawMessage(`{"summary":"Issue 2"}`)},
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := newTestClient(srv)

	var allIssues []*Issue
	for page, err := range client.SearchAll(context.Background(), "project = TEST", []string{"summary"}) {
		if err != nil {
			t.Fatalf("SearchAll error: %v", err)
		}
		allIssues = append(allIssues, page...)
	}

	if len(allIssues) != 2 {
		t.Errorf("expected 2 issues, got %d", len(allIssues))
	}
}

func TestGetIssueChangelog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/api/3/issue/TEST-1" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("expand") != "changelog" {
			t.Errorf("expected expand=changelog, got %q", r.URL.Query().Get("expand"))
		}
		resp := ChangelogResponse{
			Key: "TEST-1",
			Changelog: &Changelog{
				Histories: []ChangelogHistory{
					{
						ID: "100",
						Author: &struct {
							DisplayName string `json:"displayName"`
						}{"Jane Doe"},
						Created: "2026-06-10T14:30:00.000+0000",
						Items: []ChangelogItem{
							{Field: "status", FieldType: "jira", From: "10001", FromString: "In Progress", To: "10002", ToString: "Release Pending"},
						},
					},
					{
						ID: "101",
						Author: &struct {
							DisplayName string `json:"displayName"`
						}{"Bob Smith"},
						Created: "2026-06-01T10:00:00.000+0000",
						Items: []ChangelogItem{
							{Field: "status", FieldType: "jira", From: "10000", FromString: "New", To: "10001", ToString: "In Progress"},
							{Field: "assignee", FieldType: "jira", FromString: "", ToString: "Jane Doe"},
						},
					},
				},
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := newTestClient(srv)
	resp, err := client.GetIssueChangelog(context.Background(), "TEST-1")
	if err != nil {
		t.Fatalf("GetIssueChangelog: %v", err)
	}
	if resp.Key != "TEST-1" {
		t.Errorf("expected key TEST-1, got %q", resp.Key)
	}
	if resp.Changelog == nil {
		t.Fatal("expected changelog, got nil")
	}
	if len(resp.Changelog.Histories) != 2 {
		t.Fatalf("expected 2 histories, got %d", len(resp.Changelog.Histories))
	}
	if resp.Changelog.Histories[0].Items[0].ToString != "Release Pending" {
		t.Errorf("expected 'Release Pending', got %q", resp.Changelog.Histories[0].Items[0].ToString)
	}
	if len(resp.Changelog.Histories[1].Items) != 2 {
		t.Errorf("expected 2 items in second history, got %d", len(resp.Changelog.Histories[1].Items))
	}
}

func TestBulkFetchChangelogs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/api/3/changelog/bulkfetch" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}

		var req BulkChangelogRequest
		json.NewDecoder(r.Body).Decode(&req)
		if len(req.IssueIdsOrKeys) != 2 {
			t.Errorf("expected 2 keys, got %d", len(req.IssueIdsOrKeys))
		}

		resp := BulkChangelogResponse{
			IssueChangeLogs: []IssueChangeLog{
				{
					IssueID: "10042",
					ChangeHistories: []BulkChangeHistory{
						{
							ID: "100",
							Author: &struct {
								DisplayName string `json:"displayName"`
							}{"Jane"},
							Created: 1781101800000, // 2026-06-10T14:30:00Z
							Items:   []ChangelogItem{{Field: "status", FieldType: "jira", ToString: "Done"}},
						},
						{
							ID: "101",
							Author: &struct {
								DisplayName string `json:"displayName"`
							}{"Bob"},
							Created: 1748772000000, // 2026-06-01T10:00:00Z
							Items:   []ChangelogItem{{Field: "status", FieldType: "jira", ToString: "In Progress"}},
						},
					},
				},
				{
					IssueID: "10043",
					ChangeHistories: []BulkChangeHistory{
						{
							ID: "102",
							Author: &struct {
								DisplayName string `json:"displayName"`
							}{"Jane"},
							Created: 1749110400000,
							Items:   []ChangelogItem{{Field: "priority", FieldType: "jira", ToString: "High"}},
						},
					},
				},
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := newTestClient(srv)
	entries, err := client.BulkFetchChangelogs(context.Background(), []string{"TEST-1", "TEST-2"})
	if err != nil {
		t.Fatalf("BulkFetchChangelogs: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 flattened entries, got %d", len(entries))
	}
	if entries[0].IssueID != "10042" {
		t.Errorf("expected issueId 10042, got %q", entries[0].IssueID)
	}
	if entries[0].Created != "2026-06-10T14:30:00Z" {
		t.Errorf("expected RFC3339 created, got %q", entries[0].Created)
	}
	if entries[2].IssueID != "10043" || entries[2].Items[0].ToString != "High" {
		t.Errorf("unexpected last entry: %+v", entries[2])
	}
}

func TestBulkFetchChangelogs_Pagination(t *testing.T) {
	page := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page++

		var reqMap map[string]any
		json.NewDecoder(r.Body).Decode(&reqMap)

		var resp BulkChangelogResponse
		if page == 1 {
			if _, ok := reqMap["nextPageToken"]; ok {
				t.Errorf("first page must not send nextPageToken")
			}
			resp = BulkChangelogResponse{
				NextPageToken: "PAGE2",
				IssueChangeLogs: []IssueChangeLog{
					{IssueID: "10042", ChangeHistories: []BulkChangeHistory{
						{ID: "100", Items: []ChangelogItem{{Field: "status"}}},
						{ID: "101", Items: []ChangelogItem{{Field: "priority"}}},
					}},
					{IssueID: "10043", ChangeHistories: []BulkChangeHistory{
						{ID: "102", Items: []ChangelogItem{{Field: "status"}}},
					}},
				},
			}
		} else {
			if reqMap["nextPageToken"] != "PAGE2" {
				t.Errorf("second page must echo nextPageToken, got %v", reqMap["nextPageToken"])
			}
			resp = BulkChangelogResponse{
				IssueChangeLogs: []IssueChangeLog{
					{IssueID: "10043", ChangeHistories: []BulkChangeHistory{
						{ID: "103", Items: []ChangelogItem{{Field: "assignee"}}},
					}},
					{IssueID: "10044", ChangeHistories: []BulkChangeHistory{
						{ID: "104", Items: []ChangelogItem{{Field: "status"}}},
					}},
				},
			}
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := newTestClient(srv)
	entries, err := client.BulkFetchChangelogs(context.Background(), []string{"TEST-1", "TEST-2", "TEST-3"})
	if err != nil {
		t.Fatalf("BulkFetchChangelogs: %v", err)
	}
	if len(entries) != 5 {
		t.Fatalf("expected 5 entries across 2 pages, got %d", len(entries))
	}
	if page != 2 {
		t.Errorf("expected 2 pages fetched, got %d", page)
	}
}

func TestBulkFetchChangelogs_Empty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(BulkChangelogResponse{})
	}))
	defer srv.Close()

	client := newTestClient(srv)
	entries, err := client.BulkFetchChangelogs(context.Background(), []string{"TEST-1"})
	if err != nil {
		t.Fatalf("BulkFetchChangelogs: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("expected 0 entries, got %d", len(entries))
	}
}

func TestSearchAll_Retry429(t *testing.T) {
	attempt := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempt++
		if attempt < 2 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		resp := SearchResponse{
			Issues: []*Issue{{Key: "TEST-1", Fields: json.RawMessage(`{}`)}},
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := newTestClient(srv)

	var issues []*Issue
	for page, err := range client.SearchAll(context.Background(), "project = TEST", []string{"summary"}) {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		issues = append(issues, page...)
	}
	if len(issues) != 1 {
		t.Errorf("expected 1 issue after retry, got %d", len(issues))
	}
}

func TestGetBoardFilterJQL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/agile/1.0/board/7/configuration":
			json.NewEncoder(w).Encode(BoardConfiguration{Filter: struct {
				ID string `json:"id"`
			}{ID: "100"}})
		case "/rest/api/3/filter/100":
			json.NewEncoder(w).Encode(Filter{JQL: "project = TEST ORDER BY Rank ASC"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	got, err := newTestClient(srv).GetBoardFilterJQL(context.Background(), 7)
	if err != nil {
		t.Fatalf("GetBoardFilterJQL: %v", err)
	}
	if got != "project = TEST ORDER BY Rank ASC" {
		t.Errorf("jql = %q, want the filter's JQL", got)
	}
}

func TestGetBoardFilterJQL_NoFilter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Board configuration with an empty filter id must surface an error
		// rather than reconciling against an empty/garbage scope.
		json.NewEncoder(w).Encode(BoardConfiguration{})
	}))
	defer srv.Close()

	if _, err := newTestClient(srv).GetBoardFilterJQL(context.Background(), 7); err == nil {
		t.Fatal("expected error for board with no backing filter, got nil")
	}
}
