package jira

import (
	"encoding/json"
	"fmt"
	"strings"
)

// SearchResponse is the Jira /rest/api/3/search/jql response.
type SearchResponse struct {
	Issues          []*Issue `json:"issues"`
	NextPageToken   string   `json:"nextPageToken"`
	ErrorMessages   []string `json:"errorMessages"`
	WarningMessages []string `json:"warningMessages"`
}

// FlexID decodes a Jira numeric or quoted-string ID without reflection or
// nested json.Unmarshal.
type FlexID string

// UnmarshalJSON accepts quoted strings ("12345"), bare numbers (12345), and null.
func (f *FlexID) UnmarshalJSON(b []byte) error {
	// Trim ASCII whitespace without allocating.
	start, end := 0, len(b)
	for start < end && (b[start] == ' ' || b[start] == '\t' || b[start] == '\n' || b[start] == '\r') {
		start++
	}
	for end > start && (b[end-1] == ' ' || b[end-1] == '\t' || b[end-1] == '\n' || b[end-1] == '\r') {
		end--
	}
	b = b[start:end]
	if len(b) == 0 || (len(b) == 4 && string(b) == "null") {
		*f = ""
		return nil
	}
	if b[0] == '"' && len(b) >= 2 && b[len(b)-1] == '"' {
		inner := b[1 : len(b)-1]
		// Fast path: no escape sequences (99.99% of Jira numeric IDs).
		hasEscape := false
		for _, c := range inner {
			if c == '\\' {
				hasEscape = true
				break
			}
		}
		if !hasEscape {
			*f = FlexID(inner)
			return nil
		}
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = FlexID(s)
		return nil
	}
	*f = FlexID(b)
	return nil
}

// Issue is a Jira issue from the API.
type Issue struct {
	ID     FlexID          `json:"id"`
	Key    string          `json:"key"`
	Fields json.RawMessage `json:"fields"`
}

// IssueFields contains the commonly-accessed fields from an issue.
type IssueFields struct {
	Summary     string          `json:"summary"`
	Description json.RawMessage `json:"description"` // ADF or string
	Status      *struct {
		Name           string `json:"name"`
		StatusCategory *struct {
			Name string `json:"name"`
		} `json:"statusCategory"`
	} `json:"status"`
	Priority *struct {
		Name string `json:"name"`
	} `json:"priority"`
	Assignee *struct {
		AccountID    string `json:"accountId"`
		DisplayName  string `json:"displayName"`
		EmailAddress string `json:"emailAddress"`
	} `json:"assignee"`
	Reporter *struct {
		AccountID    string `json:"accountId"`
		DisplayName  string `json:"displayName"`
		EmailAddress string `json:"emailAddress"`
	} `json:"reporter"`
	Created        string   `json:"created"`
	Updated        string   `json:"updated"`
	ResolutionDate string   `json:"resolutiondate"`
	Labels         []string `json:"labels"`
	Components     []struct {
		Name string `json:"name"`
	} `json:"components"`
	FixVersions []struct {
		Name string `json:"name"`
	} `json:"fixVersions"`
	Parent *struct {
		Key string `json:"key"`
	} `json:"parent"`
	IssueType *struct {
		Name string `json:"name"`
	} `json:"issuetype"`
	Project *struct {
		Key string `json:"key"`
	} `json:"project"`
	Comment *struct {
		Comments []*Comment `json:"comments"`
	} `json:"comment"`
	Resolution *struct {
		Name string `json:"name"`
	} `json:"resolution"`
	DueDate              string `json:"duedate"`
	TimeOriginalEstimate *int64 `json:"timeoriginalestimate"`
	TimeSpent            *int64 `json:"timespent"`
	TimeEstimate         *int64 `json:"timeestimate"`
	Subtasks             []struct {
		Key string `json:"key"`
	} `json:"subtasks"`
	IssueLinks []struct {
		ID   string `json:"id"`
		Type struct {
			Name    string `json:"name"`
			Inward  string `json:"inward"`
			Outward string `json:"outward"`
		} `json:"type"`
		InwardIssue  *LinkedIssueRef `json:"inwardIssue"`
		OutwardIssue *LinkedIssueRef `json:"outwardIssue"`
	} `json:"issuelinks"`
	Creator *struct {
		AccountID    string `json:"accountId"`
		DisplayName  string `json:"displayName"`
		EmailAddress string `json:"emailAddress"`
	} `json:"creator"`
	Environment json.RawMessage `json:"environment"` // ADF or string
	Security    *struct {
		Name string `json:"name"`
	} `json:"security"`
	Votes *struct {
		Votes int64 `json:"votes"`
	} `json:"votes"`
	Watches *struct {
		WatchCount int64 `json:"watchCount"`
	} `json:"watches"`
	WorkRatio                *float64 `json:"workratio"`
	StatusCategoryChangeDate string   `json:"statuscategorychangedate"`
	AffectsVersions          []struct {
		Name string `json:"name"`
	} `json:"versions"`
	Attachment []IssueAttachment `json:"attachment"`
}

