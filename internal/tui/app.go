package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sthadka/jai/v7/pkg/config"
	"github.com/sthadka/jai/v7/pkg/jira"
	"github.com/sthadka/jai/v7/pkg/query"
	db "github.com/sthadka/jai/v7/pkg/store"
	synce "github.com/sthadka/jai/v7/pkg/sync"
)

// Mode represents the current UI mode.
type Mode int

const (
	ModeTable       Mode = iota
	ModeFilter           // filter input active
	ModeDetail           // detail pane open
	ModeDetailLoad       // loading detail data
	ModeFieldPicker      // field name picker modal (comma key)
	ModeFieldValue       // value input for chosen field
	ModeHelp             // help overlay
	ModeMetrics          // read-only metrics pane
)

// App is the root bubbletea model.
type App struct {
	cfg        *config.Config
	queryEng   *query.Engine
	syncEngine *synce.Engine
	database   db.Store
	jiraClient jira.JiraClient
	views      []config.ViewConfig
	activeView int
	tables     []*TableModel

	mode        Mode
	prevMode    Mode // previous mode before ModeHelp
	filterInput textinput.Model
	detail      *DetailPane

	// Field picker state (ModeFieldPicker / ModeFieldValue).
	fieldPickerInput      textinput.Model
	fieldPickerAll        []*db.FieldMapping
	fieldPickerFiltered   []*db.FieldMapping
	fieldPickerCursor     int
	fieldPickerChosen     *db.FieldMapping
	fieldValueInput       textinput.Model
	fieldValueCurrent     string
	fieldValueSugFiltered []string // DB-queried suggestions for the current input
	fieldValueSugCursor   int      // -1 = no suggestion highlighted

	width  int
	height int
	keys   KeyMap

	syncing    bool
	syncStatus string
	syncTick   time.Duration
	lastSync   time.Time

	// Read-only metrics pane (ModeMetrics).
	metrics       *MetricsPane
	metricsCancel context.CancelFunc

	err string
}

// New creates a new App model.
func New(cfg *config.Config, queryEng *query.Engine, syncEng *synce.Engine, database db.Store, jiraClient jira.JiraClient) *App {
	ti := textinput.New()
	ti.Placeholder = "filter..."
	ti.CharLimit = 100

	fpi := textinput.New()
	fpi.Placeholder = "field name..."
	fpi.CharLimit = 60

	fvi := textinput.New()
	fvi.Placeholder = "new value..."
	fvi.CharLimit = 256

	a := &App{
		cfg:                 cfg,
		queryEng:            queryEng,
		syncEngine:          syncEng,
		database:            database,
		jiraClient:          jiraClient,
		keys:                DefaultKeys(),
		filterInput:         ti,
		fieldPickerInput:    fpi,
		fieldValueInput:     fvi,
		fieldValueSugCursor: -1,
		syncTick:            15 * time.Minute,
	}

	if d, err := time.ParseDuration(cfg.Sync.Interval); err == nil {
		a.syncTick = d
	}

	a.views = cfg.Views
	if len(a.views) == 0 {
		a.views = []config.ViewConfig{
			{
				Name:  "all",
				Title: "All Issues",
				Query: "SELECT key, summary, status, priority, assignee FROM issues ORDER BY updated DESC LIMIT 500",
			},
		}
	}

	a.tables = make([]*TableModel, len(a.views))
	return a
}

// Init initializes the model and loads the first view.
func (a *App) Init() tea.Cmd {
	return tea.Batch(
		a.loadView(0),
		syncCmd(a.syncEngine, a.syncTick),
	)
}

