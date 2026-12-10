package sync

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sthadka/jai/v8/pkg/jira"
	db "github.com/sthadka/jai/v8/pkg/store"
)

func marshalJSONArray(items []string) string {
	b, _ := json.Marshal(items)
	return string(b)
}

// jiraDateFormats lists the timestamp formats Jira Cloud uses.
// The colon-less timezone offset (+0000) is not RFC3339, so go-sqlite3
// fails to parse it back from DATETIME columns, returning a zero time.Time.
// We normalise to RFC3339 at write time so SQLite date functions also work.
var jiraDateFormats = []string{
	"2006-01-02T15:04:05.999-0700",
	"2006-01-02T15:04:05.999Z07:00",
	"2006-01-02T15:04:05-0700",
	"2006-01-02T15:04:05Z07:00",
	"2006-01-02",
}

func normalizeDate(s string) string {
	if s == "" {
		return ""
	}
	for _, layout := range jiraDateFormats {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return s // unrecognised format — store as-is
}

// systemFieldColumns are the Jira system field ids denormalized into dedicated
// issues columns, or handled via side tables (comments/issue_links/attachments/
// worklog). The custom_fields loop skips them; every other field with a value
// falls through to a promoted column or the sparse custom_fields JSON.
var systemFieldColumns = map[string]bool{
	"summary": true, "description": true, "status": true, "priority": true,
	"assignee": true, "reporter": true, "created": true, "updated": true,
	"resolutiondate": true, "labels": true, "components": true, "fixVersions": true,
	"parent": true, "issuetype": true, "project": true, "resolution": true,
	"duedate": true, "timeoriginalestimate": true, "timespent": true, "timeestimate": true,
	"subtasks": true,
	// dedicated columns added for broader system-field coverage:
	"creator": true, "environment": true, "security": true, "votes": true,
	"watches": true, "workratio": true, "statuscategorychangedate": true, "versions": true,
	// handled via side tables, not issues columns:
	"comment": true, "issuelinks": true, "attachment": true, "worklog": true,
}

// CompiledFieldMap holds pre-indexed field_map lookups built once per sync run,
// eliminating per-issue full-map scans and speculative sprint unmarshals.
type CompiledFieldMap struct {
	ByJiraID       map[string]*db.FieldMapping
	StartDateIDs   []string
	SecondaryDates []string
	SprintFieldIDs []string
}

// CompileFieldMap precomputes start-date and sprint field IDs from fieldMap
// once per sync run.
func CompileFieldMap(fieldMap map[string]*db.FieldMapping) *CompiledFieldMap {
	c := &CompiledFieldMap{ByJiraID: fieldMap}
	for jiraID, m := range fieldMap {
		if m == nil {
			continue
		}
		ln := strings.ToLower(strings.TrimSpace(m.Name))
		lj := strings.ToLower(strings.TrimSpace(m.JiraName))
		switch {
		case ln == "start_date" || ln == "start date" || ln == "startdate" || lj == "start date":
			c.StartDateIDs = append(c.StartDateIDs, jiraID)
		case ln == "target_start" || ln == "target start" || lj == "target start":
			c.SecondaryDates = append(c.SecondaryDates, jiraID)
		case ln == "sprint" || lj == "sprint":
			if strings.HasPrefix(jiraID, "customfield_") {
				c.SprintFieldIDs = append(c.SprintFieldIDs, jiraID)
			}
		}
	}
	sort.Strings(c.StartDateIDs)
	sort.Strings(c.SecondaryDates)
	sort.Strings(c.SprintFieldIDs)
	return c
}

// DenormalizeBundle extracts Issue, Extra, Links, Comments, and Attachments from
// an already-decoded *jira.Issue in a single pass over apiIssue.Fields, avoiding
// redundant json.Marshal and repeated full-issue json.Unmarshal calls.
func DenormalizeBundle(apiIssue *jira.Issue, compiled *CompiledFieldMap) (*db.IssueBundle, []db.User, error) {
	if apiIssue == nil {
		return nil, nil, fmt.Errorf("nil api issue")
	}
	if compiled == nil {
		compiled = CompileFieldMap(nil)
	}

	var fields jira.IssueFields
	if err := json.Unmarshal(apiIssue.Fields, &fields); err != nil {
		return nil, nil, err
	}

	// Assemble RawJSON directly from apiIssue fields without re-marshaling Fields.
	var rawBuf strings.Builder
	rawBuf.Grow(len(apiIssue.Fields) + len(apiIssue.ID) + len(apiIssue.Key) + 32)
	rawBuf.WriteString(`{"id":`)
	idJSON, _ := json.Marshal(string(apiIssue.ID))
	rawBuf.Write(idJSON)
	rawBuf.WriteString(`,"key":`)
	keyJSON, _ := json.Marshal(apiIssue.Key)
	rawBuf.Write(keyJSON)
	rawBuf.WriteString(`,"fields":`)
	if len(apiIssue.Fields) > 0 {
		rawBuf.Write(apiIssue.Fields)
	} else {
		rawBuf.WriteString(`null`)
	}
	rawBuf.WriteByte('}')

	issue := &db.Issue{
		ID:      string(apiIssue.ID),
		Key:     apiIssue.Key,
		Summary: fields.Summary,
		RawJSON: rawBuf.String(),
	}

	if fields.Project != nil {
		issue.Project = fields.Project.Key
	}
	if fields.IssueType != nil {
		issue.Type = fields.IssueType.Name
	}
	if fields.Description != nil {
		issue.Description = jira.ADFToPlaintext(fields.Description)
	}
	if fields.Status != nil {
		issue.Status = fields.Status.Name
		if fields.Status.StatusCategory != nil {
			issue.StatusCategory = fields.Status.StatusCategory.Name
		}
	}
	if fields.Priority != nil {
		issue.Priority = fields.Priority.Name
	}
	if fields.Assignee != nil {
		issue.Assignee = fields.Assignee.DisplayName
		issue.AssigneeEmail = fields.Assignee.EmailAddress
	}
	if fields.Reporter != nil {
		issue.Reporter = fields.Reporter.DisplayName
	}
	issue.Created = normalizeDate(fields.Created)
	issue.Updated = normalizeDate(fields.Updated)
	issue.Resolved = normalizeDate(fields.ResolutionDate)

	if len(fields.Labels) > 0 {
		issue.Labels = marshalJSONArray(fields.Labels)
	}
	if len(fields.Components) > 0 {
		names := make([]string, len(fields.Components))
		for i, c := range fields.Components {
			names[i] = c.Name
		}
		issue.Components = marshalJSONArray(names)
	}
	if len(fields.FixVersions) > 0 {
		names := make([]string, len(fields.FixVersions))
		for i, v := range fields.FixVersions {
			names[i] = v.Name
		}
		issue.FixVersion = marshalJSONArray(names)
	}
	if fields.Parent != nil {
		issue.ParentKey = fields.Parent.Key
	}
	if fields.Resolution != nil {
		issue.Resolution = fields.Resolution.Name
	}
	issue.DueDate = normalizeDate(fields.DueDate)
	if fields.TimeOriginalEstimate != nil {
		issue.OriginalEstimate = sql.NullInt64{Int64: *fields.TimeOriginalEstimate, Valid: true}
	}
	if fields.TimeSpent != nil {
		issue.TimeSpent = sql.NullInt64{Int64: *fields.TimeSpent, Valid: true}
	}
	if fields.TimeEstimate != nil {
		issue.RemainingEstimate = sql.NullInt64{Int64: *fields.TimeEstimate, Valid: true}
	}
	if len(fields.Subtasks) > 0 {
		keys := make([]string, len(fields.Subtasks))
		for i, s := range fields.Subtasks {
			keys[i] = s.Key
		}
		issue.SubtaskKeys = marshalJSONArray(keys)
	}

	var rawFields map[string]json.RawMessage
	_ = json.Unmarshal(apiIssue.Fields, &rawFields)

	if sprintID, sprintName, found := extractSprintCompiled(rawFields, compiled.SprintFieldIDs); found {
		issue.SprintID = sql.NullInt64{Int64: int64(sprintID), Valid: true}
		issue.SprintName = sprintName
	}
	issue.StartDate = extractStartDateCompiled(rawFields, compiled)

	extra := make(map[string]interface{}, 8)
	if fields.Creator != nil && fields.Creator.DisplayName != "" {
		extra["creator"] = fields.Creator.DisplayName
	}
	if len(fields.Environment) > 0 && string(fields.Environment) != "null" {
		if env := jira.ADFToPlaintext(fields.Environment); env != "" {
			extra["environment"] = env
		}
	}
	if fields.Security != nil && fields.Security.Name != "" {
		extra["security_level"] = fields.Security.Name
	}
	if fields.Votes != nil {
		extra["votes"] = fields.Votes.Votes
	}
	if fields.Watches != nil {
		extra["watchers"] = fields.Watches.WatchCount
	}
	if fields.WorkRatio != nil && *fields.WorkRatio >= 0 {
		extra["work_ratio"] = *fields.WorkRatio
	}
	if d := normalizeDate(fields.StatusCategoryChangeDate); d != "" {
		extra["status_category_changed"] = d
	}
	if len(fields.AffectsVersions) > 0 {
		names := make([]string, len(fields.AffectsVersions))
		for i, v := range fields.AffectsVersions {
			names[i] = v.Name
		}
		extra["affects_versions"] = marshalJSONArray(names)
	}

	// Iterate sparse rawFields instead of dense fieldMap.
	var custom map[string]interface{}
	for jiraID, rawVal := range rawFields {
		if systemFieldColumns[jiraID] || len(rawVal) == 0 || string(rawVal) == "null" {
			continue
		}
		mapping, ok := compiled.ByJiraID[jiraID]
		if !ok || mapping == nil {
			continue
		}
		val := extractFieldValue(rawVal, mapping.Type)
		if val == nil || val == "" {
			continue
		}
		if mapping.IsColumn {
			if mapping.Name != "start_date" {
				extra[mapping.Name] = val
			}
		} else {
			if custom == nil {
				custom = make(map[string]interface{}, 8)
			}
			custom[jiraID] = val
		}
	}
	if len(custom) > 0 {
		b, err := json.Marshal(custom)
		if err != nil {
			return nil, nil, err
		}
		extra["custom_fields"] = string(b)
	} else {
		extra["custom_fields"] = nil
	}

	bundle := &db.IssueBundle{
		Issue:       issue,
		Extra:       extra,
		Links:       extractLinksFromFields(apiIssue.Key, &fields),
		UpdateLinks: true,
	}
	if fields.Comment != nil && len(fields.Comment.Comments) > 0 {
		comments := make([]*db.Comment, 0, len(fields.Comment.Comments))
		for _, c := range fields.Comment.Comments {
			dbC := &db.Comment{
				ID:       c.ID,
				IssueKey: apiIssue.Key,
				Body:     jira.ADFToPlaintext(c.Body),
				Created:  normalizeDate(c.Created),
				Updated:  normalizeDate(c.Updated),
			}
			if c.Author != nil {
				dbC.Author = c.Author.DisplayName
				dbC.AuthorEmail = c.Author.EmailAddress
			}
			comments = append(comments, dbC)
		}
		bundle.Comments = comments
		bundle.UpdateCommentsText = true
	}
	if rawAtt, ok := rawFields["attachment"]; ok && len(rawAtt) > 0 && string(rawAtt) != "null" {
		atts := make([]*db.Attachment, 0, len(fields.Attachment))
		for _, a := range fields.Attachment {
			attID, _ := strconv.Atoi(string(a.ID))
			atts = append(atts, &db.Attachment{
				ID:       attID,
				IssueKey: apiIssue.Key,
				Filename: a.Filename,
				Size:     a.Size,
				MimeType: a.MimeType,
				Author:   a.Author.DisplayName,
				Created:  normalizeDate(a.Created),
				URL:      a.Content,
			})
		}
		bundle.Attachments = atts
		bundle.UpdateAttachments = true
	}

	var users []db.User
	addUser := func(accountID, displayName, email string) {
		if accountID != "" && displayName != "" {
			users = append(users, db.User{AccountID: accountID, DisplayName: displayName, Email: email})
		}
	}
	if fields.Assignee != nil {
		addUser(fields.Assignee.AccountID, fields.Assignee.DisplayName, fields.Assignee.EmailAddress)
	}
	if fields.Reporter != nil {
		addUser(fields.Reporter.AccountID, fields.Reporter.DisplayName, fields.Reporter.EmailAddress)
	}
	if fields.Creator != nil {
		addUser(fields.Creator.AccountID, fields.Creator.DisplayName, fields.Creator.EmailAddress)
	}
	if fields.Comment != nil {
		for _, c := range fields.Comment.Comments {
			if c.Author != nil {
				addUser(c.Author.AccountID, c.Author.DisplayName, c.Author.EmailAddress)
			}
		}
	}
	return bundle, users, nil
}

func extractLinksFromFields(issueKey string, fields *jira.IssueFields) []db.IssueLink {
	if len(fields.IssueLinks) == 0 {
		return nil
	}
	links := make([]db.IssueLink, 0, len(fields.IssueLinks))
	for _, l := range fields.IssueLinks {
		if l.InwardIssue != nil {
			status := ""
			if l.InwardIssue.Fields.Status != nil {
				status = l.InwardIssue.Fields.Status.Name
			}
			links = append(links, db.IssueLink{
				ID:            l.ID + "_in",
				IssueKey:      issueKey,
				LinkType:      l.Type.Inward,
				Direction:     "inward",
				LinkedKey:     l.InwardIssue.Key,
				LinkedSummary: l.InwardIssue.Fields.Summary,
				LinkedStatus:  status,
				LinkedProject: extractProjectFromKey(l.InwardIssue.Key),
			})
		}
		if l.OutwardIssue != nil {
			status := ""
			if l.OutwardIssue.Fields.Status != nil {
				status = l.OutwardIssue.Fields.Status.Name
			}
			links = append(links, db.IssueLink{
				ID:            l.ID + "_out",
				IssueKey:      issueKey,
				LinkType:      l.Type.Outward,
				Direction:     "outward",
				LinkedKey:     l.OutwardIssue.Key,
				LinkedSummary: l.OutwardIssue.Fields.Summary,
				LinkedStatus:  status,
				LinkedProject: extractProjectFromKey(l.OutwardIssue.Key),
			})
		}
	}
	return links
}

func extractSprintCompiled(rawFields map[string]json.RawMessage, sprintIDs []string) (int, string, bool) {
	tryParse := func(rawVal json.RawMessage) (int, string, bool) {
		if len(rawVal) == 0 || rawVal[0] != '[' {
			return 0, "", false
		}
		var sprints []struct {
			ID    int    `json:"id"`
			Name  string `json:"name"`
			State string `json:"state"`
		}
		if err := json.Unmarshal(rawVal, &sprints); err != nil {
			return 0, "", false
		}
		for _, s := range sprints {
			if s.State == "active" {
				return s.ID, s.Name, true
			}
		}
		return 0, "", false
	}
	for _, id := range sprintIDs {
		if rawVal, ok := rawFields[id]; ok {
			if sid, sname, found := tryParse(rawVal); found {
				return sid, sname, true
			}
		}
	}
	if len(sprintIDs) == 0 {
		for fieldID, rawVal := range rawFields {
			if strings.HasPrefix(fieldID, "customfield_") {
				if sid, sname, found := tryParse(rawVal); found {
					return sid, sname, true
				}
			}
		}
	}
	return 0, "", false
}

func extractStartDateCompiled(rawFields map[string]json.RawMessage, c *CompiledFieldMap) string {
	readDate := func(jiraID string) string {
		raw, ok := rawFields[jiraID]
		if !ok || len(raw) == 0 || raw[0] != '"' {
			return ""
		}
		var s string
		if err := json.Unmarshal(raw, &s); err == nil && strings.TrimSpace(s) != "" {
			return normalizeDate(strings.TrimSpace(s))
		}
		return ""
	}
	for _, id := range c.StartDateIDs {
		if d := readDate(id); d != "" {
			return d
		}
	}
	if d := readDate("customfield_10015"); d != "" {
		return d
	}
	for _, id := range c.SecondaryDates {
		if d := readDate(id); d != "" {
			return d
		}
	}
	for _, fallback := range []string{"startDate", "start_date"} {
		if d := readDate(fallback); d != "" {
			return d
		}
	}
	return ""
}

// Denormalize extracts column values from a raw Jira issue JSON blob using the field map.
// Returns: (fixed IssueFields, extra dynamic columns map).
func Denormalize(raw []byte, fieldMap map[string]*db.FieldMapping) (*db.Issue, map[string]interface{}, error) {
	var apiIssue jira.Issue
	if err := json.Unmarshal(raw, &apiIssue); err != nil {
		return nil, nil, err
	}

	var fields jira.IssueFields
	if err := json.Unmarshal(apiIssue.Fields, &fields); err != nil {
		return nil, nil, err
	}

	issue := &db.Issue{
		ID:      string(apiIssue.ID),
		Key:     apiIssue.Key,
		Summary: fields.Summary,
		RawJSON: string(raw),
	}

	if fields.Project != nil {
		issue.Project = fields.Project.Key
	}
	if fields.IssueType != nil {
		issue.Type = fields.IssueType.Name
	}
	if fields.Description != nil {
		issue.Description = jira.ADFToPlaintext(fields.Description)
	}
	if fields.Status != nil {
		issue.Status = fields.Status.Name
		if fields.Status.StatusCategory != nil {
			issue.StatusCategory = fields.Status.StatusCategory.Name
		}
	}
	if fields.Priority != nil {
		issue.Priority = fields.Priority.Name
	}
	if fields.Assignee != nil {
		issue.Assignee = fields.Assignee.DisplayName
		issue.AssigneeEmail = fields.Assignee.EmailAddress
	}
	if fields.Reporter != nil {
		issue.Reporter = fields.Reporter.DisplayName
	}
	issue.Created = normalizeDate(fields.Created)
	issue.Updated = normalizeDate(fields.Updated)
	issue.Resolved = normalizeDate(fields.ResolutionDate)

	if len(fields.Labels) > 0 {
		issue.Labels = marshalJSONArray(fields.Labels)
	}
	if len(fields.Components) > 0 {
		names := make([]string, len(fields.Components))
		for i, c := range fields.Components {
			names[i] = c.Name
		}
		issue.Components = marshalJSONArray(names)
	}
	if len(fields.FixVersions) > 0 {
		names := make([]string, len(fields.FixVersions))
		for i, v := range fields.FixVersions {
			names[i] = v.Name
		}
		issue.FixVersion = marshalJSONArray(names)
	}
	if fields.Parent != nil {
		issue.ParentKey = fields.Parent.Key
	}
	if fields.Resolution != nil {
		issue.Resolution = fields.Resolution.Name
	}
	issue.DueDate = normalizeDate(fields.DueDate)
	if fields.TimeOriginalEstimate != nil {
		issue.OriginalEstimate = sql.NullInt64{Int64: *fields.TimeOriginalEstimate, Valid: true}
	}
	if fields.TimeSpent != nil {
		issue.TimeSpent = sql.NullInt64{Int64: *fields.TimeSpent, Valid: true}
	}
	if fields.TimeEstimate != nil {
		issue.RemainingEstimate = sql.NullInt64{Int64: *fields.TimeEstimate, Valid: true}
	}
	if len(fields.Subtasks) > 0 {
		keys := make([]string, len(fields.Subtasks))
		for i, s := range fields.Subtasks {
			keys[i] = s.Key
		}
		issue.SubtaskKeys = marshalJSONArray(keys)
	}

	// Split custom fields: promoted ones (is_column) go to typed columns; the long
	// tail goes to the sparse custom_fields JSON object keyed by Jira field id.
	var rawFields map[string]json.RawMessage
	if err := json.Unmarshal(apiIssue.Fields, &rawFields); err != nil {
		return issue, nil, nil
	}

	// Extract sprint info from custom field (if present).
	// The Jira API includes sprint data as a JSON array in a sprint custom field.
	sprintID, sprintName, found := extractSprintFromRawFields(rawFields)
	if found {
		issue.SprintID = sql.NullInt64{Int64: int64(sprintID), Valid: true}
		issue.SprintName = sprintName
	}
	// Extract first-class start_date from field_map start-date candidates or customfield_10015.
	issue.StartDate = extractStartDate(rawFields, fieldMap)

	extra := make(map[string]interface{})

	// Additional Jira system fields denormalized into dedicated typed columns.
	if fields.Creator != nil && fields.Creator.DisplayName != "" {
		extra["creator"] = fields.Creator.DisplayName
	}
	if len(fields.Environment) > 0 && string(fields.Environment) != "null" {
		if env := jira.ADFToPlaintext(fields.Environment); env != "" {
			extra["environment"] = env
		}
	}
	if fields.Security != nil && fields.Security.Name != "" {
		extra["security_level"] = fields.Security.Name
	}
	if fields.Votes != nil {
		extra["votes"] = fields.Votes.Votes
	}
	if fields.Watches != nil {
		extra["watchers"] = fields.Watches.WatchCount
	}
	if fields.WorkRatio != nil && *fields.WorkRatio >= 0 {
		extra["work_ratio"] = *fields.WorkRatio
	}
	if d := normalizeDate(fields.StatusCategoryChangeDate); d != "" {
		extra["status_category_changed"] = d
	}
	if len(fields.AffectsVersions) > 0 {
		names := make([]string, len(fields.AffectsVersions))
		for i, v := range fields.AffectsVersions {
			names[i] = v.Name
		}
		extra["affects_versions"] = marshalJSONArray(names)
	}

	// Everything else: promoted / column-backed fields go to their column; the long
	// tail (custom fields and any uncoded system field) goes to the sparse
	// custom_fields JSON so no data is dropped. systemFieldColumns are the system
	// fields already denormalized above or handled via side tables.
	custom := make(map[string]interface{})
	for jiraID, mapping := range fieldMap {
		if systemFieldColumns[jiraID] {
			continue
		}
		rawVal, ok := rawFields[jiraID]
		if !ok || string(rawVal) == "null" {
			continue
		}
		val := extractFieldValue(rawVal, mapping.Type)
		if val == nil || val == "" {
			continue
		}
		if mapping.IsColumn {
			// start_date is already populated as a dedicated column on Issue.
			if mapping.Name != "start_date" {
				extra[mapping.Name] = val
			}
		} else {
			custom[jiraID] = val
		}
	}
	// custom_fields is sparse: only fields with a value are written, and the
	// column is NULL when the issue has no non-promoted custom values, so a
	// re-sync clears stale data. Absence of a key means NULL for that field.
	if len(custom) > 0 {
		b, err := json.Marshal(custom)
		if err != nil {
			return nil, nil, err
		}
		extra["custom_fields"] = string(b)
	} else {
		extra["custom_fields"] = nil
	}

	return issue, extra, nil
}

// extractStartDate resolves Jira's Start Date custom field from field_map
// candidates ("Start date", "start_date", "Target start") or Jira Cloud's
// standard customfield_10015, normalizing the value to RFC3339 UTC.
func extractStartDate(rawFields map[string]json.RawMessage, fieldMap map[string]*db.FieldMapping) string {
	readDate := func(jiraID string) string {
		raw, ok := rawFields[jiraID]
		if !ok || len(raw) == 0 || string(raw) == "null" {
			return ""
		}
		var s string
		if err := json.Unmarshal(raw, &s); err == nil && strings.TrimSpace(s) != "" {
			return normalizeDate(strings.TrimSpace(s))
		}
		return ""
	}

	var primaryIDs, secondaryIDs []string
	for jiraID, m := range fieldMap {
		if m == nil {
			continue
		}
		ln := strings.ToLower(strings.TrimSpace(m.Name))
		lj := strings.ToLower(strings.TrimSpace(m.JiraName))
		switch {
		case ln == "start_date" || ln == "start date" || ln == "startdate" || lj == "start date":
			primaryIDs = append(primaryIDs, jiraID)
		case ln == "target_start" || ln == "target start" || lj == "target start":
			secondaryIDs = append(secondaryIDs, jiraID)
		}
	}
	for _, id := range primaryIDs {
		if d := readDate(id); d != "" {
			return d
		}
	}
	if d := readDate("customfield_10015"); d != "" {
		return d
	}
	for _, id := range secondaryIDs {
		if d := readDate(id); d != "" {
			return d
		}
	}
	for _, fallback := range []string{"startDate", "start_date"} {
		if d := readDate(fallback); d != "" {
			return d
		}
	}
	return ""
}

// extractFieldValue converts a raw JSON field value to a Go value based on Jira field type.
func extractFieldValue(raw json.RawMessage, fieldType string) interface{} {
	switch fieldType {
	case "text", "string", "richtext":
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			return s
		}
		if v := jira.ADFToPlaintext(raw); v != "" {
			return v
		}

	case "number":
		var f float64
		if err := json.Unmarshal(raw, &f); err == nil {
			return f
		}

	case "date", "datetime":
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			return s
		}

	case "option":
		var obj struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(raw, &obj); err == nil && obj.Value != "" {
			return obj.Value
		}

	case "user":
		var obj struct {
			DisplayName string `json:"displayName"`
		}
		if err := json.Unmarshal(raw, &obj); err == nil && obj.DisplayName != "" {
			return obj.DisplayName
		}

	case "array":
		// Try array of objects (options, users, versions, components). Jira
		// returns heterogeneous shapes here: options carry value/name,
		// versions/components carry name, users carry emailAddress/displayName/
		// accountId. Contributors is an array of user objects, so those user
		// keys MUST be covered or the column silently stays empty despite data
		// being present in the raw JSON.
		//
		// For user elements prefer emailAddress: it is the stable identity
		// consumers key on (e.g. team-map maps engineers by email). Fall back
		// to displayName then accountId when Jira hides the email.
		var objs []struct {
			Value        string `json:"value"`
			Name         string `json:"name"`
			EmailAddress string `json:"emailAddress"`
			DisplayName  string `json:"displayName"`
			AccountID    string `json:"accountId"`
		}
		if err := json.Unmarshal(raw, &objs); err == nil {
			names := make([]string, 0, len(objs))
			for _, o := range objs {
				switch {
				case o.Value != "":
					names = append(names, o.Value)
				case o.Name != "":
					names = append(names, o.Name)
				case o.EmailAddress != "":
					names = append(names, o.EmailAddress)
				case o.DisplayName != "":
					names = append(names, o.DisplayName)
				case o.AccountID != "":
					names = append(names, o.AccountID)
				}
			}
			if len(names) > 0 {
				return marshalJSONArray(names)
			}
		}
		// Try array of strings.
		var strs []string
		if err := json.Unmarshal(raw, &strs); err == nil {
			if len(strs) == 0 {
				return nil
			}
			return marshalJSONArray(strs)
		}
	}

	// Generic fallback: some Jira field types (e.g. Team) return objects whose
	// structure doesn't match their declared schema type. Try common string keys
	// so values aren't silently lost on unfamiliar Jira instances.
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err == nil {
		for _, key := range []string{"name", "value", "displayName", "title"} {
			if v, ok := obj[key]; ok {
				var s string
				if err := json.Unmarshal(v, &s); err == nil && s != "" {
					return s
				}
			}
		}
	}

	return nil
}