// LinkedIssueRef is the inward or outward target of a Jira issue link.
type LinkedIssueRef struct {
	Key    string `json:"key"`
	Fields struct {
		Summary string `json:"summary"`
		Status  *struct {
			Name string `json:"name"`
		} `json:"status"`
	} `json:"fields"`
}

// IssueAttachment is an attachment entry inside IssueFields.
type IssueAttachment struct {
	ID       FlexID `json:"id"`
	Filename string `json:"filename"`
	Size     int    `json:"size"`
	MimeType string `json:"mimeType"`
	Author   struct {
		DisplayName string `json:"displayName"`
	} `json:"author"`
	Created string `json:"created"`
	Content string `json:"content"`
}

// Comment is a Jira comment from the API.
type Comment struct {
	ID     string `json:"id"`
	Author *struct {
		AccountID    string `json:"accountId"`
		DisplayName  string `json:"displayName"`
		EmailAddress string `json:"emailAddress"`
	} `json:"author"`
	Body    json.RawMessage `json:"body"` // ADF or string
	Created string          `json:"created"`
	Updated string          `json:"updated"`
}

// ChangelogResponse is the response from GET /rest/api/3/issue/{key}?expand=changelog.
type ChangelogResponse struct {
	Key       string     `json:"key"`
	Changelog *Changelog `json:"changelog"`
}

// Changelog contains the history of changes to an issue.
type Changelog struct {
	Histories []ChangelogHistory `json:"histories"`
}

// ChangelogHistory is a single changelog entry (one user action at one timestamp).
type ChangelogHistory struct {
	ID     string `json:"id"`
	Author *struct {
		DisplayName string `json:"displayName"`
	} `json:"author"`
	Created string          `json:"created"`
	Items   []ChangelogItem `json:"items"`
}

// ChangelogItem is a single field change within a changelog history.
type ChangelogItem struct {
	Field      string `json:"field"`
	FieldType  string `json:"fieldtype"`
	From       string `json:"from"`
	FromString string `json:"fromString"`
	To         string `json:"to"`
	ToString   string `json:"toString"`
}

// BulkChangelogRequest is the request body for POST /rest/api/3/changelog/bulkfetch.
type BulkChangelogRequest struct {
	IssueIdsOrKeys []string `json:"issueIdsOrKeys"`
	FieldIDs       []string `json:"fieldIds,omitempty"`
	MaxResults     int      `json:"maxResults,omitempty"`
	NextPageToken  string   `json:"nextPageToken,omitempty"`
}

// BulkChangelogResponse is the response from POST /rest/api/3/changelog/bulkfetch.
// The API groups change histories under each issue and paginates with an opaque
// nextPageToken (it is NOT offset/total based).
type BulkChangelogResponse struct {
	IssueChangeLogs []IssueChangeLog `json:"issueChangeLogs"`
	NextPageToken   string           `json:"nextPageToken"`
}