// loadView returns a command that queries and loads data for view i.
func (a *App) loadView(i int) tea.Cmd {
	return func() tea.Msg {
		v := a.views[i]
		results, err := a.queryEng.Execute(v.Query)
		if err != nil {
			return viewLoadedMsg{index: i, err: err}
		}

		rows := make([][]string, len(results.Rows))
		for r, row := range results.Rows {
			cells := make([]string, len(row))
			for c, val := range row {
				cells[c] = fmtCell(val)
			}
			rows[r] = cells
		}

		cols := results.Columns

		// Extract group values from full result set before display-column filtering,
		// so group_by can reference a column not in the visible columns list.
		var groupVals []string
		if v.GroupBy != "" {
			for ci, c := range cols {
				if c == v.GroupBy {
					groupVals = make([]string, len(rows))
					for r, row := range rows {
						if ci < len(row) {
							groupVals[r] = row[ci]
						}
					}
					break
				}
			}
		}

		if len(v.Columns) > 0 {
			colIdx := make(map[string]int, len(cols))
			for i, c := range cols {
				colIdx[c] = i
			}
			filtCols := make([]string, 0, len(v.Columns))
			filtIdxs := make([]int, 0, len(v.Columns))
			for _, vc := range v.Columns {
				if idx, ok := colIdx[vc]; ok {
					filtCols = append(filtCols, vc)
					filtIdxs = append(filtIdxs, idx)
				}
			}
			if len(filtCols) > 0 {
				filtRows := make([][]string, len(rows))
				for r, row := range rows {
					filtRow := make([]string, len(filtIdxs))
					for j, idx := range filtIdxs {
						if idx < len(row) {
							filtRow[j] = row[idx]
						}
					}
					filtRows[r] = filtRow
				}
				cols = filtCols
				rows = filtRows
			}
		}

		return viewLoadedMsg{index: i, columns: cols, rows: rows, groupVals: groupVals}
	}
}

type viewLoadedMsg struct {
	index     int
	columns   []string
	rows      [][]string
	groupVals []string // parallel to rows; non-nil when group_by is configured
	err       error
}

// detailLoadedMsg carries the result of an async detail data load.
type detailLoadedMsg struct {
	data *DetailData
	err  error
}

// loadDetailCmd asynchronously fetches all data needed for the detail pane.
func (a *App) loadDetailCmd(issueKey string) tea.Cmd {
	return func() tea.Msg {
		issue, err := a.database.GetIssue(issueKey)
		if err != nil || issue == nil {
			return detailLoadedMsg{err: fmt.Errorf("issue %s not found", issueKey)}
		}

		projectKey := issueStr(issue, "project")
		projectName := a.database.GetProjectName(projectKey)
		chain := BuildParentChain(a.database, issue)
		comments, _ := a.database.GetComments(issueKey)
		fieldMap, _ := a.database.AllFieldMappings()

		return detailLoadedMsg{
			data: &DetailData{
				IssueKey:     issueKey,
				ProjectName:  projectName,
				Chain:        chain,
				Issue:        issue,
				Comments:     comments,
				FieldMap:     fieldMap,
				SidebarExtra: a.cfg.Detail.SidebarFields,
			},
		}
	}
}

// loadFieldMapCmd fetches field mappings for the field picker.
func (a *App) loadFieldMapCmd() tea.Cmd {
	return func() tea.Msg {
		fields, _ := a.database.AllFieldMappings()
		return fieldMapLoadedMsg{fields: fields}
	}
}

type fieldMapLoadedMsg struct {
	fields []*db.FieldMapping
}

type fieldValuesLoadedMsg struct {
	values []string
}

type fieldSavedMsg struct {
	err error
}

// loadFieldValuesCmd queries distinct existing values for a field column,
// filtered live by the user's current input text. Each keystroke fires a
// fresh DB query so there is no cap on the total number of distinct values.
func (a *App) loadFieldValuesCmd(colName, filter string) tea.Cmd {
	return func() tea.Msg {
		var (
			q    string
			args []interface{}
		)
		if filter == "" {
			q = fmt.Sprintf(
				`SELECT DISTINCT "%s" FROM issues WHERE "%s" IS NOT NULL AND "%s" != '' ORDER BY 1 LIMIT 50`,
				colName, colName, colName,
			)
		} else {
			q = fmt.Sprintf(
				`SELECT DISTINCT "%s" FROM issues WHERE "%s" LIKE ? ORDER BY 1 LIMIT 50`,
				colName, colName,
			)
			args = []interface{}{"%" + filter + "%"}
		}
		rows, err := a.database.Query(q, args...)
		if err != nil {
			return fieldValuesLoadedMsg{}
		}
		defer rows.Close()
		var vals []string
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err == nil && v != "" {
				vals = append(vals, v)
			}
		}
		return fieldValuesLoadedMsg{values: vals}
	}
}

