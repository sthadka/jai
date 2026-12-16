package jira

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// ProjectSearchOptions configures GET /rest/api/3/project/search.
type ProjectSearchOptions struct {
	// Query filters projects by case-insensitive match on key or name.
	Query string
	// Keys restricts results to specific project keys (Jira accepts up to 50).
	Keys []string
	// Status filters by project status (e.g. "live", "archived", "deleted").
	Status []string
	// OrderBy specifies sort order (e.g. "name", "key", "lastIssueUpdatedTime").
	OrderBy string
	// StartAt is the zero-based pagination offset.
	StartAt int
	// MaxResults is the page size (default 50, max 100).
	MaxResults int
}

// ProjectSearchResponse is a paginated response from GET /rest/api/3/project/search.
type ProjectSearchResponse struct {
	Values     []ProjectInfo `json:"values"`
	StartAt    int           `json:"startAt"`
	MaxResults int           `json:"maxResults"`
	Total      int           `json:"total"`
	IsLast     bool          `json:"isLast"`
}

// GetRecentProjects returns up to 20 projects recently viewed by the
// authenticated user via GET /rest/api/3/project/recent.
func (c *Client) GetRecentProjects(ctx context.Context) ([]ProjectInfo, error) {
	var projects []ProjectInfo
	if err := c.get(ctx, "/rest/api/3/project/recent", &projects); err != nil {
		return nil, err
	}
	return projects, nil
}

// SearchProjects queries Jira projects with pagination and filtering via
// GET /rest/api/3/project/search.
func (c *Client) SearchProjects(ctx context.Context, opts ProjectSearchOptions) (*ProjectSearchResponse, error) {
	q := url.Values{}
	if s := strings.TrimSpace(opts.Query); s != "" {
		q.Set("query", s)
	}
	for _, k := range opts.Keys {
		if k = strings.TrimSpace(k); k != "" {
			q.Add("keys", k)
		}
	}
	for _, st := range opts.Status {
		if st = strings.TrimSpace(st); st != "" {
			q.Add("status", st)
		}
	}
	if s := strings.TrimSpace(opts.OrderBy); s != "" {
		q.Set("orderBy", s)
	}
	if opts.StartAt > 0 {
		q.Set("startAt", strconv.Itoa(opts.StartAt))
	}
	maxResults := opts.MaxResults
	if maxResults <= 0 {
		maxResults = 50
	} else if maxResults > 100 {
		maxResults = 100
	}
	q.Set("maxResults", strconv.Itoa(maxResults))

	var resp ProjectSearchResponse
	if err := c.get(ctx, "/rest/api/3/project/search?"+q.Encode(), &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// BoardSearchOptions configures GET /rest/agile/1.0/board.
type BoardSearchOptions struct {
	// ProjectKeyOrID filters boards belonging to a project.
	ProjectKeyOrID string
	// Name filters boards whose name contains this substring.
	Name string
	// Type filters by board type ("scrum", "kanban", "simple"). Empty returns all types.
	Type string
	// IncludePrivate includes private boards visible to the caller when true.
	IncludePrivate bool
	// FilterID filters boards backed by the given saved filter ID.
	FilterID string
	// AccountIDLocation filters user-located boards by owner account ID.
	AccountIDLocation string
	// ProjectLocation filters project-located boards by project key or ID.
	ProjectLocation string
	// NegateLocationFiltering inverts AccountIDLocation / ProjectLocation filtering when true.
	NegateLocationFiltering bool
	// OrderBy specifies board sort order (e.g. "name", "-name").
	OrderBy string
	// Expand specifies comma-separated fields to expand (e.g. "admins").
	Expand string
	// StartAt is the zero-based pagination offset.
	StartAt int
	// MaxResults is the page size (default 50, max 50).
	MaxResults int
}

// BoardSearchResponse is a paginated response from GET /rest/agile/1.0/board.
type BoardSearchResponse struct {
	Values     []Board `json:"values"`
	StartAt    int     `json:"startAt"`
	MaxResults int     `json:"maxResults"`
	Total      int     `json:"total"`
	IsLast     bool    `json:"isLast"`
}

// SearchBoards queries Jira Agile boards with pagination and optional filtering
// via GET /rest/agile/1.0/board. Unlike GetBoards in earlier releases, omitting
// Type returns both Scrum and Kanban boards.
func (c *Client) SearchBoards(ctx context.Context, opts BoardSearchOptions) (*BoardSearchResponse, error) {
	q := url.Values{}
	if s := strings.TrimSpace(opts.ProjectKeyOrID); s != "" {
		q.Set("projectKeyOrId", s)
	}
	if s := strings.TrimSpace(opts.Name); s != "" {
		q.Set("name", s)
	}
	if s := strings.TrimSpace(opts.Type); s != "" {
		q.Set("type", s)
	}
	if opts.IncludePrivate {
		q.Set("includePrivate", "true")
	}
	if s := strings.TrimSpace(opts.FilterID); s != "" {
		q.Set("filterId", s)
	}
	if s := strings.TrimSpace(opts.AccountIDLocation); s != "" {
		q.Set("accountIdLocation", s)
	}
	if s := strings.TrimSpace(opts.ProjectLocation); s != "" {
		q.Set("projectLocation", s)
	}
	if opts.NegateLocationFiltering {
		q.Set("negateLocationFiltering", "true")
	}
	if s := strings.TrimSpace(opts.OrderBy); s != "" {
		q.Set("orderBy", s)
	}
	if s := strings.TrimSpace(opts.Expand); s != "" {
		q.Set("expand", s)
	}
	if opts.StartAt > 0 {
		q.Set("startAt", strconv.Itoa(opts.StartAt))
	}
	maxResults := opts.MaxResults
	if maxResults <= 0 {
		maxResults = 50
	} else if maxResults > 50 {
		maxResults = 50
	}
	q.Set("maxResults", strconv.Itoa(maxResults))

	var resp BoardSearchResponse
	if err := c.get(ctx, "/rest/agile/1.0/board?"+q.Encode(), &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetBoard fetches a single Agile board by ID via GET /rest/agile/1.0/board/{boardId}.
func (c *Client) GetBoard(ctx context.Context, boardID int) (*Board, error) {
	var board Board
	if err := c.get(ctx, fmt.Sprintf("/rest/agile/1.0/board/%d", boardID), &board); err != nil {
		return nil, err
	}
	return &board, nil
}

// GetBoardsByFilterID fetches boards backed by a saved filter via
// GET /rest/agile/1.0/board/filter/{filterId}.
func (c *Client) GetBoardsByFilterID(ctx context.Context, filterID string, startAt, maxResults int) (*BoardSearchResponse, error) {
	fid := strings.TrimSpace(filterID)
	if fid == "" {
		return nil, fmt.Errorf("filterID is required")
	}
	q := url.Values{}
	if startAt > 0 {
		q.Set("startAt", strconv.Itoa(startAt))
	}
	if maxResults <= 0 {
		maxResults = 50
	} else if maxResults > 50 {
		maxResults = 50
	}
	q.Set("maxResults", strconv.Itoa(maxResults))

	var resp BoardSearchResponse
	path := fmt.Sprintf("/rest/agile/1.0/board/filter/%s?%s", url.PathEscape(fid), q.Encode())
	if err := c.get(ctx, path, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}