// ExtractChangelog extracts changelog entries from a Jira changelog API response.
func ExtractChangelog(issueKey string, resp *jira.ChangelogResponse) []*db.ChangelogEntry {
	if resp == nil || resp.Changelog == nil {
		return nil
	}

	var entries []*db.ChangelogEntry
	for _, h := range resp.Changelog.Histories {
		author := ""
		if h.Author != nil {
			author = h.Author.DisplayName
		}
		changedAt := normalizeDate(h.Created)

		// h.ID is globally unique across the Jira instance, so historyID_itemIndex is unique.
		for i, item := range h.Items {
			entries = append(entries, &db.ChangelogEntry{
				ID:         fmt.Sprintf("%s_%d", h.ID, i),
				IssueKey:   issueKey,
				Author:     author,
				Field:      item.Field,
				FieldType:  item.FieldType,
				FromValue:  item.From,
				FromString: item.FromString,
				ToValue:    item.To,
				ToString:   item.ToString,
				ChangedAt:  changedAt,
			})
		}
	}
	return entries
}

// ExtractBulkChangelog converts bulk changelog API entries into DB entries.
// issueIDToKey maps Jira numeric issue IDs to keys (e.g. "10042" -> "ROX-123").
func ExtractBulkChangelog(entries []jira.BulkChangelogEntry, issueIDToKey map[string]string) []*db.ChangelogEntry {
	var result []*db.ChangelogEntry
	for _, e := range entries {
		issueKey, ok := issueIDToKey[e.IssueID]
		if !ok {
			continue
		}
		author := ""
		if e.Author != nil {
			author = e.Author.DisplayName
		}
		changedAt := normalizeDate(e.Created)

		for i, item := range e.Items {
			result = append(result, &db.ChangelogEntry{
				ID:         fmt.Sprintf("%s_%d", e.ID, i),
				IssueKey:   issueKey,
				Author:     author,
				Field:      item.Field,
				FieldType:  item.FieldType,
				FromValue:  item.From,
				FromString: item.FromString,
				ToValue:    item.To,
				ToString:   item.ToString,
				ChangedAt:  changedAt,
			})
		}
	}
	return result
}

