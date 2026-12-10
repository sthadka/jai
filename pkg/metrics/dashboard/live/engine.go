// Package live implements the live, interactive flow-metrics dashboard: a
// localhost-only HTTP server backed by one persistent DuckDB process that has
// the live jai.db ATTACHed READ_ONLY. The browser SPA (vendored Vega-Lite, no
// CDN) calls the read-only, SELECT-only, parameterized /q endpoint, which builds
// every query from a FIXED SQL template plus whitelisted identifiers — never raw
// client SQL (see query.go).
package live

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// eoqMarker is the sentinel column name emitted after every query so the reader
// knows where one query's JSON output ends on the shared stdout stream.
const eoqMarker = "__jai_eoq__"

// markerLine is the exact single-line JSON the sentinel query prints; the reader
// treats it as the end-of-query delimiter.
const markerLine = `[{"` + eoqMarker + `":"` + eoqMarker + `"}]`

// defaultQueryTimeout bounds a single /q round-trip against the persistent process so a
// pathological query can never hang the server forever.
const defaultQueryTimeout = 60 * time.Second

// stderrFlushGrace bounds how long QueryCheck waits for the DuckDB stderr copier
// goroutine to deliver an error diagnostic after a zero-row statement.
const stderrFlushGrace = 10 * time.Millisecond

// maxStderrBytes caps the retained DuckDB stderr buffer to 64 KiB so a
// long-running dashboard server never leaks memory on repeated diagnostics.
const maxStderrBytes = 64 << 10

// refreshActiveGen re-binds the `g` DuckDB variable to the currently-active fact
// generation. It is prepended to every /q query so a `metrics rebuild` that
// publishes a new generation (and DELETEs the obsolete one) is served live
// without restarting the server — `SET VARIABLE g = (subquery)` at setup alone
// would freeze g to the generation active at startup. SET emits no JSON output,
// so it does not perturb the result buffer. (done_res/done_res_set/blocker_links
// are config-derived and stay bound from setup.)
const refreshActiveGen = "SET VARIABLE g = (SELECT generation FROM jai.metrics_active_generation WHERE id = 1);"

// ErrDuckDBNotFound is returned by NewEngine when no `duckdb` binary is on PATH.
// The CLI turns this into an actionable install hint and exits cleanly.
var ErrDuckDBNotFound = errors.New("duckdb binary not found on PATH")

// EngineConfig configures the persistent DuckDB process.
type EngineConfig struct {
	// DBPath is the on-disk path of the live jai.db SQLite file (ATTACHed READ_ONLY).
	DBPath string
	// DoneResolutions is the genuine-delivery resolution set from the metrics
	// config (no tenant literal in code); used to bind the `done_res` DuckDB
	// variable for the delivered cohort. May be empty.
	DoneResolutions []string
	// BlockerLinkTypes is the configured blocker link-type set from the metrics
	// config (metrics.blocker_link_types — no tenant literal in code); used to bind
	// the `blocker_links` DuckDB variable for the blocker_ageing measure. When empty
	// the measure matches nothing (the dashboard renders it as an explicit
	// unavailable card), never fabricated data.
	BlockerLinkTypes []string
	// PoolSize optionally enables a bounded pool of read-only DuckDB workers
	// (clamped to [1, 4]). Default (<=1) uses a single persistent process.
	PoolSize int
}

// Engine owns one long-lived `duckdb` process in JSON output mode with jai.db
// ATTACHed READ_ONLY. Queries are serialized over a single stdin/stdout pipe;
// holding one process is lower latency than a subprocess per query.
type Engine struct {
	cfg          EngineConfig
	bin          string
	queryTimeout time.Duration
	cmd          *exec.Cmd
	stdin        io.WriteCloser
	out          *bufio.Reader
	stderr       *syncBuffer
	mu           sync.Mutex
	closed       bool
	unhealthy    bool
	doneResSet   bool
	pool         chan *Engine
	poolWorkers  []*Engine
}

// DoneResolutionsConfigured reports whether the engine was configured with at
// least one genuine-delivery resolution (mirroring Policy.DoneResolutionsConfigured).
func (e *Engine) DoneResolutionsConfigured() bool { return e.doneResSet }

