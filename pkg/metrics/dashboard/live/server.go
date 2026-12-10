package live

import (
	"container/list"
	"embed"
	"encoding/json"
	"fmt"
	"github.com/sthadka/jai/v8/pkg/jql"
	"github.com/sthadka/jai/v8/pkg/metrics/dashboard/specs"
	"io/fs"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// assets holds the single-page app and the VENDORED Apache ECharts runtime plus
// the IBM Plex Sans webfont. They are embedded (go:embed) and served by this
// server — NOT loaded from any CDN. The served index.html references only
// /assets/* (echarts.min.js, the font under /assets/fonts/, and inline styles).
//
//go:embed assets/index.html assets/echarts.min.js assets/fonts/*
var assets embed.FS

// Server is the live dashboard HTTP server. It is localhost-only and read-only:
// every data request goes through the whitelisted /q template.
type Server struct {
	engine     *Engine
	whitelist  *Whitelist
	projects   []string
	generation any
	mux        *http.ServeMux
	// specDirs are the runtime custom-spec directories (lowest->highest precedence),
	// re-read on every /dashboards request so custom specs appear without a rebuild.
	specDirs []string
	// caps names the satisfied server capabilities (e.g. blocker_link_types) used to
	// resolve config-dependent panels to explicit unavailable cards.
	caps map[string]bool
	// deliveredGenuine records whether the delivered cohort is restricted to the
	// configured genuine-delivery resolutions (done_resolutions set). When false
	// the cohort covers all resolved issues and /meta labels it with the CLI's
	// "includes non-delivery resolutions" caveat. Initialized from engine when
	// non-nil (defaulting to true for engine-less tests); can be overridden via
	// SetDeliveredGenuine.
	deliveredGenuine bool
	// jiraBaseURL is the Jira site root (trailing slash trimmed) used by the SPA to
	// build /browse/<key> links for drill-through issue lists. Empty = no links.
	jiraBaseURL string
	// csrfToken is a same-origin token minted at startup, emitted to the page via
	// /meta and required on POST /explore/* (X-Jai-CSRF header) so a cross-site
	// page cannot drive the free-form SQL endpoint.
	csrfToken string
	// jqlFields caches the JQL field map built from jai.field_map. It is rebuilt
	// lazily on first use and on every /meta refresh so a resync is picked up
	// without a restart. Guarded by mu.
	jqlFields jql.FieldMap
	// qCache caches /q JSON responses keyed by (activeGeneration, QueryParams)
	// with bounded LRU eviction so repeat dashboard loads return in <1ms.
	qCache *queryLRUCache
	// genCheckedAt tracks the last time active generation was probed on /q.
	genCheckedAt time.Time
	// mu guards the live-refreshed projects/generation metadata (updated on /meta
	// so a rebuild is honored without a restart).
	mu sync.RWMutex
}

const (
	queryCacheMaxEntries = 256
	genRefreshTTL        = time.Second
)

type queryCacheKey struct {
	gen    string
	params QueryParams
}

type queryCacheEntry struct {
	key  queryCacheKey
	sql  string
	rows []map[string]any
}

type queryLRUCache struct {
	mu      sync.Mutex
	maxSize int
	order   *list.List
	items   map[queryCacheKey]*list.Element
}

func newQueryLRUCache(maxSize int) *queryLRUCache {
	return &queryLRUCache{
		maxSize: maxSize,
		order:   list.New(),
		items:   make(map[queryCacheKey]*list.Element, maxSize),
	}
}

func (c *queryLRUCache) Get(key queryCacheKey) (string, []map[string]any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return "", nil, false
	}
	c.order.MoveToFront(el)
	ent := el.Value.(*queryCacheEntry)
	return ent.sql, ent.rows, true
}

func (c *queryLRUCache) Put(key queryCacheKey, sql string, rows []map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		ent := el.Value.(*queryCacheEntry)
		ent.sql = sql
		ent.rows = rows
		c.order.MoveToFront(el)
		return
	}
	el := c.order.PushFront(&queryCacheEntry{key: key, sql: sql, rows: rows})
	c.items[key] = el
	if c.order.Len() > c.maxSize {
		back := c.order.Back()
		if back != nil {
			c.order.Remove(back)
			delete(c.items, back.Value.(*queryCacheEntry).key)
		}
	}
}

// NewServer wires routes over the given engine and active-generation metadata.
func NewServer(engine *Engine, projects []string, generation any) *Server {
	deliveredGenuine := true
	if engine != nil {
		deliveredGenuine = engine.DoneResolutionsConfigured()
	}
	s := &Server{
		engine:           engine,
		whitelist:        NewWhitelist(projects),
		projects:         projects,
		generation:       generation,
		mux:              http.NewServeMux(),
		specDirs:         specs.DefaultDirs(),
		caps:             map[string]bool{},
		deliveredGenuine: deliveredGenuine,
		csrfToken:        newCSRFToken(),
		qCache:           newQueryLRUCache(queryCacheMaxEntries),
	}
	s.routes()
	return s
}