// ExtractIssueLinks extracts formal Jira issue links from a raw issue JSON.
// Each link produces two rows (inward + outward perspective) so both sides are queryable.
// Also extracts linked_summary, linked_status, and linked_project from the linked issue.
func ExtractIssueLinks(issueKey string, raw []byte) []db.IssueLink {
	var apiIssue jira.Issue
	if err := json.Unmarshal(raw, &apiIssue); err != nil {
		return nil
	}
	var fields jira.IssueFields
	if err := json.Unmarshal(apiIssue.Fields, &fields); err != nil {
		return nil
	}

	var links []db.IssueLink
	for _, l := range fields.IssueLinks {
		if l.InwardIssue != nil {
			linkedProject := extractProjectFromKey(l.InwardIssue.Key)
			links = append(links, db.IssueLink{
				ID:            l.ID + "_in",
				IssueKey:      issueKey,
				LinkType:      l.Type.Inward,
				Direction:     "inward",
				LinkedKey:     l.InwardIssue.Key,
				LinkedSummary: extractLinkedSummary(l.InwardIssue),
				LinkedStatus:  extractLinkedStatus(l.InwardIssue),
				LinkedProject: linkedProject,
			})
		}
		if l.OutwardIssue != nil {
			linkedProject := extractProjectFromKey(l.OutwardIssue.Key)
			links = append(links, db.IssueLink{
				ID:            l.ID + "_out",
				IssueKey:      issueKey,
				LinkType:      l.Type.Outward,
				Direction:     "outward",
				LinkedKey:     l.OutwardIssue.Key,
				LinkedSummary: extractLinkedSummary(l.OutwardIssue),
				LinkedStatus:  extractLinkedStatus(l.OutwardIssue),
				LinkedProject: linkedProject,
			})
		}
	}
	return links
}