// NewEngine locates the duckdb binary, starts it, and runs the ATTACH + setup
// boilerplate (mirrors docs/attach.sql). It returns ErrDuckDBNotFound when no
// duckdb binary is on PATH so the caller can print an install hint instead of
// crashing.
func NewEngine(cfg EngineConfig) (*Engine, error) {
	bin, err := exec.LookPath("duckdb")
	if err != nil {
		return nil, ErrDuckDBNotFound
	}

	poolSize := min(4, max(1, cfg.PoolSize))
	if poolSize > 1 {
		e := &Engine{
			cfg:         cfg,
			bin:         bin,
			pool:        make(chan *Engine, poolSize),
			poolWorkers: make([]*Engine, 0, poolSize),
			doneResSet:  len(cfg.DoneResolutions) > 0,
		}
		workerCfg := cfg
		workerCfg.PoolSize = 1
		for range poolSize {
			w := &Engine{
				cfg:          workerCfg,
				bin:          bin,
				queryTimeout: defaultQueryTimeout,
			}
			if err := w.startLocked(); err != nil {
				_ = e.Close()
				return nil, err
			}
			e.poolWorkers = append(e.poolWorkers, w)
			e.pool <- w
		}
		return e, nil
	}

	e := &Engine{
		cfg:          cfg,
		bin:          bin,
		queryTimeout: defaultQueryTimeout,
	}
	if err := e.startLocked(); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *Engine) timeout() time.Duration {
	if e.queryTimeout > 0 {
		return e.queryTimeout
	}
	return defaultQueryTimeout
}

// startLocked spawns a fresh duckdb subprocess and runs setup. Callers must hold e.mu.
func (e *Engine) startLocked() error {
	// `:memory:` is the DuckDB catalog the ATTACH lives in; the READ_ONLY guarantee
	// is on the SQLite ATTACH below, which keeps jai.db untouched (see docs/attach.sql).
	cmd := exec.Command(e.bin, ":memory:")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("duckdb stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("duckdb stdout: %w", err)
	}
	stderrBuf := &syncBuffer{maxBytes: maxStderrBytes}
	cmd.Stderr = stderrBuf
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start duckdb: %w", err)
	}

	e.cmd = cmd
	e.stdin = stdin
	e.out = bufio.NewReaderSize(stdout, 1<<20)
	e.stderr = stderrBuf
	e.unhealthy = false

	if err := e.setup(e.cfg); err != nil {
		e.killLocked()
		return err
	}
	return nil
}

// killLocked terminates the current duckdb subprocess and marks the engine
// unhealthy so the next query lazily respawns a clean process. Callers must hold e.mu.
func (e *Engine) killLocked() {
	if e.stdin != nil {
		_ = e.stdin.Close()
		e.stdin = nil
	}
	if e.cmd != nil {
		if e.cmd.Process != nil {
			_ = e.cmd.Process.Kill()
		}
		_ = e.cmd.Wait()
		e.cmd = nil
	}
	e.out = nil
	e.unhealthy = true
}

