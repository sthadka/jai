package store

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func TestMigrationV30_IdempotentFreshAndUpgrade(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "v30.db")
	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var ver int
	if err := db.QueryRow(`SELECT MAX(version) FROM schema_version`).Scan(&ver); err != nil {
		t.Fatalf("query schema_version: %v", err)
	}
	if ver != 30 {
		t.Fatalf("schema version = %d, want 30", ver)
	}

	// Simulate an existing v29 DB (tables/columns already exist, version rolled back to 29)
	// and re-run Migrate() to prove full idempotency.
	if _, err := db.Exec(`DELETE FROM schema_version WHERE version >= 30`); err != nil {
		t.Fatalf("reset schema_version: %v", err)
	}
	if err := db.Migrate(); err != nil {
		t.Fatalf("re-run Migrate v29->v30: %v", err)
	}
	if err := db.QueryRow(`SELECT MAX(version) FROM schema_version`).Scan(&ver); err != nil {
		t.Fatalf("query schema_version after rerun: %v", err)
	}
	if ver != 30 {
		t.Fatalf("schema version after rerun = %d, want 30", ver)
	}

	// Verify all 5 new tables and 3 indexes exist.
	for _, tbl := range []string{
		"board_quick_filters", "board_projects", "board_epics", "board_features", "board_issues",
	} {
		var count int
		if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&count); err != nil || count != 1 {
			t.Errorf("table %s missing (count=%d, err=%v)", tbl, count, err)
		}
	}
	for _, idx := range []string{
		"idx_board_quick_filters_board_pos",
		"idx_board_epics_board_key",
		"idx_board_issues_board_mode_rank",
	} {
		var count int
		if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='index' AND name=?`, idx).Scan(&count); err != nil || count != 1 {
			t.Errorf("index %s missing (count=%d, err=%v)", idx, count, err)
		}
	}
}

func TestBoardsUpsert_PreservesFKAndNonEmptyFilterID(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "boards.db")
	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	ctx := context.Background()

	assertBoardRow := func(step, wantName, wantLoc, wantFilter string, wantFav, wantPriv, wantEdit int) {
		t.Helper()
		var name, locType, filterID string
		var fav, priv, canEdit int
		if err := db.ReadDB().QueryRow(`
			SELECT name, location_type, filter_id, favourite, is_private, can_edit
			FROM boards WHERE id = 7`).Scan(&name, &locType, &filterID, &fav, &priv, &canEdit); err != nil {
			t.Fatalf("%s: query board 7: %v", step, err)
		}
		if name != wantName || locType != wantLoc || filterID != wantFilter || fav != wantFav || priv != wantPriv || canEdit != wantEdit {
			t.Fatalf("%s: board 7 = (%q, %q, %q, fav=%d, priv=%d, edit=%d), want (%q, %q, %q, fav=%d, priv=%d, edit=%d)",
				step, name, locType, filterID, fav, priv, canEdit,
				wantName, wantLoc, wantFilter, wantFav, wantPriv, wantEdit)
		}
	}

	// Seed board with non-default location_type ("user"), filter_id, and user flags,
	// plus a child sprint referencing boards(id) FK.
	if err := db.UpsertBoardsBatch(ctx, []Board{{
		ID:           7,
		Name:         "Team Scrum",
		Type:         "scrum",
		ProjectKey:   "ENG",
		LocationType: "user",
		FilterID:     "10042",
		Favourite:    true,
		IsPrivate:    false,
		CanEdit:      true,
	}}); err != nil {
		t.Fatalf("UpsertBoardsBatch initial: %v", err)
	}
	if err := db.UpsertSprint(501, 7, "Sprint 1", "active", "", "", "", ""); err != nil {
		t.Fatalf("UpsertSprint: %v", err)
	}

	// Minimal list call omits FilterID and LocationType; must NOT fail FK or clobber FilterID/LocationType.
	if err := db.UpsertBoardsBatch(ctx, []Board{{
		ID:         7,
		Name:       "Team Scrum Renamed",
		Type:       "scrum",
		ProjectKey: "ENG",
		Favourite:  true,
		CanEdit:    true,
	}}); err != nil {
		t.Fatalf("UpsertBoardsBatch minimal: %v", err)
	}
	assertBoardRow("after minimal UpsertBoardsBatch", "Team Scrum Renamed", "user", "10042", 1, 0, 1)

	// Legacy 4-arg UpsertBoard must also preserve filter_id, location_type, and flags without FK violation.
	if err := db.UpsertBoard(7, "Team Scrum Legacy", "scrum", "ENG"); err != nil {
		t.Fatalf("UpsertBoard: %v", err)
	}
	assertBoardRow("after legacy UpsertBoard", "Team Scrum Legacy", "user", "10042", 1, 0, 1)

	// UpsertBoardConfigMeta updates filter_id & location_type without clobbering favourite/can_edit.
	if err := db.UpsertBoardConfigMeta(ctx, 7, "Team Scrum Final", "scrum", "ENG", "project", "20099"); err != nil {
		t.Fatalf("UpsertBoardConfigMeta: %v", err)
	}
	assertBoardRow("after UpsertBoardConfigMeta", "Team Scrum Final", "project", "20099", 1, 0, 1)

	// Child sprint must still exist (proves ON CONFLICT DO UPDATE, never DELETE+INSERT/REPLACE).
	var sprintCount int
	if err := db.ReadDB().QueryRow(`SELECT count(*) FROM sprints WHERE id = 501 AND board_id = 7`).Scan(&sprintCount); err != nil || sprintCount != 1 {
		t.Fatalf("child sprint missing after board upserts: count=%d err=%v", sprintCount, err)
	}
}

func TestBoardMetaRepositories_ReplaceListAndAtomicity(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "meta.db")
	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	ctx := context.Background()

	// 1. Quick filters: insert, update, delete stale, isolate by board_id.
	if err := db.ReplaceBoardQuickFilters(ctx, 1, []BoardQuickFilter{
		{FilterID: 20, Name: "Bugs", JQL: "type = Bug", Position: 2},
		{FilterID: 10, Name: "Mine", JQL: "assignee = currentUser()", Description: "My items", Position: 1},
	}); err != nil {
		t.Fatalf("ReplaceBoardQuickFilters(1): %v", err)
	}
	if err := db.ReplaceBoardQuickFilters(ctx, 2, []BoardQuickFilter{
		{FilterID: 99, Name: "Other Board", JQL: "project = OPS", Position: 0},
	}); err != nil {
		t.Fatalf("ReplaceBoardQuickFilters(2): %v", err)
	}
	// Replace board 1 removing filter 20 and updating filter 10.
	if err := db.ReplaceBoardQuickFilters(ctx, 1, []BoardQuickFilter{
		{FilterID: 10, Name: "My Active", JQL: "assignee = currentUser() AND status != Done", Position: 0},
	}); err != nil {
		t.Fatalf("ReplaceBoardQuickFilters(1 update): %v", err)
	}
	qfs1, err := db.ListBoardQuickFilters(ctx, 1)
	if err != nil {
		t.Fatalf("ListBoardQuickFilters(1): %v", err)
	}
	if len(qfs1) != 1 || qfs1[0].FilterID != 10 || qfs1[0].Name != "My Active" || qfs1[0].BoardID != 1 {
		t.Fatalf("qfs1 = %+v", qfs1)
	}
	qfs2, err := db.ListBoardQuickFilters(ctx, 2)
	if err != nil || len(qfs2) != 1 || qfs2[0].FilterID != 99 {
		t.Fatalf("qfs2 = (%+v, %v), want board 2 untouched", qfs2, err)
	}

	// 2. Board projects.
	if err := db.ReplaceBoardProjects(ctx, 1, []BoardProject{
		{ProjectKey: "OPS", ProjectID: "10002", ProjectName: "Operations"},
		{ProjectKey: "ENG", ProjectID: "10001", ProjectName: "Engineering"},
	}); err != nil {
		t.Fatalf("ReplaceBoardProjects: %v", err)
	}
	if err := db.ReplaceBoardProjects(ctx, 1, []BoardProject{
		{ProjectKey: "ENG", ProjectID: "10001", ProjectName: "Core Engineering"},
	}); err != nil {
		t.Fatalf("ReplaceBoardProjects update: %v", err)
	}
	projs, err := db.ListBoardProjects(ctx, 1)
	if err != nil || len(projs) != 1 || projs[0].ProjectKey != "ENG" || projs[0].ProjectName != "Core Engineering" {
		t.Fatalf("projs = (%+v, %v)", projs, err)
	}

	// 3. Board epics.
	if err := db.ReplaceBoardEpics(ctx, 1, []BoardEpic{
		{EpicID: 101, EpicKey: "ENG-101", Name: "E1", Summary: "S1", ColorKey: "color_1", Done: false},
		{EpicID: 102, EpicKey: "ENG-102", Name: "E2", Summary: "S2", ColorKey: "color_2", Done: true},
	}); err != nil {
		t.Fatalf("ReplaceBoardEpics: %v", err)
	}
	if err := db.ReplaceBoardEpics(ctx, 1, []BoardEpic{
		{EpicID: 102, EpicKey: "ENG-102", Name: "E2", Summary: "S2 updated", ColorKey: "color_3", Done: true},
	}); err != nil {
		t.Fatalf("ReplaceBoardEpics update: %v", err)
	}
	epics, err := db.ListBoardEpics(ctx, 1)
	if err != nil || len(epics) != 1 || epics[0].EpicID != 102 || !epics[0].Done || epics[0].ColorKey != "color_3" {
		t.Fatalf("epics = (%+v, %v)", epics, err)
	}

	// 4. Board features.
	if err := db.ReplaceBoardFeatures(ctx, 1, []BoardFeature{
		{FeatureKey: "BACKLOG", FeatureType: "BASIC", State: "ENABLED", ToggleLocked: false},
		{FeatureKey: "SPRINTS", FeatureType: "BASIC", State: "DISABLED", ToggleLocked: true},
	}); err != nil {
		t.Fatalf("ReplaceBoardFeatures: %v", err)
	}
	if err := db.ReplaceBoardFeatures(ctx, 1, []BoardFeature{
		{FeatureKey: "BACKLOG", FeatureType: "BASIC", State: "DISABLED", ToggleLocked: true},
	}); err != nil {
		t.Fatalf("ReplaceBoardFeatures update: %v", err)
	}
	feats, err := db.ListBoardFeatures(ctx, 1)
	if err != nil || len(feats) != 1 || feats[0].FeatureKey != "BACKLOG" || feats[0].State != "DISABLED" || !feats[0].ToggleLocked {
		t.Fatalf("feats = (%+v, %v)", feats, err)
	}

	// Empty-slice replacement must clear all rows for board 1 in a single transaction while leaving board 2 intact.
	if commits := countCommits(t, db, func() {
		if err := db.ReplaceBoardQuickFilters(ctx, 1, nil); err != nil {
			t.Fatalf("ReplaceBoardQuickFilters(empty): %v", err)
		}
	}); commits != 1 {
		t.Errorf("ReplaceBoardQuickFilters(empty) commits = %d, want 1", commits)
	}
	if emptyQFs, err := db.ListBoardQuickFilters(ctx, 1); err != nil || len(emptyQFs) != 0 {
		t.Fatalf("board 1 quick filters after empty replace = (%+v, %v), want empty", emptyQFs, err)
	}
	if qfs2After, err := db.ListBoardQuickFilters(ctx, 2); err != nil || len(qfs2After) != 1 {
		t.Fatalf("board 2 quick filters after board 1 clear = (%+v, %v), want 1", qfs2After, err)
	}
	if err := db.ReplaceBoardProjects(ctx, 1, nil); err != nil {
		t.Fatalf("ReplaceBoardProjects(empty): %v", err)
	}
	if emptyProjs, err := db.ListBoardProjects(ctx, 1); err != nil || len(emptyProjs) != 0 {
		t.Fatalf("board 1 projects after empty replace = (%+v, %v), want empty", emptyProjs, err)
	}
	if err := db.ReplaceBoardEpics(ctx, 1, nil); err != nil {
		t.Fatalf("ReplaceBoardEpics(empty): %v", err)
	}
	if emptyEpics, err := db.ListBoardEpics(ctx, 1); err != nil || len(emptyEpics) != 0 {
		t.Fatalf("board 1 epics after empty replace = (%+v, %v), want empty", emptyEpics, err)
	}
	if err := db.ReplaceBoardFeatures(ctx, 1, nil); err != nil {
		t.Fatalf("ReplaceBoardFeatures(empty): %v", err)
	}
	if emptyFeats, err := db.ListBoardFeatures(ctx, 1); err != nil || len(emptyFeats) != 0 {
		t.Fatalf("board 1 features after empty replace = (%+v, %v), want empty", emptyFeats, err)
	}
}

func TestBoardMembership_ChunkingBacklogIsolationAndConcurrentReads(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "membership.db")
	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	ctx := context.Background()

	// Seed >500 keys (1100) on board (inBacklog=false) and 3 keys in backlog (inBacklog=true).
	const largeCount = 1100
	boardKeys := make([]string, largeCount)
	for i := range largeCount {
		boardKeys[i] = fmt.Sprintf("ENG-%04d", i+1)
	}
	// Include duplicates and whitespace to verify deduplication preserves order.
	withDup := append([]string{"ENG-0001", "  ", "ENG-0002"}, boardKeys...)
	if err := db.ReplaceBoardMembership(ctx, 42, false, withDup); err != nil {
		t.Fatalf("ReplaceBoardMembership(1100): %v", err)
	}
	backlogKeys := []string{"ENG-9001", "ENG-9002", "ENG-9003"}
	if err := db.ReplaceBoardMembership(ctx, 42, true, backlogKeys); err != nil {
		t.Fatalf("ReplaceBoardMembership(backlog): %v", err)
	}

	gotBoard, err := db.ListBoardMembership(ctx, 42, false)
	if err != nil {
		t.Fatalf("ListBoardMembership(board): %v", err)
	}
	if !reflect.DeepEqual(gotBoard, boardKeys) {
		t.Fatalf("got %d board keys, want %d in exact rank order", len(gotBoard), len(boardKeys))
	}

	// Replace >500 stale board keys down to 2 reversed keys — exercises chunked stale DELETE (>500 bind params) in 1 tx.
	shrunk := []string{"ENG-0002", "ENG-0001"}
	if commits := countCommits(t, db, func() {
		if err := db.ReplaceBoardMembership(ctx, 42, false, shrunk); err != nil {
			t.Fatalf("ReplaceBoardMembership(shrink >1000 stale): %v", err)
		}
	}); commits != 1 {
		t.Errorf("ReplaceBoardMembership(shrink) commits = %d, want 1", commits)
	}
	gotShrunk, err := db.ListBoardMembership(ctx, 42, false)
	if err != nil || !reflect.DeepEqual(gotShrunk, shrunk) {
		t.Fatalf("gotShrunk = (%v, %v), want %v", gotShrunk, err, shrunk)
	}

	// Empty-slice replacement clears board mode without touching backlog mode.
	if err := db.ReplaceBoardMembership(ctx, 42, false, nil); err != nil {
		t.Fatalf("ReplaceBoardMembership(empty): %v", err)
	}
	if cleared, err := db.ListBoardMembership(ctx, 42, false); err != nil || len(cleared) != 0 {
		t.Fatalf("board membership after empty replace = (%v, %v), want empty", cleared, err)
	}
	if err := db.ReplaceBoardMembership(ctx, 42, false, shrunk); err != nil {
		t.Fatalf("ReplaceBoardMembership(restore): %v", err)
	}

	// Backlog mode must remain completely untouched.
	gotBacklog, err := db.ListBoardMembership(ctx, 42, true)
	if err != nil || !reflect.DeepEqual(gotBacklog, backlogKeys) {
		t.Fatalf("gotBacklog = (%v, %v), want %v", gotBacklog, err, backlogKeys)
	}

	// Concurrent reads via ReadDB under -race.
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				if _, err := db.ListBoardMembership(ctx, 42, false); err != nil {
					t.Errorf("concurrent ListBoardMembership: %v", err)
				}
			}
		}()
	}
	wg.Wait()
}
