package jira

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// ErrBoardFeatureUnsupported indicates Jira rejected a board sub-resource request
// with HTTP 400 or 404 because the feature or endpoint does not apply to this
// board type (e.g. quick filters on a team-managed board or features on a classic board).
var ErrBoardFeatureUnsupported = errors.New("jira board feature unsupported")

// BoardQuickFilter represents an item from GET /rest/agile/1.0/board/{boardId}/quickfilter.
type BoardQuickFilter struct {
	ID          int    `json:"id"`
	BoardID     int    `json:"boardId"`
	Name        string `json:"name"`
	JQL         string `json:"jql"`
	Description string `json:"description,omitempty"`
	Position    int    `json:"position"`
}

// UnmarshalJSON accepts id, boardId, and position as either JSON numbers or quoted strings.
func (q *BoardQuickFilter) UnmarshalJSON(b []byte) error {
	var raw struct {
		ID          FlexID `json:"id"`
		BoardID     FlexID `json:"boardId"`
		Name        string `json:"name"`
		JQL         string `json:"jql"`
		Description string `json:"description"`
		Position    FlexID `json:"position"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	id, err := parseFlexInt(raw.ID)
	if err != nil {
		return fmt.Errorf("quick filter id: %w", err)
	}
	boardID, err := parseFlexInt(raw.BoardID)
	if err != nil {
		return fmt.Errorf("quick filter boardId: %w", err)
	}
	pos, err := parseFlexInt(raw.Position)
	if err != nil {
		return fmt.Errorf("quick filter position: %w", err)
	}
	q.ID = id
	q.BoardID = boardID
	q.Name = raw.Name
	q.JQL = raw.JQL
	q.Description = raw.Description
	q.Position = pos
	return nil
}

// BoardFeature represents an item from GET /rest/agile/1.0/board/{boardId}/features.
type BoardFeature struct {
	BoardID       int    `json:"boardId"`
	BoardFeature  string `json:"boardFeature"`
	FeatureID     string `json:"featureId,omitempty"`
	FeatureType   string `json:"featureType,omitempty"`
	State         string `json:"state"`
	ToggleLocked  bool   `json:"toggleLocked,omitempty"`
	LocalisedName string `json:"localisedName,omitempty"`
}

// BoardEpicColor holds the Jira color key for an epic.
type BoardEpicColor struct {
	Key string `json:"key"`
}

// BoardEpic represents an item from GET /rest/agile/1.0/board/{boardId}/epic.
type BoardEpic struct {
	ID      int            `json:"id"`
	Key     string         `json:"key"`
	Name    string         `json:"name"`
	Summary string         `json:"summary"`
	Done    bool           `json:"done"`
	Color   BoardEpicColor `json:"color"`
}

// UnmarshalJSON accepts id as either a JSON number or quoted string.
func (e *BoardEpic) UnmarshalJSON(b []byte) error {
	var raw struct {
		ID      FlexID         `json:"id"`
		Key     string         `json:"key"`
		Name    string         `json:"name"`
		Summary string         `json:"summary"`
		Done    bool           `json:"done"`
		Color   BoardEpicColor `json:"color"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	id, err := parseFlexInt(raw.ID)
	if err != nil {
		return fmt.Errorf("board epic id: %w", err)
	}
	e.ID = id
	e.Key = raw.Key
	e.Name = raw.Name
	e.Summary = raw.Summary
	e.Done = raw.Done
	e.Color = raw.Color
	return nil
}

// BoardVersion represents an item from GET /rest/agile/1.0/board/{boardId}/version.
type BoardVersion struct {
	ID          FlexID `json:"id"`
	ProjectID   FlexID `json:"projectId,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Archived    bool   `json:"archived"`
	Released    bool   `json:"released"`
	StartDate   string `json:"startDate,omitempty"`
	ReleaseDate string `json:"releaseDate,omitempty"`
}

// BoardMetadataClient is an optional capability interface implemented by *Client
// for Agile board discovery, full configuration, filter resolution, and board
// context sub-resources without altering the core JiraClient interface.
type BoardMetadataClient interface {
	GetBoard(ctx context.Context, boardID int) (*Board, error)
	GetBoardsByFilterID(ctx context.Context, filterID string, startAt, maxResults int) (*BoardSearchResponse, error)
	GetBoardConfiguration(ctx context.Context, boardID int) (*BoardConfiguration, error)
	GetFilter(ctx context.Context, filterID string) (*Filter, error)
	GetBoardQuickFilters(ctx context.Context, boardID int) ([]BoardQuickFilter, error)
	GetBoardFeatures(ctx context.Context, boardID int) ([]BoardFeature, error)
	GetBoardProjects(ctx context.Context, boardID int) ([]ProjectInfo, error)
	GetBoardEpics(ctx context.Context, boardID int, done *bool) ([]BoardEpic, error)
	GetBoardVersions(ctx context.Context, boardID int, released *bool) ([]BoardVersion, error)
}

var _ BoardMetadataClient = (*Client)(nil)

func wrapBoardFeatureErr(err error) error {
	if err == nil {
		return nil
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusBadRequest || apiErr.StatusCode == http.StatusNotFound) {
		return fmt.Errorf("%w: %w", ErrBoardFeatureUnsupported, err)
	}
	return err
}

type pagedValuesResponse[T any] struct {
	StartAt    int  `json:"startAt"`
	MaxResults int  `json:"maxResults"`
	Total      int  `json:"total"`
	IsLast     bool `json:"isLast"`
	Values     []T  `json:"values"`
}

func getBoardSubResourceAll[T any](ctx context.Context, c *Client, basePath string, extra url.Values) ([]T, error) {
	const pageSize = 50
	var all []T
	startAt := 0
	for {
		q := url.Values{}
		for k, vals := range extra {
			for _, v := range vals {
				q.Add(k, v)
			}
		}
		q.Set("startAt", strconv.Itoa(startAt))
		q.Set("maxResults", strconv.Itoa(pageSize))

		var resp pagedValuesResponse[T]
		if err := c.get(ctx, basePath+"?"+q.Encode(), &resp); err != nil {
			return nil, wrapBoardFeatureErr(err)
		}
		all = append(all, resp.Values...)
		if resp.IsLast || len(resp.Values) == 0 || (resp.Total > 0 && startAt+len(resp.Values) >= resp.Total) {
			break
		}
		startAt += len(resp.Values)
	}
	return all, nil
}

// GetBoardQuickFilters fetches all quick filters configured on a board via
// GET /rest/agile/1.0/board/{boardId}/quickfilter.
func (c *Client) GetBoardQuickFilters(ctx context.Context, boardID int) ([]BoardQuickFilter, error) {
	return getBoardSubResourceAll[BoardQuickFilter](ctx, c, fmt.Sprintf("/rest/agile/1.0/board/%d/quickfilter", boardID), nil)
}

// GetBoardFeatures fetches board feature flags via
// GET /rest/agile/1.0/board/{boardId}/features.
func (c *Client) GetBoardFeatures(ctx context.Context, boardID int) ([]BoardFeature, error) {
	var resp struct {
		Features []BoardFeature `json:"features"`
	}
	if err := c.get(ctx, fmt.Sprintf("/rest/agile/1.0/board/%d/features", boardID), &resp); err != nil {
		return nil, wrapBoardFeatureErr(err)
	}
	return resp.Features, nil
}

// GetBoardProjects fetches all projects associated with a board via
// GET /rest/agile/1.0/board/{boardId}/project.
func (c *Client) GetBoardProjects(ctx context.Context, boardID int) ([]ProjectInfo, error) {
	return getBoardSubResourceAll[ProjectInfo](ctx, c, fmt.Sprintf("/rest/agile/1.0/board/%d/project", boardID), nil)
}

// GetBoardEpics fetches all epics belonging to a board via
// GET /rest/agile/1.0/board/{boardId}/epic. When done is non-nil, it filters by
// epic completion state.
func (c *Client) GetBoardEpics(ctx context.Context, boardID int, done *bool) ([]BoardEpic, error) {
	var extra url.Values
	if done != nil {
		extra = url.Values{"done": {strconv.FormatBool(*done)}}
	}
	return getBoardSubResourceAll[BoardEpic](ctx, c, fmt.Sprintf("/rest/agile/1.0/board/%d/epic", boardID), extra)
}

// GetBoardVersions fetches all versions belonging to a board via
// GET /rest/agile/1.0/board/{boardId}/version. When released is non-nil, it
// filters by release state.
func (c *Client) GetBoardVersions(ctx context.Context, boardID int, released *bool) ([]BoardVersion, error) {
	var extra url.Values
	if released != nil {
		extra = url.Values{"released": {strconv.FormatBool(*released)}}
	}
	return getBoardSubResourceAll[BoardVersion](ctx, c, fmt.Sprintf("/rest/agile/1.0/board/%d/version", boardID), extra)
}