// Update handles messages and key events.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		if a.tables[a.activeView] != nil {
			a.tables[a.activeView].SetSize(a.width, a.tableHeight())
		}
		if a.metrics != nil {
			a.metrics.SetSize(a.width, a.tableHeight())
		}
		return a, nil

	case viewLoadedMsg:
		if msg.err != nil {
			a.err = msg.err.Error()
		} else {
			a.err = ""
			t := NewTableModel(msg.columns, msg.rows)
			t.SetSize(a.width, a.tableHeight())
			if msg.groupVals != nil {
				t.SetGroupBy(0, msg.groupVals) // col 0 unused; vals drive the headers
			}
			a.tables[msg.index] = t
		}
		return a, nil

	case detailLoadedMsg:
		if msg.err != nil {
			a.err = msg.err.Error()
			a.mode = ModeTable
		} else {
			a.detail = NewDetailPane(msg.data, a.cfg.Jira.URL, a.width)
			a.mode = ModeDetail
			a.err = ""
		}
		return a, nil

	case fieldMapLoadedMsg:
		a.fieldPickerAll = msg.fields
		a.applyFieldFilter()
		return a, nil

	case fieldValuesLoadedMsg:
		a.fieldValueSugFiltered = msg.values
		return a, nil

	case fieldSavedMsg:
		if msg.err != nil {
			a.err = fmt.Sprintf("save failed: %v (queued for push)", msg.err)
		} else {
			a.err = ""
		}
		return a, nil

	case metricsLoadedMsg:
		if a.metrics != nil {
			a.metrics.loading = false
			a.metrics.err = msg.err
			a.metrics.data = msg.data
		}
		return a, nil

	case SyncTickMsg:
		a.syncing = true
		a.syncStatus = "syncing..."
		cmds = append(cmds, doSync(a.syncEngine), syncCmd(a.syncEngine, a.syncTick))

	case SyncMsg:
		a.syncing = false
		if msg.Err != nil {
			a.syncStatus = "sync error"
		} else if msg.Warn != "" {
			a.syncStatus = "synced " + time.Now().Format("15:04") + " (" + msg.Warn + ")"
		} else {
			a.syncStatus = "synced " + time.Now().Format("15:04")
		}
		a.lastSync = time.Now()
		cmds = append(cmds, a.loadView(a.activeView))

	case tea.KeyMsg:
		return a.handleKey(msg, cmds)
	}

	// Pass to active text input.
	switch a.mode {
	case ModeFilter:
		var cmd tea.Cmd
		a.filterInput, cmd = a.filterInput.Update(msg)
		if a.tables[a.activeView] != nil {
			a.tables[a.activeView].SetFilter(a.filterInput.Value())
		}
		cmds = append(cmds, cmd)

	case ModeFieldPicker:
		var cmd tea.Cmd
		a.fieldPickerInput, cmd = a.fieldPickerInput.Update(msg)
		a.applyFieldFilter()
		cmds = append(cmds, cmd)

	case ModeFieldValue:
		var cmd tea.Cmd
		a.fieldValueInput, cmd = a.fieldValueInput.Update(msg)
		cmds = append(cmds, cmd)
	}

	return a, tea.Batch(cmds...)
}

