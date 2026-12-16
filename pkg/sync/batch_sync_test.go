package sync

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/sthadka/jai/v8/pkg/config"
	"github.com/sthadka/jai/v8/pkg/jira"
	db "github.com/sthadka/jai/v8/pkg/store"
)

// countingBatchStore wraps *db.DB and records batch vs single-row method calls
// to prove pkg/sync uses the batched store paths.
type countingBatchStore struct {
	*db.DB
	boardsBatchCalls       int
	sprintsBatchCalls      int
	sprintSingleCalls      int
	issueSprintBatchCalls  int
	issueSprintSingleCalls int
	commentsBatchCalls     int
	commentSingleCalls     int
	fieldsBatchCalls       int
	projectsBatchCalls     int
	devLinksBatchCalls     int
	bundleTxCalls          int
}

func (s *countingBatchStore) UpsertBoardsBatch(ctx context.Context, boards []db.Board) error {
	s.boardsBatchCalls++
	return s.DB.UpsertBoardsBatch(ctx, boards)
}

func (s *countingBatchStore) UpsertSprintsBatch(ctx context.Context, sprints []db.Sprint) error {
	s.sprintsBatchCalls++
	return s.DB.UpsertSprintsBatch(ctx, sprints)
}

func (s *countingBatchStore) UpsertSprint(id, boardID int, name, state, startDate, endDate, completeDate, goal string) error {
	s.sprintSingleCalls++
	return s.DB.UpsertSprint(id, boardID, name, state, startDate, endDate, completeDate, goal)
}

func (s *countingBatchStore) UpdateIssuesSprintInfoBatch(ctx context.Context, sprintID int, sprintName string, issueKeys []string) error {
	s.issueSprintBatchCalls++
	return s.DB.UpdateIssuesSprintInfoBatch(ctx, sprintID, sprintName, issueKeys)
}

func (s *countingBatchStore) UpdateIssueSprintInfo(issueKey string, sprintID int, sprintName string) error {
	s.issueSprintSingleCalls++
	return s.DB.UpdateIssueSprintInfo(issueKey, sprintID, sprintName)
}

func (s *countingBatchStore) UpsertCommentsBatch(ctx context.Context, comments []*db.Comment) error {
	s.commentsBatchCalls++
	return s.DB.UpsertCommentsBatch(ctx, comments)
}

func (s *countingBatchStore) UpsertComment(c *db.Comment) error {
	s.commentSingleCalls++
	return s.DB.UpsertComment(c)
}

func (s *countingBatchStore) UpsertFieldMappingsBatch(ctx context.Context, mappings []*db.FieldMapping) error {
	s.fieldsBatchCalls++
	return s.DB.UpsertFieldMappingsBatch(ctx, mappings)
}

func (s *countingBatchStore) UpsertProjectsBatch(ctx context.Context, projects []db.Project) error {
	s.projectsBatchCalls++
	return s.DB.UpsertProjectsBatch(ctx, projects)
}

func (s *countingBatchStore) UpsertDevLinksBatch(ctx context.Context, items []db.DevLinksBatchItem) error {
	s.devLinksBatchCalls++
	return s.DB.UpsertDevLinksBatch(ctx, items)
}

func (s *countingBatchStore) UpsertIssueBundleTx(bundles []*db.IssueBundle) error {
	s.bundleTxCalls++
	return s.DB.UpsertIssueBundleTx(bundles)
}

type batchMockClient struct {
	jira.JiraClient
	boards       []jira.Board
	sprints      map[int][]jira.Sprint
	sprintIssues map[int][]string
	fields       []*jira.Field
	projects     []jira.ProjectInfo
	devInfo      map[string]*jira.DevInfoResponse
	issues       map[string]*jira.Issue
}

func (m *batchMockClient) GetBoards(_ context.Context, _ string) ([]jira.Board, error) {
	return m.boards, nil
}

func (m *batchMockClient) GetSprints(_ context.Context, boardID int) ([]jira.Sprint, error) {
	return m.sprints[boardID], nil
}

func (m *batchMockClient) GetSprintIssues(_ context.Context, sprintID int) ([]string, error) {
	return m.sprintIssues[sprintID], nil
}

func (m *batchMockClient) Fields(_ context.Context) ([]*jira.Field, error) {
	return m.fields, nil
}

