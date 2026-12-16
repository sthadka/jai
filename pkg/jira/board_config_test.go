package jira

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestBoardDiscovery_SearchGetAndByFilter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/agile/1.0/board":
			q := r.URL.Query()
			if q.Get("includePrivate") != "true" ||
				q.Get("filterId") != "501" ||
				q.Get("accountIdLocation") != "acct-1" ||
				q.Get("projectLocation") != "ENG" ||
				q.Get("negateLocationFiltering") != "true" ||
				q.Get("orderBy") != "name" ||
				q.Get("expand") != "admins" {
				t.Errorf("unexpected query params: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{
				"isLast": true,
				"maxResults": 50,
				"startAt": 0,
				"total": 1,
				"values": [{
					"id": 12,
					"name": "Team Board",
					"type": "scrum",
					"favourite": true,
					"canEdit": true,
					"isPrivate": false,
					"location": {
						"projectId": 10040,
						"projectKey": "ENG",
						"projectName": "Engineering",
						"projectTypeKey": "software",
						"displayName": "Engineering (ENG)",
						"name": "Engineering",
						"avatarURI": "/avatar.png",
						"userAccountId": "acct-1",
						"userId": "999"
					}
				}]
			}`))
		case "/rest/agile/1.0/board/12":
			_, _ = w.Write([]byte(`{
				"id": 12,
				"name": "Personal Board",
				"type": "kanban",
				"favourite": true,
				"canEdit": true,
				"isPrivate": true,
				"location": {
					"type": "user",
					"userAccountId": "acct-personal",
					"userId": 777
				}
			}`))
		case "/rest/agile/1.0/board/filter/501":
			if r.URL.Query().Get("startAt") != "10" || r.URL.Query().Get("maxResults") != "25" {
				t.Errorf("unexpected filter board query: %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(BoardSearchResponse{
				IsLast: true,
				Total:  1,
				Values: []Board{{ID: 12, Name: "Team Board", Type: "scrum"}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	ctx := context.Background()

	resp, err := c.SearchBoards(ctx, BoardSearchOptions{
		IncludePrivate:          true,
		FilterID:                "501",
		AccountIDLocation:       "acct-1",
		ProjectLocation:         "ENG",
		NegateLocationFiltering: true,
		OrderBy:                 "name",
		Expand:                  "admins",
	})
	if err != nil {
		t.Fatalf("SearchBoards: %v", err)
	}
	if len(resp.Values) != 1 {
		t.Fatalf("len(Values) = %d, want 1", len(resp.Values))
	}
	b := resp.Values[0]
	if !b.Favourite || !b.CanEdit || b.IsPrivate {
		t.Errorf("flags = (%v, %v, %v), want (true, true, false)", b.Favourite, b.CanEdit, b.IsPrivate)
	}
	if b.Location == nil || b.Location.ProjectID != "10040" || b.Location.UserID != "999" || b.Location.ProjectKey != "ENG" {
		t.Errorf("Location = %+v", b.Location)
	}

	single, err := c.GetBoard(ctx, 12)
	if err != nil {
		t.Fatalf("GetBoard: %v", err)
	}
	if !single.IsPrivate || single.Location == nil || single.Location.Type != "user" || single.Location.UserID != "777" {
		t.Errorf("GetBoard = %+v", single)
	}

	byFilter, err := c.GetBoardsByFilterID(ctx, "501", 10, 25)
	if err != nil || len(byFilter.Values) != 1 || byFilter.Values[0].ID != 12 {
		t.Fatalf("GetBoardsByFilterID = (%+v, %v)", byFilter, err)
	}

	if _, err := c.GetBoardsByFilterID(ctx, "   ", 0, 50); err == nil {
		t.Fatal("expected error for empty filterID")
	}
}

func TestBoardDiscovery_OmitsUnsetOptionalQueryParams(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Path+"?"+r.URL.RawQuery)
		_ = json.NewEncoder(w).Encode(BoardSearchResponse{IsLast: true})
	}))
	defer srv.Close()

	c := newTestClient(srv)
	ctx := context.Background()

	if _, err := c.SearchBoards(ctx, BoardSearchOptions{}); err != nil {
		t.Fatalf("SearchBoards(zero): %v", err)
	}
	if _, err := c.SearchBoards(ctx, BoardSearchOptions{
		ProjectKeyOrID: "   ",
		Name:           " ",
		FilterID:       "\t",
		OrderBy:        " ",
		Expand:         "",
	}); err != nil {
		t.Fatalf("SearchBoards(whitespace): %v", err)
	}
	if _, err := c.GetBoardsByFilterID(ctx, "501", 0, 0); err != nil {
		t.Fatalf("GetBoardsByFilterID(default): %v", err)
	}

	want := []string{
		"/rest/agile/1.0/board?maxResults=50",
		"/rest/agile/1.0/board?maxResults=50",
		"/rest/agile/1.0/board/filter/501?maxResults=50",
	}
	if len(queries) != len(want) {
		t.Fatalf("queries = %v, want %v", queries, want)
	}
	for i := range want {
		if queries[i] != want[i] {
			t.Errorf("query[%d] = %q, want %q", i, queries[i], want[i])
		}
	}
}

func TestBoardConfiguration_DecodingVariants(t *testing.T) {
	t.Run("scrum board with numeric IDs and field estimation", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/rest/agile/1.0/board/10/configuration" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(`{
				"id": 10,
				"name": "Scrum Board",
				"type": "scrum",
				"location": {"type": "project", "projectKeyOrId": "ENG", "id": 10010, "key": "ENG"},
				"filter": {"id": 2001, "self": "https://example.atlassian.net/rest/api/3/filter/2001"},
				"columnConfig": {
					"constraintType": "none",
					"columns": [
						{"name": "To Do", "statuses": [{"id": 1}, {"id": "4"}]},
						{"name": "Done", "statuses": [{"id": "5"}]}
					]
				},
				"estimation": {
					"type": "field",
					"field": {"fieldId": "customfield_10016", "displayName": "Story Points"}
				},
				"ranking": {"rankCustomFieldId": "10019"}
			}`))
		}))
		defer srv.Close()

		cfg, err := newTestClient(srv).GetBoardConfiguration(context.Background(), 10)
		if err != nil {
			t.Fatalf("GetBoardConfiguration: %v", err)
		}
		if cfg.Filter.ID != "2001" {
			t.Errorf("Filter.ID = %q, want 2001", cfg.Filter.ID)
		}
		if cfg.Location == nil || cfg.Location.Type != "project" || cfg.Location.ProjectKeyOrID != "ENG" || cfg.Location.ID != "10010" {
			t.Errorf("Location = %+v", cfg.Location)
		}
		if len(cfg.ColumnConfig.Columns) != 2 || cfg.ColumnConfig.Columns[0].Statuses[0].ID != "1" || cfg.ColumnConfig.Columns[0].Statuses[1].ID != "4" {
			t.Errorf("ColumnConfig = %+v", cfg.ColumnConfig)
		}
		if cfg.Estimation == nil || cfg.Estimation.Type != "field" || cfg.Estimation.Field == nil || cfg.Estimation.Field.FieldID != "customfield_10016" {
			t.Errorf("Estimation = %+v", cfg.Estimation)
		}
		if cfg.Ranking == nil || cfg.Ranking.RankCustomFieldID != 10019 {
			t.Errorf("Ranking = %+v, want RankCustomFieldID=10019", cfg.Ranking)
		}
	})

	t.Run("kanban board with subQuery, WIP min/max, constraintType, user location", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{
				"id": 20,
				"name": "Kanban Personal",
				"type": "kanban",
				"location": {"type": "user", "userAccountId": "5b10a284"},
				"filter": {"id": "3002"},
				"subQuery": {"query": "fixVersion in unreleasedVersions() OR fixVersion is EMPTY"},
				"columnConfig": {
					"constraintType": "issueCountExclSubs",
					"columns": [
						{"name": "In Progress", "min": 2, "max": 6, "statuses": [{"id": "3"}]}
					]
				},
				"estimation": {"type": "issueCount"},
				"ranking": {"rankCustomFieldId": 10019}
			}`))
		}))
		defer srv.Close()

		cfg, err := newTestClient(srv).GetBoardConfiguration(context.Background(), 20)
		if err != nil {
			t.Fatalf("GetBoardConfiguration: %v", err)
		}
		if cfg.SubQuery == nil || cfg.SubQuery.Query != "fixVersion in unreleasedVersions() OR fixVersion is EMPTY" {
			t.Errorf("SubQuery = %+v", cfg.SubQuery)
		}
		if cfg.ColumnConfig.ConstraintType != "issueCountExclSubs" {
			t.Errorf("ConstraintType = %q", cfg.ColumnConfig.ConstraintType)
		}
		col := cfg.ColumnConfig.Columns[0]
		if col.Min == nil || *col.Min != 2 || col.Max == nil || *col.Max != 6 {
			t.Errorf("WIP bounds = (%v, %v), want (2, 6)", col.Min, col.Max)
		}
		if cfg.Location == nil || cfg.Location.Type != "user" {
			t.Errorf("Location = %+v", cfg.Location)
		}
		if cfg.Estimation == nil || cfg.Estimation.Type != "issueCount" || cfg.Estimation.Field != nil {
			t.Errorf("Estimation = %+v", cfg.Estimation)
		}
	})

	t.Run("GetFilter decodes full struct and GetBoardFilterJQL fetches configuration once", func(t *testing.T) {
		var cfgCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/rest/agile/1.0/board/7/configuration":
				cfgCalls.Add(1)
				_, _ = w.Write([]byte(`{"id":7,"filter":{"id":100}}`))
			case "/rest/api/3/filter/100":
				_, _ = w.Write([]byte(`{
					"id": 100,
					"name": "Board Filter",
					"jql": "project = ENG ORDER BY Rank ASC",
					"description": "Main board filter",
					"favourite": true
				}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		c := newTestClient(srv)
		jql, err := c.GetBoardFilterJQL(context.Background(), 7)
		if err != nil {
			t.Fatalf("GetBoardFilterJQL: %v", err)
		}
		if jql != "project = ENG ORDER BY Rank ASC" {
			t.Errorf("jql = %q", jql)
		}
		if cfgCalls.Load() != 1 {
			t.Errorf("configuration calls = %d, want 1", cfgCalls.Load())
		}

		f, err := c.GetFilter(context.Background(), "100")
		if err != nil {
			t.Fatalf("GetFilter: %v", err)
		}
		if f.ID != "100" || f.Name != "Board Filter" || !f.Favourite || f.Description != "Main board filter" {
			t.Errorf("Filter = %+v", f)
		}
		if _, err := c.GetFilter(context.Background(), ""); err == nil {
			t.Fatal("expected error for empty filterID")
		}
	})
}