func (a *App) handleKey(msg tea.KeyMsg, cmds []tea.Cmd) (tea.Model, tea.Cmd) {
	t := a.tables[a.activeView]

	// ── Help mode ────────────────────────────────────────────────────────────
	if a.mode == ModeHelp {
		if key.Matches(msg, a.keys.Help) || key.Matches(msg, a.keys.Back) {
			a.mode = a.prevMode
		}
		return a, tea.Batch(cmds...)
	}

	// ── Toggle help from any mode ────────────────────────────────────────────
	if key.Matches(msg, a.keys.Help) {
		a.prevMode = a.mode
		a.mode = ModeHelp
		return a, tea.Batch(cmds...)
	}

	// ── Filter mode ──────────────────────────────────────────────────────────
	if a.mode == ModeFilter {
		switch {
		case key.Matches(msg, a.keys.Back):
			a.mode = ModeTable
			a.filterInput.Blur()
			if t != nil {
				t.ClearFilter()
			}
		case key.Matches(msg, a.keys.Select):
			a.mode = ModeTable
			a.filterInput.Blur()
		default:
			var cmd tea.Cmd
			a.filterInput, cmd = a.filterInput.Update(msg)
			if t != nil {
				t.SetFilter(a.filterInput.Value())
			}
			cmds = append(cmds, cmd)
		}
		return a, tea.Batch(cmds...)
	}

	// ── Detail mode ──────────────────────────────────────────────────────────
	if a.mode == ModeDetail {
		switch {
		case key.Matches(msg, a.keys.Back):
			a.mode = ModeTable
			a.detail = nil
		case key.Matches(msg, a.keys.Up):
			if a.detail != nil {
				a.detail.ScrollUp()
			}
		case key.Matches(msg, a.keys.Down):
			if a.detail != nil {
				a.detail.ScrollDown()
			}
		case key.Matches(msg, a.keys.HalfUp):
			for i := 0; i < a.tableHeight()/2; i++ {
				if a.detail != nil {
					a.detail.ScrollUp()
				}
			}
		case key.Matches(msg, a.keys.HalfDown):
			for i := 0; i < a.tableHeight()/2; i++ {
				if a.detail != nil {
					a.detail.ScrollDown()
				}
			}
		case key.Matches(msg, a.keys.Open):
			if a.detail != nil {
				cmds = append(cmds, openBrowser(a.detail.IssueKey(), a.cfg.Jira.URL))
			}
		case key.Matches(msg, a.keys.FieldPicker):
			// Open the field picker modal.
			a.fieldPickerInput.SetValue("")
			a.fieldPickerInput.Focus()
			a.fieldPickerCursor = 0
			a.mode = ModeFieldPicker
			cmds = append(cmds, a.loadFieldMapCmd())
		}
		return a, tea.Batch(cmds...)
	}

	// ── Loading detail ───────────────────────────────────────────────────────
	if a.mode == ModeDetailLoad {
		if key.Matches(msg, a.keys.Back) {
			a.mode = ModeTable
		}
		return a, tea.Batch(cmds...)
	}

	// ── Metrics pane (read-only) ───────────────────────────────────────────────
	if a.mode == ModeMetrics {
		switch {
		case key.Matches(msg, a.keys.Back):
			a.closeMetrics()
		case key.Matches(msg, a.keys.Up):
			if a.metrics != nil {
				a.metrics.ScrollUp()
			}
		case key.Matches(msg, a.keys.Down):
			if a.metrics != nil {
				a.metrics.ScrollDown()
			}
		case key.Matches(msg, a.keys.HalfUp):
			for i := 0; a.metrics != nil && i < a.tableHeight()/2; i++ {
				a.metrics.ScrollUp()
			}
		case key.Matches(msg, a.keys.HalfDown):
			for i := 0; a.metrics != nil && i < a.tableHeight()/2; i++ {
				a.metrics.ScrollDown()
			}
		case key.Matches(msg, a.keys.Refresh):
			cmds = append(cmds, a.openMetricsCmd())
		}
		return a, tea.Batch(cmds...)
	}

	// ── Field picker mode ────────────────────────────────────────────────────
	if a.mode == ModeFieldPicker {
		switch {
		case key.Matches(msg, a.keys.Back):
			a.mode = ModeDetail
			a.fieldPickerInput.Blur()
		case key.Matches(msg, a.keys.Up):
			if a.fieldPickerCursor > 0 {
				a.fieldPickerCursor--
			}
		case key.Matches(msg, a.keys.Down):
			if a.fieldPickerCursor < len(a.fieldPickerFiltered)-1 {
				a.fieldPickerCursor++
			}
		case key.Matches(msg, a.keys.Select):
			if a.fieldPickerCursor < len(a.fieldPickerFiltered) {
				chosen := a.fieldPickerFiltered[a.fieldPickerCursor]
				a.fieldPickerChosen = chosen
				a.fieldPickerInput.Blur()
				a.fieldValueCurrent = ""
				if a.detail != nil && a.detail.data != nil {
					a.fieldValueCurrent = issueStr(a.detail.data.Issue, chosen.Name)
				}
				a.fieldValueInput.SetValue("")
				a.fieldValueInput.Focus()
				a.fieldValueSugFiltered = nil
				a.fieldValueSugCursor = -1
				a.mode = ModeFieldValue
				cmds = append(cmds, a.loadFieldValuesCmd(chosen.Name, ""))
			}
		default:
			// Pass all other keys (letters, backspace, etc.) to the text input.
			var cmd tea.Cmd
			a.fieldPickerInput, cmd = a.fieldPickerInput.Update(msg)
			a.applyFieldFilter()
			cmds = append(cmds, cmd)
		}
		return a, tea.Batch(cmds...)
	}

	// ── Field value mode ─────────────────────────────────────────────────────
	if a.mode == ModeFieldValue {
		switch {
		case key.Matches(msg, a.keys.Back):
			a.mode = ModeFieldPicker
			a.fieldValueInput.Blur()
			a.fieldPickerInput.Focus()
		case key.Matches(msg, a.keys.Up):
			if a.fieldValueSugCursor > 0 {
				a.fieldValueSugCursor--
			} else if a.fieldValueSugCursor == 0 {
				a.fieldValueSugCursor = -1 // deselect: back to raw input
			}
		case key.Matches(msg, a.keys.Down):
			if a.fieldValueSugCursor < len(a.fieldValueSugFiltered)-1 {
				a.fieldValueSugCursor++
			}
		case key.Matches(msg, a.keys.Select):
			if a.fieldPickerChosen != nil && a.detail != nil {
				newVal := a.fieldValueInput.Value()
				if a.fieldValueSugCursor >= 0 && a.fieldValueSugCursor < len(a.fieldValueSugFiltered) {
					newVal = a.fieldValueSugFiltered[a.fieldValueSugCursor]
				}
				issueKey := a.detail.IssueKey()
				fieldID := a.fieldPickerChosen.JiraID
				cmds = append(cmds, a.saveFieldCmd(issueKey, fieldID, newVal))
			}
			a.fieldValueInput.Blur()
			a.mode = ModeDetail
		default:
			// Pass all other keys to the text input; typing resets suggestion cursor.
			var cmd tea.Cmd
			a.fieldValueInput, cmd = a.fieldValueInput.Update(msg)
			a.fieldValueSugCursor = -1
			if a.fieldPickerChosen != nil {
				cmds = append(cmds, a.loadFieldValuesCmd(a.fieldPickerChosen.Name, a.fieldValueInput.Value()))
			}
			cmds = append(cmds, cmd)
		}
		return a, tea.Batch(cmds...)
	}

	// ── Normal table mode ────────────────────────────────────────────────────
	switch {
	case key.Matches(msg, a.keys.Quit):
		return a, tea.Quit

	case key.Matches(msg, a.keys.Up):
		if t != nil {
			t.MoveUp(1)
		}
	case key.Matches(msg, a.keys.Down):
		if t != nil {
			t.MoveDown(1)
		}
	case key.Matches(msg, a.keys.HalfUp):
		if t != nil {
			t.MoveUp(a.tableHeight() / 2)
		}
	case key.Matches(msg, a.keys.HalfDown):
		if t != nil {
			t.MoveDown(a.tableHeight() / 2)
		}
	case key.Matches(msg, a.keys.PageUp):
		if t != nil {
			t.MoveUp(a.tableHeight())
		}
	case key.Matches(msg, a.keys.PageDown):
		if t != nil {
			t.MoveDown(a.tableHeight())
		}
	case key.Matches(msg, a.keys.GoTop):
		if t != nil {
			t.GoTop()
		}
	case key.Matches(msg, a.keys.GoBottom):
		if t != nil {
			t.GoBottom()
		}

	case key.Matches(msg, a.keys.TabNext):
		a.switchView((a.activeView + 1) % len(a.views))
		cmds = append(cmds, a.loadViewIfNeeded(a.activeView))

	case key.Matches(msg, a.keys.TabPrev):
		a.switchView((a.activeView - 1 + len(a.views)) % len(a.views))
		cmds = append(cmds, a.loadViewIfNeeded(a.activeView))

	case key.Matches(msg, a.keys.Tab1):
		a.switchAndLoad(0)
	case key.Matches(msg, a.keys.Tab2):
		a.switchAndLoad(1)
	case key.Matches(msg, a.keys.Tab3):
		a.switchAndLoad(2)
	case key.Matches(msg, a.keys.Tab4):
		a.switchAndLoad(3)
	case key.Matches(msg, a.keys.Tab5):
		a.switchAndLoad(4)

	case key.Matches(msg, a.keys.Filter):
		a.mode = ModeFilter
		a.filterInput.SetValue("")
		a.filterInput.Focus()

	case key.Matches(msg, a.keys.Back):
		if t != nil && t.FilterText() != "" {
			t.ClearFilter()
		}

	case key.Matches(msg, a.keys.Sort):
		if t != nil && len(t.columns) > 0 {
			next := (t.sortCol + 1) % len(t.columns)
			t.SortByColumn(next)
		}

	case key.Matches(msg, a.keys.Select):
		if t != nil {
			row := t.Selected()
			if row != nil {
				issueKey := ""
				for i, col := range t.columns {
					if col == "key" && i < len(row) {
						issueKey = row[i]
					}
				}
				if issueKey != "" {
					a.mode = ModeDetailLoad
					cmds = append(cmds, a.loadDetailCmd(issueKey))
				}
			}
		}

	case key.Matches(msg, a.keys.Refresh):
		cmds = append(cmds, a.loadView(a.activeView))

	case key.Matches(msg, a.keys.Metrics):
		cmds = append(cmds, a.openMetricsCmd())

	case key.Matches(msg, a.keys.Open):
		if t != nil {
			row := t.Selected()
			if row != nil {
				for i, col := range t.columns {
					if col == "key" && i < len(row) {
						cmds = append(cmds, openBrowser(row[i], a.cfg.Jira.URL))
					}
				}
			}
		}
	}

	return a, tea.Batch(cmds...)
}

