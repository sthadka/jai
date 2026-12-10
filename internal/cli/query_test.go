package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sthadka/jai/v7/pkg/config"
	"github.com/sthadka/jai/v7/pkg/jira"
	"github.com/sthadka/jai/v7/pkg/jql"
	"github.com/sthadka/jai/v7/pkg/query"
	db "github.com/sthadka/jai/v7/pkg/store"
)

// TestJQLIssueToRow_DescriptionPreservesLinks guards the JQL path against the
// smart-link drop bug: a description column requested via --fields must render
// the ADF to markdown (preserving URLs), not return null.
func TestJQLIssueToRow_DescriptionPreservesLinks(t *testing.T) {
	const docURL = "https://docs.google.com/document/d/1gXyX/edit"
	fields := json.RawMessage(`{
		"summary": "Project with linked doc",
		"description": {"type":"doc","version":1,"content":[
			{"type":"paragraph","content":[{"type":"text","text":"See project document:"}]},
			{"type":"paragraph","content":[{"type":"inlineCard","attrs":{"url":"` + docURL + `"}}]}
		]}
	}`)
	issue := &jira.Issue{Key: "ROX-36990", Fields: fields}

	row, err := jqlIssueToRow(issue, []string{"key", "description"})
	if err != nil {
		t.Fatalf("jqlIssueToRow: %v", err)
	}
	desc, _ := row[1].(string)
	if !strings.Contains(desc, docURL) {
		t.Errorf("expected description column to contain %q, got %q", docURL, desc)
	}
}

// TestJQLColumnsToAPIFields verifies requested columns map to the API field IDs
// needed to populate them (so description/reporter aren't silently dropped).
func TestJQLColumnsToAPIFields(t *testing.T) {
	got := jqlColumnsToAPIFields([]string{"key", "description", "reporter", "type"})
	want := map[string]bool{"description": true, "reporter": true, "issuetype": true}
	if len(got) != len(want) {
		t.Fatalf("expected %d fields, got %v", len(want), got)
	}
	for _, f := range got {
		if !want[f] {
			t.Errorf("unexpected API field %q in %v", f, got)
		}
	}
}

// setupLocalJQL opens a fresh jai.db, wires the package globals, and seeds a
// small issue set so the local-JQL translate → SQL path can be exercised
// end-to-end. The DB handle is returned for additional seeding.
func setupLocalJQL(t *testing.T) *db.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "jai.db")
	cfg := &config.Config{DB: config.DBConfig{Path: path}}
	database, err := db.Open(path)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	g.engine.Store = database
	g.engine.Config = cfg
	g.engine.Query = query.New(database, cfg)
	g.jsonOut = false
	g.format = "table"
	g.fields = ""
	t.Cleanup(func() {
		g.engine.Store = nil
		g.engine.Config = nil
		g.engine.Query = nil
		g.jsonOut = false
		g.format = ""
		g.fields = ""
		querySQL = false
		queryLocalJQL = false
		queryJQL = ""
	})

	seed := func(key, project, status, priority string) {
		iss := &db.Issue{
			Key: key, Project: project, Type: "Bug", Summary: key, RawJSON: "{}",
			Status: status, StatusCategory: "In Progress", Priority: priority,
			Created: "2024-01-01T00:00:00Z", Updated: "2024-01-02T00:00:00Z",
		}
		if err := database.UpsertIssue(iss, nil); err != nil {
			t.Fatalf("UpsertIssue %s: %v", key, err)
		}
	}
	seed("ROX-1", "ROX", "In Progress", "High")
	seed("ROX-2", "ROX", "Done", "Low")
	seed("ACS-1", "ACS", "In Progress", "High")
	return database
}