// IssueChangeLog holds the change histories for a single issue in a bulk response.
type IssueChangeLog struct {
	IssueID         string              `json:"issueId"`
	ChangeHistories []BulkChangeHistory `json:"changeHistories"`
}

// BulkChangeHistory is one change history (a user action at one timestamp) from
// the bulk endpoint. Created is epoch milliseconds here, unlike the ISO-8601
// string returned by the per-issue ?expand=changelog endpoint.
type BulkChangeHistory struct {
	ID     string `json:"id"`
	Author *struct {
		DisplayName string `json:"displayName"`
	} `json:"author"`
	Created int64           `json:"created"`
	Items   []ChangelogItem `json:"items"`
}

// BulkChangelogEntry is a single change history flattened with its issue ID.
// BulkFetchChangelogs produces these from the nested API response; Created is
// normalised to RFC3339 so downstream extraction matches the per-issue path.
type BulkChangelogEntry struct {
	ID      string
	IssueID string
	Author  *struct {
		DisplayName string `json:"displayName"`
	}
	Created string
	Items   []ChangelogItem
}

// Field is a Jira field from /rest/api/3/field.
type Field struct {
	ID     string       `json:"id"`
	Name   string       `json:"name"`
	Custom bool         `json:"custom"`
	Schema *FieldSchema `json:"schema"`
}

// FieldSchema describes the type of a Jira field.
type FieldSchema struct {
	Type   string `json:"type"`
	Items  string `json:"items"` // for array types
	System string `json:"system"`
	Custom string `json:"custom"`
}

// Priority is a Jira priority from /rest/api/3/priority. Jira serves the
// instance's priorities in configured rank order (the order JQL
// ORDER BY priority uses); Rank is derived from that list position client-side
// because the API does not expose an explicit rank field.
type Priority struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	StatusColor string `json:"statusColor"`
	Description string `json:"description"`
	Rank        int    `json:"-"`
}

// ProjectInfo is a Jira project returned by /rest/api/3/project/{key},
// /rest/api/3/project/recent, and /rest/api/3/project/search.
type ProjectInfo struct {
	ID             string            `json:"id,omitempty"`
	Key            string            `json:"key"`
	Name           string            `json:"name"`
	ProjectTypeKey string            `json:"projectTypeKey,omitempty"`
	Style          string            `json:"style,omitempty"`
	AvatarURLs     map[string]string `json:"avatarUrls,omitempty"`
	Archived       bool              `json:"archived,omitempty"`
}

// MySelf is the /rest/api/3/myself response.
type MySelf struct {
	DisplayName  string `json:"displayName"`
	EmailAddress string `json:"emailAddress"`
	TimeZone     string `json:"timeZone"`
}

// TransitionsResponse is the Jira transitions response.
type TransitionsResponse struct {
	Transitions []*Transition `json:"transitions"`
}

// Transition is a single workflow transition.
type Transition struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const maxADFDepth = 64

// firstNonSpaceByte returns the first non-whitespace byte of b, or 0 if empty.
func firstNonSpaceByte(b []byte) byte {
	for _, c := range b {
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			return c
		}
	}
	return 0
}

// adfPlainNode is a lightweight ADF node used by ADFToPlaintext (omits Marks/Attrs).
type adfPlainNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Content []adfPlainNode `json:"content"`
}

func (n *adfPlainNode) writePlaintext(sb *strings.Builder, depth int) {
	if depth > maxADFDepth {
		return
	}
	switch n.Type {
	case "text":
		sb.WriteString(n.Text)
		return
	case "hardBreak", "rule":
		sb.WriteByte('\n')
		return
	}
	isListOrDoc := n.Type == "doc" || n.Type == "bulletList" || n.Type == "orderedList"
	for i := range n.Content {
		n.Content[i].writePlaintext(sb, depth+1)
		if isListOrDoc && i < len(n.Content)-1 {
			sb.WriteByte('\n')
		}
	}
	switch n.Type {
	case "paragraph", "heading", "listItem":
		sb.WriteByte('\n')
	}
}

