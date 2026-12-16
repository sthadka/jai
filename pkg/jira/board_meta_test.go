package jira

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestBoardMeta_SubResourcesPaginationAndDecoding(t *testing.T) {
	var qfCalls, projCalls, epicCalls, verCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		startAt := r.URL.Query().Get("startAt")
		switch r.URL.Path {
		case "/rest/agile/1.0/board/7/quickfilter":
			qfCalls.Add(1)
			if startAt == "0" {
				_, _ = w.Write([]byte(`{
					"startAt": 0, "maxResults": 50, "isLast": false,
					"values": [{"id": "10", "boardId": "7", "name": "Mine", "jql": "assignee = currentUser()", "description": "My issues", "position": "0"}]
				}`))
			} else {
				_, _ = w.Write([]byte(`{
					"startAt": 1, "maxResults": 50, "isLast": true,
					"values": [{"id": 11, "boardId": 7, "name": "Bugs", "jql": "type = Bug", "position": 1}]
				}`))
			}
		case "/rest/agile/1.0/board/7/features":
			_, _ = w.Write([]byte(`{
				"features": [
					{"boardId": 7, "boardFeature": "BACKLOG", "featureId": "jsw.agility.backlog", "featureType": "BASIC", "state": "ENABLED", "toggleLocked": false, "localisedName": "Backlog"},
					{"boardId": 7, "boardFeature": "SPRINTS", "featureId": "jsw.agility.sprints", "featureType": "BASIC", "state": "DISABLED", "toggleLocked": true}
				]
			}`))
		case "/rest/agile/1.0/board/7/project":
			projCalls.Add(1)
			if startAt == "0" {
				_, _ = w.Write([]byte(`{
					"startAt": 0, "maxResults": 50, "isLast": false,
					"values": [{"id": "10001", "key": "ENG", "name": "Engineering"}]
				}`))
			} else {
				_, _ = w.Write([]byte(`{
					"startAt": 1, "maxResults": 50, "isLast": true,
					"values": [{"id": "10002", "key": "OPS", "name": "Operations"}]
				}`))
			}
		case "/rest/agile/1.0/board/7/epic":
			epicCalls.Add(1)
			if r.URL.Query().Get("done") != "false" {
				t.Errorf("epic done param = %q, want false", r.URL.Query().Get("done"))
			}
			if startAt == "0" {
				_, _ = w.Write([]byte(`{
					"startAt": 0, "maxResults": 50, "isLast": false,
					"values": [{"id": "37", "key": "ENG-100", "name": "Auth", "summary": "Auth overhaul", "done": false, "color": {"key": "color_4"}}]
				}`))
			} else {
				_, _ = w.Write([]byte(`{
					"startAt": 1, "maxResults": 50, "isLast": true,
					"values": [{"id": 38, "key": "ENG-101", "name": "Sync", "summary": "Sync speed", "done": false, "color": {"key": "color_2"}}]
				}`))
			}
		case "/rest/agile/1.0/board/7/version":
			verCalls.Add(1)
			if r.URL.Query().Get("released") != "true" {
				t.Errorf("version released param = %q, want true", r.URL.Query().Get("released"))
			}
			if startAt == "0" {
				_, _ = w.Write([]byte(`{
					"startAt": 0, "maxResults": 50, "isLast": false,
					"values": [{"id": 10000, "projectId": 10001, "name": "v1.0", "released": true, "archived": false, "releaseDate": "2026-01-15"}]
				}`))
			} else {
				_, _ = w.Write([]byte(`{
					"startAt": 1, "maxResults": 50, "isLast": true,
					"values": [{"id": "10001", "projectId": "10001", "name": "v2.0", "released": true, "archived": false}]
				}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	ctx := context.Background()

	qfs, err := c.GetBoardQuickFilters(ctx, 7)
	if err != nil {
		t.Fatalf("GetBoardQuickFilters: %v", err)
	}
	if len(qfs) != 2 || qfCalls.Load() != 2 || qfs[0].ID != 10 || qfs[0].BoardID != 7 || qfs[1].ID != 11 {
		t.Fatalf("quickFilters = (%+v, calls=%d)", qfs, qfCalls.Load())
	}

	feats, err := c.GetBoardFeatures(ctx, 7)
	if err != nil {
		t.Fatalf("GetBoardFeatures: %v", err)
	}
	if len(feats) != 2 || feats[0].BoardFeature != "BACKLOG" || feats[0].State != "ENABLED" || !feats[1].ToggleLocked {
		t.Fatalf("features = %+v", feats)
	}

	projs, err := c.GetBoardProjects(ctx, 7)
	if err != nil {
		t.Fatalf("GetBoardProjects: %v", err)
	}
	if len(projs) != 2 || projCalls.Load() != 2 || projs[0].Key != "ENG" || projs[1].Key != "OPS" {
		t.Fatalf("projects = (%+v, calls=%d)", projs, projCalls.Load())
	}

	doneFalse := false
	epics, err := c.GetBoardEpics(ctx, 7, &doneFalse)
	if err != nil {
		t.Fatalf("GetBoardEpics: %v", err)
	}
	if len(epics) != 2 || epicCalls.Load() != 2 || epics[0].ID != 37 || epics[0].Color.Key != "color_4" || epics[1].ID != 38 {
		t.Fatalf("epics = (%+v, calls=%d)", epics, epicCalls.Load())
	}

	releasedTrue := true
	vers, err := c.GetBoardVersions(ctx, 7, &releasedTrue)
	if err != nil {
		t.Fatalf("GetBoardVersions: %v", err)
	}
	if len(vers) != 2 || verCalls.Load() != 2 || vers[0].ID != "10000" || vers[0].ProjectID != "10001" || vers[1].ID != "10001" {
		t.Fatalf("versions = (%+v, calls=%d)", vers, verCalls.Load())
	}
}

func TestBoardMeta_OmitsNilOptionalFilterParams(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path+"?"+r.URL.RawQuery)
		_, _ = w.Write([]byte(`{"startAt":0,"maxResults":50,"isLast":true,"values":[]}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	ctx := context.Background()

	if _, err := c.GetBoardEpics(ctx, 7, nil); err != nil {
		t.Fatalf("GetBoardEpics(nil): %v", err)
	}
	if _, err := c.GetBoardVersions(ctx, 7, nil); err != nil {
		t.Fatalf("GetBoardVersions(nil): %v", err)
	}

	want := []string{
		"/rest/agile/1.0/board/7/epic?maxResults=50&startAt=0",
		"/rest/agile/1.0/board/7/version?maxResults=50&startAt=0",
	}
	if len(seen) != len(want) {
		t.Fatalf("seen = %v, want %v", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Errorf("request[%d] = %q, want %q", i, seen[i], want[i])
		}
	}
}

func TestBoardMeta_UnsupportedAndAuthErrorSemantics(t *testing.T) {
	for _, code := range []int{http.StatusBadRequest, http.StatusNotFound} {
		t.Run("unsupported "+http.StatusText(code), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
				_, _ = w.Write([]byte(`{"errorMessages":["board does not support this feature"]}`))
			}))
			defer srv.Close()

			c := newTestClient(srv)
			ctx := context.Background()

			for _, call := range []func() error{
				func() error { _, err := c.GetBoardQuickFilters(ctx, 7); return err },
				func() error { _, err := c.GetBoardFeatures(ctx, 7); return err },
				func() error { _, err := c.GetBoardProjects(ctx, 7); return err },
				func() error { _, err := c.GetBoardEpics(ctx, 7, nil); return err },
				func() error { _, err := c.GetBoardVersions(ctx, 7, nil); return err },
			} {
				err := call()
				if !errors.Is(err, ErrBoardFeatureUnsupported) {
					t.Errorf("err = %v, want errors.Is(_, ErrBoardFeatureUnsupported)", err)
				}
				var apiErr *APIError
				if !errors.As(err, &apiErr) || apiErr.StatusCode != code {
					t.Errorf("err = %v, want *APIError with StatusCode %d", err, code)
				}
			}
		})
	}

	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run("auth "+http.StatusText(code)+" not masked", func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
				_, _ = w.Write([]byte(`{"errorMessages":["forbidden"]}`))
			}))
			defer srv.Close()

			c := newTestClient(srv)
			_, err := c.GetBoardFeatures(context.Background(), 7)
			if errors.Is(err, ErrBoardFeatureUnsupported) {
				t.Fatalf("HTTP %d must NOT wrap ErrBoardFeatureUnsupported: %v", code, err)
			}
			var authErr *AuthError
			if !errors.As(err, &authErr) || authErr.StatusCode != code {
				t.Fatalf("err = %v, want *AuthError with StatusCode %d", err, code)
			}
		})
	}
}
