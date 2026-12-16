package jira

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

func parseFlexInt64(id FlexID) (int64, error) {
	s := strings.TrimSpace(string(id))
	if s == "" {
		return 0, nil
	}
	return strconv.ParseInt(s, 10, 64)
}

func parseFlexInt(id FlexID) (int, error) {
	v, err := parseFlexInt64(id)
	if err != nil {
		return 0, err
	}
	return int(v), nil
}

// GetBoardConfiguration fetches the full configuration of a Jira Agile board
// via GET /rest/agile/1.0/board/{boardId}/configuration.
func (c *Client) GetBoardConfiguration(ctx context.Context, boardID int) (*BoardConfiguration, error) {
	var cfg BoardConfiguration
	if err := c.get(ctx, fmt.Sprintf("/rest/agile/1.0/board/%d/configuration", boardID), &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// GetFilter fetches a Jira saved filter by ID via GET /rest/api/3/filter/{id}.
func (c *Client) GetFilter(ctx context.Context, filterID string) (*Filter, error) {
	fid := strings.TrimSpace(filterID)
	if fid == "" {
		return nil, fmt.Errorf("filterID is required")
	}
	var f Filter
	if err := c.get(ctx, fmt.Sprintf("/rest/api/3/filter/%s", url.PathEscape(fid)), &f); err != nil {
		return nil, err
	}
	return &f, nil
}
