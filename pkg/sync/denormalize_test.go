package sync

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/sthadka/jai/v7/pkg/jira"
	db "github.com/sthadka/jai/v7/pkg/store"
)

func TestDenormalize_Basic(t *testing.T) {
	raw := []byte(`{
		"key": "TEST-1",
		"fields": {
			"summary": "Test issue",
			"issuetype": {"name": "Story"},
			"project": {"key": "TEST"},
			"status": {
				"name": "In Progress",
				"statusCategory": {"name": "In Progress"}
			},
			"priority": {"name": "High"},
			"assignee": {"displayName": "Jane Doe", "emailAddress": "jane@example.com"},
			"reporter": {"displayName": "Bob Smith"},
			"created": "2026-01-01T00:00:00.000+0000",
			"updated": "2026-01-02T00:00:00.000+0000",
			"labels": ["security", "auth"],
			"components": [{"name": "Backend"}],
			"fixVersions": [{"name": "v1.0"}]
		}
	}`)

	issue, _, err := Denormalize(raw, map[string]*db.FieldMapping{})
	if err != nil {
		t.Fatalf("Denormalize: %v", err)
	}

	if issue.Key != "TEST-1" {
		t.Errorf("expected key TEST-1, got %s", issue.Key)
	}
	if issue.Summary != "Test issue" {
		t.Errorf("expected summary 'Test issue', got %s", issue.Summary)
	}
	if issue.Status != "In Progress" {
		t.Errorf("expected status 'In Progress', got %s", issue.Status)
	}
	if issue.Priority != "High" {
		t.Errorf("expected priority 'High', got %s", issue.Priority)
	}
	if issue.Assignee != "Jane Doe" {
		t.Errorf("expected assignee 'Jane Doe', got %s", issue.Assignee)
	}
	if issue.Labels != `["security","auth"]` {
		t.Errorf("expected labels as JSON array, got %s", issue.Labels)
	}
	if issue.Components != `["Backend"]` {
		t.Errorf("expected components as JSON array, got %s", issue.Components)
	}
	if issue.FixVersion != `["v1.0"]` {
		t.Errorf("expected fix_version as JSON array, got %s", issue.FixVersion)
	}
}

func TestDenormalize_CustomFields(t *testing.T) {
	raw := []byte(`{
		"key": "TEST-2",
		"fields": {
			"summary": "Custom fields test",
			"project": {"key": "TEST"},
			"customfield_12345": {"value": "ACS Scanner"},
			"customfield_67890": 8.0
		}
	}`)

	fieldMap := map[string]*db.FieldMapping{
		"customfield_12345": {JiraID: "customfield_12345", Name: "team", Type: "option", IsCustom: true, IsColumn: true},
		"customfield_67890": {JiraID: "customfield_67890", Name: "story_points", Type: "number", IsCustom: true, IsColumn: true},
	}

	_, extra, err := Denormalize(raw, fieldMap)
	if err != nil {
		t.Fatalf("Denormalize: %v", err)
	}

	if extra["team"] != "ACS Scanner" {
		t.Errorf("expected team 'ACS Scanner', got %v", extra["team"])
	}
	if extra["story_points"] != 8.0 {
		t.Errorf("expected story_points 8.0, got %v", extra["story_points"])
	}
}

func TestDenormalize_CustomArrayField(t *testing.T) {
	raw := []byte(`{
		"key": "TEST-3",
		"fields": {
			"summary": "Array field test",
			"project": {"key": "TEST"},
			"customfield_11128": ["123","456","789"]
		}
	}`)

	fieldMap := map[string]*db.FieldMapping{
		"customfield_11128": {JiraID: "customfield_11128", Name: "ebs_account_number", Type: "array", IsCustom: true, IsColumn: true},
	}

	_, extra, err := Denormalize(raw, fieldMap)
	if err != nil {
		t.Fatalf("Denormalize: %v", err)
	}

	want := `["123","456","789"]`
	if extra["ebs_account_number"] != want {
		t.Errorf("expected %s, got %v", want, extra["ebs_account_number"])
	}
}