// ADFToPlaintext converts an Atlassian Document Format JSON blob to plain text.
func ADFToPlaintext(raw json.RawMessage) string {
	first := firstNonSpaceByte(raw)
	if first == 0 || first == 'n' { // empty or null
		return ""
	}
	if first == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			return s
		}
		return ""
	}
	if first != '{' {
		return ""
	}
	var node adfPlainNode
	if err := json.Unmarshal(raw, &node); err != nil {
		return ""
	}
	var sb strings.Builder
	sb.Grow(len(raw) / 3)
	node.writePlaintext(&sb, 0)
	return strings.TrimSpace(sb.String())
}

type adfNode struct {
	Type    string                     `json:"type"`
	Text    string                     `json:"text"`
	Content []adfNode                  `json:"content"`
	Marks   []adfMark                  `json:"marks"`
	Attrs   map[string]json.RawMessage `json:"attrs"`
}

type adfMark struct {
	Type  string                     `json:"type"`
	Attrs map[string]json.RawMessage `json:"attrs"`
}

// ADFToMarkdown converts an Atlassian Document Format JSON blob to markdown text.
func ADFToMarkdown(raw json.RawMessage) string {
	first := firstNonSpaceByte(raw)
	if first == 0 || first == 'n' {
		return ""
	}
	if first == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			return s
		}
		return ""
	}
	if first != '{' {
		return ""
	}
	var node adfNode
	if err := json.Unmarshal(raw, &node); err != nil {
		return ""
	}
	var sb strings.Builder
	sb.Grow(len(raw) / 2)
	node.writeMarkdown(&sb, 0, 0)
	return strings.TrimSpace(sb.String())
}

func (n *adfNode) writeMarkdown(sb *strings.Builder, listDepth, recDepth int) {
	if recDepth > maxADFDepth {
		return
	}
	switch n.Type {
	case "text":
		sb.WriteString(adfApplyMarks(n.Text, n.Marks))
		return
	case "hardBreak":
		sb.WriteByte('\n')
		return
	case "rule":
		sb.WriteString("---\n\n")
		return
	case "mention":
		sb.WriteByte('@')
		n.writeCollectText(sb, recDepth+1)
		return
	case "emoji":
		if raw, ok := n.Attrs["text"]; ok {
			var t string
			json.Unmarshal(raw, &t) //nolint
			sb.WriteString(t)
		}
		return
	case "inlineCard", "embedCard", "blockCard":
		if raw, ok := n.Attrs["url"]; ok {
			var u string
			json.Unmarshal(raw, &u) //nolint
			sb.WriteString(u)
		}
		return
	case "doc":
		for i := range n.Content {
			n.Content[i].writeMarkdown(sb, listDepth, recDepth+1)
		}
		return
	case "paragraph":
		start := sb.Len()
		for i := range n.Content {
			n.Content[i].writeMarkdown(sb, listDepth, recDepth+1)
		}
		if sb.Len() > start {
			trimmed := strings.TrimRight(sb.String()[start:], "\n")
			// Re-append only if trailing newlines were present; common case has none.
			if len(trimmed) < sb.Len()-start {
				prefix := sb.String()[:start]
				sb.Reset()
				sb.WriteString(prefix)
				sb.WriteString(trimmed)
			}
		}
		sb.WriteString("\n\n")
		return
	case "heading":
		level := 1
		if raw, ok := n.Attrs["level"]; ok {
			var l int
			json.Unmarshal(raw, &l) //nolint
			level = l
		}
		for range level {
			sb.WriteByte('#')
		}
		sb.WriteByte(' ')
		n.writeCollectText(sb, recDepth+1)
		sb.WriteString("\n\n")
		return
	case "bulletList":
		for i := range n.Content {
			n.Content[i].writeMarkdownListItem(sb, listDepth, recDepth+1, "- ")
		}
		if listDepth == 0 {
			sb.WriteByte('\n')
		}
		return
	case "orderedList":
		for i := range n.Content {
			n.Content[i].writeMarkdownListItem(sb, listDepth, recDepth+1, fmt.Sprintf("%d. ", i+1))
		}
		if listDepth == 0 {
			sb.WriteByte('\n')
		}
		return
	case "codeBlock":
		lang := ""
		if raw, ok := n.Attrs["language"]; ok {
			json.Unmarshal(raw, &lang) //nolint
		}
		sb.WriteString("```")
		sb.WriteString(lang)
		sb.WriteByte('\n')
		n.writeCollectText(sb, recDepth+1)
		sb.WriteString("\n```\n\n")
		return
	case "blockquote":
		var inner strings.Builder
		for i := range n.Content {
			inner.Reset()
			n.Content[i].writeMarkdown(&inner, listDepth, recDepth+1)
			if inner.Len() == 0 {
				continue
			}
			for _, line := range strings.Split(strings.TrimRight(inner.String(), "\n"), "\n") {
				sb.WriteString("> ")
				sb.WriteString(line)
				sb.WriteByte('\n')
			}
		}
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		return
	case "table":
		sb.WriteString(n.markdownTable())
		sb.WriteByte('\n')
		return
	case "mediaSingle", "media":
		sb.WriteString("[attachment]\n\n")
		return
	}
	for i := range n.Content {
		n.Content[i].writeMarkdown(sb, listDepth, recDepth+1)
	}
}

