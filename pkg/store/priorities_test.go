package store

import "testing"

func TestReplacePriorities(t *testing.T) {
	db := openTestDB(t)

	first := []*Priority{
		{JiraID: "1", Name: "Highest", Rank: 0, StatusColor: "#ff0000"},
		{JiraID: "2", Name: "High", Rank: 1, StatusColor: "#ff3300"},
	}
	if err := db.ReplacePriorities(first); err != nil {
		t.Fatalf("ReplacePriorities (first): %v", err)
	}

	// Second refresh: renames Highest→Blocker, drops High, adds two new rows.
	second := []*Priority{
		{JiraID: "1", Name: "Blocker", Rank: 0, StatusColor: "#ff0000"},
		{JiraID: "3", Name: "Medium", Rank: 1, StatusColor: "#ffff00"},
		{JiraID: "4", Name: "Low", Rank: 2, StatusColor: "#00ff00"},
	}
	if err := db.ReplacePriorities(second); err != nil {
		t.Fatalf("ReplacePriorities (second): %v", err)
	}

	rows, err := db.ReadDB().Query(`SELECT jira_id, name, rank, status_color FROM priorities ORDER BY rank`)
	if err != nil {
		t.Fatalf("query priorities: %v", err)
	}
	defer rows.Close()

	var got []*Priority
	for rows.Next() {
		p := &Priority{}
		if err := rows.Scan(&p.JiraID, &p.Name, &p.Rank, &p.StatusColor); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got = append(got, p)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}

	if len(got) != 3 {
		t.Fatalf("expected 3 priorities after replace, got %d: %+v", len(got), got)
	}
	want := [][2]string{{"1", "Blocker"}, {"3", "Medium"}, {"4", "Low"}}
	for i, w := range want {
		if got[i].JiraID != w[0] || got[i].Name != w[1] {
			t.Errorf("row %d = (%s, %s), want (%s, %s)", i, got[i].JiraID, got[i].Name, w[0], w[1])
		}
		if got[i].Rank != i {
			t.Errorf("row %d rank = %d, want %d", i, got[i].Rank, i)
		}
	}

	// The stale row (High, jira_id 2) must be gone.
	var n int
	if err := db.ReadDB().QueryRow(`SELECT COUNT(*) FROM priorities WHERE jira_id = '2'`).Scan(&n); err != nil {
		t.Fatalf("count stale: %v", err)
	}
	if n != 0 {
		t.Errorf("stale priority jira_id=2 still present (%d rows)", n)
	}
}