// TestDenormalize_ArrayOfUsers guards the Contributors bug: the field is an
// array of user objects ({accountId, emailAddress, displayName, ...}) with no
// value/name key. Before the fix, extractFieldValue's array case fell through
// to nil, leaving the column empty even though the raw JSON carried the data.
// Consumers key on emailAddress, so it must win; displayName/accountId are
// fallbacks for when Jira hides the email.
func TestDenormalize_ArrayOfUsers(t *testing.T) {
	raw := []byte(`{
		"key": "ROX-1",
		"fields": {
			"summary": "Contributors test",
			"project": {"key": "ROX"},
			"customfield_10466": [
				{"accountId":"1","emailAddress":"a@example.com","displayName":"Anna S"},
				{"accountId":"2","displayName":"Bob T"},
				{"accountId":"3"}
			]
		}
	}`)

	fieldMap := map[string]*db.FieldMapping{
		"customfield_10466": {JiraID: "customfield_10466", Name: "contributors", Type: "array", IsCustom: true, IsColumn: true},
	}

	_, extra, err := Denormalize(raw, fieldMap)
	if err != nil {
		t.Fatalf("Denormalize: %v", err)
	}

	// email preferred; displayName then accountId as fallbacks.
	want := `["a@example.com","Bob T","3"]`
	if extra["contributors"] != want {
		t.Errorf("expected %s, got %v", want, extra["contributors"])
	}
}

func TestDenormalize_ObjectFieldFallback(t *testing.T) {
	tests := []struct {
		name      string
		fieldType string
		rawValue  string
		want      string
	}{
		{"name key (Team-type)", "text", `{"id":"abc","name":"ACS Cloud Service","isShared":true}`, "ACS Cloud Service"},
		{"value key", "text", `{"id":"xyz","value":"High Impact"}`, "High Impact"},
		{"displayName key", "text", `{"self":"http://...","displayName":"Jane Doe"}`, "Jane Doe"},
		{"title key", "text", `{"id":"t1","title":"Sprint 42"}`, "Sprint 42"},
		{"name key on option type", "option", `{"id":"o1","name":"Fallback Name"}`, "Fallback Name"},
		{"priority order: name wins over title", "text", `{"name":"Preferred","title":"Alt"}`, "Preferred"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := []byte(fmt.Sprintf(`{
				"key": "TEST-FB",
				"fields": {
					"summary": "Fallback test",
					"project": {"key": "TEST"},
					"customfield_99999": %s
				}
			}`, tt.rawValue))

			fieldMap := map[string]*db.FieldMapping{
				"customfield_99999": {JiraID: "customfield_99999", Name: "test_field", Type: tt.fieldType, IsCustom: true, IsColumn: true},
			}

			_, extra, err := Denormalize(raw, fieldMap)
			if err != nil {
				t.Fatalf("Denormalize: %v", err)
			}

			if extra["test_field"] != tt.want {
				t.Errorf("expected %q, got %v", tt.want, extra["test_field"])
			}
		})
	}
}