func (n *adfNode) writeMarkdownListItem(sb *strings.Builder, listDepth, recDepth int, prefix string) {
	if recDepth > maxADFDepth {
		return
	}
	indent := strings.Repeat("  ", listDepth)
	first := true
	var isb strings.Builder
	for i := range n.Content {
		child := &n.Content[i]
		if child.Type == "bulletList" || child.Type == "orderedList" {
			child.writeMarkdown(sb, listDepth+1, recDepth+1)
			continue
		}
		isb.Reset()
		if child.Type == "paragraph" {
			for j := range child.Content {
				child.Content[j].writeMarkdown(&isb, listDepth, recDepth+2)
			}
		} else {
			child.writeMarkdown(&isb, listDepth, recDepth+1)
		}
		text := strings.TrimRight(isb.String(), "\n")
		sb.WriteString(indent)
		if first {
			sb.WriteString(prefix)
			first = false
		} else {
			sb.WriteString(strings.Repeat(" ", len(prefix)))
		}
		sb.WriteString(text)
		sb.WriteByte('\n')
	}
}

func (n *adfNode) writeCollectText(sb *strings.Builder, recDepth int) {
	if recDepth > maxADFDepth {
		return
	}
	if n.Type == "text" {
		sb.WriteString(n.Text)
		return
	}
	for i := range n.Content {
		n.Content[i].writeCollectText(sb, recDepth+1)
	}
}

func (n *adfNode) collectText() string {
	var sb strings.Builder
	n.writeCollectText(&sb, 0)
	return sb.String()
}

func (n *adfNode) markdownTable() string {
	type row struct {
		cells  []string
		header bool
	}
	var rows []row
	for i := range n.Content {
		rn := &n.Content[i]
		if rn.Type != "tableRow" {
			continue
		}
		var cells []string
		isHeader := false
		for j := range rn.Content {
			cell := &rn.Content[j]
			if cell.Type == "tableHeader" {
				isHeader = true
			}
			cells = append(cells, strings.TrimSpace(cell.collectText()))
		}
		rows = append(rows, row{cells: cells, header: isHeader})
	}
	if len(rows) == 0 {
		return ""
	}
	numCols := 0
	for _, r := range rows {
		if len(r.cells) > numCols {
			numCols = len(r.cells)
		}
	}
	var sb strings.Builder
	for i, r := range rows {
		sb.WriteString("|")
		for j := 0; j < numCols; j++ {
			cell := ""
			if j < len(r.cells) {
				cell = r.cells[j]
			}
			sb.WriteString(" " + cell + " |")
		}
		sb.WriteString("\n")
		if i == 0 {
			sb.WriteString("|")
			for j := 0; j < numCols; j++ {
				sb.WriteString(" --- |")
			}
			sb.WriteString("\n")
		}
	}
	return sb.String()
}