// extractProjectFromKey extracts the project key from an issue key (e.g., "ROX-123" -> "ROX").
func extractProjectFromKey(issueKey string) string {
	parts := strings.Split(issueKey, "-")
	if len(parts) > 0 {
		return parts[0]
	}
	return ""
}

// extractLinkedSummary extracts the summary from a linked issue struct.
func extractLinkedSummary(linkedIssue interface{}) string {
	// The linked issue in issuelinks contains fields.summary
	type linkedIssueType struct {
		Key    string `json:"key"`
		Fields struct {
			Summary string `json:"summary"`
		} `json:"fields"`
	}

	// Try to marshal and unmarshal to extract the summary
	b, err := json.Marshal(linkedIssue)
	if err != nil {
		return ""
	}

	var linked linkedIssueType
	if err := json.Unmarshal(b, &linked); err != nil {
		return ""
	}

	return linked.Fields.Summary
}

// extractLinkedStatus extracts the status from a linked issue struct.
func extractLinkedStatus(linkedIssue interface{}) string {
	// The linked issue in issuelinks contains fields.status.name
	type linkedIssueType struct {
		Key    string `json:"key"`
		Fields struct {
			Status struct {
				Name string `json:"name"`
			} `json:"status"`
		} `json:"fields"`
	}

	// Try to marshal and unmarshal to extract the status
	b, err := json.Marshal(linkedIssue)
	if err != nil {
		return ""
	}

	var linked linkedIssueType
	if err := json.Unmarshal(b, &linked); err != nil {
		return ""
	}

	return linked.Fields.Status.Name
}

