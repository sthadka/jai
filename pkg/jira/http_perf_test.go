package jira

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCooperative429AbortsOnCtxDoneAndCapsWait(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "9999")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"errorMessages":["rate limited"]}`))
	}))
	defer srv.Close()

	c := NewWithClient(srv.URL, srv.Client(), 100)
	// Verify setPause caps at maxRetryAfterWait.
	c.setPause(10 * time.Hour)
	rem := time.Until(time.Unix(0, c.pauseUntil.Load()))
	if rem > maxRetryAfterWait+time.Second {
		t.Fatalf("pauseUntil not capped: rem=%v > %v", rem, maxRetryAfterWait)
	}
	c.pauseUntil.Store(0)

	// Verify 429 sleep aborts immediately when ctx is cancelled.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.doRequest(ctx, http.MethodGet, "/rest/api/3/myself", nil)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatalf("expected context error, got nil")
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("429 wait did not abort promptly on ctx.Done(): elapsed=%v", elapsed)
	}
}

func TestGetSprintsAndSprintIssuesPagination(t *testing.T) {
	var sprintCalls, issueCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		startAt := r.URL.Query().Get("startAt")
		switch r.URL.Path {
		case "/rest/agile/1.0/board/42/sprint":
			sprintCalls.Add(1)
			if startAt == "0" {
				_ = json.NewEncoder(w).Encode(SprintResponse{
					StartAt:    0,
					MaxResults: 2,
					IsLast:     false,
					Values:     []Sprint{{ID: 1, Name: "S1"}, {ID: 2, Name: "S2"}},
				})
			} else {
				_ = json.NewEncoder(w).Encode(SprintResponse{
					StartAt:    2,
					MaxResults: 2,
					IsLast:     true,
					Values:     []Sprint{{ID: 3, Name: "S3"}},
				})
			}
		case "/rest/agile/1.0/sprint/1/issue":
			issueCalls.Add(1)
			if startAt == "0" {
				_ = json.NewEncoder(w).Encode(SprintIssuesResponse{
					StartAt:    0,
					MaxResults: 2,
					Total:      3,
					Issues:     []*Issue{{Key: "A-1"}, {Key: "A-2"}},
				})
			} else {
				_ = json.NewEncoder(w).Encode(SprintIssuesResponse{
					StartAt:    2,
					MaxResults: 2,
					Total:      3,
					Issues:     []*Issue{{Key: "A-3"}},
				})
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewWithClient(srv.URL, srv.Client(), 100)
	sprints, err := c.GetSprints(context.Background(), 42)
	if err != nil {
		t.Fatalf("GetSprints: %v", err)
	}
	if len(sprints) != 3 || sprintCalls.Load() != 2 {
		t.Fatalf("GetSprints got %d sprints in %d calls, want 3 in 2", len(sprints), sprintCalls.Load())
	}

	keys, err := c.GetSprintIssues(context.Background(), 1)
	if err != nil {
		t.Fatalf("GetSprintIssues: %v", err)
	}
	if len(keys) != 3 || issueCalls.Load() != 2 {
		t.Fatalf("GetSprintIssues got %d keys in %d calls, want 3 in 2", len(keys), issueCalls.Load())
	}
}

func TestBulkFetchChangelogsIterStreamsPages(t *testing.T) {
	var pageNum atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := pageNum.Add(1)
		next := ""
		if n == 1 {
			next = "tok-2"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"nextPageToken": next,
			"issueChangeLogs": []map[string]any{{
				"issueId": "1001",
				"changeHistories": []map[string]any{{
					"id":      string(rune('0' + n)),
					"created": 1700000000000,
				}},
			}},
		})
	}))
	defer srv.Close()

	c := NewWithClient(srv.URL, srv.Client(), 100)
	pages := 0
	for page, err := range c.BulkFetchChangelogsIter(context.Background(), []string{"1001"}, BulkChangelogOptions{}) {
		if err != nil {
			t.Fatalf("iter err: %v", err)
		}
		if len(page) != 1 {
			t.Fatalf("page len = %d, want 1", len(page))
		}
		pages++
	}
	if pages != 2 {
		t.Fatalf("pages = %d, want 2", pages)
	}
}