func adfApplyMarks(text string, marks []adfMark) string {
	bold, italic, code, strike := false, false, false, false
	linkURL := ""
	for _, m := range marks {
		switch m.Type {
		case "strong":
			bold = true
		case "em":
			italic = true
		case "code":
			code = true
		case "strike":
			strike = true
		case "link":
			if raw, ok := m.Attrs["href"]; ok {
				json.Unmarshal(raw, &linkURL) //nolint
			}
		}
	}
	s := text
	if code {
		return "`" + s + "`"
	}
	if bold {
		s = "**" + s + "**"
	}
	if italic {
		s = "*" + s + "*"
	}
	if strike {
		s = "~~" + s + "~~"
	}
	if linkURL != "" {
		s = "[" + s + "](" + linkURL + ")"
	}
	return s
}

// BoardResponse is the response from GET /rest/agile/1.0/board.
type BoardResponse struct {
	Values     []Board `json:"values"`
	StartAt    int     `json:"startAt,omitempty"`
	MaxResults int     `json:"maxResults,omitempty"`
	Total      int     `json:"total,omitempty"`
	IsLast     bool    `json:"isLast,omitempty"`
}

// BoardLocation describes the project or user container of a Jira Agile board.
// Fields cover both /rest/agile/1.0/board and /configuration responses.
type BoardLocation struct {
	Type           string `json:"type,omitempty"`
	ID             FlexID `json:"id,omitempty"`
	Key            string `json:"key,omitempty"`
	ProjectID      FlexID `json:"projectId,omitempty"`
	ProjectKey     string `json:"projectKey,omitempty"`
	ProjectKeyOrID string `json:"projectKeyOrId,omitempty"`
	ProjectName    string `json:"projectName,omitempty"`
	ProjectTypeKey string `json:"projectTypeKey,omitempty"`
	DisplayName    string `json:"displayName,omitempty"`
	Name           string `json:"name,omitempty"`
	AvatarURI      string `json:"avatarURI,omitempty"`
	UserAccountID  string `json:"userAccountId,omitempty"`
	UserID         FlexID `json:"userId,omitempty"`
}

// Board represents a Jira Agile board.
type Board struct {
	ID        int            `json:"id"`
	Name      string         `json:"name"`
	Type      string         `json:"type"`
	Favourite bool           `json:"favourite,omitempty"`
	CanEdit   bool           `json:"canEdit,omitempty"`
	IsPrivate bool           `json:"isPrivate,omitempty"`
	Location  *BoardLocation `json:"location,omitempty"`
}

// SprintResponse is the response from GET /rest/agile/1.0/board/{boardId}/sprint.
type SprintResponse struct {
	StartAt    int      `json:"startAt"`
	MaxResults int      `json:"maxResults"`
	IsLast     bool     `json:"isLast"`
	Values     []Sprint `json:"values"`
}

// Sprint represents a Jira sprint.
type Sprint struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	State        string `json:"state"`
	StartDate    string `json:"startDate"`
	EndDate      string `json:"endDate"`
	CompleteDate string `json:"completeDate"`
	Goal         string `json:"goal"`
}

// SprintIssuesResponse is the response from GET /rest/agile/1.0/sprint/{sprintId}/issue.
type SprintIssuesResponse struct {
	StartAt    int      `json:"startAt"`
	MaxResults int      `json:"maxResults"`
	Total      int      `json:"total"`
	Issues     []*Issue `json:"issues"`
}

// BoardConfiguration represents the response from GET /rest/agile/1.0/board/{boardId}/configuration.
type BoardConfiguration struct {
	ID           int                 `json:"id"`
	Name         string              `json:"name"`
	Type         string              `json:"type"`
	Location     *BoardLocation      `json:"location,omitempty"`
	Filter       BoardFilterRef      `json:"filter"`
	SubQuery     *BoardSubQuery      `json:"subQuery,omitempty"`
	ColumnConfig BoardColumnConfig   `json:"columnConfig"`
	Estimation   *BoardEstimation    `json:"estimation,omitempty"`
	Ranking      *BoardRankingConfig `json:"ranking,omitempty"`
}

