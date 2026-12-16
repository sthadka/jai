package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// CreateIssueResponse is the response from POST /rest/api/3/issue.
type CreateIssueResponse struct {
	ID   string `json:"id"`
	Key  string `json:"key"`
	Self string `json:"self"`
}

// CreateIssue creates a new Jira issue and returns the created issue's key.
func (c *Client) CreateIssue(ctx context.Context, fields map[string]interface{}) (*CreateIssueResponse, error) {
	payload := map[string]interface{}{
		"fields": fields,
	}
	var resp CreateIssueResponse
	if err := c.postDecode(ctx, "/rest/api/3/issue", payload, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// UpdateField updates a single field on a Jira issue.
func (c *Client) UpdateField(ctx context.Context, issueKey, fieldID string, value interface{}) error {
	payload := map[string]interface{}{
		"fields": map[string]interface{}{
			fieldID: value,
		},
	}
	return c.put(ctx, fmt.Sprintf("/rest/api/3/issue/%s", issueKey), payload)
}

// UpdateFields updates multiple fields on a Jira issue in a single PUT request.
func (c *Client) UpdateFields(ctx context.Context, issueKey string, fields map[string]interface{}) error {
	payload := map[string]interface{}{
		"fields": fields,
	}
	return c.put(ctx, fmt.Sprintf("/rest/api/3/issue/%s", issueKey), payload)
}

// UpdateFieldOp performs an add or remove operation on an array field using Jira's update API.
// value may be a bare string (e.g. a label) or an object (e.g. {"name": "..."} for
// components/fixVersions), depending on what the target field requires.
func (c *Client) UpdateFieldOp(ctx context.Context, issueKey, fieldID, op string, value interface{}) error {
	payload := map[string]interface{}{
		"update": map[string]interface{}{
			fieldID: []map[string]interface{}{
				{op: value},
			},
		},
	}
	return c.put(ctx, fmt.Sprintf("/rest/api/3/issue/%s", issueKey), payload)
}

// AddComment adds a comment to a Jira issue and returns the comment ID.
func (c *Client) AddComment(ctx context.Context, issueKey, body string) (string, error) {
	payload := map[string]interface{}{
		"body": MarkdownToADF(body),
	}
	var resp struct {
		ID string `json:"id"`
	}
	if err := c.postDecode(ctx, fmt.Sprintf("/rest/api/3/issue/%s/comment", issueKey), payload, &resp); err != nil {
		return "", err
	}
	return resp.ID, nil
}

// GetTransitions returns available transitions for an issue.
func (c *Client) GetTransitions(ctx context.Context, issueKey string) ([]*Transition, error) {
	var resp TransitionsResponse
	if err := c.get(ctx, fmt.Sprintf("/rest/api/3/issue/%s/transitions", issueKey), &resp); err != nil {
		return nil, err
	}
	return resp.Transitions, nil
}

// ExecuteTransition executes a workflow transition on an issue.
func (c *Client) ExecuteTransition(ctx context.Context, issueKey, transitionID string) error {
	payload := map[string]interface{}{
		"transition": map[string]string{"id": transitionID},
	}
	return c.post(ctx, fmt.Sprintf("/rest/api/3/issue/%s/transitions", issueKey), payload)
}

// LinkType represents an issue link type from the Jira API.
type LinkType struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Inward  string `json:"inward"`
	Outward string `json:"outward"`
}

type linkTypesResponse struct {
	IssueLinkTypes []LinkType `json:"issueLinkTypes"`
}

// GetLinkTypes returns the available issue link types.
func (c *Client) GetLinkTypes(ctx context.Context) ([]LinkType, error) {
	var resp linkTypesResponse
	if err := c.get(ctx, "/rest/api/3/issueLinkType", &resp); err != nil {
		return nil, err
	}
	return resp.IssueLinkTypes, nil
}

// CreateLink creates a link between two issues.
func (c *Client) CreateLink(ctx context.Context, linkType, inwardKey, outwardKey string) error {
	payload := map[string]interface{}{
		"type":         map[string]string{"name": linkType},
		"inwardIssue":  map[string]string{"key": inwardKey},
		"outwardIssue": map[string]string{"key": outwardKey},
	}
	return c.post(ctx, "/rest/api/3/issueLink", payload)
}

// AddWatcher adds a watcher to a Jira issue.
// The Jira Cloud watchers API expects a quoted accountId string as the request body.
func (c *Client) AddWatcher(ctx context.Context, issueKey, accountID string) error {
	return c.post(ctx, fmt.Sprintf("/rest/api/3/issue/%s/watchers", issueKey), accountID)
}

// RemoveWatcher removes a watcher from a Jira issue.
func (c *Client) RemoveWatcher(ctx context.Context, issueKey, accountID string) error {
	return c.del(ctx, fmt.Sprintf("/rest/api/3/issue/%s/watchers?accountId=%s", issueKey, accountID))
}

// CreateRemoteLink creates a remote (web URL) link on a Jira issue.
func (c *Client) CreateRemoteLink(ctx context.Context, issueKey, url, title string) error {
	payload := map[string]interface{}{
		"object": map[string]string{
			"url":   url,
			"title": title,
		},
	}
	return c.post(ctx, fmt.Sprintf("/rest/api/3/issue/%s/remotelink", issueKey), payload)
}

// MoveIssuesToBoardMaxIssues is Jira Cloud's hard per-request cap for
// POST /rest/agile/1.0/board/{boardId}/issue.
const MoveIssuesToBoardMaxIssues = 50

// MoveIssuesToBoardRequest is the payload for POST /rest/agile/1.0/board/{boardId}/issue.
type MoveIssuesToBoardRequest struct {
	Issues            []string `json:"issues"`
	RankBeforeIssue   string   `json:"rankBeforeIssue,omitempty"`
	RankAfterIssue    string   `json:"rankAfterIssue,omitempty"`
	RankCustomFieldID int64    `json:"rankCustomFieldId,omitempty"`
}

// BoardMoveEntry is one per-issue status row from an HTTP 207 Multi-Status
// response to POST /rest/agile/1.0/board/{boardId}/issue.
type BoardMoveEntry struct {
	IssueID  FlexID   `json:"issueId,omitempty"`
	IssueKey string   `json:"issueKey,omitempty"`
	Status   int      `json:"status"`
	Errors   []string `json:"errors,omitempty"`
}

// MoveIssuesPartialError is returned when POST /rest/agile/1.0/board/{boardId}/issue
// responds with HTTP 207 Multi-Status containing at least one failed issue entry.
type MoveIssuesPartialError struct {
	BoardID int
	Entries []BoardMoveEntry
}

func (e *MoveIssuesPartialError) Error() string {
	var parts []string
	for _, entry := range e.Entries {
		if entry.Status < 200 || entry.Status >= 300 || len(entry.Errors) > 0 {
			key := entry.IssueKey
			if key == "" {
				key = string(entry.IssueID)
			}
			msg := fmt.Sprintf("%s (HTTP %d)", key, entry.Status)
			if len(entry.Errors) > 0 {
				msg += ": " + strings.Join(entry.Errors, "; ")
			}
			parts = append(parts, msg)
		}
	}
	return fmt.Sprintf("jira POST /rest/agile/1.0/board/%d/issue partial failure: %s", e.BoardID, strings.Join(parts, ", "))
}

// BoardWriteClient is an optional capability interface implemented by *Client
// for Agile board write operations without altering the core JiraClient interface.
type BoardWriteClient interface {
	MoveIssuesToBoard(ctx context.Context, boardID int, req MoveIssuesToBoardRequest) error
}

var _ BoardWriteClient = (*Client)(nil)

// MoveIssuesToBoard moves up to 50 issues onto a board (for example, promoting
// issues from a Kanban backlog onto the board) via POST /rest/agile/1.0/board/{boardId}/issue.
func (c *Client) MoveIssuesToBoard(ctx context.Context, boardID int, req MoveIssuesToBoardRequest) error {
	if len(req.Issues) == 0 {
		return fmt.Errorf("move issues to board %d: at least one issue key is required", boardID)
	}
	if len(req.Issues) > MoveIssuesToBoardMaxIssues {
		return fmt.Errorf("move issues to board %d: at most %d issues allowed per request, got %d", boardID, MoveIssuesToBoardMaxIssues, len(req.Issues))
	}

	path := fmt.Sprintf("/rest/agile/1.0/board/%d/issue", boardID)
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	resp, err := c.doRequest(ctx, http.MethodPost, path, data)
	if err != nil {
		return err
	}
	defer drainAndClose(resp.Body)

	if resp.StatusCode == http.StatusMultiStatus {
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			return fmt.Errorf("reading 207 response from %s: %w", path, err)
		}
		var multi struct {
			Entries []BoardMoveEntry `json:"entries"`
		}
		if err := json.Unmarshal(b, &multi); err != nil {
			return fmt.Errorf("decoding 207 response from %s: %w", path, err)
		}
		for _, entry := range multi.Entries {
			if entry.Status < 200 || entry.Status >= 300 || len(entry.Errors) > 0 {
				return &MoveIssuesPartialError{
					BoardID: boardID,
					Entries: multi.Entries,
				}
			}
		}
		return nil
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		if authErr := authError(resp.StatusCode, b); authErr != nil {
			return authErr
		}
		return &APIError{StatusCode: resp.StatusCode, Method: http.MethodPost, Path: path, Body: string(b)}
	}
	return nil
}