// TestDenormalize_SparseCustomJSON verifies the hybrid split: promoted custom
// fields (is_column) go to typed columns, non-promoted ones to the sparse
// custom_fields JSON keyed by Jira field id, and empty/null values are omitted.
func TestDenormalize_SparseCustomJSON(t *testing.T) {
	raw := []byte(`{
		"key": "TEST-CF",
		"fields": {
			"summary": "sparse json",
			"project": {"key": "TEST"},
			"customfield_111": {"value": "Promoted"},
			"customfield_222": "json-value",
			"customfield_333": 7.5,
			"customfield_444": null
		}
	}`)
	fieldMap := map[string]*db.FieldMapping{
		"customfield_111": {JiraID: "customfield_111", Name: "promoted", Type: "option", IsCustom: true, IsColumn: true},
		"customfield_222": {JiraID: "customfield_222", Name: "json_text", Type: "text", IsCustom: true, IsColumn: false},
		"customfield_333": {JiraID: "customfield_333", Name: "json_num", Type: "number", IsCustom: true, IsColumn: false},
		"customfield_444": {JiraID: "customfield_444", Name: "empty_one", Type: "text", IsCustom: true, IsColumn: false},
	}

	_, extra, err := Denormalize(raw, fieldMap)
	if err != nil {
		t.Fatalf("Denormalize: %v", err)
	}

	// Promoted field -> typed column.
	if extra["promoted"] != "Promoted" {
		t.Errorf("promoted column = %v, want Promoted", extra["promoted"])
	}
	// Non-promoted fields -> sparse custom_fields JSON keyed by jira_id.
	cf, ok := extra["custom_fields"].(string)
	if !ok || cf == "" {
		t.Fatalf("custom_fields not a non-empty string: %v", extra["custom_fields"])
	}
	var got map[string]interface{}
	if err := json.Unmarshal([]byte(cf), &got); err != nil {
		t.Fatalf("custom_fields invalid JSON: %v", err)
	}
	if got["customfield_222"] != "json-value" {
		t.Errorf("json_text = %v, want json-value", got["customfield_222"])
	}
	if got["customfield_333"] != 7.5 {
		t.Errorf("json_num = %v, want 7.5", got["customfield_333"])
	}
	if _, exists := got["customfield_444"]; exists {
		t.Error("empty/null field must be omitted from custom_fields (sparse)")
	}
	if _, exists := got["customfield_111"]; exists {
		t.Error("promoted field must not be duplicated in custom_fields JSON")
	}
}

// TestDenormalize_SystemFields verifies the additional Jira system fields are
// denormalized into their dedicated typed columns.
func TestDenormalize_SystemFields(t *testing.T) {
	raw := []byte(`{
		"key": "SYS-1",
		"fields": {
			"summary": "system fields",
			"project": {"key": "SYS"},
			"creator": {"displayName": "Ada Lovelace"},
			"environment": "Prod cluster",
			"security": {"name": "Red Hat Employee"},
			"votes": {"votes": 5},
			"watches": {"watchCount": 3},
			"workratio": 42.0,
			"statuscategorychangedate": "2026-01-02T03:04:05.000+0000",
			"versions": [{"name": "1.0"}, {"name": "1.1"}]
		}
	}`)
	_, extra, err := Denormalize(raw, map[string]*db.FieldMapping{})
	if err != nil {
		t.Fatalf("Denormalize: %v", err)
	}
	want := map[string]interface{}{
		"creator":          "Ada Lovelace",
		"environment":      "Prod cluster",
		"security_level":   "Red Hat Employee",
		"votes":            int64(5),
		"watchers":         int64(3),
		"work_ratio":       42.0,
		"affects_versions": `["1.0","1.1"]`,
	}
	for k, v := range want {
		if extra[k] != v {
			t.Errorf("%s = %v (%T), want %v", k, extra[k], extra[k], v)
		}
	}
	if d, _ := extra["status_category_changed"].(string); d == "" {
		t.Errorf("status_category_changed not set: %v", extra["status_category_changed"])
	}
}

// TestDenormalize_UncodedFieldSafetyNet verifies an uncoded system field (no
// dedicated column, not promoted) falls through to the sparse custom_fields JSON
// instead of being dropped.
func TestDenormalize_UncodedFieldSafetyNet(t *testing.T) {
	raw := []byte(`{
		"key": "SN-1",
		"fields": {"summary": "x", "project": {"key": "SN"}, "dataclassification": "Public"}
	}`)
	fm := map[string]*db.FieldMapping{
		"dataclassification": {JiraID: "dataclassification", Name: "classification_level", Type: "text", IsCustom: false, IsColumn: false},
	}
	_, extra, err := Denormalize(raw, fm)
	if err != nil {
		t.Fatalf("Denormalize: %v", err)
	}
	cf, ok := extra["custom_fields"].(string)
	if !ok || cf == "" {
		t.Fatalf("expected uncoded field in custom_fields JSON, got %v", extra["custom_fields"])
	}
	var got map[string]interface{}
	if err := json.Unmarshal([]byte(cf), &got); err != nil {
		t.Fatalf("custom_fields JSON: %v", err)
	}
	if got["dataclassification"] != "Public" {
		t.Errorf("uncoded system field not routed to JSON safety net: %v", got)
	}
}

