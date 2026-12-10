package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/sthadka/jai/v7/pkg/output"
	db "github.com/sthadka/jai/v7/pkg/store"
)

var (
	fieldsFilter  string
	fieldsStats   bool
	fieldsProject string
	fieldsSearch  string
	fieldsSuggest string
)

// handleFieldsSearch performs a LIKE search on field_map.name and field_map.jira_name.
func (app *CLI) handleFieldsSearch(keyword string) error {
	sql := `SELECT name, jira_id, jira_name, type, is_custom, searchable, is_column
			FROM field_map
			WHERE name LIKE ? OR jira_name LIKE ?
			ORDER BY is_column DESC, name ASC`
	pattern := "%" + keyword + "%"
	rows, err := app.engine.Store.Query(sql, pattern, pattern)
	if err != nil {
		if app.jsonOut {
			fmt.Println(string(output.Err("QueryError", err.Error())))
			return nil
		}
		return err
	}
	defer rows.Close()

	var mappings []db.FieldMapping
	for rows.Next() {
		var m db.FieldMapping
		if err := rows.Scan(&m.Name, &m.JiraID, &m.JiraName, &m.Type, &m.IsCustom, &m.Searchable, &m.IsColumn); err != nil {
			continue
		}
		mappings = append(mappings, m)
	}

	if app.jsonOut {
		fields := make([]map[string]interface{}, len(mappings))
		for i, m := range mappings {
			fields[i] = map[string]interface{}{
				"name":       m.Name,
				"jira_id":    m.JiraID,
				"jira_name":  m.JiraName,
				"type":       m.Type,
				"is_custom":  m.IsCustom,
				"searchable": m.Searchable,
			}
		}
		fmt.Println(string(output.OK(map[string]interface{}{
			"fields": fields,
			"count":  len(fields),
		})))
		return nil
	}

	cols := []string{"name", "jira_name", "jira_id", "type", "fts"}
	rows2 := make([][]interface{}, len(mappings))
	for i, m := range mappings {
		fts := ""
		if m.Searchable {
			fts = "*"
		}
		rows2[i] = []interface{}{m.Name, m.JiraName, m.JiraID, m.Type, fts}
	}

	switch app.format {
	case "json":
		fields := make([]map[string]interface{}, len(mappings))
		for i, m := range mappings {
			fields[i] = map[string]interface{}{
				"name":       m.Name,
				"jira_id":    m.JiraID,
				"jira_name":  m.JiraName,
				"type":       m.Type,
				"is_custom":  m.IsCustom,
				"searchable": m.Searchable,
			}
		}
		fmt.Println(string(output.OK(map[string]interface{}{
			"fields": fields,
			"count":  len(fields),
		})))
	case "csv":
		fmt.Print(output.CSV(cols, rows2))
	case "tsv":
		fmt.Print(output.TSV(cols, rows2))
	case "markdown":
		fmt.Print(output.Markdown(cols, rows2))
	default:
		fmt.Print(output.Table(cols, rows2))
	}

	return nil
}

