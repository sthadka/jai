package sync

import (
	"context"

	"github.com/sthadka/jai/v7/pkg/config"
	"sync"
	"github.com/sthadka/jai/v7/pkg/jira"
	db "github.com/sthadka/jai/v7/pkg/store"
)

// SyncDevInfo fetches development information (PRs, branches, commits) for issues
// and updates the dev_links table. Non-fatal: errors are logged to stderr.
func (e *Engine) SyncDevInfo(ctx context.Context, src config.SyncSource) {
	// Get all issues for this sync source that have numeric IDs.
	query := `SELECT key, id FROM issues WHERE id != '' AND id IS NOT NULL`

	// Filter by project if this is a project-keyed source.
	if src.JQL == "" && len(src.Projects) > 0 {
		placeholders := ""
		for i := range src.Projects {
			if i > 0 {
				placeholders += ","
			}
			placeholders += "?"
		}
		query += ` AND project IN (` + placeholders + `)`
	}

	var args []interface{}
	if src.JQL == "" && len(src.Projects) > 0 {
		for _, p := range src.Projects {
			args = append(args, p)
		}
	}

	rows, err := e.db.ReadDB().Query(query, args...)
	if err != nil {
		e.warnf("warning: dev info sync query failed: %v\n", err)
		return
	}

	type issueInfo struct {
		key string
		id  string
	}
	var issues []issueInfo
	for rows.Next() {
		var info issueInfo
		if err := rows.Scan(&info.key, &info.id); err == nil {
			issues = append(issues, info)
		}
	}
	rows.Close()
	if len(issues) == 0 {
		return
	}
	// Parallelize dev-info fetches across e.concurrency() workers and flush
	// results in bounded transactions on a single writer goroutine.
	const flushBatchSize = 50
	workers := e.concurrency()
	if workers < 1 {
		workers = 1
	}
	if workers > len(issues) {
		workers = len(issues)
	}
	jobs := make(chan issueInfo, workers*2)
	results := make(chan db.DevLinksBatchItem, flushBatchSize)

	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for issue := range jobs {
				if ctx.Err() != nil {
					return
				}
				devInfo, err := e.client.GetDevInfo(ctx, issue.id)
				if err != nil {
					continue
				}
				links := extractDevLinks(issue.key, devInfo)
				if len(links) > 0 {
					select {
					case results <- db.DevLinksBatchItem{IssueKey: issue.key, Links: links}:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for _, issue := range issues {
			select {
			case jobs <- issue:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		wg.Wait()
		close(results)
	}()

	var pending []db.DevLinksBatchItem
	flush := func() {
		if len(pending) == 0 {
			return
		}
		if ds, ok := e.db.(db.DevLinksBatchStore); ok {
			if err := ds.UpsertDevLinksBatch(ctx, pending); err == nil {
				pending = pending[:0]
				return
			}
		}
		for _, item := range pending {
			_ = e.db.UpsertDevLinks(item.IssueKey, item.Links)
		}
		pending = pending[:0]
	}
	for item := range results {
		pending = append(pending, item)
		if len(pending) >= flushBatchSize {
			flush()
		}
	}
	flush()
}

// extractDevLinks converts dev info API response to db.DevLink structs.
func extractDevLinks(issueKey string, devInfo *jira.DevInfoResponse) []*db.DevLink {
	var links []*db.DevLink

	for _, detail := range devInfo.Detail {
		for _, repo := range detail.Repositories {
			// Extract pull requests.
			for _, pr := range repo.PullRequests {
				author := ""
				if pr.Author != nil {
					author = pr.Author.Name
				}
				links = append(links, &db.DevLink{
					IssueKey: issueKey,
					Type:     "pullrequest",
					URL:      pr.URL,
					Title:    pr.Title,
					Status:   pr.Status,
					Repo:     repo.Name,
					Author:   author,
					Created:  normalizeDate(pr.LastUpdate),
				})
			}

			// Extract branches.
			for _, branch := range repo.Branches {
				links = append(links, &db.DevLink{
					IssueKey: issueKey,
					Type:     "branch",
					URL:      branch.URL,
					Title:    branch.Name,
					Status:   "",
					Repo:     repo.Name,
					Author:   "",
					Created:  "",
				})
			}

			// Extract commits.
			for _, commit := range repo.Commits {
				author := ""
				if commit.Author != nil {
					author = commit.Author.Name
				}
				links = append(links, &db.DevLink{
					IssueKey: issueKey,
					Type:     "commit",
					URL:      commit.URL,
					Title:    commit.Message,
					Status:   "",
					Repo:     repo.Name,
					Author:   author,
					Created:  normalizeDate(commit.Timestamp),
				})
			}
		}
	}

	return links
}
