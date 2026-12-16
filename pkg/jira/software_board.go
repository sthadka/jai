package jira

import (
	"context"
	"fmt"
	"iter"
	"net/url"
	"strconv"
	"strings"
)

const (
	// SoftwareIssuesDefaultMaxResults is the default page size for /rest/software/1.0/* issue queries.
	SoftwareIssuesDefaultMaxResults = 100
	// SoftwareIssuesMaxResults is the Jira Cloud upper bound for /rest/software/1.0/* issue queries.
	SoftwareIssuesMaxResults = 5000
)

// SoftwareIssuePageOptions configures token-paginated /rest/software/1.0/* issue queries.
type SoftwareIssuePageOptions struct {
	JQL             string   // optional additional JQL filter
	Fields          []string // e.g. ["key"], ["key","status","customfield_10019"]
	Expand          []string // e.g. ["changelog"]
	ValidateQuery   *bool
	MaxResults      int     // default 100, capped at 5000
	NextPageToken   string  // empty on first page
	ReconcileIssues []int64 // optional strong-consistency issue IDs (max 50)
}

// SoftwareIssuePage is one page from /rest/software/1.0/{board|sprint}/.../issue or /backlog.
type SoftwareIssuePage struct {
	Issues        []*Issue          `json:"issues"`
	NextPageToken string            `json:"nextPageToken,omitempty"`
	IsLast        bool              `json:"isLast"`
	Names         map[string]string `json:"names,omitempty"`
	Warnings      []string          `json:"warningMessages,omitempty"`
}

// ApproximateCountResponse is returned by /rest/software/1.0/board/{id}/{issue|backlog}/approximate-count.
type ApproximateCountResponse struct {
	Count int `json:"count"`
}

// BoardSoftwareClient is an optional capability interface implemented by *Client
// for token-paginated Jira Software 1.0 issue, sprint, backlog, epic, and count APIs.
// Existing JiraClient mocks continue to compile without implementing these methods.
type BoardSoftwareClient interface {
	GetBoardSprintIssues(ctx context.Context, boardID, sprintID int, opts SoftwareIssuePageOptions) ([]*Issue, error)
	GetBoardSprintIssueKeys(ctx context.Context, boardID, sprintID int) ([]string, error)
	GetBoardIssuesPage(ctx context.Context, boardID int, opts SoftwareIssuePageOptions) (*SoftwareIssuePage, error)
	StreamBoardIssues(ctx context.Context, boardID int, opts SoftwareIssuePageOptions) iter.Seq2[[]*Issue, error]
	GetBoardIssueApproximateCount(ctx context.Context, boardID int, jql string) (int, error)
	GetBoardBacklogPage(ctx context.Context, boardID int, opts SoftwareIssuePageOptions) (*SoftwareIssuePage, error)
	StreamBoardBacklog(ctx context.Context, boardID int, opts SoftwareIssuePageOptions) iter.Seq2[[]*Issue, error]
	GetBoardBacklogApproximateCount(ctx context.Context, boardID int, jql string) (int, error)
	GetBoardEpicIssuesPage(ctx context.Context, boardID int, epicID string, opts SoftwareIssuePageOptions) (*SoftwareIssuePage, error)
}

var _ BoardSoftwareClient = (*Client)(nil)

func encodeSoftwareIssueQuery(opts SoftwareIssuePageOptions) string {
	q := url.Values{}
	if s := strings.TrimSpace(opts.JQL); s != "" {
		q.Set("jql", s)
	}
	if fields := cleanNonEmpty(opts.Fields); len(fields) > 0 {
		q.Set("fields", strings.Join(fields, ","))
	}
	if expand := cleanNonEmpty(opts.Expand); len(expand) > 0 {
		q.Set("expand", strings.Join(expand, ","))
	}
	if opts.ValidateQuery != nil {
		q.Set("validateQuery", strconv.FormatBool(*opts.ValidateQuery))
	}
	maxResults := opts.MaxResults
	if maxResults <= 0 {
		maxResults = SoftwareIssuesDefaultMaxResults
	} else if maxResults > SoftwareIssuesMaxResults {
		maxResults = SoftwareIssuesMaxResults
	}
	q.Set("maxResults", strconv.Itoa(maxResults))
	if opts.NextPageToken != "" {
		q.Set("nextPageToken", opts.NextPageToken)
	}
	for _, id := range opts.ReconcileIssues {
		q.Add("reconcileIssues", strconv.FormatInt(id, 10))
	}
	return q.Encode()
}

