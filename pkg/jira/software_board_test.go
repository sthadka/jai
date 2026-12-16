package jira

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
)

func TestSoftwareBoard_TokenPaginationAndGuards(t *testing.T) {
	t.Run("multi-page nextPageToken until isLast", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/rest/software/1.0/board/42/issue" {
				t.Errorf("path = %q", r.URL.Path)
			}
			calls.Add(1)
			tok := r.URL.Query().Get("nextPageToken")
			switch tok {
			case "":
				if got := r.URL.Query().Get("fields"); got != "key,status" {
					t.Errorf("fields = %q, want key,status", got)
				}
				if got := r.URL.Query().Get("expand"); got != "changelog" {
					t.Errorf("expand = %q, want changelog", got)
				}
				if got := r.URL.Query().Get("jql"); got != "priority = High" {
					t.Errorf("jql = %q, want priority = High", got)
				}
				if got := r.URL.Query().Get("validateQuery"); got != "false" {
					t.Errorf("validateQuery = %q, want false", got)
				}
				if got := r.URL.Query()["reconcileIssues"]; !reflect.DeepEqual(got, []string{"101", "202"}) {
					t.Errorf("reconcileIssues = %v, want [101 202]", got)
				}
				_ = json.NewEncoder(w).Encode(SoftwareIssuePage{
					Issues:        []*Issue{{ID: "1", Key: "ENG-1"}, {ID: "2", Key: "ENG-2"}},
					NextPageToken: "tok-2",
					IsLast:        false,
				})
			case "tok-2":
				_ = json.NewEncoder(w).Encode(SoftwareIssuePage{
					Issues:        []*Issue{{ID: "3", Key: "ENG-3"}},
					NextPageToken: "ignored-because-isLast",
					IsLast:        true,
				})
			default:
				t.Errorf("unexpected nextPageToken %q", tok)
			}
		}))
		defer srv.Close()

		validate := false
		opts := SoftwareIssuePageOptions{
			JQL:             "priority = High",
			Fields:          []string{"key", "status"},
			Expand:          []string{"changelog"},
			ValidateQuery:   &validate,
			MaxResults:      50,
			ReconcileIssues: []int64{101, 202},
		}

		var got []string
		for page, err := range newTestClient(srv).StreamBoardIssues(context.Background(), 42, opts) {
			if err != nil {
				t.Fatalf("StreamBoardIssues: %v", err)
			}
			for _, iss := range page {
				got = append(got, iss.Key)
			}
		}
		if !reflect.DeepEqual(got, []string{"ENG-1", "ENG-2", "ENG-3"}) {
			t.Errorf("keys = %v, want [ENG-1 ENG-2 ENG-3]", got)
		}
		if calls.Load() != 2 {
			t.Errorf("calls = %d, want 2", calls.Load())
		}
	})

	t.Run("repeated token loop guard", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := calls.Add(1)
			if n > 5 {
				t.Error("infinite loop not prevented")
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_ = json.NewEncoder(w).Encode(SoftwareIssuePage{
				Issues:        []*Issue{{Key: "ENG-1"}},
				NextPageToken: "stuck-token",
				IsLast:        false,
			})
		}))
		defer srv.Close()

		var pages int
		for _, err := range newTestClient(srv).StreamBoardBacklog(context.Background(), 7, SoftwareIssuePageOptions{}) {
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			pages++
		}
		// Page 1 returns "stuck-token" (recorded), page 2 requests with "stuck-token" and gets "stuck-token" again -> stops.
		if calls.Load() != 2 || pages != 2 {
			t.Errorf("calls=%d pages=%d, want 2 and 2", calls.Load(), pages)
		}
	})

	t.Run("empty page stops iteration", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			_ = json.NewEncoder(w).Encode(SoftwareIssuePage{
				Issues:        nil,
				NextPageToken: "unused",
				IsLast:        false,
			})
		}))
		defer srv.Close()

		var count int
		for page, err := range newTestClient(srv).StreamBoardIssues(context.Background(), 9, SoftwareIssuePageOptions{}) {
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			count += len(page)
		}
		if count != 0 || calls.Load() != 1 {
			t.Errorf("count=%d calls=%d, want 0 and 1", count, calls.Load())
		}
	})

	t.Run("early break does not fetch next page", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			_ = json.NewEncoder(w).Encode(SoftwareIssuePage{
				Issues:        []*Issue{{Key: "ENG-1"}},
				NextPageToken: "tok-2",
				IsLast:        false,
			})
		}))
		defer srv.Close()

		for page, err := range newTestClient(srv).StreamBoardIssues(context.Background(), 9, SoftwareIssuePageOptions{}) {
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if len(page) != 1 {
				t.Fatalf("len(page) = %d, want 1", len(page))
			}
			break
		}
		if calls.Load() != 1 {
			t.Errorf("calls = %d, want 1 (streaming must not prefetch)", calls.Load())
		}
	})
}