// SetDashboards overrides the capability set and the custom-spec directories
// (lowest->highest precedence). Called by the CLI with policy-derived capabilities
// and the resolved runtime dirs; tests may use it to point at a fixture dir.
func (s *Server) SetDashboards(caps map[string]bool, dirs []string) {
	if caps != nil {
		s.caps = caps
	}
	if dirs != nil {
		s.specDirs = dirs
	}
}

// SetJiraBaseURL sets the Jira site root used for drill-through issue links.
func (s *Server) SetJiraBaseURL(u string) { s.jiraBaseURL = u }

// SetDeliveredGenuine records whether the delivered cohort is restricted to the
// configured genuine-delivery resolutions. When false, /meta labels the cohort
// with the "includes non-delivery resolutions" caveat (the same wording the CLI
// metrics output uses) so panels and dropdowns stay honest about the fallback.
func (s *Server) SetDeliveredGenuine(v bool) { s.deliveredGenuine = v }

// Handler exposes the route mux (for tests and embedding).
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() {
	sub, _ := fs.Sub(assets, "assets")
	s.mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.FS(sub))))
	s.mux.HandleFunc("/", s.handleIndex)
	s.mux.HandleFunc("/meta", s.handleMeta)
	s.mux.HandleFunc("/q", s.handleQuery)
	s.mux.HandleFunc("/dashboards", s.handleDashboards)
	s.mux.HandleFunc("/issues", s.handleIssues)
	s.mux.HandleFunc("/explore/sql", s.handleExploreSQL)
	s.mux.HandleFunc("/explore/jql", s.handleExploreJQL)
	s.mux.HandleFunc("/explore/panel", s.handleExplorePanel)
}

// handleDashboards serves the embedded default dashboards merged with custom specs
// from the runtime dirs (project-local overrides user, which overrides embedded).
// Loaded fresh per request so a newly-dropped spec appears on reload without a
// rebuild. Config-dependent panels are resolved to explicit unavailable cards.
func (s *Server) handleDashboards(w http.ResponseWriter, r *http.Request) {
	dbs, err := specs.Load(s.specDirs...)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dashboards": specs.ResolveAvailability(dbs, s.caps),
	})
}

// ListenAndServe binds 127.0.0.1 on the given port (0 => ephemeral), returns the
// chosen URL, and serves in a goroutine. The caller opens the browser at the URL.
func (s *Server) ListenAndServe(port int) (string, *http.Server, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return "", nil, err
	}
	httpSrv := &http.Server{
		Handler:           s.mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      defaultQueryTimeout + 10*time.Second,
		IdleTimeout:       60 * time.Second,
	}
	url := fmt.Sprintf("http://%s/", ln.Addr().String())
	go func() { _ = httpSrv.Serve(ln) }()
	return url, httpSrv, nil
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := assets.ReadFile("assets/index.html")
	if err != nil {
		http.Error(w, "index unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

// handleMeta serves the control-bar vocabulary: the active generation's projects
// plus the measure/dimension/grain/cohort whitelists, so the SPA builds its
// dropdowns from the same source of truth that validates /q requests.
func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	// Re-read the live generation + project set so a `metrics rebuild` that
	// published a new generation (and deleted the obsolete one) is reflected
	// without a server restart; also refresh the /q project whitelist to match.
	// Data queries already re-bind `g` per call (see Engine.Query).
	if projects, err := FetchProjects(s.engine); err == nil {
		s.whitelist.SetProjects(projects)
		s.mu.Lock()
		s.projects = projects
		s.mu.Unlock()
	}
	if gen, err := FetchGeneration(s.engine); err == nil && gen != nil {
		s.mu.Lock()
		s.generation = gen
		s.genCheckedAt = time.Now()
		s.mu.Unlock()
	}
	// Rebuild the JQL field map so a resync that added fields is picked up live.
	s.refreshFieldMap()
	s.mu.RLock()
	projects := append([]string(nil), s.projects...)
	gen := s.generation
	s.mu.RUnlock()
	sort.Strings(projects)
	// Tell the SPA whether priority slices/segments arrive in Jira rank order
	// (priorities table populated). On a pre-first-sync DB the rank subquery
	// yields NULL and /q falls back to count order, so the SPA must not keep
	// row order either. Best-effort: any error degrades to false.
	prioritiesRanked := false
	if rows, err := s.engine.Query("SELECT 1 AS x FROM jai.priorities LIMIT 1"); err == nil && len(rows) > 0 {
		prioritiesRanked = true
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"generation":        gen,
		"projects":          projects,
		"measures":          MeasureOptions(),
		"dimensions":        DimensionOptions(),
		"grains":            GrainOptions(),
		"cohorts":           CohortOptionsFor(s.deliveredGenuine),
		"jira_base_url":     s.jiraBaseURL,
		"csrf_token":        s.exploreToken(),
		"priorities_ranked": prioritiesRanked,
	})
}

