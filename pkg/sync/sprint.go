package sync

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sthadka/jai/v8/pkg/config"
	"github.com/sthadka/jai/v8/pkg/jira"
	db "github.com/sthadka/jai/v8/pkg/store"
)

// SyncSprints fetches boards and sprints from the Jira Agile API and stores them in the DB.
// For each project in the source, it:
// 1. Fetches all boards
// 2. Upserts boards into the boards table
// 3. For each board, fetches all sprints
// 4. Upserts sprints into the sprints table
// 5. For the active sprint, fetches issue membership
// 6. Updates sprint_id and sprint_name on matching issues
//
// Sprint sync is non-fatal — errors are logged to stderr and don't abort the sync.
func (e *Engine) SyncSprints(ctx context.Context, src config.SyncSource) {
	// Only sync sprints for project-based sources, not arbitrary JQL queries.
	if src.JQL != "" || len(src.Projects) == 0 {
		return
	}

	for _, projectKey := range src.Projects {
		if err := e.syncProjectSprints(ctx, projectKey); err != nil {
			e.warnf("warning: syncing sprints for %s: %v\n", projectKey, err)
		}
	}
}

func (e *Engine) syncProjectSprints(ctx context.Context, projectKey string) error {
	// Fetch boards for this project.
	boards, err := e.client.GetBoards(ctx, projectKey)
	if err != nil {
		return fmt.Errorf("fetching boards: %w", err)
	}

	boardRows := make([]db.Board, 0, len(boards))
	for _, board := range boards {
		boardProjectKey := projectKey
		if board.Location != nil && board.Location.ProjectKey != "" {
			boardProjectKey = board.Location.ProjectKey
		}
		boardRows = append(boardRows, db.Board{
			ID:           board.ID,
			Name:         board.Name,
			Type:         board.Type,
			ProjectKey:   boardProjectKey,
			LocationType: boardLocationType(board.Location),
			Favourite:    board.Favourite,
			IsPrivate:    board.IsPrivate,
			CanEdit:      board.CanEdit,
		})
	}
	if bs, ok := e.db.(db.BoardBatchStore); ok {
		if err := bs.UpsertBoardsBatch(ctx, boardRows); err != nil {
			for _, b := range boardRows {
				if uerr := e.db.UpsertBoard(b.ID, b.Name, b.Type, b.ProjectKey); uerr != nil {
					e.warnf("warning: storing board %d: %v\n", b.ID, uerr)
				}
			}
		}
	} else {
		for _, b := range boardRows {
			if err := e.db.UpsertBoard(b.ID, b.Name, b.Type, b.ProjectKey); err != nil {
				e.warnf("warning: storing board %d: %v\n", b.ID, err)
			}
		}
	}

	for _, board := range boards {
		// Only Scrum boards support Agile sprints (Kanban boards return HTTP 400).
		if board.Type != "" && !strings.EqualFold(board.Type, "scrum") {
			continue
		}

		// Fetch sprints for this board.
		sprints, err := e.client.GetSprints(ctx, board.ID)
		if err != nil {
			e.warnf("warning: fetching sprints for board %d: %v\n", board.ID, err)
			continue
		}

		sprintRows := make([]db.Sprint, 0, len(sprints))
		for _, sprint := range sprints {
			sprintRows = append(sprintRows, db.Sprint{
				ID:           sprint.ID,
				BoardID:      board.ID,
				Name:         sprint.Name,
				State:        sprint.State,
				StartDate:    sprint.StartDate,
				EndDate:      sprint.EndDate,
				CompleteDate: sprint.CompleteDate,
				Goal:         sprint.Goal,
			})
		}
		if ss, ok := e.db.(db.SprintBatchStore); ok {
			if err := ss.UpsertSprintsBatch(ctx, sprintRows); err != nil {
				for _, s := range sprintRows {
					if uerr := e.db.UpsertSprint(s.ID, s.BoardID, s.Name, s.State, s.StartDate, s.EndDate, s.CompleteDate, s.Goal); uerr != nil {
						e.warnf("warning: storing sprint %d: %v\n", s.ID, uerr)
					}
				}
			}
		} else {
			for _, s := range sprintRows {
				if err := e.db.UpsertSprint(s.ID, s.BoardID, s.Name, s.State, s.StartDate, s.EndDate, s.CompleteDate, s.Goal); err != nil {
					e.warnf("warning: storing sprint %d: %v\n", s.ID, err)
				}
			}
		}

		for _, sprint := range sprints {
			// For active sprints, fetch issue membership and update issues table.
			if sprint.State == "active" {
				if err := e.syncSprintIssues(ctx, board.ID, sprint.ID, sprint.Name); err != nil {
					e.warnf("warning: syncing issues for sprint %d: %v\n", sprint.ID, err)
				}
			}
		}
	}

	return nil
}

func (e *Engine) syncSprintIssues(ctx context.Context, boardID, sprintID int, sprintName string) error {
	var (
		keys []string
		err  error
	)
	if sc, ok := e.client.(jira.BoardSoftwareClient); ok {
		keys, err = sc.GetBoardSprintIssueKeys(ctx, boardID, sprintID)
	} else {
		keys, err = e.client.GetSprintIssues(ctx, sprintID)
	}
	if err != nil {
		return fmt.Errorf("fetching sprint issues: %w", err)
	}

	if is, ok := e.db.(db.IssueSprintBatchStore); ok {
		if err := is.UpdateIssuesSprintInfoBatch(ctx, sprintID, sprintName, keys); err == nil {
			return nil
		}
	}

	for _, key := range keys {
		if err := e.db.UpdateIssueSprintInfo(key, sprintID, sprintName); err != nil {
			// Non-fatal: the issue might not exist locally yet.
			continue
		}
	}

	return nil
}