// ExtractComments extracts Jira comments from a raw issue JSON.
func ExtractComments(issueKey string, raw []byte) ([]*db.Comment, error) {
	var apiIssue jira.Issue
	if err := json.Unmarshal(raw, &apiIssue); err != nil {
		return nil, err
	}

	var fields jira.IssueFields
	if err := json.Unmarshal(apiIssue.Fields, &fields); err != nil {
		return nil, err
	}

	if fields.Comment == nil {
		return nil, nil
	}

	comments := make([]*db.Comment, 0, len(fields.Comment.Comments))
	for _, c := range fields.Comment.Comments {
		dbC := &db.Comment{
			ID:       c.ID,
			IssueKey: issueKey,
			Body:     jira.ADFToPlaintext(c.Body),
			Created:  normalizeDate(c.Created),
			Updated:  normalizeDate(c.Updated),
		}
		if c.Author != nil {
			dbC.Author = c.Author.DisplayName
			dbC.AuthorEmail = c.Author.EmailAddress
		}
		comments = append(comments, dbC)
	}
	return comments, nil
}

// extractSprintFromRawFields extracts sprint info from an issue's raw field data.
// The Jira API includes sprint data as a JSON array in a sprint custom field.
// This function searches for sprint custom fields and extracts the first active sprint.
// Returns (sprintID, sprintName, found).
func extractSprintFromRawFields(rawFields map[string]json.RawMessage) (int, string, bool) {
	// Look for sprint custom fields. The field name varies by Jira instance,
	// but it's typically customfield_10020 or similar.
	for fieldID, rawVal := range rawFields {
		if !strings.HasPrefix(fieldID, "customfield_") {
			continue
		}

		// Try to parse as a sprint array.
		var sprints []struct {
			ID    int    `json:"id"`
			Name  string `json:"name"`
			State string `json:"state"`
		}
		if err := json.Unmarshal(rawVal, &sprints); err != nil {
			continue
		}

		// Find the first active sprint.
		for _, s := range sprints {
			if s.State == "active" {
				return s.ID, s.Name, true
			}
		}
	}

	return 0, "", false
}