func (m *batchMockClient) SearchProjects(_ context.Context, _ jira.ProjectSearchOptions) (*jira.ProjectSearchResponse, error) {
	return &jira.ProjectSearchResponse{Values: m.projects}, nil
}

func (m *batchMockClient) GetDevInfo(_ context.Context, issueID string) (*jira.DevInfoResponse, error) {
	return m.devInfo[issueID], nil
}

func (m *batchMockClient) GetIssue(_ context.Context, keyOrID string) (*jira.Issue, error) {
	return m.issues[keyOrID], nil
}

func openCountingStore(t *testing.T) *countingBatchStore {
	t.Helper()
	raw, err := db.Open(filepath.Join(t.TempDir(), "batch.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { raw.Close() })
	return &countingBatchStore{DB: raw}
}

func TestSyncSprints_UsesBatchedPaths(t *testing.T) {
	st := openCountingStore(t)
	for _, k := range []string{"ENG-1", "ENG-2"} {
		if err := st.UpsertIssue(&db.Issue{Key: k, Project: "ENG", Summary: k, RawJSON: "{}"}, nil); err != nil {
			t.Fatal(err)
		}
	}

	client := &batchMockClient{
		boards: []jira.Board{
			{ID: 1, Name: "Scrum", Type: "scrum"},
			{ID: 2, Name: "Kanban", Type: "kanban"},
		},
		sprints: map[int][]jira.Sprint{
			1: {
				{ID: 10, Name: "Sprint 1", State: "closed"},
				{ID: 11, Name: "Sprint 2", State: "active"},
			},
		},
		sprintIssues: map[int][]string{
			11: {"ENG-1", "ENG-2"},
		},
	}

	e := New(st, client, &config.Config{})
	e.SyncSprints(context.Background(), config.SyncSource{Name: "eng", Projects: []string{"ENG"}})

	if st.boardsBatchCalls != 1 {
		t.Errorf("boardsBatchCalls = %d, want 1", st.boardsBatchCalls)
	}
	if st.sprintsBatchCalls != 1 || st.sprintSingleCalls != 0 {
		t.Errorf("sprintsBatchCalls=%d sprintSingleCalls=%d, want (1, 0)", st.sprintsBatchCalls, st.sprintSingleCalls)
	}
	if st.issueSprintBatchCalls != 1 || st.issueSprintSingleCalls != 0 {
		t.Errorf("issueSprintBatchCalls=%d issueSprintSingleCalls=%d, want (1, 0)", st.issueSprintBatchCalls, st.issueSprintSingleCalls)
	}

	var sid int
	if err := st.ReadDB().QueryRow(`SELECT sprint_id FROM issues WHERE key = 'ENG-1'`).Scan(&sid); err != nil || sid != 11 {
		t.Errorf("ENG-1 sprint_id = (%d, %v), want 11", sid, err)
	}
}

func TestApplyIssueSideEffectsAndHydrate_BatchComments(t *testing.T) {
	st := openCountingStore(t)
	if err := st.UpsertIssue(&db.Issue{Key: "ENG-1", Project: "ENG", Summary: "s", RawJSON: "{}"}, nil); err != nil {
		t.Fatal(err)
	}

	raw := []byte(`{
		"id": "1001",
		"key": "ENG-1",
		"fields": {
			"summary": "s",
			"project": {"key": "ENG"},
			"comment": {
				"comments": [
					{"id": "c1", "author": {"displayName": "Alice"}, "body": "first comment", "created": "2026-01-01T00:00:00Z"},
					{"id": "c2", "author": {"displayName": "Bob"}, "body": "second comment", "created": "2026-01-02T00:00:00Z"}
				]
			}
		}
	}`)

	e := New(st, &batchMockClient{}, &config.Config{})
	e.applyIssueSideEffects(context.Background(), "ENG-1", raw)

	if st.commentsBatchCalls != 1 || st.commentSingleCalls != 0 {
		t.Errorf("commentsBatchCalls=%d commentSingleCalls=%d, want (1, 0)", st.commentsBatchCalls, st.commentSingleCalls)
	}
	comments, err := st.GetComments("ENG-1")
	if err != nil || len(comments) != 2 {
		t.Fatalf("GetComments = (%d, %v), want 2", len(comments), err)
	}

	client := &batchMockClient{
		issues: map[string]*jira.Issue{
			"ENG-2": {
				ID:  "1002",
				Key: "ENG-2",
				Fields: json.RawMessage(`{
					"summary": "hydrated",
					"project": {"key": "ENG"},
					"comment": {
						"comments": [
							{"id": "c3", "author": {"displayName": "Carol"}, "body": "hydrated comment", "created": "2026-01-03T00:00:00Z"}
						]
					}
				}`),
			},
		},
	}
	e2 := New(st, client, &config.Config{})
	if _, err := e2.HydrateIssueDetails(context.Background(), "ENG-2"); err != nil {
		t.Fatalf("HydrateIssueDetails: %v", err)
	}
	if st.bundleTxCalls != 1 {
		t.Errorf("bundleTxCalls = %d, want 1", st.bundleTxCalls)
	}
	c2, err := st.GetComments("ENG-2")
	if err != nil || len(c2) != 1 || c2[0].Body != "hydrated comment" {
		t.Fatalf("hydrated comments = (%+v, %v)", c2, err)
	}
}

func TestDiscoverFieldsProjectsAndDevInfo_UseBatchedPaths(t *testing.T) {
	st := openCountingStore(t)
	if err := st.UpsertIssue(&db.Issue{ID: "9001", Key: "ENG-1", Project: "ENG", Summary: "s", RawJSON: "{}"}, nil); err != nil {
		t.Fatal(err)
	}

	client := &batchMockClient{
		fields: []*jira.Field{
			{ID: "customfield_2001", Name: "Team Name", Custom: true, Schema: &jira.FieldSchema{Type: "string"}},
			{ID: "customfield_2002", Name: "Risk Score", Custom: true, Schema: &jira.FieldSchema{Type: "number"}},
		},
		projects: []jira.ProjectInfo{
			{Key: "ENG", Name: "Engineering"},
		},
		devInfo: map[string]*jira.DevInfoResponse{
			"9001": {
				Detail: []jira.DevInfoDetail{{
					Repositories: []jira.DevRepository{{
						Name: "jai",
						PullRequests: []jira.DevPullRequest{{
							URL: "https://example.com/pr/1", Title: "PR 1", Status: "OPEN",
						}},
					}},
				}},
			},
		},
	}

	e := New(st, client, &config.Config{})
	ctx := context.Background()

	if err := e.DiscoverFields(ctx, nil); err != nil {
		t.Fatalf("DiscoverFields: %v", err)
	}
	e.SyncProjects(ctx)
	e.SyncDevInfo(ctx, config.SyncSource{Name: "eng", Projects: []string{"ENG"}})

	if st.fieldsBatchCalls != 1 {
		t.Errorf("fieldsBatchCalls = %d, want 1", st.fieldsBatchCalls)
	}
	if st.projectsBatchCalls != 1 {
		t.Errorf("projectsBatchCalls = %d, want 1", st.projectsBatchCalls)
	}
	if st.devLinksBatchCalls != 1 {
		t.Errorf("devLinksBatchCalls = %d, want 1", st.devLinksBatchCalls)
	}
}

type softwareBoardMockClient struct {
	*batchMockClient
	jira.BoardSoftwareClient
	boardSprintKeys  map[[2]int][]string
	boardSprintCalls [][2]int
	legacySprintCall int
}

func (m *softwareBoardMockClient) GetSprintIssues(_ context.Context, sprintID int) ([]string, error) {
	m.legacySprintCall++
	return m.batchMockClient.GetSprintIssues(context.Background(), sprintID)
}

func (m *softwareBoardMockClient) GetBoardSprintIssueKeys(_ context.Context, boardID, sprintID int) ([]string, error) {
	m.boardSprintCalls = append(m.boardSprintCalls, [2]int{boardID, sprintID})
	return m.boardSprintKeys[[2]int{boardID, sprintID}], nil
}

func TestSyncSprints_PrefersBoardScopedSprintIssues(t *testing.T) {
	st := openCountingStore(t)
	for _, k := range []string{"ENG-1", "ENG-2"} {
		if err := st.UpsertIssue(&db.Issue{Key: k, Project: "ENG", Summary: k, RawJSON: "{}"}, nil); err != nil {
			t.Fatal(err)
		}
	}

	client := &softwareBoardMockClient{
		batchMockClient: &batchMockClient{
			boards: []jira.Board{{ID: 77, Name: "Scrum", Type: "scrum"}},
			sprints: map[int][]jira.Sprint{
				77: {{ID: 11, Name: "Sprint 2", State: "active"}},
			},
			sprintIssues: map[int][]string{
				11: {"ENG-1", "ENG-2"},
			},
		},
		boardSprintKeys: map[[2]int][]string{
			{77, 11}: {"ENG-1"},
		},
	}

	e := New(st, client, &config.Config{})
	e.SyncSprints(context.Background(), config.SyncSource{Name: "eng", Projects: []string{"ENG"}})

	if client.legacySprintCall != 0 {
		t.Errorf("legacy GetSprintIssues called %d times, want 0", client.legacySprintCall)
	}
	if len(client.boardSprintCalls) != 1 || client.boardSprintCalls[0] != [2]int{77, 11} {
		t.Errorf("boardSprintCalls = %v, want [[77 11]]", client.boardSprintCalls)
	}

	var s1, s2 int
	_ = st.QueryRow(`SELECT COALESCE(sprint_id, 0) FROM issues WHERE key = 'ENG-1'`).Scan(&s1)
	_ = st.QueryRow(`SELECT COALESCE(sprint_id, 0) FROM issues WHERE key = 'ENG-2'`).Scan(&s2)
	if s1 != 11 || s2 != 0 {
		t.Errorf("sprint_ids = (%d, %d), want (11, 0) (board-scoped intersection)", s1, s2)
	}
}

func TestSyncSprints_StoresBoardMetadataWithoutFetchingSubResources(t *testing.T) {
	var subResourceCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/agile/1.0/board":
			_, _ = w.Write([]byte(`{
				"isLast": true,
				"values": [{
					"id": 50,
					"name": "Personal Kanban",
					"type": "kanban",
					"favourite": true,
					"isPrivate": true,
					"canEdit": true,
					"location": {"type": "user", "userAccountId": "acct-1"}
				}]
			}`))
		default:
			subResourceCalls.Add(1)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	database, err := db.Open(filepath.Join(t.TempDir(), "sprints_meta.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()

	e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), &config.Config{})
	e.SyncSprints(context.Background(), config.SyncSource{Name: "eng", Projects: []string{"ENG"}})

	if subResourceCalls.Load() != 0 {
		t.Errorf("SyncSprints issued %d unexpected sub-resource/sprint calls for kanban board", subResourceCalls.Load())
	}

	var locType string
	var fav, priv, edit int
	if err := database.ReadDB().QueryRow(`SELECT location_type, favourite, is_private, can_edit FROM boards WHERE id = 50`).Scan(&locType, &fav, &priv, &edit); err != nil {
		t.Fatalf("query board 50: %v", err)
	}
	if locType != "user" || fav != 1 || priv != 1 || edit != 1 {
		t.Errorf("board 50 = (loc=%q, fav=%d, priv=%d, edit=%d), want (user, 1, 1, 1)", locType, fav, priv, edit)
	}
}

func TestSyncBoardMetadata_PersistsSubResourcesToleratesUnsupportedAndPropagatesAuth(t *testing.T) {
	t.Run("tolerates ErrBoardFeatureUnsupported on quickfilter while syncing others", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/rest/agile/1.0/board/7/configuration":
				_, _ = w.Write([]byte(`{
					"id": 7,
					"name": "Team Board",
					"type": "kanban",
					"location": {"type": "project", "projectKeyOrId": "ENG"},
					"filter": {"id": 555}
				}`))
			case "/rest/agile/1.0/board/7/quickfilter":
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"errorMessages":["unsupported on team-managed board"]}`))
			case "/rest/agile/1.0/board/7/project":
				_, _ = w.Write([]byte(`{"isLast":true,"values":[{"id":"10001","key":"ENG","name":"Engineering"}]}`))
			case "/rest/agile/1.0/board/7/epic":
				_, _ = w.Write([]byte(`{"isLast":true,"values":[{"id":37,"key":"ENG-99","name":"Epic 1","summary":"Sum","done":false,"color":{"key":"color_4"}}]}`))
			case "/rest/agile/1.0/board/7/features":
				_, _ = w.Write([]byte(`{"features":[{"boardId":7,"boardFeature":"BACKLOG","featureType":"BASIC","state":"ENABLED","toggleLocked":false}]}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		database, err := db.Open(filepath.Join(t.TempDir(), "board_meta.db"))
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer database.Close()

		// Seed existing favourite flag to prove SyncBoardMetadata does not clobber it.
		if err := database.UpsertBoardsBatch(context.Background(), []db.Board{{
			ID: 7, Name: "Team Board", Type: "kanban", ProjectKey: "ENG", Favourite: true,
		}}); err != nil {
			t.Fatalf("seed board: %v", err)
		}

		e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), &config.Config{})
		if err := e.SyncBoardMetadata(context.Background(), 7); err != nil {
			t.Fatalf("SyncBoardMetadata: %v", err)
		}

		var filterID, locType string
		var fav int
		if err := database.ReadDB().QueryRow(`SELECT filter_id, location_type, favourite FROM boards WHERE id = 7`).Scan(&filterID, &locType, &fav); err != nil {
			t.Fatalf("query board 7: %v", err)
		}
		if filterID != "555" || locType != "project" || fav != 1 {
			t.Errorf("board 7 = (filter_id=%q, loc=%q, fav=%d), want (555, project, 1)", filterID, locType, fav)
		}

		projs, err := database.ListBoardProjects(context.Background(), 7)
		if err != nil || len(projs) != 1 || projs[0].ProjectKey != "ENG" {
			t.Fatalf("projects = (%+v, %v)", projs, err)
		}
		epics, err := database.ListBoardEpics(context.Background(), 7)
		if err != nil || len(epics) != 1 || epics[0].EpicID != 37 {
			t.Fatalf("epics = (%+v, %v)", epics, err)
		}
		feats, err := database.ListBoardFeatures(context.Background(), 7)
		if err != nil || len(feats) != 1 || feats[0].FeatureKey != "BACKLOG" {
			t.Fatalf("features = (%+v, %v)", feats, err)
		}
	})

	t.Run("preserves user location_type when configuration omits location", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/rest/agile/1.0/board/8/configuration":
				_, _ = w.Write([]byte(`{"id":8,"name":"Personal","type":"kanban","filter":{"id":"777"}}`))
			case "/rest/agile/1.0/board/8/features":
				_, _ = w.Write([]byte(`{"features":[]}`))
			default:
				_, _ = w.Write([]byte(`{"isLast":true,"values":[]}`))
			}
		}))
		defer srv.Close()

		database, err := db.Open(filepath.Join(t.TempDir(), "board_meta_user_loc.db"))
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer database.Close()

		if err := database.UpsertBoardsBatch(context.Background(), []db.Board{{
			ID: 8, Name: "Personal", Type: "kanban", LocationType: "user", Favourite: true,
		}}); err != nil {
			t.Fatalf("seed board 8: %v", err)
		}

		e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), &config.Config{})
		if err := e.SyncBoardMetadata(context.Background(), 8); err != nil {
			t.Fatalf("SyncBoardMetadata: %v", err)
		}

		var filterID, locType string
		if err := database.ReadDB().QueryRow(`SELECT filter_id, location_type FROM boards WHERE id = 8`).Scan(&filterID, &locType); err != nil {
			t.Fatalf("query board 8: %v", err)
		}
		if filterID != "777" || locType != "user" {
			t.Errorf("board 8 = (filter_id=%q, loc=%q), want (777, user)", filterID, locType)
		}
	})

	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run("propagates AuthError "+http.StatusText(code), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/rest/agile/1.0/board/7/configuration":
					_, _ = w.Write([]byte(`{"id":7,"name":"B","type":"scrum","filter":{"id":"10"}}`))
				case "/rest/agile/1.0/board/7/quickfilter":
					w.WriteHeader(code)
					_, _ = w.Write([]byte(`{"errorMessages":["denied"]}`))
				default:
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(`{"isLast":true,"values":[]}`))
				}
			}))
			defer srv.Close()

			database, err := db.Open(filepath.Join(t.TempDir(), "board_meta_auth.db"))
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			defer database.Close()

			e := New(database, jira.New(srv.URL, "t@t.com", "tok", 100), &config.Config{})
			err = e.SyncBoardMetadata(context.Background(), 7)
			var authErr *jira.AuthError
			if !errors.As(err, &authErr) || authErr.StatusCode != code {
				t.Fatalf("err = %v, want *jira.AuthError(%d)", err, code)
			}
		})
	}
}