func boardLocationType(loc *jira.BoardLocation) string {
	if loc == nil {
		return ""
	}
	if t := strings.TrimSpace(loc.Type); t != "" {
		return t
	}
	if loc.UserAccountID != "" && loc.ProjectKey == "" && loc.ProjectID == "" {
		return "user"
	}
	if loc.ProjectKey != "" || loc.ProjectID != "" || loc.ProjectKeyOrID != "" {
		return "project"
	}
	return ""
}

// SyncBoardMetadata fetches and persists on-demand board configuration metadata
// (filter_id, location_type) and board context sub-resources (quick filters,
// associated projects, epics, features) for a single opened or pinned board.
//
// Sub-resources unsupported on a given board type (jira.ErrBoardFeatureUnsupported)
// are skipped without aborting the remaining sub-resources. Authentication and
// permission errors (*jira.AuthError) are propagated immediately.
func (e *Engine) SyncBoardMetadata(ctx context.Context, boardID int) error {
	mc, ok := e.client.(jira.BoardMetadataClient)
	if !ok {
		return fmt.Errorf("sync board %d metadata: client does not implement BoardMetadataClient", boardID)
	}
	ms, ok := e.db.(db.BoardMetadataStore)
	if !ok {
		return fmt.Errorf("sync board %d metadata: store does not implement BoardMetadataStore", boardID)
	}

	cfg, err := mc.GetBoardConfiguration(ctx, boardID)
	if err != nil {
		return fmt.Errorf("sync board %d configuration: %w", boardID, err)
	}
	if cfg != nil {
		locType := boardLocationType(cfg.Location)
		projKey := ""
		if cfg.Location != nil {
			switch {
			case cfg.Location.ProjectKey != "":
				projKey = cfg.Location.ProjectKey
			case cfg.Location.Key != "":
				projKey = cfg.Location.Key
			case locType != "user" && cfg.Location.ProjectKeyOrID != "":
				projKey = cfg.Location.ProjectKeyOrID
			}
		}
		if err := ms.UpsertBoardConfigMeta(ctx, boardID, cfg.Name, cfg.Type, projKey, locType, string(cfg.Filter.ID)); err != nil {
			return fmt.Errorf("storing board %d config meta: %w", boardID, err)
		}
	}

	if qfs, err := mc.GetBoardQuickFilters(ctx, boardID); err == nil {
		rows := make([]db.BoardQuickFilter, 0, len(qfs))
		for _, qf := range qfs {
			rows = append(rows, db.BoardQuickFilter{
				BoardID:     boardID,
				FilterID:    qf.ID,
				Name:        qf.Name,
				JQL:         qf.JQL,
				Description: qf.Description,
				Position:    qf.Position,
			})
		}
		if err := ms.ReplaceBoardQuickFilters(ctx, boardID, rows); err != nil {
			return fmt.Errorf("storing board %d quick filters: %w", boardID, err)
		}
	} else if !errors.Is(err, jira.ErrBoardFeatureUnsupported) {
		return fmt.Errorf("fetching board %d quick filters: %w", boardID, err)
	}

	if projs, err := mc.GetBoardProjects(ctx, boardID); err == nil {
		rows := make([]db.BoardProject, 0, len(projs))
		for _, p := range projs {
			rows = append(rows, db.BoardProject{
				BoardID:     boardID,
				ProjectKey:  p.Key,
				ProjectID:   p.ID,
				ProjectName: p.Name,
			})
		}
		if err := ms.ReplaceBoardProjects(ctx, boardID, rows); err != nil {
			return fmt.Errorf("storing board %d projects: %w", boardID, err)
		}
	} else if !errors.Is(err, jira.ErrBoardFeatureUnsupported) {
		return fmt.Errorf("fetching board %d projects: %w", boardID, err)
	}

	if epics, err := mc.GetBoardEpics(ctx, boardID, nil); err == nil {
		rows := make([]db.BoardEpic, 0, len(epics))
		for _, ep := range epics {
			rows = append(rows, db.BoardEpic{
				BoardID:  boardID,
				EpicID:   ep.ID,
				EpicKey:  ep.Key,
				Name:     ep.Name,
				Summary:  ep.Summary,
				ColorKey: ep.Color.Key,
				Done:     ep.Done,
			})
		}
		if err := ms.ReplaceBoardEpics(ctx, boardID, rows); err != nil {
			return fmt.Errorf("storing board %d epics: %w", boardID, err)
		}
	} else if !errors.Is(err, jira.ErrBoardFeatureUnsupported) {
		return fmt.Errorf("fetching board %d epics: %w", boardID, err)
	}

	if feats, err := mc.GetBoardFeatures(ctx, boardID); err == nil {
		rows := make([]db.BoardFeature, 0, len(feats))
		for _, f := range feats {
			key := strings.TrimSpace(f.BoardFeature)
			if key == "" {
				key = strings.TrimSpace(f.FeatureID)
			}
			if key == "" {
				continue
			}
			rows = append(rows, db.BoardFeature{
				BoardID:      boardID,
				FeatureKey:   key,
				FeatureType:  f.FeatureType,
				State:        f.State,
				ToggleLocked: f.ToggleLocked,
			})
		}
		if err := ms.ReplaceBoardFeatures(ctx, boardID, rows); err != nil {
			return fmt.Errorf("storing board %d features: %w", boardID, err)
		}
	} else if !errors.Is(err, jira.ErrBoardFeatureUnsupported) {
		return fmt.Errorf("fetching board %d features: %w", boardID, err)
	}

	return nil
}