func TestExtractComments(t *testing.T) {
	raw := []byte(`{
		"key": "TEST-1",
		"fields": {
			"summary": "Test",
			"project": {"key": "TEST"},
			"comment": {
				"comments": [
					{
						"id": "c1",
						"author": {"displayName": "Alice", "emailAddress": "alice@example.com"},
						"body": "First comment",
						"created": "2026-01-01T00:00:00.000+0000",
						"updated": "2026-01-01T00:00:00.000+0000"
					}
				]
			}
		}
	}`)

	comments, err := ExtractComments("TEST-1", raw)
	if err != nil {
		t.Fatalf("ExtractComments: %v", err)
	}
	if len(comments) != 1 {
		t.Fatalf("expected 1 comment, got %d", len(comments))
	}
	if comments[0].Author != "Alice" {
		t.Errorf("expected author 'Alice', got %s", comments[0].Author)
	}
}

func TestExtractChangelog(t *testing.T) {
	resp := &jira.ChangelogResponse{
		Key: "TEST-1",
		Changelog: &jira.Changelog{
			Histories: []jira.ChangelogHistory{
				{
					ID: "100",
					Author: &struct {
						DisplayName string `json:"displayName"`
					}{"Jane Doe"},
					Created: "2026-06-10T14:30:00.000+0000",
					Items: []jira.ChangelogItem{
						{Field: "status", FieldType: "jira", From: "10001", FromString: "In Progress", To: "10002", ToString: "Release Pending"},
					},
				},
				{
					ID: "101",
					Author: &struct {
						DisplayName string `json:"displayName"`
					}{"Bob Smith"},
					Created: "2026-06-01T10:00:00.000+0000",
					Items: []jira.ChangelogItem{
						{Field: "status", FieldType: "jira", From: "10000", FromString: "New", To: "10001", ToString: "In Progress"},
						{Field: "assignee", FieldType: "jira", FromString: "", ToString: "Jane Doe"},
					},
				},
			},
		},
	}

	entries := ExtractChangelog("TEST-1", resp)
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(entries))
	}

	// First history, first item
	if entries[0].ID != "100_0" {
		t.Errorf("expected ID '100_0', got %q", entries[0].ID)
	}
	if entries[0].IssueKey != "TEST-1" {
		t.Errorf("expected issue key 'TEST-1', got %q", entries[0].IssueKey)
	}
	if entries[0].Author != "Jane Doe" {
		t.Errorf("expected author 'Jane Doe', got %q", entries[0].Author)
	}
	if entries[0].Field != "status" {
		t.Errorf("expected field 'status', got %q", entries[0].Field)
	}
	if entries[0].FromString != "In Progress" {
		t.Errorf("expected fromString 'In Progress', got %q", entries[0].FromString)
	}
	if entries[0].ToString != "Release Pending" {
		t.Errorf("expected toString 'Release Pending', got %q", entries[0].ToString)
	}
	if entries[0].ChangedAt != "2026-06-10T14:30:00Z" {
		t.Errorf("expected normalized date '2026-06-10T14:30:00Z', got %q", entries[0].ChangedAt)
	}

	// Second history, second item (assignee change)
	if entries[2].ID != "101_1" {
		t.Errorf("expected ID '101_1', got %q", entries[2].ID)
	}
	if entries[2].Field != "assignee" {
		t.Errorf("expected field 'assignee', got %q", entries[2].Field)
	}
}

func TestExtractChangelog_Nil(t *testing.T) {
	entries := ExtractChangelog("TEST-1", nil)
	if len(entries) != 0 {
		t.Errorf("expected 0 entries for nil response, got %d", len(entries))
	}

	entries = ExtractChangelog("TEST-1", &jira.ChangelogResponse{Key: "TEST-1"})
	if len(entries) != 0 {
		t.Errorf("expected 0 entries for nil changelog, got %d", len(entries))
	}
}

