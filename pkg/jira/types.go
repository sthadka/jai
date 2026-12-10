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
		DisplayName  string `json:"displayName"`
		EmailAddress string `json:"emailAddress"`
	} `json:"assignee"`
	Reporter *struct {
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
	ID       int    `json:"id"`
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
	return strings.TrimSpace(node.markdown(0))
}

func (n *adfNode) markdown(depth int) string {
	if depth > maxADFDepth {
		return ""
	}
	switch n.Type {
	case "text":
		return adfApplyMarks(n.Text, n.Marks)
	case "hardBreak":
		return "\n"
	case "rule":
		return "---\n\n"
	case "mention":
		return "@" + n.collectText()
	case "emoji":
		if raw, ok := n.Attrs["text"]; ok {
			var t string
			json.Unmarshal(raw, &t) //nolint
			return t
		}
		return ""
	case "inlineCard", "embedCard", "blockCard":
		if raw, ok := n.Attrs["url"]; ok {
			var u string
			json.Unmarshal(raw, &u) //nolint
			return u
		}
		return ""
	case "doc":
		var sb strings.Builder
		for i := range n.Content {
			sb.WriteString(n.Content[i].markdown(depth))
		}
		return sb.String()
	case "paragraph":
		var sb strings.Builder
		for i := range n.Content {
			sb.WriteString(n.Content[i].markdown(depth))
		}
		return strings.TrimRight(sb.String(), "\n") + "\n\n"
	case "heading":
		level := 1
		if raw, ok := n.Attrs["level"]; ok {
			var l int
			json.Unmarshal(raw, &l) //nolint
			level = l
		}
		return strings.Repeat("#", level) + " " + n.collectText() + "\n\n"
	case "bulletList":
		var sb strings.Builder
		for i := range n.Content {
			sb.WriteString(n.Content[i].markdownListItem(depth, "- "))
		}
		if depth == 0 {
			sb.WriteString("\n")
		}
		return sb.String()
	case "orderedList":
		var sb strings.Builder
		for i := range n.Content {
			sb.WriteString(n.Content[i].markdownListItem(depth, fmt.Sprintf("%d. ", i+1)))
		}
		if depth == 0 {
			sb.WriteString("\n")
		}
		return sb.String()
	case "codeBlock":
		lang := ""
		if raw, ok := n.Attrs["language"]; ok {
			json.Unmarshal(raw, &lang) //nolint
		}
		return "```" + lang + "\n" + n.collectText() + "\n```\n\n"
	case "blockquote":
		var sb strings.Builder
		for i := range n.Content {
			inner := n.Content[i].markdown(depth)
			for _, line := range strings.Split(strings.TrimRight(inner, "\n"), "\n") {
				sb.WriteString("> " + line + "\n")
			}
		}
		sb.WriteString("\n")
		return sb.String()
	case "table":
		return n.markdownTable() + "\n"
	case "mediaSingle", "media":
		return "[attachment]\n\n"
	}
	var sb strings.Builder
	for i := range n.Content {
		sb.WriteString(n.Content[i].markdown(depth))
	}
	return sb.String()
}

func (n *adfNode) markdownListItem(depth int, prefix string) string {
	indent := strings.Repeat("  ", depth)
	var sb strings.Builder
	first := true
	for i := range n.Content {
		child := &n.Content[i]
		if child.Type == "bulletList" || child.Type == "orderedList" {
			sb.WriteString(child.markdown(depth + 1))
			continue
		}
		var text string
		if child.Type == "paragraph" {
			var isb strings.Builder
			for j := range child.Content {
				isb.WriteString(child.Content[j].markdown(depth))
			}
			text = strings.TrimRight(isb.String(), "\n")
		} else {
			text = strings.TrimRight(child.markdown(depth), "\n")
		}
		if first {
			sb.WriteString(indent + prefix + text + "\n")
			first = false
		} else {
			sb.WriteString(indent + strings.Repeat(" ", len(prefix)) + text + "\n")
		}
	}
	return sb.String()
}

func (n *adfNode) collectText() string {
	if n.Type == "text" {
		return n.Text
	}
	var sb strings.Builder
	for i := range n.Content {
		sb.WriteString(n.Content[i].collectText())
	}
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

// Board represents a Jira Agile board.
type Board struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Location *struct {
		ProjectKey string `json:"projectKey"`
	} `json:"location"`
}

// SprintResponse is the response from GET /rest/agile/1.0/board/{boardId}/sprint.
type SprintResponse struct {
	Values []Sprint `json:"values"`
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
	Issues []*Issue `json:"issues"`
}

// BoardConfiguration is the subset of GET /rest/agile/1.0/board/{id}/configuration
// we need: every board is backed by a saved filter whose JQL defines which
// issues appear on it.
type BoardConfiguration struct {
	Filter struct {
		ID string `json:"id"`
	} `json:"filter"`
}

// Filter is the subset of GET /rest/api/3/filter/{id} we need: the JQL that
// defines the filter's issue set.
type Filter struct {
	JQL string `json:"jql"`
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
