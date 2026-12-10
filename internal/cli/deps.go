package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/sthadka/jai/v7/pkg/output"
)

var (
	depsDepth   int
	depsProject string
)

var depsCmd = &cobra.Command{
	Use:   "deps <issue-key>",
	Short: "Show issue dependencies",
	Long: `Show issue link dependencies in tree format.

Single issue mode:
  jai deps ROX-123 [--depth N]    # show tree (default depth=1, max=5)

Project mode:
  jai deps --project ROX          # show cross-project summary`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {

		app := cliFrom(cmd)
		if depsProject != "" {
			return app.runDepsProject(depsProject)
		}

		if len(args) == 0 {
			return fmt.Errorf("issue key required (or use --project)")
		}

		issueKey := strings.ToUpper(args[0])
		return app.runDepsTree(issueKey, depsDepth)
	},
}

func init() {
	depsCmd.Flags().IntVar(&depsDepth, "depth", 1, "recursion depth (max 5)")
	depsCmd.Flags().StringVar(&depsProject, "project", "", "show cross-project summary for a project")
	rootCmd.AddCommand(depsCmd)
}

// linkSummary represents a link summary in project mode.
type linkSummary struct {
	TargetProject string `json:"target_project"`
	LinkType      string `json:"link_type"`
	Count         int    `json:"count"`
}

// runDepsTree shows a tree view of dependencies for a single issue.
func (app *CLI) runDepsTree(issueKey string, depth int) error {
	if depth < 1 {
		depth = 1
	}
	if depth > 5 {
		depth = 5
	}

	// Get the root issue.
	issue, err := app.engine.Store.GetIssue(issueKey)
	if err != nil {
		return fmt.Errorf("fetching issue: %w", err)
	}
	if issue == nil {
		return fmt.Errorf("issue %s not found", issueKey)
	}

	// Build the tree.
	tree := app.buildDepsTree(issueKey, depth, make(map[string]bool))

	if app.jsonOut {
		fmt.Println(string(output.OK(tree)))
		return nil
	}

	// Human output: print tree.
	summary := ""
	status := ""
	if s, ok := issue["summary"].(string); ok {
		summary = s
	}
	if st, ok := issue["status"].(string); ok {
		status = st
	}
	fmt.Printf("%s: %s (%s)\n", issueKey, summary, status)
	app.printDepsTree(tree.Links, "", true)

	// Check for unsynced projects.
	unsynced := app.findUnsyncedProjects(tree)
	if len(unsynced) > 0 {
		fmt.Println()
		for _, proj := range unsynced {
			fmt.Printf("⚠ Target project %s is not synced locally. Add it: jai init --add-source %s\n", proj, proj)
		}
	}

	return nil
}

// runDepsProject shows a cross-project dependency summary.
func (app *CLI) runDepsProject(project string) error {
	query := `
		SELECT l.linked_project, l.link_type, COUNT(*) as count
		FROM issue_links l
		JOIN issues i ON l.issue_key = i.key
		WHERE i.project = ?
		  AND l.linked_project != ''
		  AND l.linked_project != i.project
		GROUP BY l.linked_project, l.link_type
		ORDER BY l.linked_project, count DESC
	`

	rows, err := app.engine.Store.Query(query, project)
	if err != nil {
		return fmt.Errorf("querying links: %w", err)
	}
	defer rows.Close()

	var results []linkSummary

	for rows.Next() {
		var ls linkSummary
		if err := rows.Scan(&ls.TargetProject, &ls.LinkType, &ls.Count); err != nil {
			continue
		}
		results = append(results, ls)
	}

	if app.jsonOut {
		type response struct {
			Project          string        `json:"project"`
			Links            []linkSummary `json:"links"`
			UnsyncedProjects []string      `json:"unsynced_projects"`
		}
		unsynced := app.findUnsyncedProjectsFromResults(results)
		fmt.Println(string(output.OK(response{
			Project:          project,
			Links:            results,
			UnsyncedProjects: unsynced,
		})))
		return nil
	}

	// Human output.
	if len(results) == 0 {
		fmt.Printf("No cross-project dependencies for %s\n", project)
		return nil
	}

	fmt.Printf("Cross-project dependencies for %s:\n", project)

	// Group by target project.
	byProject := make(map[string][]linkSummary)
	for _, r := range results {
		byProject[r.TargetProject] = append(byProject[r.TargetProject], r)
	}

	for targetProj, links := range byProject {
		totalCount := 0
		linkTypes := make(map[string]int)
		for _, l := range links {
			totalCount += l.Count
			linkTypes[l.LinkType] = l.Count
		}

		// Format link type breakdown.
		var parts []string
		for lt, count := range linkTypes {
			parts = append(parts, fmt.Sprintf("%d %s", count, lt))
		}

		fmt.Printf("  %s → %s: %d links (%s)\n", project, targetProj, totalCount, strings.Join(parts, ", "))
	}

	// Check for unsynced projects.
	unsynced := app.findUnsyncedProjectsFromResults(results)
	if len(unsynced) > 0 {
		fmt.Println()
		for _, proj := range unsynced {
			fmt.Printf("⚠ Target project %s is not synced locally. Add it: jai init --add-source %s\n", proj, proj)
		}
	}

	return nil
}