func TestExtractBulkChangelog(t *testing.T) {
	entries := []jira.BulkChangelogEntry{
		{
			ID:      "200",
			IssueID: "10042",
			Author: &struct {
				DisplayName string `json:"displayName"`
			}{"Jane Doe"},
			Created: "2026-06-10T14:30:00.000+0000",
			Items: []jira.ChangelogItem{
				{Field: "status", FieldType: "jira", From: "10001", FromString: "In Progress", To: "10002", ToString: "Release Pending"},
			},
		},
		{
			ID:      "201",
			IssueID: "10043",
			Author: &struct {
				DisplayName string `json:"displayName"`
			}{"Bob Smith"},
			Created: "2026-06-01T10:00:00.000+0000",
			Items: []jira.ChangelogItem{
				{Field: "status", FieldType: "jira", FromString: "New", ToString: "In Progress"},
				{Field: "assignee", FieldType: "jira", ToString: "Jane Doe"},
			},
		},
	}

	idToKey := map[string]string{
		"10042": "TEST-1",
		"10043": "TEST-2",
	}

	result := ExtractBulkChangelog(entries, idToKey)
	if len(result) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(result))
	}

	if result[0].ID != "200_0" {
		t.Errorf("expected ID '200_0', got %q", result[0].ID)
	}
	if result[0].IssueKey != "TEST-1" {
		t.Errorf("expected issue key 'TEST-1', got %q", result[0].IssueKey)
	}
	if result[0].ChangedAt != "2026-06-10T14:30:00Z" {
		t.Errorf("expected normalized date, got %q", result[0].ChangedAt)
	}
	if result[2].ID != "201_1" {
		t.Errorf("expected ID '201_1', got %q", result[2].ID)
	}
	if result[2].IssueKey != "TEST-2" {
		t.Errorf("expected issue key 'TEST-2', got %q", result[2].IssueKey)
	}
}

func TestExtractBulkChangelog_UnknownID(t *testing.T) {
	entries := []jira.BulkChangelogEntry{
		{
			ID:      "300",
			IssueID: "99999",
			Created: "2026-06-10T14:30:00.000+0000",
			Items:   []jira.ChangelogItem{{Field: "status", ToString: "Done"}},
		},
	}

	result := ExtractBulkChangelog(entries, map[string]string{"10042": "TEST-1"})
	if len(result) != 0 {
		t.Errorf("expected 0 entries for unknown issue ID, got %d", len(result))
	}
}

func TestInferColumnName(t *testing.T) {
	tests := []struct {
		name     string
		expected string
	}{
		{"Custom Team Field", "custom_team_field"},
		{"Story Points", "story_points"},
		{"sprint", "sprint"},
	}

	for _, tt := range tests {
		f := &jira.Field{ID: "customfield_test", Name: tt.name, Custom: true}
		got := inferColumnName(f, nil)
		if got != tt.expected {
			t.Errorf("inferColumnName(%q) = %q, want %q", tt.name, got, tt.expected)
		}
	}
}

func TestDenormalize_StartDateExtraction(t *testing.T) {
	// Case 1: field_map custom field named "Start date"
	raw := []byte(`{"id":"1","key":"TL-1","fields":{"summary":"Roadmap","customfield_99999":"2026-04-15","customfield_10015":"2026-01-01"}}`)
	fm := map[string]*db.FieldMapping{
		"customfield_99999": {JiraID: "customfield_99999", JiraName: "Start date", Name: "start_date", Type: "date", IsCustom: true, IsColumn: true},
	}
	issue, extra, err := Denormalize(raw, fm)
	if err != nil {
		t.Fatalf("Denormalize: %v", err)
	}
	if issue.StartDate != "2026-04-15T00:00:00Z" {
		t.Errorf("StartDate = %q, want 2026-04-15T00:00:00Z", issue.StartDate)
	}
	if _, dup := extra["start_date"]; dup {
		t.Errorf("extra must not duplicate start_date column")
	}

	// Case 2: fallback to standard customfield_10015 when field_map has no mapping
	raw2 := []byte(`{"id":"2","key":"TL-2","fields":{"summary":"Default CF","customfield_10015":"2026-05-01"}}`)
	issue2, _, err := Denormalize(raw2, nil)
	if err != nil {
		t.Fatalf("Denormalize fallback: %v", err)
	}
	if issue2.StartDate != "2026-05-01T00:00:00Z" {
		t.Errorf("fallback StartDate = %q, want 2026-05-01T00:00:00Z", issue2.StartDate)
	}
}