func (c *Client) del(ctx context.Context, path string) error {
	resp, err := c.doRequest(ctx, http.MethodDelete, path, nil)
	if err != nil {
		return err
	}
	defer drainAndClose(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		if authErr := authError(resp.StatusCode, b); authErr != nil {
			return authErr
		}
		return &APIError{StatusCode: resp.StatusCode, Method: http.MethodDelete, Path: path, Body: string(b)}
	}
	return nil
}

func (c *Client) put(ctx context.Context, path string, body interface{}) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	resp, err := c.doRequest(ctx, http.MethodPut, path, data)
	if err != nil {
		return err
	}
	defer drainAndClose(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		if authErr := authError(resp.StatusCode, b); authErr != nil {
			return authErr
		}
		return &APIError{StatusCode: resp.StatusCode, Method: http.MethodPut, Path: path, Body: string(b)}
	}
	return nil
}

func (c *Client) post(ctx context.Context, path string, body interface{}) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	resp, err := c.doRequest(ctx, http.MethodPost, path, data)
	if err != nil {
		return err
	}
	defer drainAndClose(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		if authErr := authError(resp.StatusCode, b); authErr != nil {
			return authErr
		}
		return &APIError{StatusCode: resp.StatusCode, Method: http.MethodPost, Path: path, Body: string(b)}

	}
	return nil
}