// depsTreeNode represents a node in the dependency tree.
type depsTreeNode struct {
	Key     string         `json:"key"`
	Summary string         `json:"summary"`
	Status  string         `json:"status"`
	Project string         `json:"project"`
	Links   []depsTreeLink `json:"links"`
}

// depsTreeLink represents a link in the dependency tree.
type depsTreeLink struct {
	Type      string       `json:"type"`
	Direction string       `json:"direction"` // "→" or "←"
	Target    depsTreeNode `json:"target"`
}

// buildDepsTree loads the dependency subgraph up to depth in a single recursive
// CTE (excluding issue_blobs) and assembles the tree in memory with cycle detection.
func (app *CLI) buildDepsTree(issueKey string, depth int, visited map[string]bool) depsTreeNode {
	type edge struct {
		src, linkType, direction, dst, linkedSummary, linkedStatus, linkedProject string
	}
	type issueMeta struct {
		summary, status, project string
	}

	edgesBySrc := make(map[string][]edge)
	metaByKey := make(map[string]issueMeta)

	// Fetch root metadata without joining issue_blobs.
	var rootSum, rootStat, rootProj string
	if err := app.engine.Store.ReadDB().QueryRow(
		`SELECT COALESCE(summary,''), COALESCE(status,''), COALESCE(project,'') FROM issues WHERE key = ?`,
		issueKey,
	).Scan(&rootSum, &rootStat, &rootProj); err == nil {
		metaByKey[issueKey] = issueMeta{summary: rootSum, status: rootStat, project: rootProj}
	}

	if depth > 0 {
		cteSQL := `
			WITH RECURSIVE dep_walk(src, link_type, direction, dst, linked_summary, linked_status, linked_project, lvl, path) AS (
				SELECT l.issue_key, l.link_type, l.direction, l.linked_key,
				       COALESCE(l.linked_summary,''), COALESCE(l.linked_status,''), COALESCE(l.linked_project,''),
				       1, ',' || l.issue_key || ',' || l.linked_key || ','
				FROM issue_links l
				WHERE l.issue_key = ?
				UNION ALL
				SELECT l.issue_key, l.link_type, l.direction, l.linked_key,
				       COALESCE(l.linked_summary,''), COALESCE(l.linked_status,''), COALESCE(l.linked_project,''),
				       w.lvl + 1, w.path || l.linked_key || ','
				FROM issue_links l
				JOIN dep_walk w ON l.issue_key = w.dst
				WHERE w.lvl < ?
				  AND instr(w.path, ',' || l.linked_key || ',') = 0
			)
			SELECT DISTINCT w.src, w.link_type, w.direction, w.dst,
			       w.linked_summary, w.linked_status, w.linked_project,
			       COALESCE(i.summary,''), COALESCE(i.status,''), COALESCE(i.project,'')
			FROM dep_walk w
			LEFT JOIN issues i ON i.key = w.dst`
		if rows, err := app.engine.Store.ReadDB().Query(cteSQL, issueKey, depth); err == nil {
			for rows.Next() {
				var e edge
				var iSum, iStat, iProj string
				if err := rows.Scan(&e.src, &e.linkType, &e.direction, &e.dst, &e.linkedSummary, &e.linkedStatus, &e.linkedProject, &iSum, &iStat, &iProj); err != nil {
					continue
				}
				edgesBySrc[e.src] = append(edgesBySrc[e.src], e)
				if iSum != "" || iStat != "" || iProj != "" {
					metaByKey[e.dst] = issueMeta{summary: iSum, status: iStat, project: iProj}
				}
			}
			rows.Close()
		}
	}

	var assemble func(key string, rem int) depsTreeNode
	assemble = func(key string, rem int) depsTreeNode {
		if visited[key] {
			return depsTreeNode{Key: key, Summary: "(circular)"}
		}
		visited[key] = true
		m := metaByKey[key]
		node := depsTreeNode{Key: key, Summary: m.summary, Status: m.status, Project: m.project}
		if rem <= 0 {
			return node
		}
		for _, e := range edgesBySrc[key] {
			child := assemble(e.dst, rem-1)
			if child.Summary == "" {
				child.Summary = e.linkedSummary
			}
			if child.Status == "" {
				child.Status = e.linkedStatus
			}
			if child.Project == "" {
				child.Project = e.linkedProject
			}
			dirSymbol := "→"
			if e.direction == "inward" {
				dirSymbol = "←"
			}
			node.Links = append(node.Links, depsTreeLink{
				Type:      e.linkType,
				Direction: dirSymbol,
				Target:    child,
			})
		}
		return node
	}
	return assemble(issueKey, depth)
}

