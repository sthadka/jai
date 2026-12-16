package jira

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMoveIssuesToBoard_ValidationBeforeHTTP(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	ctx := context.Background()

	if err := c.MoveIssuesToBoard(ctx, 10, MoveIssuesToBoardRequest{}); err == nil {
		t.Fatal("expected error for empty issues slice")
	}

	tooMany := make([]string, MoveIssuesToBoardMaxIssues+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("ENG-%d", i+1)
	}
	if err := c.MoveIssuesToBoard(ctx, 10, MoveIssuesToBoardRequest{Issues: tooMany}); err == nil {
		t.Fatal("expected error for >50 issues")
	}

	if calls.Load() != 0 {
		t.Errorf("HTTP calls = %d, want 0 (validation must run before network)", calls.Load())
	}

	// Exact 50-issue boundary must be accepted and sent.
	exactMax := make([]string, MoveIssuesToBoardMaxIssues)
	for i := range exactMax {
		exactMax[i] = fmt.Sprintf("ENG-%d", i+1)
	}
	if err := c.MoveIssuesToBoard(ctx, 10, MoveIssuesToBoardRequest{Issues: exactMax}); err != nil {
		t.Fatalf("MoveIssuesToBoard(50): %v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("HTTP calls = %d, want 1 for exact 50-issue boundary", calls.Load())
	}
}

func TestMoveIssuesToBoard_204AndPayload(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	err := newTestClient(srv).MoveIssuesToBoard(context.Background(), 42, MoveIssuesToBoardRequest{
		Issues:            []string{"ENG-1", "ENG-2"},
		RankBeforeIssue:   "ENG-9",
		RankCustomFieldID: 10019,
	})
	if err != nil {
		t.Fatalf("MoveIssuesToBoard: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/rest/agile/1.0/board/42/issue" {
		t.Errorf("request = %s %s, want POST /rest/agile/1.0/board/42/issue", gotMethod, gotPath)
	}
	rawIssues, ok := gotBody["issues"].([]any)
	if !ok || len(rawIssues) != 2 || rawIssues[0] != "ENG-1" || rawIssues[1] != "ENG-2" {
		t.Errorf("issues = %#v, want [ENG-1 ENG-2]", gotBody["issues"])
	}
	if gotBody["rankBeforeIssue"] != "ENG-9" {
		t.Errorf("rankBeforeIssue = %v, want ENG-9", gotBody["rankBeforeIssue"])
	}
	if _, hasAfter := gotBody["rankAfterIssue"]; hasAfter {
		t.Errorf("rankAfterIssue should be omitted when empty: %v", gotBody)
	}
	if gotBody["rankCustomFieldId"] != float64(10019) {
		t.Errorf("rankCustomFieldId = %v, want 10019", gotBody["rankCustomFieldId"])
	}
}

func TestMoveIssuesToBoard_207MultiStatus(t *testing.T) {
	t.Run("partial failure returns MoveIssuesPartialError", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`{
				"entries": [
					{"issueId": 10000, "issueKey": "ENG-1", "status": 200},
					{"issueId": "10001", "issueKey": "ENG-2", "status": 503, "errors": ["rank lock busy"]}
				]
			}`))
		}))
		defer srv.Close()

		err := newTestClient(srv).MoveIssuesToBoard(context.Background(), 7, MoveIssuesToBoardRequest{
			Issues: []string{"ENG-1", "ENG-2"},
		})
		var partialErr *MoveIssuesPartialError
		if !errors.As(err, &partialErr) {
			t.Fatalf("err = %v, want *MoveIssuesPartialError", err)
		}
		if partialErr.BoardID != 7 || len(partialErr.Entries) != 2 || partialErr.Entries[1].IssueID != "10001" {
			t.Errorf("partialErr = %+v", partialErr)
		}
		if !strings.Contains(partialErr.Error(), "ENG-2") || !strings.Contains(partialErr.Error(), "rank lock busy") {
			t.Errorf("Error() = %q", partialErr.Error())
		}
	})

	t.Run("all-200 multi-status succeeds", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`{"entries":[{"issueId":1,"issueKey":"ENG-1","status":200}]}`))
		}))
		defer srv.Close()

		if err := newTestClient(srv).MoveIssuesToBoard(context.Background(), 7, MoveIssuesToBoardRequest{Issues: []string{"ENG-1"}}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("207 entry with status 200 and non-empty errors returns MoveIssuesPartialError", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`{"entries":[{"issueId":1,"issueKey":"ENG-1","status":200,"errors":["rank warning"]}]}`))
		}))
		defer srv.Close()

		err := newTestClient(srv).MoveIssuesToBoard(context.Background(), 7, MoveIssuesToBoardRequest{Issues: []string{"ENG-1"}})
		var partialErr *MoveIssuesPartialError
		if !errors.As(err, &partialErr) {
			t.Fatalf("err = %v, want *MoveIssuesPartialError", err)
		}
	})
}

func TestMoveIssuesToBoard_AuthAndAPIErrors(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
				_, _ = w.Write([]byte(`{"errorMessages":["forbidden"]}`))
			}))
			defer srv.Close()

			err := newTestClient(srv).MoveIssuesToBoard(context.Background(), 7, MoveIssuesToBoardRequest{Issues: []string{"ENG-1"}})
			var authErr *AuthError
			if !errors.As(err, &authErr) || authErr.StatusCode != code {
				t.Fatalf("err = %v, want *AuthError(%d)", err, code)
			}
		})
	}

	t.Run("400 returns APIError", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errorMessages":["invalid issue"]}`))
		}))
		defer srv.Close()

		err := newTestClient(srv).MoveIssuesToBoard(context.Background(), 7, MoveIssuesToBoardRequest{Issues: []string{"BAD-1"}})
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest {
			t.Fatalf("err = %v, want *APIError(400)", err)
		}
	})
}