// ExtractAttachments extracts attachment metadata from a raw issue JSON.
func ExtractAttachments(issueKey string, raw []byte) ([]*db.Attachment, error) {
	var apiIssue jira.Issue
	if err := json.Unmarshal(raw, &apiIssue); err != nil {
		return nil, err
	}

	var fields jira.IssueFields
	if err := json.Unmarshal(apiIssue.Fields, &fields); err != nil {
		return nil, err
	}

	// Extract attachments from fields.attachment
	var rawFields map[string]json.RawMessage
	if err := json.Unmarshal(apiIssue.Fields, &rawFields); err != nil {
		return nil, err
	}

	attachmentData, ok := rawFields["attachment"]
	if !ok || string(attachmentData) == "null" {
		return nil, nil
	}

	// Parse the attachment array
	var attachments []struct {
		ID       int    `json:"id"`
		Filename string `json:"filename"`
		Size     int    `json:"size"`
		MimeType string `json:"mimeType"`
		Author   struct {
			DisplayName string `json:"displayName"`
		} `json:"author"`
		Created string `json:"created"`
		Content string `json:"content"` // download URL
	}

	if err := json.Unmarshal(attachmentData, &attachments); err != nil {
		return nil, err
	}

	result := make([]*db.Attachment, 0, len(attachments))
	for _, a := range attachments {
		author := ""
		if a.Author.DisplayName != "" {
			author = a.Author.DisplayName
		}
		result = append(result, &db.Attachment{
			ID:       a.ID,
			IssueKey: issueKey,
			Filename: a.Filename,
			Size:     a.Size,
			MimeType: a.MimeType,
			Author:   author,
			Created:  normalizeDate(a.Created),
			URL:      a.Content,
		})
	}

	return result, nil
}