func cleanNonEmpty(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (c *Client) getSoftwareIssuesPage(ctx context.Context, endpointPath string, opts SoftwareIssuePageOptions) (*SoftwareIssuePage, error) {
	path := endpointPath
	if qs := encodeSoftwareIssueQuery(opts); qs != "" {
		path += "?" + qs
	}
	var page SoftwareIssuePage
	if err := c.get(ctx, path, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

// streamSoftwareIssues yields pages from a token-paginated /rest/software/1.0/*
// endpoint until IsLast is true, NextPageToken is empty, a page returns zero
// issues, or a repeated nextPageToken is observed.
func (c *Client) streamSoftwareIssues(ctx context.Context, endpointPath string, opts SoftwareIssuePageOptions) iter.Seq2[[]*Issue, error] {
	return func(yield func([]*Issue, error) bool) {
		seenTokens := make(map[string]struct{})
		pageOpts := opts
		if pageOpts.NextPageToken != "" {
			seenTokens[pageOpts.NextPageToken] = struct{}{}
		}
		for {
			page, err := c.getSoftwareIssuesPage(ctx, endpointPath, pageOpts)
			if err != nil {
				yield(nil, err)
				return
			}
			if len(page.Issues) == 0 {
				return
			}
			if !yield(page.Issues, nil) {
				return
			}
			if page.IsLast || page.NextPageToken == "" {
				return
			}
			if _, seen := seenTokens[page.NextPageToken]; seen {
				return
			}
			seenTokens[page.NextPageToken] = struct{}{}
			pageOpts.NextPageToken = page.NextPageToken
		}
	}
}

func (c *Client) getSoftwareIssuesAll(ctx context.Context, endpointPath string, opts SoftwareIssuePageOptions) ([]*Issue, error) {
	var all []*Issue
	for page, err := range c.streamSoftwareIssues(ctx, endpointPath, opts) {
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
	}
	return all, nil
}

func (c *Client) getSoftwareIssueKeysAll(ctx context.Context, endpointPath string) ([]string, error) {
	var keys []string
	opts := SoftwareIssuePageOptions{
		Fields:     []string{"key"},
		MaxResults: SoftwareIssuesDefaultMaxResults,
	}
	for page, err := range c.streamSoftwareIssues(ctx, endpointPath, opts) {
		if err != nil {
			return nil, err
		}
		for _, issue := range page {
			keys = append(keys, issue.Key)
		}
	}
	return keys, nil
}

func (c *Client) getApproximateCount(ctx context.Context, endpointPath, jql string) (int, error) {
	path := endpointPath
	if s := strings.TrimSpace(jql); s != "" {
		q := url.Values{}
		q.Set("jql", s)
		path += "?" + q.Encode()
	}
	var resp ApproximateCountResponse
	if err := c.get(ctx, path, &resp); err != nil {
		return 0, err
	}
	return resp.Count, nil
}

// GetBoardSprintIssues fetches all issues belonging to the intersection of a
// board and a sprint via GET /rest/software/1.0/board/{boardId}/sprint/{sprintId}/issue.
func (c *Client) GetBoardSprintIssues(ctx context.Context, boardID, sprintID int, opts SoftwareIssuePageOptions) ([]*Issue, error) {
	return c.getSoftwareIssuesAll(ctx, fmt.Sprintf("/rest/software/1.0/board/%d/sprint/%d/issue", boardID, sprintID), opts)
}

// GetBoardSprintIssueKeys fetches all issue keys belonging to the intersection
// of a board and a sprint via GET /rest/software/1.0/board/{boardId}/sprint/{sprintId}/issue.
func (c *Client) GetBoardSprintIssueKeys(ctx context.Context, boardID, sprintID int) ([]string, error) {
	return c.getSoftwareIssueKeysAll(ctx, fmt.Sprintf("/rest/software/1.0/board/%d/sprint/%d/issue", boardID, sprintID))
}

// GetBoardIssuesPage fetches one page of authoritative board issues via
// GET /rest/software/1.0/board/{boardId}/issue.
func (c *Client) GetBoardIssuesPage(ctx context.Context, boardID int, opts SoftwareIssuePageOptions) (*SoftwareIssuePage, error) {
	return c.getSoftwareIssuesPage(ctx, fmt.Sprintf("/rest/software/1.0/board/%d/issue", boardID), opts)
}

// StreamBoardIssues streams pages of authoritative board issues via
// GET /rest/software/1.0/board/{boardId}/issue without buffering all pages.
func (c *Client) StreamBoardIssues(ctx context.Context, boardID int, opts SoftwareIssuePageOptions) iter.Seq2[[]*Issue, error] {
	return c.streamSoftwareIssues(ctx, fmt.Sprintf("/rest/software/1.0/board/%d/issue", boardID), opts)
}

// GetBoardIssueApproximateCount returns the approximate issue count on a board
// via GET /rest/software/1.0/board/{boardId}/issue/approximate-count.
func (c *Client) GetBoardIssueApproximateCount(ctx context.Context, boardID int, jql string) (int, error) {
	return c.getApproximateCount(ctx, fmt.Sprintf("/rest/software/1.0/board/%d/issue/approximate-count", boardID), jql)
}

// GetBoardBacklogPage fetches one page of board backlog issues via
// GET /rest/software/1.0/board/{boardId}/backlog.
func (c *Client) GetBoardBacklogPage(ctx context.Context, boardID int, opts SoftwareIssuePageOptions) (*SoftwareIssuePage, error) {
	return c.getSoftwareIssuesPage(ctx, fmt.Sprintf("/rest/software/1.0/board/%d/backlog", boardID), opts)
}

// StreamBoardBacklog streams pages of board backlog issues via
// GET /rest/software/1.0/board/{boardId}/backlog without buffering all pages.
func (c *Client) StreamBoardBacklog(ctx context.Context, boardID int, opts SoftwareIssuePageOptions) iter.Seq2[[]*Issue, error] {
	return c.streamSoftwareIssues(ctx, fmt.Sprintf("/rest/software/1.0/board/%d/backlog", boardID), opts)
}

// GetBoardBacklogApproximateCount returns the approximate backlog issue count
// on a board via GET /rest/software/1.0/board/{boardId}/backlog/approximate-count.
func (c *Client) GetBoardBacklogApproximateCount(ctx context.Context, boardID int, jql string) (int, error) {
	return c.getApproximateCount(ctx, fmt.Sprintf("/rest/software/1.0/board/%d/backlog/approximate-count", boardID), jql)
}

// GetBoardEpicIssuesPage fetches one page of issues for a board epic via
// GET /rest/software/1.0/board/{boardId}/epic/{epicId}/issue. When epicID is
// empty or "none", it requests /rest/software/1.0/board/{boardId}/epic/none/issue.
func (c *Client) GetBoardEpicIssuesPage(ctx context.Context, boardID int, epicID string, opts SoftwareIssuePageOptions) (*SoftwareIssuePage, error) {
	trimmed := strings.TrimSpace(epicID)
	var endpoint string
	if trimmed == "" || strings.EqualFold(trimmed, "none") {
		endpoint = fmt.Sprintf("/rest/software/1.0/board/%d/epic/none/issue", boardID)
	} else {
		endpoint = fmt.Sprintf("/rest/software/1.0/board/%d/epic/%s/issue", boardID, url.PathEscape(trimmed))
	}
	return c.getSoftwareIssuesPage(ctx, endpoint, opts)
}