// handleFieldsSuggest shows which custom fields have non-null values for a given issue key.
func (app *CLI) handleFieldsSuggest(key string) error {
	// Get all custom column fields from field_map.
	sql := `SELECT name, jira_name, type FROM field_map WHERE is_column = 1 AND is_custom = 1`
	rows, err := app.engine.Store.Query(sql)
	if err != nil {
		if app.jsonOut {
			fmt.Println(string(output.Err("QueryError", err.Error())))
			return nil
		}
		return err
	}
	defer rows.Close()

	type customField struct {
		Name     string
		JiraName string
		Type     string
	}
	var customFields []customField
	for rows.Next() {
		var cf customField
		if err := rows.Scan(&cf.Name, &cf.JiraName, &cf.Type); err != nil {
			continue
		}
		customFields = append(customFields, cf)
	}
	rows.Close()

	// Fetch all custom column values for this issue in a single SELECT.
	var populated []map[string]interface{}
	if len(customFields) > 0 {
		quotedCols := make([]string, len(customFields))
		for i, cf := range customFields {
			quotedCols[i] = `"` + cf.Name + `"`
		}
		singleSQL := fmt.Sprintf(`SELECT %s FROM issues WHERE key = ? LIMIT 1`, strings.Join(quotedCols, ", "))
		checkRows, err := app.engine.Store.ReadDB().Query(singleSQL, key)
		if err == nil {
			if checkRows.Next() {
				vals := make([]interface{}, len(customFields))
				ptrs := make([]interface{}, len(customFields))
				for i := range vals {
					ptrs[i] = &vals[i]
				}
				if checkRows.Scan(ptrs...) == nil {
					for i, cf := range customFields {
						if vals[i] == nil {
							continue
						}
						if s, ok := vals[i].(string); ok && s == "" {
							continue
						}
						if b, ok := vals[i].([]byte); ok && len(b) == 0 {
							continue
						}
						populated = append(populated, map[string]interface{}{
							"name":      cf.Name,
							"jira_name": cf.JiraName,
							"type":      cf.Type,
						})
					}
				}
			}
			checkRows.Close()
		}
	}

	if app.jsonOut {
		fmt.Println(string(output.OK(map[string]interface{}{
			"issue":  key,
			"fields": populated,
			"count":  len(populated),
		})))
		return nil
	}

	cols := []string{"name", "jira_name", "type"}
	rows2 := make([][]interface{}, len(populated))
	for i, f := range populated {
		rows2[i] = []interface{}{f["name"], f["jira_name"], f["type"]}
	}

	switch app.format {
	case "json":
		fmt.Println(string(output.OK(map[string]interface{}{
			"issue":  key,
			"fields": populated,
			"count":  len(populated),
		})))
	case "csv":
		fmt.Print(output.CSV(cols, rows2))
	case "tsv":
		fmt.Print(output.TSV(cols, rows2))
	case "markdown":
		fmt.Print(output.Markdown(cols, rows2))
	default:
		fmt.Print(output.Table(cols, rows2))
	}

	return nil
}

var fieldsCmd = &cobra.Command{
	Use:   "fields",
	Short: "List available fields and their Jira mappings",
	RunE: func(cmd *cobra.Command, args []string) error {

		app := cliFrom(cmd)
		// Handle --suggest flag.
		if fieldsSuggest != "" {
			return app.handleFieldsSuggest(fieldsSuggest)
		}

		// Handle --search flag.
		if fieldsSearch != "" {
			return app.handleFieldsSearch(fieldsSearch)
		}

		mappings, err := app.engine.Store.AllFieldMappings()
		if err != nil {
			if app.jsonOut {
				fmt.Println(string(output.Err("QueryError", err.Error())))
				return nil
			}
			return err
		}

		// Apply filter.
		if fieldsFilter != "" {
			filter := strings.ToLower(fieldsFilter)
			var filtered = mappings[:0]
			for _, m := range mappings {
				if strings.Contains(strings.ToLower(m.Name), filter) ||
					strings.Contains(strings.ToLower(m.JiraName), filter) {
					filtered = append(filtered, m)
				}
			}
			mappings = filtered
		}

		// Optionally gather population stats.
		var stats map[string]*db.FieldStats
		if fieldsStats {
			var colNames []string
			for _, m := range mappings {
				if m.IsColumn {
					colNames = append(colNames, m.Name)
				}
			}
			stats, _ = app.engine.Store.FieldPopulationStats(colNames, fieldsProject)
		}

		if app.jsonOut {
			fields := make([]map[string]interface{}, len(mappings))
			for i, m := range mappings {
				f := map[string]interface{}{
					"name":       m.Name,
					"jira_id":    m.JiraID,
					"jira_name":  m.JiraName,
					"type":       m.Type,
					"is_custom":  m.IsCustom,
					"searchable": m.Searchable,
				}
				if s, ok := stats[m.Name]; ok {
					f["populated"] = s.NonNull
					f["total"] = s.Total
					if s.Sample != "" {
						f["sample"] = s.Sample
					}
				}
				fields[i] = f
			}
			fmt.Println(string(output.OK(map[string]interface{}{
				"fields": fields,
				"count":  len(fields),
			})))
			return nil
		}

		// Human output.
		cols := []string{"name", "jira_name", "jira_id", "type", "fts"}
		if fieldsStats {
			cols = append(cols, "populated")
		}
		rows := make([][]interface{}, len(mappings))
		for i, m := range mappings {
			fts := ""
			if m.Searchable {
				fts = "*"
			}
			row := []interface{}{m.Name, m.JiraName, m.JiraID, m.Type, fts}
			if fieldsStats {
				if s, ok := stats[m.Name]; ok {
					pct := 0.0
					if s.Total > 0 {
						pct = float64(s.NonNull) / float64(s.Total) * 100
					}
					row = append(row, fmt.Sprintf("%d/%d (%.1f%%)", s.NonNull, s.Total, pct))
				} else {
					row = append(row, "N/A")
				}
			}
			rows[i] = row
		}

		// Use --format flag (--json already handled above).
		switch app.format {
		case "json":
			// Already handled above with the full JSON envelope.
			fields := make([]map[string]interface{}, len(mappings))
			for i, m := range mappings {
				f := map[string]interface{}{
					"name":       m.Name,
					"jira_id":    m.JiraID,
					"jira_name":  m.JiraName,
					"type":       m.Type,
					"is_custom":  m.IsCustom,
					"searchable": m.Searchable,
				}
				if s, ok := stats[m.Name]; ok {
					f["populated"] = s.NonNull
					f["total"] = s.Total
					if s.Sample != "" {
						f["sample"] = s.Sample
					}
				}
				fields[i] = f
			}
			fmt.Println(string(output.OK(map[string]interface{}{
				"fields": fields,
				"count":  len(fields),
			})))
		case "csv":
			fmt.Print(output.CSV(cols, rows))
		case "tsv":
			fmt.Print(output.TSV(cols, rows))
		case "markdown":
			fmt.Print(output.Markdown(cols, rows))
		default: // "table"
			fmt.Print(output.Table(cols, rows))
		}

		return nil
	},
}