// setup pins JSON output mode, attaches jai.db READ_ONLY, and binds the active
// generation and delivered-resolution variables the SQL template reads.
func (e *Engine) setup(cfg EngineConfig) error {
	var b strings.Builder
	b.WriteString(".mode json\n")
	b.WriteString("INSTALL sqlite;\n")
	b.WriteString("LOAD sqlite;\n")
	fmt.Fprintf(&b, "ATTACH '%s' AS jai (TYPE sqlite, READ_ONLY);\n", sqlEscape(cfg.DBPath))
	// Active generation: every fact query filters on it so staged/obsolete
	// generations are never visible.
	b.WriteString("SET VARIABLE g = (SELECT generation FROM jai.metrics_active_generation WHERE id = 1);\n")
	// done_res_set mirrors Policy.DoneResolutionsConfigured: a non-empty list is
	// exactly the "configured" condition (an explicitly empty done_resolutions
	// list is treated as omitted by the policy compiler too). When false, the
	// delivered cohort falls back to all resolved issues — mirroring the
	// build-side semantics — so an unconfigured metrics section renders the
	// delivery dashboard over resolved data instead of empty graphs.
	doneRes := make([]string, 0, len(cfg.DoneResolutions))
	for _, r := range cfg.DoneResolutions {
		if r = strings.TrimSpace(r); r != "" {
			doneRes = append(doneRes, r)
		}
	}
	e.doneResSet = len(doneRes) > 0
	fmt.Fprintf(&b, "SET VARIABLE done_res_set = %t;\n", e.doneResSet)
	b.WriteString("SET VARIABLE done_res = " + sqlStringList(doneRes) + ";\n")
	b.WriteString("SET VARIABLE blocker_links = " + sqlStringList(cfg.BlockerLinkTypes) + ";\n")
	// Session hardening for the free-form /explore/* SQL path (see
	// docs/query-driven-explore-design.md §6, §10.1). Order matters: the ATTACH
	// above already happened, so disabling external access cannot break it.
	//   - sqlite_all_varchar: read every SQLite column as VARCHAR. Empty-string
	//     '' values in TIMESTAMP columns otherwise throw on scan; the /q template
	//     TRY_CASTs the columns it needs typed, so the fixed path stays correct.
	//   - enable_external_access=false: blocks local-file reads/writes, COPY…TO,
	//     httpfs, and further ATTACH, so free-form SQL cannot escape to the host.
	//   - lock_configuration=true: prevents a query re-enabling the above. Must be
	//     last — once locked no further SET (including these) is accepted.
	b.WriteString("SET GLOBAL sqlite_all_varchar = true;\n")
	b.WriteString("SET enable_external_access = false;\n")
	b.WriteString("SET lock_configuration = true;\n")
	if _, err := io.WriteString(e.stdin, b.String()); err != nil {
		return fmt.Errorf("duckdb setup write: %w", err)
	}

	// Probe: confirm the attach + variable bind succeeded and the pipe is live.
	rows, err := e.query("SELECT getvariable('g') AS g")
	if err != nil {
		return fmt.Errorf("duckdb attach failed (%s): %w", strings.TrimSpace(e.stderr.String()), err)
	}
	if len(rows) == 0 || rows[0]["g"] == nil {
		return fmt.Errorf("no active metrics generation in %s — run `jai metrics rebuild` first", cfg.DBPath)
	}
	return nil
}

// Query runs a single SELECT against the persistent process and returns the
// decoded JSON rows. It is safe for concurrent callers (serialized internally).
func (e *Engine) Query(sql string) ([]map[string]any, error) {
	if e.pool != nil {
		w := <-e.pool
		defer func() { e.pool <- w }()
		return w.Query(sql)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, errors.New("duckdb engine closed")
	}
	if e.unhealthy || e.cmd == nil {
		if err := e.startLocked(); err != nil {
			return nil, fmt.Errorf("duckdb respawn: %w", err)
		}
	}
	return e.query(refreshActiveGen + "\n" + sql)
}

// QueryCheck runs a single SELECT like Query but ALSO surfaces a DuckDB
// execution error. The CLI (with .mode json, piped stdin) does not bail on a
// failed statement: it writes the diagnostic only to stderr and emits nothing on
// stdout, so Query returns empty rows with a NIL error. That is correct for the
// fixed, always-valid /q template but wrong for the free-form /explore path,
// which must report a bad user query. QueryCheck captures the stderr written
// during this call and converts it into an error. The /q path keeps using Query,
// so its behavior is unchanged.
//
// A statement that produced rows definitively ran, so the common path returns
// immediately. Only a zero-row result is ambiguous; there we briefly wait for
// the stderr copier goroutine (separate pipe) to flush any diagnostic for THIS
// call before concluding the result was legitimately empty.
func (e *Engine) QueryCheck(sql string) ([]map[string]any, error) {
	if e.pool != nil {
		w := <-e.pool
		defer func() { e.pool <- w }()
		return w.QueryCheck(sql)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, errors.New("duckdb engine closed")
	}
	if e.unhealthy || e.cmd == nil {
		if err := e.startLocked(); err != nil {
			return nil, fmt.Errorf("duckdb respawn: %w", err)
		}
	}
	before := e.stderr.Len()
	rows, err := e.query(refreshActiveGen + "\n" + sql)
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		return rows, nil
	}
	if msg := strings.TrimSpace(e.stderr.TailFrom(before)); msg != "" {
		return nil, errors.New(msg)
	}
	deadline := time.Now().Add(stderrFlushGrace)
	for time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		if msg := strings.TrimSpace(e.stderr.TailFrom(before)); msg != "" {
			return nil, errors.New(msg)
		}
	}
	return rows, nil
}