// openMetricsCmd enters the read-only metrics pane and returns a command that
// computes results off the Update loop. Any in-flight computation is cancelled
// first so a refresh never races a stale result. as_of is taken at compute time
// inside the command so open-interval ages advance on every refresh.
func (a *App) openMetricsCmd() tea.Cmd {
	if a.metricsCancel != nil {
		a.metricsCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), metricsComputeTimeout)
	a.metricsCancel = cancel
	a.mode = ModeMetrics
	a.metrics = NewMetricsPane(a.width, a.tableHeight())
	a.err = ""
	return a.loadMetricsCmd(ctx)
}

// closeMetrics cancels any in-flight computation and returns to the table.
func (a *App) closeMetrics() {
	if a.metricsCancel != nil {
		a.metricsCancel()
		a.metricsCancel = nil
	}
	a.metrics = nil
	a.mode = ModeTable
}

func (a *App) switchView(i int) {
	if i < 0 || i >= len(a.views) {
		return
	}
	a.activeView = i
}

func (a *App) switchAndLoad(i int) {
	if i < 0 || i >= len(a.views) {
		return
	}
	a.activeView = i
}

func (a *App) loadViewIfNeeded(i int) tea.Cmd {
	if a.tables[i] == nil {
		return a.loadView(i)
	}
	return nil
}