func TestDenormalizeBundle_FidelityAndCustomFields(t *testing.T) {
	rawFields := json.RawMessage(`{
		"summary": "Bundle fidelity test",
		"project": {"key": "ENG"},
		"status": {"name": "In Progress", "statusCategory": {"name": "In Progress"}},
		"assignee": {"accountId": "acc-1", "displayName": "Alice", "emailAddress": "alice@example.com"},
		"reporter": {"accountId": "acc-2", "displayName": "Bob"},
		"issuelinks": [{
			"id": "L1",
			"type": {"inward": "is blocked by", "outward": "blocks"},
			"outwardIssue": {"key": "ENG-99", "fields": {"summary": "Downstream", "status": {"name": "Open"}}}
		}],
		"attachment": [
			{"id": "10001", "filename": "str-id.txt", "size": 12, "mimeType": "text/plain", "author": {"displayName": "Alice"}, "created": "2025-01-01T00:00:00.000+0000", "content": "https://x/1"},
			{"id": 10002, "filename": "int-id.txt", "size": 34, "mimeType": "text/plain", "author": {"displayName": "Bob"}, "created": "2025-01-01T00:00:00.000+0000", "content": "https://x/2"}
		],
		"customfield_10015": "2026-03-10",
		"customfield_20001": "promoted-val",
		"customfield_20002": "sparse-val"
	}`)
	fm := map[string]*db.FieldMapping{
		"customfield_20001": {JiraID: "customfield_20001", JiraName: "Promoted", Name: "promoted_col", Type: "text", IsCustom: true, IsColumn: true},
		"customfield_20002": {JiraID: "customfield_20002", JiraName: "Sparse", Name: "sparse_col", Type: "text", IsCustom: true, IsColumn: false},
	}
	compiled := CompileFieldMap(fm)
	apiIssue := &jira.Issue{ID: "42", Key: "ENG-42", Fields: rawFields}

	b, users, err := DenormalizeBundle(apiIssue, compiled)
	if err != nil {
		t.Fatalf("DenormalizeBundle: %v", err)
	}
	if b.Issue.ID != "42" || b.Issue.Key != "ENG-42" || b.Issue.StartDate != "2026-03-10T00:00:00Z" {
		t.Fatalf("unexpected Issue: %+v", b.Issue)
	}
	// RawJSON must be valid JSON preserving id, key, and fields.
	var roundTrip map[string]json.RawMessage
	if err := json.Unmarshal([]byte(b.Issue.RawJSON), &roundTrip); err != nil {
		t.Fatalf("RawJSON invalid JSON: %v", err)
	}
	if string(roundTrip["key"]) != `"ENG-42"` || len(roundTrip["fields"]) == 0 {
		t.Fatalf("RawJSON lost fields: %s", b.Issue.RawJSON)
	}
	// Promoted vs sparse custom fields.
	if b.Extra["promoted_col"] != "promoted-val" {
		t.Errorf("promoted_col = %v, want promoted-val", b.Extra["promoted_col"])
	}
	if cf, _ := b.Extra["custom_fields"].(string); !strings.Contains(cf, `"customfield_20002":"sparse-val"`) {
		t.Errorf("custom_fields = %q, want customfield_20002", cf)
	}
	// Both string ("10001") and numeric (10002) attachment IDs decoded cleanly.
	if len(b.Attachments) != 2 || b.Attachments[0].ID != 10001 || b.Attachments[1].ID != 10002 {
		t.Fatalf("attachments = %+v, want IDs 10001 and 10002", b.Attachments)
	}
	// Direct typed link summary & status.
	if len(b.Links) != 1 || b.Links[0].LinkedSummary != "Downstream" || b.Links[0].LinkedStatus != "Open" {
		t.Fatalf("links = %+v", b.Links)
	}
	// Users extracted in the same pass.
	if len(users) != 2 {
		t.Fatalf("users = %+v, want 2 (Alice, Bob)", users)
	}
}