// syncBuffer is a goroutine-safe byte accumulator used to capture the DuckDB
// subprocess stderr. The os/exec stderr copier writes from its own goroutine
// while query paths read the captured diagnostics, so a plain strings.Builder
// would race. TailFrom returns everything appended since an earlier Len offset,
// letting QueryCheck isolate one call's diagnostic.
type syncBuffer struct {
	mu       sync.Mutex
	buf      []byte
	maxBytes int
	total    int64
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.total += int64(len(p))
	limit := b.maxBytes
	if limit <= 0 {
		limit = maxStderrBytes
	}
	if len(p) >= limit {
		b.buf = append(b.buf[:0], p[len(p)-limit:]...)
		return len(p), nil
	}
	b.buf = append(b.buf, p...)
	if excess := len(b.buf) - limit; excess > 0 {
		copy(b.buf, b.buf[excess:])
		b.buf = b.buf[:limit]
	}
	return len(p), nil
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

func (b *syncBuffer) Len() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.total
}

func (b *syncBuffer) TailFrom(offset int64) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	delta := b.total - offset
	if delta <= 0 {
		return ""
	}
	if delta > int64(len(b.buf)) {
		delta = int64(len(b.buf))
	}
	return string(b.buf[len(b.buf)-int(delta):])
}

// query writes a statement plus the sentinel and reads rows until the sentinel.
// Callers must hold e.mu (setup runs before any concurrent use).
func (e *Engine) query(sql string) ([]map[string]any, error) {
	stmt := strings.TrimRight(strings.TrimSpace(sql), ";")
	payload := stmt + ";\nSELECT '" + eoqMarker + "' AS " + eoqMarker + ";\n"
	if _, err := io.WriteString(e.stdin, payload); err != nil {
		e.killLocked()
		return nil, fmt.Errorf("duckdb write: %w", err)
	}

	type readResult struct {
		rows []map[string]any
		err  error
	}
	out := e.out
	done := make(chan readResult, 1)
	go func() {
		rows, err := readUntilMarker(out)
		done <- readResult{rows, err}
	}()

	timer := time.NewTimer(e.timeout())
	defer timer.Stop()

	select {
	case r := <-done:
		if r.err != nil {
			errMsg := strings.TrimSpace(e.stderr.String())
			e.killLocked()
			return nil, fmt.Errorf("duckdb query (%s): %w", errMsg, r.err)
		}
		return r.rows, nil
	case <-timer.C:
		// Close stdin and kill the child process first so stdout reaches EOF
		// and the reader goroutine exits BEFORE cmd.Wait() (os/exec.StdoutPipe
		// contract) and before e.out is cleared.
		if e.stdin != nil {
			_ = e.stdin.Close()
			e.stdin = nil
		}
		if e.cmd != nil && e.cmd.Process != nil {
			_ = e.cmd.Process.Kill()
		}
		<-done
		e.killLocked()
		return nil, errors.New("duckdb query timed out")
	}
}

// readUntilMarker accumulates DuckDB's JSON output up to the sentinel line and
// returns the decoded rows of the single preceding result array.
func readUntilMarker(out *bufio.Reader) ([]map[string]any, error) {
	// DuckDB's JSON mode prints a result array that may span multiple lines; the
	// sentinel query always prints on its own single line. Accumulate every line
	// up to the marker line, then decode the joined buffer as one JSON array.
	var buf strings.Builder
	for {
		line, err := out.ReadString('\n')
		if line != "" {
			if strings.TrimSpace(line) == markerLine {
				trimmed := strings.TrimSpace(buf.String())
				if trimmed == "" {
					return []map[string]any{}, nil
				}
				return decodeRows(trimmed)
			}
			buf.WriteString(line)
		}
		if err != nil {
			return nil, fmt.Errorf("duckdb read (%s): %w", strings.TrimSpace(buf.String()), err)
		}
	}
}

// Close terminates the persistent process.
func (e *Engine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	e.closed = true
	for _, w := range e.poolWorkers {
		_ = w.Close()
	}
	if e.stdin != nil {
		_, _ = io.WriteString(e.stdin, ".quit\n")
		_ = e.stdin.Close()
	}
	if e.cmd != nil && e.cmd.Process != nil {
		_ = e.cmd.Process.Kill()
		_ = e.cmd.Wait()
	}
	return nil
}