// applyFieldFilter filters a.fieldPickerAll by the current input text.
func (a *App) applyFieldFilter() {
	filter := strings.ToLower(a.fieldPickerInput.Value())
	if filter == "" {
		a.fieldPickerFiltered = a.fieldPickerAll
		return
	}
	var out []*db.FieldMapping
	for _, f := range a.fieldPickerAll {
		if strings.Contains(strings.ToLower(f.Name), filter) ||
			strings.Contains(strings.ToLower(f.JiraName), filter) {
			out = append(out, f)
		}
	}
	a.fieldPickerFiltered = out
	if a.fieldPickerCursor >= len(out) {
		a.fieldPickerCursor = 0
	}
}

// tableHeight returns the usable table height.
func (a *App) tableHeight() int {
	reserved := 3
	h := a.height - reserved
	if h < 5 {
		h = 5
	}
	return h
}

// View renders the entire TUI.
func (a *App) View() string {
	if a.width == 0 {
		return "Loading..."
	}

	var sb strings.Builder

	// Tab bar.
	sb.WriteString(a.renderTabBar())
	sb.WriteString("\n")

	// Main content.
	if a.mode == ModeHelp {
		sb.WriteString(a.renderHelp())
		sb.WriteString(a.renderStatusBar())
		return sb.String()
	}

	if a.mode == ModeMetrics {
		if a.metrics != nil {
			sb.WriteString(a.metrics.Render(a.width, a.tableHeight()))
		} else {
			sb.WriteString("Computing metrics…")
		}
		sb.WriteString("\n")
		sb.WriteString(a.renderStatusBar())
		return sb.String()
	}

	if a.err != "" {
		errStyle := lipgloss.NewStyle().Foreground(colorBlocked)
		sb.WriteString(errStyle.Render("Error: " + a.err))
		sb.WriteString("\n")
	} else if a.mode == ModeDetailLoad {
		sb.WriteString(lipgloss.NewStyle().Foreground(colorTab).Render("Loading..."))
		sb.WriteString("\n")
	} else if (a.mode == ModeDetail || a.mode == ModeFieldPicker || a.mode == ModeFieldValue) && a.detail != nil {
		detailContent := a.detail.Render(a.width, a.tableHeight())
		sb.WriteString(detailContent)
		switch a.mode {
		case ModeFieldPicker:
			sb.WriteString("\n" + a.renderFieldPickerModal())
		case ModeFieldValue:
			sb.WriteString("\n" + a.renderFieldValueModal())
		}
	} else {
		t := a.tables[a.activeView]
		if t == nil {
			sb.WriteString("Loading view...\n")
		} else {
			sb.WriteString(t.Render(a.tableHeight()))
		}
	}

	// Status bar.
	sb.WriteString(a.renderStatusBar())

	return sb.String()
}

