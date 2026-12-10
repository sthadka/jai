package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// DevLink represents a row from the dev_links table.
type DevLink struct {
	IssueKey string
	Type     string // "pullrequest", "branch", "commit"
	URL      string
	Title    string
	Status   string
	Repo     string
	Author   string
	Created  string
}

// DevLinksBatchItem groups an issue key with its replacement dev links.
type DevLinksBatchItem struct {
	IssueKey string
	Links    []*DevLink
}

// DevLinksBatchStore is an optional capability interface implemented by *DB for
// single-transaction multi-issue dev_links upserts without breaking v7 store.Store consumers.
type DevLinksBatchStore interface {
	UpsertDevLinksBatch(ctx context.Context, items []DevLinksBatchItem) error
}

var _ DevLinksBatchStore = (*DB)(nil)

// UpsertDevLinks replaces all dev links for an issue and updates pr_count,
// has_open_pr, and branch_name atomically in a single transaction.
func (db *DB) UpsertDevLinks(issueKey string, links []*DevLink) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := UpsertDevLinksTx(tx, issueKey, links); err != nil {
		return err
	}
	return tx.Commit()
}

// UpsertDevLinksBatch replaces dev links for all given issues in a single transaction.
func (db *DB) UpsertDevLinksBatch(ctx context.Context, items []DevLinksBatchItem) error {
	if len(items) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin dev_links batch tx: %w", err)
	}
	defer tx.Rollback()

	delStmt, err := tx.PrepareContext(ctx, `DELETE FROM dev_links WHERE issue_key = ?`)
	if err != nil {
		return fmt.Errorf("prepare dev_links delete: %w", err)
	}
	defer delStmt.Close()

	insStmt, err := tx.PrepareContext(ctx,
		`INSERT INTO dev_links (issue_key, type, url, title, status, repo, author, created, synced_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("prepare dev_links insert: %w", err)
	}
	defer insStmt.Close()

	updStmt, err := tx.PrepareContext(ctx, `UPDATE issues SET pr_count = ?, has_open_pr = ?, branch_name = ? WHERE key = ?`)
	if err != nil {
		return fmt.Errorf("prepare dev_links issue update: %w", err)
	}
	defer updStmt.Close()

	now := time.Now().UTC().Format(time.RFC3339)
	for _, item := range items {
		if _, err := delStmt.ExecContext(ctx, item.IssueKey); err != nil {
			return fmt.Errorf("delete dev_links for %s: %w", item.IssueKey, err)
		}
		prCount, hasOpenPR := 0, 0
		branchName := ""
		for _, link := range item.Links {
			if _, err := insStmt.ExecContext(ctx, link.IssueKey, link.Type, link.URL, link.Title, link.Status, link.Repo, link.Author, link.Created, now); err != nil {
				return fmt.Errorf("insert dev_link for %s: %w", item.IssueKey, err)
			}
			if link.Type == "pullrequest" {
				prCount++
				if link.Status == "OPEN" {
					hasOpenPR = 1
				}
			}
			if link.Type == "branch" && branchName == "" {
				branchName = link.Title
			}
		}
		if _, err := updStmt.ExecContext(ctx, prCount, hasOpenPR, branchName, item.IssueKey); err != nil {
			return fmt.Errorf("update issue dev_links for %s: %w", item.IssueKey, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit dev_links batch tx: %w", err)
	}
	return nil
}

// UpsertDevLinksTx replaces all dev links for an issue within an existing transaction.
func UpsertDevLinksTx(tx *sql.Tx, issueKey string, links []*DevLink) error {
	if _, err := tx.Exec(`DELETE FROM dev_links WHERE issue_key = ?`, issueKey); err != nil {
		return err
	}

	if len(links) > 0 {
		stmt, err := tx.Prepare(
			`INSERT INTO dev_links (issue_key, type, url, title, status, repo, author, created, synced_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		)
		if err != nil {
			return err
		}
		defer stmt.Close()
		now := time.Now().UTC().Format(time.RFC3339)
		for _, link := range links {
			if _, err := stmt.Exec(link.IssueKey, link.Type, link.URL, link.Title, link.Status, link.Repo, link.Author, link.Created, now); err != nil {
				return err
			}
		}
	}

	prCount := 0
	hasOpenPR := 0
	branchName := ""

	for _, link := range links {
		if link.Type == "pullrequest" {
			prCount++
			if link.Status == "OPEN" {
				hasOpenPR = 1
			}
		}
		if link.Type == "branch" && branchName == "" {
			branchName = link.Title // For branches, Title contains the branch name
		}
	}

	_, err := tx.Exec(
		`UPDATE issues SET pr_count = ?, has_open_pr = ?, branch_name = ? WHERE key = ?`,
		prCount, hasOpenPR, branchName, issueKey,
	)
	return err
}