func TestSoftwareBoard_ErrorsPropagated(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
				_, _ = w.Write([]byte(`{"errorMessages":["denied"]}`))
			}))
			defer srv.Close()

			_, err := newTestClient(srv).GetBoardIssuesPage(context.Background(), 12, SoftwareIssuePageOptions{})
			var authErr *AuthError
			if !errors.As(err, &authErr) {
				t.Fatalf("err = %v, want *AuthError", err)
			}
			if authErr.StatusCode != code {
				t.Errorf("StatusCode = %d, want %d", authErr.StatusCode, code)
			}
		})
	}

	t.Run("404 returns typed APIError", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errorMessages":["board not found"]}`))
		}))
		defer srv.Close()

		_, err := newTestClient(srv).GetBoardBacklogPage(context.Background(), 999, SoftwareIssuePageOptions{})
		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("err = %v, want *APIError", err)
		}
		if apiErr.StatusCode != http.StatusNotFound {
			t.Errorf("StatusCode = %d, want 404", apiErr.StatusCode)
		}
	})
}

func TestSoftwareBoard_EndpointsAndApproximateCounts(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		switch r.URL.Path {
		case "/rest/software/1.0/board/10/sprint/55/issue":
			_ = json.NewEncoder(w).Encode(SoftwareIssuePage{
				Issues: []*Issue{{ID: "1", Key: "ENG-10"}},
				IsLast: true,
			})
		case "/rest/software/1.0/board/10/issue/approximate-count":
			_ = json.NewEncoder(w).Encode(ApproximateCountResponse{Count: 128})
		case "/rest/software/1.0/board/10/backlog/approximate-count":
			_ = json.NewEncoder(w).Encode(ApproximateCountResponse{Count: 47})
		case "/rest/software/1.0/board/10/backlog":
			_ = json.NewEncoder(w).Encode(SoftwareIssuePage{
				Issues: []*Issue{{Key: "ENG-20"}},
				IsLast: true,
			})
		case "/rest/software/1.0/board/10/epic/300/issue":
			_ = json.NewEncoder(w).Encode(SoftwareIssuePage{
				Issues: []*Issue{{Key: "ENG-30"}},
				IsLast: true,
			})
		case "/rest/software/1.0/board/10/epic/none/issue":
			_ = json.NewEncoder(w).Encode(SoftwareIssuePage{
				Issues: []*Issue{{Key: "ENG-31"}},
				IsLast: true,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	ctx := context.Background()

	sprintIssues, err := c.GetBoardSprintIssues(ctx, 10, 55, SoftwareIssuePageOptions{Fields: []string{"key", "summary"}})
	if err != nil || len(sprintIssues) != 1 || sprintIssues[0].Key != "ENG-10" {
		t.Fatalf("GetBoardSprintIssues = (%v, %v)", sprintIssues, err)
	}

	sprintKeys, err := c.GetBoardSprintIssueKeys(ctx, 10, 55)
	if err != nil || !reflect.DeepEqual(sprintKeys, []string{"ENG-10"}) {
		t.Fatalf("GetBoardSprintIssueKeys = (%v, %v)", sprintKeys, err)
	}

	boardCount, err := c.GetBoardIssueApproximateCount(ctx, 10, `status != "Done"`)
	if err != nil || boardCount != 128 {
		t.Fatalf("GetBoardIssueApproximateCount = (%d, %v), want 128", boardCount, err)
	}

	backlogCount, err := c.GetBoardBacklogApproximateCount(ctx, 10, "")
	if err != nil || backlogCount != 47 {
		t.Fatalf("GetBoardBacklogApproximateCount = (%d, %v), want 47", backlogCount, err)
	}

	backlogPage, err := c.GetBoardBacklogPage(ctx, 10, SoftwareIssuePageOptions{MaxResults: 25})
	if err != nil || len(backlogPage.Issues) != 1 || backlogPage.Issues[0].Key != "ENG-20" {
		t.Fatalf("GetBoardBacklogPage = (%v, %v)", backlogPage, err)
	}

	epicPage, err := c.GetBoardEpicIssuesPage(ctx, 10, "300", SoftwareIssuePageOptions{})
	if err != nil || len(epicPage.Issues) != 1 || epicPage.Issues[0].Key != "ENG-30" {
		t.Fatalf("GetBoardEpicIssuesPage(300) = (%v, %v)", epicPage, err)
	}

	for _, noneArg := range []string{"", "none", "NONE"} {
		nonePage, err := c.GetBoardEpicIssuesPage(ctx, 10, noneArg, SoftwareIssuePageOptions{})
		if err != nil || len(nonePage.Issues) != 1 || nonePage.Issues[0].Key != "ENG-31" {
			t.Fatalf("GetBoardEpicIssuesPage(%q) = (%v, %v)", noneArg, nonePage, err)
		}
	}

	// Verify approximate-count includes jql when provided and omits it when empty.
	wantJQL := "/rest/software/1.0/board/10/issue/approximate-count?jql=status+%21%3D+%22Done%22"
	if paths[2] != wantJQL {
		t.Errorf("board approximate-count URI = %q, want %q", paths[2], wantJQL)
	}
	if paths[3] != "/rest/software/1.0/board/10/backlog/approximate-count" {
		t.Errorf("backlog approximate-count URI = %q, want no query string", paths[3])
	}
}