func (a *App) renderTabBar() string {
	var tabs []string
	for i, v := range a.views {
		label := v.Title
		if label == "" {
			label = v.Name
		}
		if i < 9 {
			label = fmt.Sprintf("%d:%s", i+1, label)
		}
		if i == a.activeView {
			s := lipgloss.NewStyle().Foreground(colorActiveTab).Bold(true).
				Underline(true).Render(label)
			tabs = append(tabs, s)
		} else {
			s := lipgloss.NewStyle().Foreground(colorTab).Render(label)
			tabs = append(tabs, s)
		}
	}
	return strings.Join(tabs, "  ")
}

// renderContextualHints returns mode-specific keybinding hints for the status bar.
func (a *App) renderContextualHints() string {
	switch a.mode {
	case ModeTable:
		return "/ filter  s sort  enter detail  m metrics  ? help  q quit"
	case ModeDetail:
		return "esc back  o open  , edit  ? help"
	case ModeFilter:
		return "enter apply  esc cancel"
	case ModeFieldPicker:
		return "type filter  ↑↓ select  enter choose  esc back"
	case ModeFieldValue:
		return "type value  ↑↓ suggestion  enter save  esc back"
	case ModeHelp:
		return "? or esc to close"
	case ModeMetrics:
		return "r refresh  j/k scroll  esc back"
	default:
		return "? help  q quit"
	}
}

func (a *App) renderStatusBar() string {
	var parts []string

	t := a.tables[a.activeView]
	if t != nil && (a.mode == ModeTable || a.mode == ModeFilter) {
		count := fmt.Sprintf("%d rows", t.RowCount())
		if t.FilterText() != "" {
			count += fmt.Sprintf(" (filtered: %q)", t.FilterText())
		}
		parts = append(parts, count)
	}

	if a.mode == ModeFilter {
		filterBar := "Filter: " + a.filterInput.View()
		parts = append([]string{filterBar}, parts...)
	}

	if a.syncing {
		parts = append(parts, lipgloss.NewStyle().Foreground(colorSync).Render("⟳ syncing"))
	} else if a.syncStatus != "" {
		parts = append(parts, lipgloss.NewStyle().Foreground(colorTab).Render(a.syncStatus))
	}

	parts = append(parts, a.renderContextualHints())

	return lipgloss.NewStyle().Foreground(colorStatusBar).Render(strings.Join(parts, "  |  "))
}

// renderFieldPickerModal renders the field picker modal overlay.
func (a *App) renderFieldPickerModal() string {
	w := 50
	if w > a.width-4 {
		w = a.width - 4
	}
	maxVisible := 8

	borderStyle := lipgloss.NewStyle().Foreground(colorHeader)
	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(colorActiveTab)
	selectedStyle := lipgloss.NewStyle().Background(colorSelected).Foreground(colorActiveTab)
	normalStyle := lipgloss.NewStyle().Foreground(colorTab)

	var sb strings.Builder
	inner := w - 4

	line := func(content string) {
		sb.WriteString(borderStyle.Render("│") + " " + content + " " + borderStyle.Render("│") + "\n")
	}
	hline := func(l, r string) {
		sb.WriteString(borderStyle.Render(l+strings.Repeat("─", w-2)+r) + "\n")
	}

	hline("╭", "╮")
	line(titleStyle.Render(fmt.Sprintf("%-*s", inner, "Edit field  "+a.detail.IssueKey())))
	line(lipgloss.NewStyle().Foreground(colorStatusBar).Render(strings.Repeat("─", inner)))
	line(a.fieldPickerInput.View())

	// Visible window of filtered results.
	start := 0
	if a.fieldPickerCursor >= maxVisible {
		start = a.fieldPickerCursor - maxVisible + 1
	}
	end := start + maxVisible
	if end > len(a.fieldPickerFiltered) {
		end = len(a.fieldPickerFiltered)
	}

	for i := start; i < end; i++ {
		f := a.fieldPickerFiltered[i]
		label := fmt.Sprintf("%-*s", inner, f.JiraName+" ("+f.Name+")")
		if len(label) > inner {
			label = label[:inner]
		}
		if i == a.fieldPickerCursor {
			line(selectedStyle.Render(label))
		} else {
			line(normalStyle.Render(label))
		}
	}
	if len(a.fieldPickerFiltered) == 0 {
		line(normalStyle.Render(fmt.Sprintf("%-*s", inner, "(no matches)")))
	}

	hline("╰", "╯")
	return sb.String()
}