// printDepsTree prints the dependency tree in human-readable format.
func (app *CLI) printDepsTree(links []depsTreeLink, prefix string, isLast bool) {
	for i, link := range links {
		isLastLink := i == len(links)-1
		branch := "├── "
		if isLast && isLastLink {
			branch = "└── "
		} else if isLastLink {
			branch = "└── "
		}

		statusIcon := ""
		if strings.Contains(strings.ToLower(link.Target.Status), "done") ||
			strings.Contains(strings.ToLower(link.Target.Status), "closed") {
			statusIcon = " ✓"
		} else if link.Target.Project != "" {
			// Check if target project is synced.
			if !app.isProjectSynced(link.Target.Project) {
				statusIcon = " ⚠️"
			}
		}

		fmt.Printf("%s%s%s %s %s: %s (%s)%s\n",
			prefix, branch, link.Type, link.Direction,
			link.Target.Key, link.Target.Summary, link.Target.Status, statusIcon)

		// Recurse to child links.
		if len(link.Target.Links) > 0 {
			childPrefix := prefix
			if isLast && isLastLink {
				childPrefix += "    "
			} else {
				childPrefix += "│   "
			}
			app.printDepsTree(link.Target.Links, childPrefix, true)
		}
	}
}

// findUnsyncedProjects finds projects referenced in links that are not synced locally.
func (app *CLI) findUnsyncedProjects(tree depsTreeNode) []string {
	seen := make(map[string]bool)
	var unsynced []string

	var walk func(node depsTreeNode)
	walk = func(node depsTreeNode) {
		if node.Project != "" && !seen[node.Project] {
			seen[node.Project] = true
			if !app.isProjectSynced(node.Project) {
				unsynced = append(unsynced, node.Project)
			}
		}
		for _, link := range node.Links {
			walk(link.Target)
		}
	}

	walk(tree)
	return unsynced
}

// findUnsyncedProjectsFromResults finds unsynced projects from link summary results.
func (app *CLI) findUnsyncedProjectsFromResults(results []linkSummary) []string {
	seen := make(map[string]bool)
	var unsynced []string

	for _, r := range results {
		if !seen[r.TargetProject] {
			seen[r.TargetProject] = true
			if !app.isProjectSynced(r.TargetProject) {
				unsynced = append(unsynced, r.TargetProject)
			}
		}
	}

	return unsynced
}

// isProjectSynced checks if a project is in the sync sources.
func (app *CLI) isProjectSynced(project string) bool {
	for _, src := range app.engine.Config.SyncSources {
		for _, p := range src.Projects {
			if p == project {
				return true
			}
		}
	}
	return false
}