// TestResolveQueryRoute covers the SQL-vs-JQL detector and the explicit override
// flags: SELECT/WITH → SQL, bare JQL → local JQL, --sql/--local-jql force a path,
// and --jql always routes live without consulting the local translator.
func TestResolveQueryRoute(t *testing.T) {
	tests := []struct {
		name                    string
		arg, live               string
		forceSQL, forceLocalJQL bool
		want                    queryRoute
	}{
		{name: "select is sql", arg: "SELECT * FROM issues", want: routeSQL},
		{name: "lowercase select is sql", arg: "select 1", want: routeSQL},
		{name: "with is sql", arg: "WITH t AS (SELECT 1) SELECT * FROM t", want: routeSQL},
		{name: "leading space select is sql", arg: "  SELECT 1", want: routeSQL},
		{name: "bare jql is local jql", arg: "project = ROX AND status IS NOT EMPTY", want: routeLocalJQL},
		{name: "status jql is local jql", arg: "status = Done", want: routeLocalJQL},
		{name: "force sql on bare jql", arg: "project = ROX", forceSQL: true, want: routeSQL},
		{name: "force local jql on select", arg: "SELECT 1", forceLocalJQL: true, want: routeLocalJQL},
		{name: "jql routes live", arg: "SELECT 1", live: "project = ROX", want: routeLiveJQL},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveQueryRoute(tc.arg, tc.live, tc.forceSQL, tc.forceLocalJQL)
			if err != nil {
				t.Fatalf("resolveQueryRoute: %v", err)
			}
			if got != tc.want {
				t.Errorf("route = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestResolveQueryRoute_ConflictingOverrides rejects --sql with --local-jql.
func TestResolveQueryRoute_ConflictingOverrides(t *testing.T) {
	if _, err := resolveQueryRoute("project = ROX", "", true, true); err == nil {
		t.Fatal("expected error when both --sql and --local-jql are set")
	}
}

// TestRunLocalJQLQuery_Rows translates a bare JQL filter to local SQL and runs it
// against the seeded DB, asserting the expected issue keys come back.
func TestRunLocalJQLQuery_Rows(t *testing.T) {
	setupLocalJQL(t)
	g.jsonOut = true

	out := captureStdout(t, func() {
		if err := g.runLocalJQLQuery("project = ROX AND status = \"In Progress\""); err != nil {
			t.Fatalf("runLocalJQLQuery: %v", err)
		}
	})

	var env struct {
		OK      bool            `json:"ok"`
		Columns []string        `json:"columns"`
		Rows    [][]interface{} `json:"rows"`
		Count   int             `json:"count"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &env); err != nil {
		t.Fatalf("unmarshal envelope %q: %v", out, err)
	}
	if !env.OK {
		t.Fatalf("expected ok envelope, got %q", out)
	}
	keyIdx := -1
	for i, c := range env.Columns {
		if c == "key" {
			keyIdx = i
		}
	}
	if keyIdx < 0 {
		t.Fatalf("no key column in %v", env.Columns)
	}
	var keys []string
	for _, row := range env.Rows {
		keys = append(keys, row[keyIdx].(string))
	}
	if len(keys) != 1 || keys[0] != "ROX-1" {
		t.Errorf("keys = %v, want [ROX-1]", keys)
	}
}

// TestRunLocalJQLQuery_FormatPassthrough verifies --format (csv here) flows
// through the shared SQL path unchanged for a translated JQL query.
func TestRunLocalJQLQuery_FormatPassthrough(t *testing.T) {
	setupLocalJQL(t)
	g.format = "csv"
	g.fields = "key"

	out := captureStdout(t, func() {
		if err := g.runLocalJQLQuery("project = ROX"); err != nil {
			t.Fatalf("runLocalJQLQuery: %v", err)
		}
	})

	if !strings.Contains(out, "key") {
		t.Errorf("expected csv header 'key' in %q", out)
	}
	if !strings.Contains(out, "ROX-1") || !strings.Contains(out, "ROX-2") {
		t.Errorf("expected ROX rows in csv output %q", out)
	}
	if strings.Contains(out, "ACS-1") {
		t.Errorf("csv output should not include ACS-1: %q", out)
	}
}

// TestRunLocalJQLQuery_UnsupportedConstruct asserts a v1-unsupported construct
// (a WAS history operator) is rejected with a clear local-JQL error message.
func TestRunLocalJQLQuery_UnsupportedConstruct(t *testing.T) {
	setupLocalJQL(t)
	g.jsonOut = false

	err := g.runLocalJQLQuery("status WAS Done")
	if err == nil {
		t.Fatal("expected error for history operator, got nil")
	}
	if !strings.Contains(err.Error(), "historical operator") {
		t.Errorf("error = %q, want it to mention the unsupported historical operator", err.Error())
	}
}

// TestRunLocalJQLQuery_UnsupportedFunction asserts membersOf() is rejected
// clearly (group membership is not synced locally).
func TestRunLocalJQLQuery_UnsupportedFunction(t *testing.T) {
	setupLocalJQL(t)
	g.jsonOut = false

	err := g.runLocalJQLQuery("assignee in membersOf(\"devs\")")
	if err == nil {
		t.Fatal("expected error for membersOf(), got nil")
	}
	if !strings.Contains(err.Error(), "membersOf") {
		t.Errorf("error = %q, want it to mention membersOf()", err.Error())
	}
}

// TestRunLocalJQLQuery_CustomJSONField proves a non-promoted custom field stored
// in the sparse custom_fields JSON is filterable via local JQL: buildJQLFieldMap
// resolves it to a json_extract expression and the translated predicate matches.
func TestRunLocalJQLQuery_CustomJSONField(t *testing.T) {
	database := setupLocalJQL(t)
	g.jsonOut = true

	if err := database.UpsertFieldMapping(&db.FieldMapping{
		JiraID: "customfield_55555", Name: "risk_level", Type: "text",
		IsCustom: true, IsColumn: false, Searchable: true,
	}); err != nil {
		t.Fatalf("UpsertFieldMapping: %v", err)
	}
	iss := &db.Issue{
		Key: "ROX-9", Project: "ROX", Type: "Bug", Summary: "has risk",
		Status: "In Progress", StatusCategory: "In Progress", Priority: "High",
		Created: "2024-01-01T00:00:00Z", Updated: "2024-01-02T00:00:00Z",
	}
	if err := database.UpsertIssue(iss, map[string]interface{}{
		"custom_fields": `{"customfield_55555":"high"}`,
	}); err != nil {
		t.Fatalf("UpsertIssue: %v", err)
	}

	out := captureStdout(t, func() {
		if err := g.runLocalJQLQuery(`risk_level = high`); err != nil {
			t.Fatalf("runLocalJQLQuery: %v", err)
		}
	})

	var env struct {
		OK      bool            `json:"ok"`
		Columns []string        `json:"columns"`
		Rows    [][]interface{} `json:"rows"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &env); err != nil {
		t.Fatalf("unmarshal envelope %q: %v", out, err)
	}
	if !env.OK {
		t.Fatalf("expected ok envelope, got %q", out)
	}
	keyIdx := -1
	for i, c := range env.Columns {
		if c == "key" {
			keyIdx = i
		}
	}
	if keyIdx < 0 {
		t.Fatalf("no key column in %v", env.Columns)
	}
	var keys []string
	for _, row := range env.Rows {
		keys = append(keys, row[keyIdx].(string))
	}
	if len(keys) != 1 || keys[0] != "ROX-9" {
		t.Errorf("keys = %v, want [ROX-9] (filtered on JSON custom field)", keys)
	}
}

func TestRunLocalJQLQuery_NeqExcludesNullAndEmptyStatus(t *testing.T) {
	database := setupLocalJQL(t)
	g.jsonOut = true

	for _, stmt := range []string{
		`INSERT INTO issues (key, project, summary, status) VALUES ('NEQ-OPEN', 'NEQ', 'Open issue', 'Open')`,
		`INSERT INTO issues (key, project, summary, status) VALUES ('NEQ-DONE', 'NEQ', 'Done issue', 'Done')`,
		`INSERT INTO issues (key, project, summary, status) VALUES ('NEQ-EMPTY', 'NEQ', 'Empty status', '')`,
		`INSERT INTO issues (key, project, summary, status) VALUES ('NEQ-NULL', 'NEQ', 'Null status', NULL)`,
	} {
		if _, err := database.Exec(stmt); err != nil {
			t.Fatalf("seed %q: %v", stmt, err)
		}
	}

	out := captureStdout(t, func() {
		if err := g.runLocalJQLQuery(`project = NEQ AND status != Done`); err != nil {
			t.Fatalf("runLocalJQLQuery: %v", err)
		}
	})
	var env struct {
		OK      bool     `json:"ok"`
		Columns []string `json:"columns"`
		Rows    [][]any  `json:"rows"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &env); err != nil {
		t.Fatalf("unmarshal %q: %v", out, err)
	}
	if len(env.Rows) != 1 || env.Rows[0][0] != "NEQ-OPEN" {
		t.Fatalf("status != Done rows = %v, want only [NEQ-OPEN] (must exclude Done, '', and NULL)", env.Rows)
	}
}

func TestJQLIDResolverUsersAndChangelogPrecedence(t *testing.T) {
	database := setupLocalJQL(t)
	fm := jql.FieldMap{"assignee": {Column: "assignee", Kind: jql.KindString, Entity: true}}
	resolve := g.jqlIDResolver(fm)

	const sharedID = "5f8a00010002000300040005"
	// Seed BOTH changelog and users for the same account_id: users must win.
	if err := database.InsertChangelog(&db.ChangelogEntry{
		ID: "cl-u-shared", IssueKey: "ROX-1", Field: "assignee",
		ToValue: sharedID, ToString: "Alice FromChangelog",
		ChangedAt: "2025-01-01T00:00:00Z",
	}); err != nil {
		t.Fatalf("InsertChangelog shared: %v", err)
	}
	if err := database.UpsertUsersBatch(t.Context(), []db.User{{AccountID: sharedID, DisplayName: "Alice FromUsers"}}); err != nil {
		t.Fatalf("UpsertUsersBatch: %v", err)
	}
	name, ok, err := resolve("assignee", sharedID)
	if err != nil || !ok || name != "Alice FromUsers" {
		t.Fatalf("users precedence lookup = (%q, %v, %v), want (Alice FromUsers, true, nil)", name, ok, err)
	}

	// Changelog fallback when absent from users table.
	if err := database.InsertChangelog(&db.ChangelogEntry{
		ID: "cl-u1", IssueKey: "ROX-1", Field: "assignee",
		ToValue: "5f8a00010002000300040006", ToString: "Bob FromChangelog",
		ChangedAt: "2025-01-01T00:00:00Z",
	}); err != nil {
		t.Fatalf("InsertChangelog: %v", err)
	}

	name, ok, err = resolve("assignee", "5f8a00010002000300040006")
	if err != nil || !ok || name != "Bob FromChangelog" {
		t.Fatalf("changelog lookup = (%q, %v, %v), want (Bob FromChangelog, true, nil)", name, ok, err)
	}
}
func TestBuildDepsTree_MaxDepthAndCycles(t *testing.T) {
	database := setupLocalJQL(t)
	for _, k := range []string{"D-1", "D-2", "D-3"} {
		if err := database.UpsertIssue(&db.Issue{Key: k, Project: "D", Summary: "Sum " + k, Status: "Open"}, nil); err != nil {
			t.Fatalf("UpsertIssue %s: %v", k, err)
		}
	}
	// Cycle D-1 -> D-2 -> D-1, plus deeper D-2 -> D-3.
	_ = database.UpsertIssueLinks("D-1", []db.IssueLink{{ID: "l1", IssueKey: "D-1", LinkType: "blocks", Direction: "outward", LinkedKey: "D-2"}})
	_ = database.UpsertIssueLinks("D-2", []db.IssueLink{
		{ID: "l2", IssueKey: "D-2", LinkType: "blocks", Direction: "outward", LinkedKey: "D-1"},
		{ID: "l3", IssueKey: "D-2", LinkType: "blocks", Direction: "outward", LinkedKey: "D-3"},
	})

	// Depth 1: D-1 -> D-2, must NOT expand D-2's children.
	tree1 := g.buildDepsTree("D-1", 1, map[string]bool{})
	if len(tree1.Links) != 1 || tree1.Links[0].Target.Key != "D-2" {
		t.Fatalf("depth=1 links = %+v, want [D-2]", tree1.Links)
	}
	if len(tree1.Links[0].Target.Links) != 0 {
		t.Fatalf("depth=1 must not expand D-2 children, got %+v", tree1.Links[0].Target.Links)
	}

	// Depth 3: expands D-2 -> D-3 and emits D-2 -> D-1 marked "(circular)".
	tree3 := g.buildDepsTree("D-1", 3, map[string]bool{})
	if len(tree3.Links) != 1 || len(tree3.Links[0].Target.Links) != 2 {
		t.Fatalf("depth=3 expected 2 children under D-2 (D-1 circular + D-3), got %+v", tree3)
	}
	foundCircular := false
	for _, l := range tree3.Links[0].Target.Links {
		if l.Target.Key == "D-1" && l.Target.Summary == "(circular)" {
			foundCircular = true
		}
	}
	if !foundCircular {
		t.Errorf("expected D-2 -> D-1 back-edge marked (circular), got %+v", tree3.Links[0].Target.Links)
	}
}