// handleQuery is the read-only, SELECT-only, parameterized data endpoint. It
// builds SQL from the fixed template + whitelisted tokens only; any
// non-whitelisted token or malformed date is rejected with 400 before a single
// character reaches DuckDB.
func (s *Server) handleQuery(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	params := QueryParams{
		Measure: q.Get("measure"),
		Slice:   q.Get("slice"),
		Segment: q.Get("segment"),
		Grain:   q.Get("grain"),
		Project: q.Get("project"),
		From:    q.Get("from"),
		To:      q.Get("to"),
		Cohort:  q.Get("cohort"),
	}
	sql, err := s.whitelist.Build(params)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	genKey := s.activeGenerationKey()
	if genKey != "" && s.qCache != nil {
		if cachedSQL, cachedRows, ok := s.qCache.Get(queryCacheKey{gen: genKey, params: params}); ok {
			writeJSON(w, http.StatusOK, map[string]any{
				"sql":  cachedSQL,
				"rows": cachedRows,
			})
			return
		}
	}
	rows, err := s.engine.Query(sql)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if genKey != "" && s.qCache != nil {
		s.qCache.Put(queryCacheKey{gen: genKey, params: params}, sql, rows)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sql":  sql,
		"rows": rows,
	})
}

func (s *Server) activeGenerationKey() string {
	s.mu.RLock()
	gen := s.generation
	fresh := time.Since(s.genCheckedAt) < genRefreshTTL
	s.mu.RUnlock()
	if (!fresh || gen == nil) && s.engine != nil {
		if liveGen, err := FetchGeneration(s.engine); err == nil && liveGen != nil {
			s.mu.Lock()
			s.generation = liveGen
			s.genCheckedAt = time.Now()
			s.mu.Unlock()
			gen = liveGen
		}
	}
	if gen == nil {
		return ""
	}
	return fmt.Sprintf("%v", gen)
}

// handleIssues is the read-only drill-through: it lists the individual issues
// behind a chart cell (the clicked slice/segment value under the panel's measure/
// cohort/project/date filters). Same whitelist + SELECT-only guarantees as /q; the
// slice_value/segment_value are emitted as escaped literals, never identifiers. It
// also returns a ready-to-run `jai query` over the local DB for the matched keys.
func (s *Server) handleIssues(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	params := QueryParams{
		Measure: q.Get("measure"),
		Slice:   q.Get("slice"),
		Segment: q.Get("segment"),
		Grain:   q.Get("grain"),
		Project: q.Get("project"),
		From:    q.Get("from"),
		To:      q.Get("to"),
		Cohort:  q.Get("cohort"),
	}
	sql, err := s.whitelist.BuildIssues(params, q.Get("slice_value"), q.Get("segment_value"), 500)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	rows, err := s.engine.Query(sql)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	keys := make([]string, 0, len(rows))
	for _, row := range rows {
		if k, ok := row["issue_key"].(string); ok && k != "" {
			keys = append(keys, k)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sql":       sql,
		"count":     len(rows),
		"rows":      rows,
		"jai_query": buildJaiQuery(keys),
	})
}

// buildJaiQuery renders a copy-paste `jai query` (SQLite over the local DB) that
// lists the matched issues' current details by key. Capped so the command stays
// shell-friendly; empty key set yields an empty string.
func buildJaiQuery(keys []string) string {
	if len(keys) == 0 {
		return ""
	}
	const cap = 200
	capped := keys
	if len(capped) > cap {
		capped = capped[:cap]
	}
	quoted := make([]string, len(capped))
	for i, k := range capped {
		quoted[i] = "'" + sqlEscape(k) + "'"
	}
	sql := "SELECT key, status, priority, assignee, team, summary FROM issues WHERE key IN (" +
		strings.Join(quoted, ", ") + ") ORDER BY key"
	return "jai query \"" + sql + "\""
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// FetchProjects returns the distinct projects present in the active generation,
// so the project dropdown reflects the active fact generation (never hardcoded).
func FetchProjects(engine *Engine) ([]string, error) {
	rows, err := engine.Query("SELECT DISTINCT project FROM jai.fact_issue_flow WHERE generation = getvariable('g') ORDER BY project")
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if p, ok := row["project"].(string); ok && p != "" {
			out = append(out, p)
		}
	}
	return out, nil
}

// ActiveGeneration returns the current active generation id (refreshed on /meta).
func (s *Server) ActiveGeneration() any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.generation
}

// FetchGeneration returns the active fact generation id from the live DB. The id
// is TRY_CAST to BIGINT because the engine scans jai.db with sqlite_all_varchar
// (every SQLite column arrives as VARCHAR); without the cast /meta would emit the
// generation as a JSON string instead of a number.
func FetchGeneration(engine *Engine) (any, error) {
	rows, err := engine.Query("SELECT TRY_CAST(generation AS BIGINT) AS generation FROM jai.metrics_active_generation WHERE id = 1")
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return rows[0]["generation"], nil
}