// renderFieldValueModal renders the value input modal overlay.
func (a *App) renderFieldValueModal() string {
	if a.fieldPickerChosen == nil {
		return ""
	}
	w := 52
	if w > a.width-4 {
		w = a.width - 4
	}

	borderStyle := lipgloss.NewStyle().Foreground(colorHeader)
	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(colorActiveTab)
	labelStyle := lipgloss.NewStyle().Foreground(colorTab)
	selectedStyle := lipgloss.NewStyle().Background(colorSelected).Foreground(colorActiveTab)
	normalStyle := lipgloss.NewStyle().Foreground(colorTab)

	var sb strings.Builder
	inner := w - 4

	line := func(content string) {
		sb.WriteString(borderStyle.Render("│") + " " + content + " " + borderStyle.Render("│") + "\n")
	}
	hline := func(l, r string) {
		sb.WriteString(borderStyle.Render(l+strings.Repeat("─", w-2)+r) + "\n")
	}

	field := a.fieldPickerChosen
	hline("╭", "╮")
	line(titleStyle.Render(fmt.Sprintf("%-*s", inner, "Edit: "+field.JiraName)))
	line(lipgloss.NewStyle().Foreground(colorStatusBar).Render(strings.Repeat("─", inner)))

	cur := a.fieldValueCurrent
	if cur == "" {
		cur = "(empty)"
	}
	line(labelStyle.Render(fmt.Sprintf("%-*s", inner, "Current: "+cur)))
	line("")
	line(labelStyle.Render(fmt.Sprintf("%-*s", inner, "New value:")))
	line(a.fieldValueInput.View())

	// Suggestion dropdown.
	if len(a.fieldValueSugFiltered) > 0 {
		line(lipgloss.NewStyle().Foreground(colorStatusBar).Render(strings.Repeat("─", inner)))
		maxVisible := 6
		start := 0
		if a.fieldValueSugCursor >= maxVisible {
			start = a.fieldValueSugCursor - maxVisible + 1
		}
		end := start + maxVisible
		if end > len(a.fieldValueSugFiltered) {
			end = len(a.fieldValueSugFiltered)
		}
		for i := start; i < end; i++ {
			v := a.fieldValueSugFiltered[i]
			label := fmt.Sprintf("%-*s", inner, v)
			if len(label) > inner {
				label = label[:inner]
			}
			if i == a.fieldValueSugCursor {
				line(selectedStyle.Render(label))
			} else {
				line(normalStyle.Render(label))
			}
		}
	}

	hline("╰", "╯")
	return sb.String()
}

func fmtCell(v interface{}) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case []byte:
		return string(t)
	case string:
		return t
	default:
		return fmt.Sprintf("%v", t)
	}
}

// marshalSetPayload builds the JSON payload for a set_field pending change.
func marshalSetPayload(fieldID string, value interface{}) string {
	payload := map[string]interface{}{"field": fieldID, "value": value}
	b, _ := json.Marshal(payload)
	return string(b)
}

func (a *App) saveFieldCmd(issueKey, fieldID, value string) tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()
		// Rich-text fields (description, environment, textarea customs) must be
		// sent as ADF documents, not raw strings.
		var payloadVal interface{} = value
		if jira.IsADFField(fieldID, "") {
			payloadVal = jira.MarkdownToADF(value)
		}
		if err := a.jiraClient.UpdateField(ctx, issueKey, fieldID, payloadVal); err != nil {
			payload := marshalSetPayload(fieldID, payloadVal)
			_ = a.database.InsertPendingChange(issueKey, "set_field", payload)
			return fieldSavedMsg{err: err}
		}
		return fieldSavedMsg{}
	}
}