// BoardFilterRef references the saved filter backing a board.
type BoardFilterRef struct {
	ID   FlexID `json:"id"`
	Self string `json:"self,omitempty"`
}

// BoardSubQuery holds the Kanban board sub-query JQL clause.
type BoardSubQuery struct {
	Query string `json:"query"`
}

// BoardColumnConfig holds the board's column layout and WIP constraint mode.
type BoardColumnConfig struct {
	ConstraintType string              `json:"constraintType,omitempty"`
	Columns        []BoardConfigColumn `json:"columns"`
}

// BoardConfigColumn describes one board column, its WIP bounds, and mapped statuses.
type BoardConfigColumn struct {
	Name     string                 `json:"name"`
	Min      *int                   `json:"min,omitempty"`
	Max      *int                   `json:"max,omitempty"`
	Statuses []BoardConfigStatusRef `json:"statuses"`
}

// BoardConfigStatusRef identifies a Jira status mapped to a board column.
type BoardConfigStatusRef struct {
	ID   FlexID `json:"id"`
	Self string `json:"self,omitempty"`
}

// BoardEstimation describes how issues are estimated on a board.
type BoardEstimation struct {
	Type  string                `json:"type"`
	Field *BoardEstimationField `json:"field,omitempty"`
}

// BoardEstimationField identifies the custom field used for board estimation.
type BoardEstimationField struct {
	FieldID     string `json:"fieldId"`
	DisplayName string `json:"displayName"`
}

// BoardRankingConfig identifies the custom field storing board LexoRank values.
type BoardRankingConfig struct {
	RankCustomFieldID int64 `json:"rankCustomFieldId"`
}

// UnmarshalJSON accepts rankCustomFieldId as either a JSON number or quoted string.
func (r *BoardRankingConfig) UnmarshalJSON(b []byte) error {
	var raw struct {
		RankCustomFieldID FlexID `json:"rankCustomFieldId"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	v, err := parseFlexInt64(raw.RankCustomFieldID)
	if err != nil {
		return fmt.Errorf("board ranking rankCustomFieldId: %w", err)
	}
	r.RankCustomFieldID = v
	return nil
}

// Filter represents a Jira saved filter from GET /rest/api/3/filter/{id}.
type Filter struct {
	ID          FlexID `json:"id,omitempty"`
	Name        string `json:"name,omitempty"`
	JQL         string `json:"jql"`
	Description string `json:"description,omitempty"`
	Favourite   bool   `json:"favourite,omitempty"`
}

// DevInfoResponse is the response from GET /rest/dev-status/latest/issue/detail.
type DevInfoResponse struct {
	Detail []DevInfoDetail `json:"detail"`
}

// DevInfoDetail contains development information for a single application type.
type DevInfoDetail struct {
	Repositories []DevRepository `json:"repositories"`
}

// DevRepository contains development links from a single repository.
type DevRepository struct {
	Name         string           `json:"name"`
	PullRequests []DevPullRequest `json:"pullRequests"`
	Branches     []DevBranch      `json:"branches"`
	Commits      []DevCommit      `json:"commits"`
}

// DevPullRequest represents a pull request linked to an issue.
type DevPullRequest struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	Status     string `json:"status"`
	LastUpdate string `json:"lastUpdate"`
	Author     *struct {
		Name string `json:"name"`
	} `json:"author"`
}

// DevBranch represents a branch linked to an issue.
type DevBranch struct {
	Name       string `json:"name"`
	URL        string `json:"url"`
	LastCommit *struct {
		ID string `json:"id"`
	} `json:"lastCommit"`
}

// DevCommit represents a commit linked to an issue.
type DevCommit struct {
	ID        string `json:"id"`
	Message   string `json:"message"`
	URL       string `json:"url"`
	Timestamp string `json:"timestamp"`
	Author    *struct {
		Name string `json:"name"`
	} `json:"author"`
}