// fieldsPromoteCmd promotes a JSON-stored custom field to a typed column so it can
// be sorted/filtered as efficiently as a core field, with identical query results.
var fieldsPromoteCmd = &cobra.Command{
	Use:   "promote <field>",
	Short: "Promote a JSON-stored custom field to a typed, queryable column",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		app := cliFrom(cmd)
		target := strings.ToLower(args[0])
		mappings, err := app.engine.Store.AllFieldMappings()
		if err != nil {
			return err
		}
		var m *db.FieldMapping
		for _, fm := range mappings {
			if strings.ToLower(fm.Name) == target ||
				strings.ToLower(fm.JiraID) == target ||
				strings.ToLower(fm.JiraName) == target {
				m = fm
				break
			}
		}
		if m == nil {
			return fmt.Errorf("unknown field %q", args[0])
		}
		if m.IsColumn {
			if app.jsonOut {
				fmt.Println(string(output.OK(map[string]interface{}{"field": m.Name, "already_column": true})))
				return nil
			}
			fmt.Printf("%s is already a column\n", m.Name)
			return nil
		}
		if err := app.engine.Store.PromoteField(m.JiraID, m.Name, sqliteColumnType(m.Type)); err != nil {
			return err
		}
		if app.jsonOut {
			fmt.Println(string(output.OK(map[string]interface{}{"field": m.Name, "promoted": true})))
			return nil
		}
		fmt.Printf("Promoted %s (%s) to a typed column\n", m.Name, m.JiraID)
		return nil
	},
}

// sqliteColumnType maps a field_map type to the SQLite column type for a promoted
// column (mirrors the sync package's type mapping for custom fields).
func sqliteColumnType(t string) string {
	switch strings.ToLower(t) {
	case "number":
		return "REAL"
	case "date", "datetime":
		return "DATETIME"
	default:
		return "TEXT"
	}
}

func init() {
	fieldsCmd.Flags().StringVar(&fieldsFilter, "filter", "", "filter by name pattern")
	fieldsCmd.Flags().BoolVar(&fieldsStats, "stats", false, "show population counts per field")
	fieldsCmd.Flags().StringVar(&fieldsProject, "project", "", "scope --stats to a specific project")
	fieldsCmd.Flags().StringVar(&fieldsSearch, "search", "", "LIKE match on field name or jira_name")
	fieldsCmd.Flags().StringVar(&fieldsSuggest, "suggest", "", "given issue key, show custom fields with non-null values")
	fieldsCmd.AddCommand(fieldsPromoteCmd)
	rootCmd.AddCommand(fieldsCmd)
}
