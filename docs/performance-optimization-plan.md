# `jai` Performance Optimization Plan

**Companion report:** [`docs/performance-assessment.md`](performance-assessment.md)  
**Scope:** Hierarchical remediation plan covering `pkg/store`, `pkg/sync`, `pkg/jira`, `pkg/metrics` (including `dashboard/live`), `pkg/jql`, `pkg/query`, `pkg/output`, `pkg/mcp`, `pkg/config`, `pkg/fieldwrap`, and `internal/cli`.  
*(Note: `internal/tui` and `jai tui` have been removed — shedding `bubbletea`, `bubbles`, `lipgloss`, and 20 transitive dependencies — so all TUI work items are retired.)*

---

## 1. Guiding Principles & Constraints

1. **Measure before and after every workstream.** Establish `*testing.B` benchmarks and `EXPLAIN QUERY PLAN` regression tests in Phase 0 before modifying production code; every PR records `-benchmem` deltas.
2. **Preserve `github.com/sthadka/jai/v7` API compatibility.** External Go embedders implement `store.Store` and `jira.JiraClient`. Never add required methods to those interfaces in v7; expose new batch/streaming/context capabilities as concrete methods on `*store.DB`, `*jira.Client`, `*query.Engine`, and `*metrics.Service`, plus additive optional capability interfaces where `pkg/sync` or `pkg/mcp` needs them.
3. **Single schema migration per release wave.** Bundle all SQLite index additions, redundant index drops, and new lookup tables into **migration v28** (`pkg/store/migrations.go`) rather than scattering micro-migrations.
4. **Correctness & durability invariants stay intact.** Never relax WAL durability (`synchronous=NORMAL`), atomic metrics generation swaps, or Jira watermark safety (`last_issue_updated` advances only after Stage 2 succeeds).
5. **Parallelize cleanly.** Workstreams touch disjoint packages where possible so multiple contributors/agents can execute them concurrently without merge conflicts.

---

## 2. Execution Architecture & Dependency Graph

```mermaid
flowchart TD
    P0[Phase 0: Benchmark & Query-Plan Harness]

    subgraph Wave1 [Wave 1 — P0 Quick Wins & Stability]
        W1_1[1.1 Live Dashboard Stability & Cache]
        W1_2[1.2 Metrics Sweep-Line CFD/WIP & Occupancy]
        W1_3[1.3 CLI & MCP Startup / Auto-Sync Lifecycle]
        W1_4[1.4 Store DeleteIssuesTx & Summary N+1]
    end

    subgraph Wave2 [Wave 2 — Schema v28, JQL & Write Amplification]
        W2_1[2.1 Migration v28: Indexes & users Table]
        W2_2[2.2 JQL Index-Friendly SQL & Memoized IDs]
        W2_3[2.3 Snippets & CLI/MCP N+1 Elimination]
        W2_4[2.4 UpsertIssueBundleTx & DevLinks Batching]
    end

    subgraph Wave3 [Wave 3 — Sync & Jira Client Throughput]
        W3_1[3.1 Single-Pass Denormalize & Fast ADF]
        W3_2[3.2 HTTP Keep-Alive, Timeouts & Shared 429]
        W3_3[3.3 Streaming/Parallel Bulk & Two-Stage Sync]
        W3_4[3.4 Column-Direct Reconcile & Parallel DevInfo]
    end

    subgraph Wave4 [Wave 4 — Metrics & Dashboard at 100k+ Scale]
        W4_1[4.1 Single-Load Dashboard & SQL Snapshots]
        W4_2[4.2 Batched BuildAll & Chunked Prune]
        W4_3[4.3 Live Dashboard Worker Pool & Pushdown]
    end

    subgraph Wave5 [Wave 5 — Library Ergonomics & Streaming]
        W5_1[5.1 Context Cancellation & Cancellable flock]
        W5_2[5.2 Streaming Query/Output & MCP Row Caps]
        W5_3[5.3 Store OpenOptions, Lazy Pool & Caching]
    end

    P7[Phase 7: Final Perf Re-Assessment & Before/After Comparison]

    P0 --> W1_1 & W1_2 & W1_3 & W1_4
    W1_4 --> W2_1
    W2_1 --> W2_2 & W2_3
    W1_4 --> W2_4
    W2_4 --> W3_1
    W3_1 --> W3_3
    W3_2 --> W3_3 & W3_4
    W1_2 --> W4_1 & W4_2
    W1_1 --> W4_3
    W4_1 --> W5_1
    W2_3 --> W5_2
    W1_4 --> W5_3
    W3_3 & W3_4 & W4_2 & W4_3 & W5_1 & W5_2 & W5_3 --> P7
```

---

## 3. Detailed Hierarchical Plan

---

### Phase 0: Baseline Benchmark Harness & Query-Plan Guards

**Goal:** Eliminate the blind spot of having zero `*testing.B` benchmarks so every subsequent change has deterministic latency, memory (`B/op`), allocation (`allocs/op`), and SQLite query-plan verification.

#### Task 0.1 — Core Micro-Benchmarks
- **Files:**
  - `pkg/sync/denormalize_bench_test.go` — `BenchmarkDenormalizeBundle` (1,000 realistic issues, 200-entry `fieldMap`, ADF description/comments, links, attachments).
  - `pkg/jira/adf_bench_test.go` — `BenchmarkADFToPlaintext`, `BenchmarkADFToMarkdown`, `BenchmarkMarkdownToADF`, `BenchmarkIssueUnmarshal`.
  - `pkg/store/store_bench_test.go` — `BenchmarkUpsertIssueBundleTx`, `BenchmarkGetIssuesSummaryByIDs`, `BenchmarkDeleteIssuesTx` (seeded with 10k issues + 30k fact rows).
  - `pkg/metrics/metrics_bench_test.go` — `BenchmarkBuildAll_3k`, `BenchmarkCFD_3k_365d`, `BenchmarkWIP_3k_365d`, `BenchmarkExportDashboard_3k_365d`, `BenchmarkFlowOccupancy_3k`.
  - `pkg/query/query_bench_test.go` & `pkg/output/output_bench_test.go` — `BenchmarkExecute_10k`, `BenchmarkTable_10k`, `BenchmarkCSV_10k`, `BenchmarkOKQuery_10k`.
- **Acceptance:** `go test -tags fts5 -run=^$ -bench=. -benchmem ./pkg/...` completes in <30s and establishes baseline numbers committed or logged in PR descriptions.

#### Task 0.2 — Automated `EXPLAIN QUERY PLAN` Guard Suite
- **Files:** `pkg/store/query_plan_test.go` (or extend `pkg/store/indexes_test.go`).
- **Recommendation:** Table-driven test asserting expected SQLite plans on schema v27+ (rejecting unexpected `SCAN issues`, `SCAN fact_*`, and `USE TEMP B-TREE FOR ORDER BY` on indexed hot paths). Start with known failing cases skipped/marked `TODO` and flip them to strict assertions as Waves 1–2 land.

---

### Phase 1: P0 Quick Wins, Stability & Leak Elimination

All 4 workstreams are independent and can execute in parallel immediately after Phase 0.

---

#### Workstream 1.1 — Live Dashboard Stability, Leak Fixes & Generation Cache
**Targets:** `pkg/metrics/dashboard/live/engine.go`, `pkg/metrics/dashboard/live/server.go`, `pkg/metrics/dashboard/specs/specs.go`

1. **Fix timeout goroutine leak & pipe desynchronization (`engine.go:270-299`):**
   - On `queryTimeout`, kill the DuckDB child process (`e.cmd.Process.Kill()`), close pipes so the blocked `readUntilMarker` goroutine exits immediately, mark the engine unhealthy, and lazily respawn DuckDB on the next query.
   - Guard against zombie processes with `e.cmd.Wait()` in a cleanup helper.
2. **Eliminate unbounded `stderr` memory leak (`engine.go:245-268`):**
   - Replace `syncBuffer` (`buf []byte`) with a fixed-capacity ring buffer (64 KB). Snapshot only the tail since the current query's start offset for error diagnostics.
3. **Eliminate 150 ms global mutex stall on empty results (`engine.go:219-237`):**
   - Remove the `time.Sleep(2ms)` loop inside `QueryCheck` under `e.mu`. Instead, write a unique stderr sentinel (or inspect DuckDB exit/error channel directly via `SELECT` error propagation) so empty legitimate results return in <1 ms instead of stalling all requests for 150 ms.
4. **Add generation-keyed LRU cache in `Server` (`server.go:199-227`):**
   - Fact tables are immutable within a `generation`. Add a bounded in-memory LRU cache (e.g. 256 entries / 32 MB cap) keyed by `(activeGeneration, normalizedQueryParams)` for `/q` and `/meta` responses.
   - Cache active generation lookup for 1–2s (or read directly from SQLite `ReadDB()` in <50 µs instead of prepending `SET VARIABLE g = ...` via DuckDB on every query).
5. **Cache embedded dashboard YAML & harden HTTP server (`server.go:121-147`, `specs/specs.go:180-220`):**
   - Load `specs.Embedded()` once via `sync.Once`; cache disk specs by directory `ModTime`.
   - Set `ReadTimeout: 15s`, `WriteTimeout: queryTimeout + 10s`, `IdleTimeout: 60s` on `http.Server`.
   - Wrap POST request bodies in `http.MaxBytesReader(w, r.Body, 1<<20)`.
   - Add `gzip` response compression middleware for `/q`, `/issues`, `/explore/*`, and `/assets/*`.

- **Acceptance:** Repeat `/q` latency <1 ms (cache hit); forced timeout recovers cleanly on the next query with `runtime.NumGoroutine()` returning to baseline; 10,000 queries keep `stderr` buffer ≤64 KB.

---

#### Workstream 1.2 — Metrics Algorithmic Fixes (Sweep-Line CFD/WIP & Persisted Occupancy)
**Targets:** `pkg/metrics/flow.go`, `pkg/metrics/wip.go`, `pkg/metrics/cohorts.go`

1. **Replace $O(D \cdot N(\log N + \bar{I}))$ daily loop with $O(N \cdot \bar{I} + D)$ difference-array sweep-line (`flow.go:88-99`, `wip.go:68-76`):**
   - Given `days := DailySamples(from, to)` ($D$ daily sample timestamps at day boundaries), iterate over raw `[]IntervalRow` directly (no `IntervalIndex` or `ix.Keys()` sort needed!):
     - Map each interval `[EnteredAt, ExitedAt)` (with `NULL` `ExitedAt` treated as `asOf`) to the inclusive sample-index range `[lo, hi]` via integer day arithmetic (`int(t.Sub(baseDay) / (24*time.Hour))` with boundary check, or `sort.Search` over `days`).
     - Increment `diff[stage][lo]++` and decrement `diff[stage][hi+1]--`.
   - Single prefix-sum pass over `0..D-1` yields exact daily counts per stage for CFD and daily active WIP counts for WIP.
   - Keep `IntervalIndex` optimized too: check `isSortedBySeq` before calling `sort.SliceStable` (`cohorts.go:88-98`), pre-size `byKey`, and switch `IntervalIndex.At` (`cohorts.go:118-127`) from linear scan to binary search for callers that still need point-in-time lookups.
2. **Use pre-materialized `fact_issue_flow.flow_occupancy` (`flow.go:170-213`):**
   - `flowOccupancyProvider.Compute` already loads `FlowRows`; read `fr.FlowOccupancy` directly instead of querying all `fact_field_interval` rows and building an `IntervalIndex`.
   - Verify semantic equivalence with existing `flow_test.go` (handle `asOf`/filter edge cases cleanly; fall back to interval recompute only if a query's `AsOf` differs from snapshot semantics where required).

- **Acceptance:** `BenchmarkCFD_3k_365d` drops from **226 ms / 51.9 MB / 1.33M allocs** to **<5 ms / <2 MB** (>40× speedup); `BenchmarkWIP_3k_365d` drops from **182 ms** to **<5 ms**; all existing `pkg/metrics` tests pass unchanged.

---

#### Workstream 1.3 — CLI & MCP Startup Latency and Lifecycle Cleanup
**Targets:** `internal/cli/root.go`, `internal/cli/serve.go`, `internal/cli/prime.go`

1. **Fix CLI non-blocking auto-sync & DB close lifecycle (`internal/cli/root.go:140-208, 335-342`):**
   - **Lifecycle:** Add `defer func() { if app.engine != nil { _ = app.engine.Close() } }()` in `Execute()` (and stop `bgWorker` if started).
   - **Auto-sync:** Do **not** run synchronous `VerifyAuth(ctx)` before checking `app.waitSync`.
     - When `app.waitSync == true`: run `VerifyAuth` + `runSyncSynchronous` as today.
     - When `app.waitSync == false` (default CLI read): do not start an in-process goroutine that dies on `main()` exit! Either spawn a detached background subprocess (`os.Args[0] sync --quiet` with a lockfile so at most one background sync runs per DB) OR emit a staleness hint without blocking. Zero Jira HTTP calls on the foreground CLI read path!
   - Replace per-source `GetSyncMeta` loop in `shouldAutoSync` (`root.go:151-168`) and `syncAge` (`root.go:280-292`) with a single `AllSyncMeta()` query.
2. **Unblock MCP server startup (`internal/cli/serve.go:48-55`):**
   - Move `DiscoverFields` and `SyncPriorities` off the synchronous path before `srv.ServeStdio/ServeHTTP/ServeSSE` into the background worker's initial run (which already starts alongside `serve`), so the MCP `initialize` handshake responds immediately even when Jira is slow or offline.
3. **Bound `jai prime` auth probe (`internal/cli/prime.go:118-126`):**
   - Gate `Client.MySelf(ctx)` behind a short timeout (e.g., 2s) or opt-in `--check-auth` flag (defaulting to local cached auth/sync state so offline agents never stall).

- **Acceptance:** Stale `jai get KEY` and `jai query ...` complete in <20 ms with zero foreground network calls (verified with a hanging mock Jira server); `jai serve` binds stdio/HTTP in <50 ms even when Jira is unreachable.

---

#### Workstream 1.4 — Storage Critical Query Fixes (`DeleteIssuesTx` & `GetIssuesSummaryByIDs`)
**Targets:** `pkg/store/sync_meta.go`, `pkg/store/issues.go`

1. **Eliminate full table scans in `DeleteIssuesTx` (`pkg/store/sync_meta.go:214-290`):**
   - At the start of `DeleteIssuesTx`, query `SELECT generation FROM metrics_generation` (typically 1–2 rows).
   - For `fact_field_interval`, `fact_issue_flow`, and `fact_issue_membership`, execute `DELETE FROM <table> WHERE generation IN (...) AND issue_key IN (...)` so SQLite uses the existing `(generation, issue_key, ...)` primary keys (`SEARCH` instead of `SCAN`).
   - Also remove redundant explicit `DELETE`s on tables already covered by `ON DELETE CASCADE` only if FK cascades are verified to fire cleanly — or keep explicit deletes ordered before `DELETE FROM issues` so cascade does zero extra index probes.
2. **Eliminate N+1 `field_map` queries in `GetIssuesSummaryByIDs` (`pkg/store/issues.go:650-720, 866-927`):**
   - Add an internal `mergeCustomFieldsWithMap(result map[string]any, idToName map[string]string)` helper.
   - In `GetIssuesSummaryByIDs`, load `field_map` **once** before the chunk loop instead of running `fieldNamesByJiraID` inside `for rows.Next()`.
   - Also remove the redundant per-row `vals`/`ptrs` double-allocation pattern (reuse `ptrs` slice across rows).

- **Acceptance:** `EXPLAIN QUERY PLAN` for `DeleteIssuesTx` fact deletes shows `SEARCH ... USING PRIMARY KEY`; `BenchmarkGetIssuesSummaryByIDs` executes $O(\lceil N/500 \rceil)$ SQL queries instead of $O(N)$ (verified via SQLite query counter / hook).

---

### Phase 2: Schema Migration v28, JQL Optimization & Write Amplification

---

#### Workstream 2.1 — Schema Migration v28 (Indexes & `users` Lookup Table)
**Targets:** `pkg/store/migrations.go`, `pkg/store/users.go` (new), `pkg/store/schema.go`

Ship a single well-tested **migration v28**:
1. **Drop 5 strictly redundant indexes** (leftmost prefixes of existing composite/PK indexes):
   - `DROP INDEX IF EXISTS idx_issues_project` (covered by `idx_issues_proj_cl_sync(project, changelog_synced_at, updated)`)
   - `DROP INDEX IF EXISTS idx_comments_issue` (covered by `idx_comments_issue_created_desc(issue_key, created DESC, id DESC)`)
   - `DROP INDEX IF EXISTS idx_changelog_issue` (covered by `idx_changelog_issue_time_desc(issue_key, changed_at DESC, id DESC)`)
   - `DROP INDEX IF EXISTS idx_ffi_gen_issue` (covered by `PK(generation, issue_key, field, seq)`)
   - `DROP INDEX IF EXISTS idx_fim_gen_issue` (covered by `PK(generation, issue_key, dimension, seq)`)
2. **Add missing high-leverage indexes:**
   - `CREATE INDEX IF NOT EXISTS idx_issues_priority_lower ON issues(LOWER(priority), updated DESC)` (fixes `priority = 'High'` JQL scan)
   - `CREATE INDEX IF NOT EXISTS idx_issues_resolved ON issues(resolved) WHERE resolved IS NOT NULL AND resolved <> ''` (partial index for `metrics-delivered` / resolution queries)
   - `CREATE INDEX IF NOT EXISTS idx_priorities_name ON priorities(name, rank)` (covering index for `ORDER BY priority`)
3. **Add `users` lookup table (replaces `issue_blobs.raw_json LIKE '%id%'`):**
   ```sql
   CREATE TABLE IF NOT EXISTS users (
       account_id   TEXT PRIMARY KEY,
       display_name TEXT NOT NULL,
       email        TEXT,
       updated_at   DATETIME NOT NULL
   );
   CREATE INDEX IF NOT EXISTS idx_users_display_name ON users(LOWER(display_name));
   ```
   - Populate incrementally during sync/denormalization from `assignee`, `reporter`, `creator`, and comment authors (`INSERT ... ON CONFLICT(account_id) DO UPDATE`).
   - Backfill on migration v28 from existing `issues` / `issue_blobs`? Avoid scanning multi-GB `issue_blobs` inside migration v28 (which would make first open slow); instead populate on sync and fall back to `changelog` (`WHERE field = 'assignee' AND to_value = ?`) before ever touching `issue_blobs`.

- **Acceptance:** Migration v28 is idempotent, fast (<50 ms on a 50k-issue DB), reduces `issues` index count from 21 → 20→19 (net -2 after adding 2 targeted indexes and dropping 1 redundant + 4 redundant on child/fact tables; total DB indexes down by 2 while closing every verified full-scan gap).

---

#### Workstream 2.2 — JQL Compiler Index-Friendly SQL & Memoized Entity Resolution
**Targets:** `pkg/jql/translate.go`, `pkg/jql/emit_sqlite.go`, `pkg/jql/resolver.go`, `internal/cli/query.go`, `pkg/metrics/dashboard/live/explore.go`

1. **Remove index-defeating `COALESCE` wrappers (`pkg/jql/translate.go:468-511`):**
   - `ciNeq`: emit `(col IS NOT NULL AND col != '' AND lower(col) != lower(?))` instead of `lower(COALESCE(col,'')) NOT IN ('', lower(?))`.
   - `ciNotIn`: emit `(col IS NOT NULL AND col != '' AND lower(col) NOT IN (...))`.
   - `keyNeq` / `keyNotIn`: emit `(col IS NOT NULL AND col != '' AND col != UPPER(?))` / `col NOT IN (...)`.
2. **Collapse `arrayIn` OR-chain into a single `json_each` `EXISTS` (`pkg/jql/translate.go:426-435`, `emit_sqlite.go:44-46`):**
   - Change `(EXISTS (SELECT 1 FROM json_each(labels) WHERE value = 'a') OR EXISTS (... 'b'))` → `EXISTS (SELECT 1 FROM json_each(labels) WHERE value IN ('a', 'b'))` ($O(R)$ JSON parses instead of $O(R \cdot K)$).
3. **Memoize `IDResolver` calls inside `resolver.Resolve` (`pkg/jql/resolver.go:466-481`):**
   - Cache `map[idCacheKey]resolvedID` per `Resolve` invocation so duplicate account IDs across `AND`/`OR` resolve once.
   - Fix `collectConjuncts` (`resolver.go:591-601`) to use an accumulator slice ($O(N)$ instead of $O(N^2)$).
4. **Replace `issue_blobs.raw_json LIKE '%id%'` in CLI & Dashboard (`internal/cli/query.go:329-358`, `live/explore.go:539-558`):**
   - Resolve account IDs via `SELECT display_name FROM users WHERE account_id = ?` (O(1) PK lookup!), falling back to `SELECT to_string FROM changelog WHERE field = 'assignee' AND to_value = ? LIMIT 1` (indexed) before any last-resort scan.
   - Cache resolved `(field, id) -> name` in memory on `live.Server`.
5. **Default `UseFTS5: true` on SQLite JQL translation** whenever `issues_fts` is present, avoiding `LIKE '%...%'` full scans on `summary`/`description`/`comments_text`.

- **Acceptance:** `EXPLAIN QUERY PLAN` confirms index seeks on `priority = 'High'`, `status != 'Done'`, `ORDER BY priority`, and `arrayIn` emits exactly 1 `json_each` subquery; entity-ID resolution runs in <1 ms instead of multi-second `issue_blobs` scans.

---

#### Workstream 2.3 — Built-in Snippets & CLI/MCP N+1 Elimination
**Targets:** `pkg/config/defaults.go`, `internal/cli/deps.go`, `internal/cli/fields.go`, `internal/cli/get.go`, `internal/cli/update.go`, `pkg/mcp/tools_read.go`, `pkg/mcp/tools_write.go`, `pkg/mcp/tools_sync.go`, `pkg/mcp/helpers.go`

1. **Rewrite quadratic/cubic `time_in_status` & `cycle_time` snippets (`pkg/config/defaults.go:32-57`):**
   - Rewrite `time_in_status` using SQLite's window function `LEAD(changed_at) OVER (PARTITION BY issue_key ORDER BY changed_at)` — reduces $O(\sum T_i^2\text{–}T_i^3)$ anti-join to a single $O(S \log S)$ pass.
   - Rewrite `cycle_time` as a single grouped CTE over `changelog` joined once to `issues`.
2. **Eliminate CLI N+1 queries:**
   - `internal/cli/deps.go:205-260`: Replace recursive `GetIssue` + nested open `sql.Rows` cursors with a single `WITH RECURSIVE` CTE over `issue_links` joined to `issues(key, summary, status, project)` (no `issue_blobs`).
   - `internal/cli/fields.go:100-147`: Replace 50–200 per-column `SELECT 1` queries in `handleFieldsSuggest` with a single `SELECT "c1", "c2", ... FROM issues WHERE key = ?`.
   - `internal/cli/get.go:40-96` & `pkg/mcp/tools_read.go:257-293`: Only `LEFT JOIN issue_blobs` (selecting only `b.raw_json`, never `b.comments_text`) when `description` (or `--raw`) is requested.
   - `internal/cli/update.go:154-239`: Batch all `--set` fields into one Jira `UpdateFields` PUT + one SQLite `UPDATE`.
3. **Eliminate MCP N+1 writes, double JSON & uncached metadata:**
   - `pkg/mcp/tools_write.go:1322-1421` (`handleJaiUpdate`): Load `FieldMapByJiraID()` once, merge all `set` fields into a single Jira multi-field PUT and single SQLite `UPDATE`.
   - `pkg/mcp/tools_write.go:520-564` (`setBulk`): Hoist `fieldwrap.WrapArrayItem(..., resolve)` outside the `for _, key := range keys` loop so `ResolveAccountID` runs once instead of $N$ times; wrap local DB updates in one transaction.
   - `pkg/fieldwrap/fieldwrap.go:79-89`: Memoize `resolve(item)` within `WrapArrayItems`.
   - `pkg/mcp/tools_read.go:453-475` (`jqlIssueToRow`): Accept `*jira.Issue` directly instead of `interface{}` → `json.Marshal` → `json.Unmarshal`.
   - `pkg/mcp/tools_write.go:1264-1305` & `tools_config.go:154-250`: Cache `GetLinkTypes` (10m TTL) on `Server`; guard config YAML mutations with a `sync.Mutex` + atomic temp-file rename; replace `reflect` in `stripNulls` (`pkg/mcp/helpers.go:34-120`) with a type switch; cache compiled `metrics.Policy` on `Server`.

- **Acceptance:** `jai update KEY --set a=1 --set b=2 --set c=3` issues 1 Jira PUT + 1 SQLite UPDATE (down from 3 each); `jai deps KEY` issues 1 SQL query (down from $O(B^D)$); `jai fields --suggest KEY` issues 1 SQL query (down from $O(\text{custom cols})$).

---

#### Workstream 2.4 — `UpsertIssueBundleTx` Write-Amplification & `DevLinks` Batching
**Targets:** `pkg/store/issues.go`, `pkg/store/dev_links.go`

1. **Collapse 3× `UPDATE issues` and 3× FTS5 trigger firings per bundle (`pkg/store/issues.go:258-420`):**
   - Add `AttachmentCount sql.NullInt64` (or `int` with flag) directly onto `store.Issue` / `buildUpsertIssue` so `attachment_count` lands in the initial `INSERT ... ON CONFLICT DO UPDATE` instead of a 3rd `UPDATE issues` at line 410.
   - Remove the redundant `UPDATE issues SET synced_at = ?` at lines 344–352 (already set in the initial upsert at line 301).
   - When `b.UpdateCommentsText` is true and `b.Comments` contains the full comment list (which Jira's issue search/bulkfetch returns), compute `comments_text` in Go with `strings.Builder` and pass it directly into the single `issue_blobs` upsert (line 313), eliminating both the `SELECT GROUP_CONCAT(body, ' ') FROM comments` subquery and the 2nd/3rd `issues_fts` trigger firings!
   - Also check `issues_fts_insert`: insert `issue_blobs` or suppress the redundant `issues_fts` update when `issue_blobs.comments_text` is written in the same bundle (or update `issues_fts` cleanly once).
2. **Stop rebuilding 2 KB SQL strings per row in `buildUpsertIssue` (`pkg/store/issues.go:93-164`):**
   - Pre-compute the base SQL template (no extra columns) as a package-level constant.
   - When `len(extra) > 0`, build a compact cache key from sorted extra-column names (`strings.Join(extraKeys, ",")`) and look up a cached SQL string in a `sync.Map` / `map[string]string` before formatting `SET c = excluded.c`.
3. **Hoist prepared statements in `UpsertDevLinksBatch` (`pkg/store/dev_links.go:51-115`):**
   - Prepare `DELETE FROM dev_links`, `INSERT INTO dev_links`, and `UPDATE issues SET pr_count=...` **once** per transaction instead of per issue inside `UpsertDevLinksTx`.

- **Acceptance:** `BenchmarkUpsertIssueBundleTx` improves ≥30% in wall time and ≥50% fewer Go allocations; SQLite statement/trigger execution count per bundle drops from 3 `issues` writes + 3 FTS writes to 1 `issues` write + 1 FTS write.

---

### Phase 3: Sync, Denormalization & Jira Client Throughput

---

#### Workstream 3.1 — Single-Pass Issue Extraction & Zero-Copy ADF
**Targets:** `pkg/sync/denormalize.go`, `pkg/sync/engine.go`, `pkg/sync/delta.go`, `pkg/jira/types.go`, `pkg/jira/markdown.go`

1. **Fix `Issue.UnmarshalJSON` & `flexID` (`pkg/jira/types.go:26-55`):**
   - Remove `Issue.UnmarshalJSON` completely (eliminates 1 full multi-KB JSON rescan per issue during HTTP decode).
   - Define `type FlexID string` with a direct byte-slice `UnmarshalJSON` (if `b[0] == '"'`, strip quotes/unescape; if `null`, `""`; else raw digits `string(b)`) — zero nested `json.Unmarshal`.
2. **Optimize `ADFToPlaintext` & `ADFToMarkdown` (`pkg/jira/types.go:292-550`):**
   - Peek the first non-whitespace byte (`'"'` → unmarshal string; `'{'` → unmarshal ADF struct; `'n'`/`null` → `""`). Eliminates 100% of failed full-document string unmarshals.
   - Use a lightweight `adfPlainNode` struct (only `Type`, `Text`, `Content`, `Attrs` omitted) for `ADFToPlaintext`.
   - Thread a single `*strings.Builder` down recursive calls instead of allocating a new `strings.Builder` per node ($O(N)$ instead of $O(N \cdot \text{depth})$).
   - Add a `maxADFDepth = 64` recursion guard.
3. **Hoist `goldmark.Markdown` singleton (`pkg/jira/markdown.go:21-38`):**
   - Move `goldmark.New(goldmark.WithExtensions(extension.GFM))` to a package-level var and replace `map[string]interface{}` ADF output nodes with typed structs.
4. **Replace 11× JSON round-trip with single-pass `DenormalizeBundle` (`pkg/sync/denormalize.go`, `engine.go:650-701`, `delta.go:466-499`):**
   - Introduce `CompiledFieldMap` built **once** per sync run:
     - Pre-resolves `startDateIDs []string` (eliminates scanning 200–2000 `fieldMap` entries with `strings.ToLower` on every issue!).
     - Pre-resolves `sprintFieldIDs []string` from `fieldMap` (by schema/name `"Sprint"` / `customfield_10020`, eliminating 30–100 failed `json.Unmarshal(&sprints)` per issue!).
     - Keeps a `customByID map[string]*db.FieldMapping` excluding `systemFieldColumns`.
   - Add typed `Fields struct { Summary string; Status struct { Name string } }` to `jira.LinkedIssue` so `ExtractIssueLinks` reads summary & status directly with **zero** `json.Marshal`/`Unmarshal` calls (eliminates 4 round-trips per link).
   - Introduce `DenormalizeBundle(apiIssue *jira.Issue, compiled *CompiledFieldMap) (*db.IssueBundle, error)`:
     - Unmarshals `apiIssue.Fields` once into `IssueFields` + once into `map[string]json.RawMessage` (only if non-system fields exist, or via a single custom decoder pass).
     - Extracts `Issue`, `Extra`, `Links`, `Comments`, `Attachments`, and `Users` (for v28 `users` table) in a single pass — zero re-marshaling of `apiIssue` except storing `RawJSON` via lightweight envelope assembly `{"id":...,"key":...,"fields":<apiIssue.Fields>}` (zero re-encoding of `Fields`!).
     - Iterates over `rawFields` (typically 25–60 keys) instead of `fieldMap` (200–2000 entries).
   - Keep exported `Denormalize`, `ExtractIssueLinks`, `ExtractComments`, `ExtractAttachments` as thin wrappers for v7 compatibility.

- **Acceptance:** `BenchmarkDenormalizeBundle` (1,000 issues, 200-entry `fieldMap`) drops from **140 ms / 61.0 MB / 883 allocs/issue** to **<25 ms / <12 MB / <180 allocs/issue** (**5–8× speedup, ~80% fewer allocations**).

---

#### Workstream 3.2 — HTTP Transport, Keep-Alive & Cooperative 429 Backoff
**Targets:** `pkg/jira/client.go`, `pkg/jira/write.go`, `pkg/jira/ratelimit.go`

1. **Drain response bodies to preserve HTTP/1.1 keep-alive (`client.go:173, 196, 240, 260`, `write.go:147, 165, 183`):**
   - Add helper `drainAndClose(rc io.ReadCloser)` running `io.Copy(io.Discard, io.LimitReader(rc, 64<<10)); rc.Close()` and call it on 429/5xx retries, 2xx writes (`del`/`put`/`post`), and after `json.NewDecoder.Decode`.
   - Cap error body reads with `io.LimitReader(resp.Body, 1<<20)`.
2. **Tune `http.Transport` & timeouts (`client.go:83-108`):**
   - Clone `http.DefaultTransport` with `MaxIdleConns: 64`, `MaxIdleConnsPerHost: 32`, `IdleConnTimeout: 90s`, `ResponseHeaderTimeout: 30s`.
   - Raise `http.Client.Timeout` to `120s` (or `0` relying on caller `ctx` + `ResponseHeaderTimeout`) so large 5,000-issue / 10,000-changelog payloads never abort mid-body at 30s.
   - Precompute `"Basic " + base64(email:token)` once in `BasicAuthTransport` and only set `Content-Type: application/json` when `len(body) > 0`.
3. **Cooperative 429 backoff (`client.go:169-192`, `ratelimit.go:205-220`):**
   - Add `pauseUntil atomic.Int64` (UnixNano) on `*Client`. When any goroutine receives HTTP 429, atomically advance `pauseUntil` to `max(current, now + retryAfter)` (capped at e.g. 60s). Every worker checks `pauseUntil` before `c.limiter.Wait(ctx)` and sleeps with `ctx.Done()` support.
4. **Fix missing pagination in `GetSprints` & `GetSprintIssues` (`client.go:650-671`):**
   - Loop with `startAt` until `isLast` or empty page, matching `GetBoards`.

- **Acceptance:** Unit tests verify HTTP connection reuse across retries and 2xx writes (`httptest.Server` connection count = 1), cooperative 429 pause halts concurrent workers immediately, and `GetSprints`/`GetSprintIssues` paginate past 50 items.

---

#### Workstream 3.3 — Streaming/Parallel Bulk Fetch & Two-Stage Full Sync
**Targets:** `pkg/jira/bulk.go`, `pkg/jira/client.go`, `pkg/sync/engine.go`, `pkg/sync/delta.go`

1. **Streaming & parallel `BulkFetchIssues` / `BulkFetchChangelogs` (additive v7 API):**
   - Add `BulkFetchIssuesIter(ctx, idsOrKeys, opts)` and `BulkFetchChangelogsIter(ctx, issueIDsOrKeys, opts)` returning push iterators (`func(yield func(Batch, error) bool)`) backed by a bounded worker pool (default concurrency 4–8, configurable via option, sharing `c.limiter`).
   - Preallocate slices in existing `BulkFetchIssues` and `BulkFetchChangelogsWithOptions` for backwards-compatible callers.
2. **Pipeline & accelerate full sync (`pkg/sync/engine.go:619-724`):**
   - **Step A (Pipelining):** Run `SearchAll` in a producer goroutine pushing pages into a 2-buffered channel while the consumer runs `DenormalizeBundle` + `UpsertIssueBundleTx`, hiding CPU + SQLite write latency behind Jira's HTTP RTT.
   - **Step B (Two-stage full sync):** For non-resumed full syncs (or via a `sync.two_stage_full: true` mode that can become default once validated), run Stage 1 `SearchAllWithOptions` with `fields=["key"]`, `maxResults=5000` (50× fewer cursor-chained pages: 2 calls per 10k issues!) → feed batches directly into parallel `BulkFetchIssuesIter` (100 issues/call across `e.concurrency()` workers).
     - *Expected impact on 9,709-issue ROX benchmark (`docs/sync-perf-optimization.md`):* issue phase drops from **~146 s** (100 serial cursor pages) to **~10–25 s** (2 narrow pages + 98 parallel bulkfetch calls at 40 req/s / 16 workers) — **~6–10× faster full sync**!
   - Update `SyncChangelogsWithOptions` to consume `BulkFetchChangelogsIter` directly, keeping peak RAM $O(\text{batch size})$ instead of $O(\text{total changelogs})$.

- **Acceptance:** Peak RSS during a 100k-issue synthetic bulk changelog/issue sync stays flat (<150 MB) instead of growing linearly with dataset size; wall time scales inversely with `concurrency` up to `rate_limit`.

---

#### Workstream 3.4 — Fast Column-Direct Reconcile & Parallel DevInfo/Sprints
**Targets:** `pkg/sync/reconcile.go`, `pkg/sync/devinfo.go`, `pkg/sync/sprint.go`, `pkg/sync/background.go`, `pkg/sync/engine.go`

1. **Column-direct `reconcileScan` (`pkg/sync/reconcile.go:240-279, 528-561`):**
   - Fast-path `if bytes.Equal(a, b) { return true }` in `rawFieldEqual` before `normalizeRaw`.
   - For promoted reconcile fields (e.g., `rank`), query `SELECT key, "rank" FROM issues WHERE key IN (...)` (or `json_extract(custom_fields, '$.customfield_...')` for non-promoted fields) instead of `GetIssuesRawJSON(keys)`! Cuts SQLite read I/O from ~20 KB/issue to ~20 B/issue (**~1,000× reduction**) and eliminates 2 full JSON unmarshals per scanned issue.
   - In `applyReconcileValues` (`reconcile.go:395-444`), when applying direct updates above `maxReconcileRefetch`, stream in 500-row chunks and update the reconciled column(s) + patch `raw_json` without holding all 50,000 `IssueUpsert` structs in RAM simultaneously.
2. **Parallelize `SyncDevInfo` & `SyncSprints` (`pkg/sync/devinfo.go`, `sprint.go`):**
   - Fan `GetDevInfo` across `e.concurrency()` workers (8–16× speedup) and add an option/watermark (`dev_info_synced_at` or `status_category != 'Done' OR updated > last_full_sync`) so closed historical issues aren't re-fetched every full sync.
   - Fan `GetSprints` / `GetSprintIssues` across boards/active sprints using `e.concurrency()`.
3. **Throttle `SyncPriorities` in `BackgroundWorker` (`pkg/sync/background.go:113`) & hoist regex (`engine.go:1142`):**
   - Gate `SyncPriorities` on the 1h metadata refresh TTL (matching `DiscoverFields`), retrying only on prior error.
   - Hoist `regexp.MustCompile("[^a-z0-9]+")` in `inferColumnName` to a package-level var.

- **Acceptance:** `reconcileScan` on 10k issues reads 0 bytes from `issue_blobs` for promoted columns; `SyncDevInfo` utilizes configured concurrency.

---

### Phase 4: Metrics Engine & Live Dashboard at 100k+ Scale

---

#### Workstream 4.1 — Single-Load `ExportDashboard` & SQL-Pushed Snapshot Metrics
**Targets:** `pkg/metrics/dashboard.go`, `pkg/metrics/snapshot.go`, `pkg/metrics/wip.go`, `pkg/metrics/coverage.go`, `pkg/metrics/sla.go`, `pkg/metrics/store.go`, `pkg/metrics/service.go`

1. **Single-load `ExportDashboard` (`dashboard.go:108-174, 248-289`):**
   - Introduce an internal `computeContext` (or `BatchReader`) holding pre-loaded `FlowRows`, `status` `Intervals`, active generation metadata, and freshness map.
   - Compute `monthlyPercentileSection` (`cycle_time` and `lead_time` across all months) in **one single pass** over `FlowRows` grouped by `resolved.Format("2006-01")`, eliminating $2 \times M$ full table scans (12–480 scans → **1 scan**).
   - Combine `ActiveGeneration()` (`store.go:114-149`) from 2 `QueryRow` calls into 1 `JOIN`.
2. **Push snapshot & coverage aggregations into SQL (`snapshot.go`, `wip.go:80-108`, `coverage.go:278-286`, `sla.go:303-366`):**
   - Rewrite `snapshotWIP`, `netFlow`, `agedOpen`, `resolutionMix`, `ratio`, and `workload` as SQL `GROUP BY` / `COUNT` queries instead of hydrating 100k `issueSnap` structs in Go.
   - Rewrite `ReportCoverage` to aggregate in SQL (`LEFT JOIN (SELECT DISTINCT issue_key FROM changelog) c ON c.issue_key = i.key ... GROUP BY i.project`) instead of 100k correlated `EXISTS` probes.
   - Filter `loadSecurityIssues` (`sla.go:303-366`) with `WHERE type IN (...)` using `idx_issues_type`, and check both columns in a single `PRAGMA table_info(issues)` pass.
3. **Eliminate `parseDBTime` trial-loop overhead (`coverage.go:420-427`, `store.go`):**
   - Fast-path ISO-8601 UTC (`len(s) >= 20 && s[10] == 'T' && s[len(s)-1] == 'Z'`) directly with `time.RFC3339` (or scan `sql.NullTime`), avoiding repeated `time.Parse` miss allocations across 300k–1M timestamps.

- **Acceptance:** `BenchmarkExportDashboard_3k_365d` drops from **717 ms** to **<50 ms** (>14× speedup); SQL query count per `ExportDashboard` drops from 25–50+ to ≤8.

---

#### Workstream 4.2 — Memory-Bounded `BuildAll` & Chunked `pruneObsoleteGenerations`
**Targets:** `pkg/metrics/build.go`

1. **Drop redundant `ORDER BY` in `loadAllEvents` (`build.go:1007-1025`):**
   - `ReplayStatus`, `ReplayScalar`, and `ReplayMembership` already sort per-issue events; removing `ORDER BY issue_key, changed_at` eliminates the 500k-row `USE TEMP B-TREE FOR ORDER BY`.
   - Fast-path `len(events) <= 1` and `isSorted` checks in `ReplayStatus`/`ReplayScalar` (`status_replay.go:93`, `scalar_replay.go:175`).
   - Parse `From`/`To` once per event in `ReplayMembership` (`membership.go:108-193`) and store intervals by value.
2. **Batch `buildLocked` by issue-key slices (`build.go:240-310`):**
   - Load, replay, and write staged facts in batches of **5,000 issues** (ordered by `key`, fetching only that batch's `changelog` rows via chunked `IN`), releasing memory between batches. Staged rows remain invisible until the atomic generation pointer swap.
   - Hoist `scalarVals`/`dest` allocations outside `for rows.Next()` in `loadSources` (`build.go:904-905`).
3. **Chunk `pruneObsoleteGenerations` & fix `Incremental` count (`build.go:331-405, 467-470`):**
   - Find obsolete generations via recursive skip-scan (like `coverage.go:336`) instead of 3 full `SELECT DISTINCT generation` index scans.
   - Delete obsolete fact rows in 5,000-row chunked transactions (`DELETE FROM ... WHERE rowid IN (SELECT rowid FROM ... WHERE generation = ? LIMIT 5000)`) so SQLite write locks stay <10 ms and WAL stays compact.
   - In `Incremental`, update `issue_count` via `RowsAffected()` delta instead of `SELECT COUNT(*) FROM fact_issue_flow`.

- **Acceptance:** Peak RSS during `BuildAll` on 100k issues stays <150 MB (flat vs cohort size); `pruneObsoleteGenerations` holds write locks <20 ms per chunk.

---

#### Workstream 4.3 — Live Dashboard Concurrency & Predicate Pushdown
**Targets:** `pkg/metrics/dashboard/live/engine.go`, `query.go`, `explore.go`

1. **Pool DuckDB workers (or serve simple panels via SQLite `ReadDB()`):**
   - Replace the single mutex-guarded DuckDB subprocess with a small worker pool (`min(4, runtime.NumCPU())` read-only DuckDB processes behind a buffered channel), eliminating head-of-line blocking across concurrent dashboard panels.
2. **Restore SQLite predicate pushdown (`query.go:220-355`):**
   - Compare RFC3339 date bounds as ISO strings (`f.resolved >= '2025-01-01'`) instead of `TRY_CAST(f.resolved AS TIMESTAMP) >= DATE '...'` so DuckDB's SQLite scanner pushes range filters into SQLite indexes.
   - Scope `changelogCountJoin` (`query.go:43-47`) by active project/issue filters when present.
3. **Eliminate `inferType` 300k-parse storm (`explore.go:194-260`):**
   - Trust `DESCRIBE` column types for non-`VARCHAR` columns; for `VARCHAR` columns, sample at most the first 200 non-null rows and guard `isDate` with a quick digit/length prefix check before trying 6 `time.Parse` layouts.

- **Acceptance:** 8 concurrent `/q` requests execute in parallel (~3–4× lower page-load latency on cache miss); `/explore/sql` on 5,000 rows spends <5 ms in Go post-processing.

---

### Phase 5: Library Embedder Ergonomics, Cancellation & Streaming I/O

---

#### Workstream 5.1 — Context Cancellation & Cancellable Locking
**Targets:** `pkg/query/engine.go`, `pkg/metrics/service.go`, `pkg/metrics/store.go`, `pkg/metrics/lock.go`, `pkg/mcp/tools_metrics.go`

1. **Add context-aware entry points (v7 additive):**
   - `(*query.Engine).ExecuteContext(ctx context.Context, sql string) (*Results, error)` (existing `Execute` delegates with `context.Background()`), using `db.ReadDB().QueryContext(ctx, ...)`.
   - `(*metrics.Service).ComputeContext(ctx context.Context, q Query) (*Result, error)` threading `ctx` through all `store.QueryContext` / `QueryRowContext` calls.
   - Update `pkg/mcp/tools_metrics.go:160-183` (`computeMetricBounded`) and `internal/cli/metrics.go` to call `ComputeContext(ctx, q)` so cancelled/timed-out requests abort SQLite via `sqlite3_interrupt` immediately with zero leaked goroutines or connections.
2. **Context-aware `AcquireLockContext(ctx, dbPath)` (`pkg/metrics/lock.go:40-75`):**
   - Use non-blocking `LOCK_EX | LOCK_NB` with jittered backoff (5 ms → 100 ms) checking `ctx.Done()` so callers never hang indefinitely waiting on a cross-process rebuild.

- **Acceptance:** Cancelling `ctx` mid-query aborts a heavy SQLite query within <50 ms and leaves 0 background goroutines running.

---

#### Workstream 5.2 — Streaming Query/Output & Hard MCP Payload Caps
**Targets:** `pkg/query/engine.go`, `pkg/query/formatter.go`, `pkg/output/table.go`, `pkg/output/json.go`, `pkg/output/export.go`, `pkg/output/fields.go`, `pkg/mcp/tools_read.go`, `pkg/mcp/resources.go`

1. **Cut `pkg/query.Execute` allocations 3× and add streaming API:**
   - Hoist `ptrs := make([]any, len(cols))` outside `for rows.Next()`, append `vals` directly (no redundant `copy(row, vals)`), cutting slice allocations from $3R$ to $R+1$.
   - Add `(*Engine).QueryEachContext(ctx, sql, fn func(cols []string, row []any) error) error` for O(1)-RAM streaming exports.
   - Guard `resolveBuiltins`/`resolveSnippets` with `if !strings.Contains(sql, "{{")`; replace `strings.ToUpper` in `requireReadOnly` with `strings.EqualFold` on the 6-byte prefix.
2. **Optimize & stream `pkg/output`:**
   - Add `WriteCSV`, `WriteTSV`, `WriteMarkdown`, `WriteTable`, and `WriteOKQuery(w io.Writer, ...)` streaming writers (existing string/bytes helpers wrap them).
   - Pre-size `strings.Builder` in `Table`, replace `fmt.Fprintf(&sb, "%-*s", ...)` with static space-padding slices, reuse `strRow` across rows in `CSV`, use package-level `strings.NewReplacer` in `escapeTSV`/`escapeMD`, fast-path `int64`/`float64`/`bool` in `ValueStr` with `strconv`, use typed JSON envelopes in `output/json.go`, and short-circuit identity projections in `FilterColumns`.
   - Deduplicate `pkg/query/formatter.go:Table` by delegating to `pkg/output.Table`.
3. **Enforce hard MCP payload limits & read-only guard (`pkg/mcp/tools_read.go`, `resources.go`):**
   - Enforce a hard cap (e.g., `maxMCPRows = 500`, returning `truncated: true` when exceeded) across `handleSQLQuery`, `handleView`, `handleViewResource`, `handleQueryResource`, `handleSearch`, `handleJQLQuery`, and `handleJaiSet` bulk queries.
   - Enforce read-only SQL validation (`requireReadOnly`) on `jira://query/{sql}` (`resources.go:367-395`).
   - Add async / bounded execution option to `handleJaiSync` (`tools_sync.go:92-190`) so long syncs don't time out MCP clients.

- **Acceptance:** `BenchmarkExecute_10k` drops slice allocs by ≥60%; `BenchmarkCSV_10k` / `BenchmarkTable_10k` drop peak memory by ≥50%; `jira://query/` rejects non-SELECT statements and caps rows at 500.

---

#### Workstream 5.3 — Configurable `store.OpenOptions`, Lazy Read Pool & Metadata Cache
**Targets:** `pkg/store/db.go`, `pkg/store/fields.go`, `pkg/store/issues.go`

1. **Lazy-initialize `readDB` pool (`pkg/store/db.go:48-131`):**
   - Defer `openReadPool(path)` via `sync.Once` on first `ReadDB()` call (or provide `OpenWithOptions(path string, opts OpenOptions)` allowing short-lived CLI commands and multi-DB embedders to configure `SingleConn: true`, `WriterCacheKB`, `ReaderCacheKB`, `MaxReadConns`, and `OptimizeOnClose`).
   - Saves a connection open + 2 pragmas + ping on every write-only or single-query CLI invocation and lets embedders bound SQLite cache RAM below the current 192 MB ceiling.
2. **In-memory `field_map` & `summaryColumns` cache on `*store.DB` (`fields.go`, `issues.go:783-808`):**
   - Cache `FieldMapByJiraID()` and `summaryColumns()` under an `RWMutex` on `*store.DB`, invalidated automatically on `UpsertFieldMapping`, `UpsertFieldMappingsBatch`, `MarkFieldAsColumn`, `PromoteField`, and `EnsureColumn`.

- **Acceptance:** Warm CLI single-query `Open` + `GetIssueSummary` executes 0 `PRAGMA table_info` and 0 `field_map` queries on repeat calls; embedder with `SingleConn: true` allocates 1 SQLite connection total.

---

### Phase 6: Future v8 Breaking Cleanups (Deferred)

Track for the next major version (`v8`), when breaking API/config changes are permitted:
1. Remove obsolete TUI-only config structs/fields (`HierarchyConfig`, `DetailConfig`, `ColorRule`, `ViewConfig.StatusSummary`/`ColorRules`) from `pkg/config/config.go` and `defaults.go`.
2. Promote `context.Context` into core `store.Store`, `jira.JiraClient`, `query.Engine`, and `metrics.Service` method signatures directly (removing non-context legacy wrappers).
3. Evaluate contentless FTS5 (`content='', contentless_delete=1` on SQLite ≥3.43) to eliminate the 3–4× text duplication in `issues_fts_content` (~30–50% smaller DB files on disk).


---

### Phase 7: Post-Optimization Re-Assessment & Before/After Comparison

**Goal:** Empirically verify every claimed speedup, memory reduction, and query-plan improvement against the Phase 0 / initial assessment baselines (`docs/performance-assessment.md`), and publish a reproducible before-vs-after scorecard.

#### Task 7.1 — Re-Run Full Micro-Benchmark & `benchstat` Diff
- Run the complete Phase 0 benchmark suite (`go test -tags fts5 -run=^$ -bench=. -benchmem -count=6 ./pkg/...`) on the same hardware/OS configuration and compare against the saved Phase 0 baseline using `benchstat` (`ns/op`, `B/op`, `allocs/op`, statistical p-values).
- Re-run the exact empirical probe workloads from `docs/performance-assessment.md` §2.2:
  - Binary size (`-tags fts5 -trimpath -ldflags "-s -w"`) and cold CLI startup (`jai --help`, `jai db path`, stale `jai get` / `jai query`).
  - Sync extraction (1,000 issues, 200-entry `fieldMap`: target `140 ms → <25 ms`, `61 MB → <12 MB`, `883 → <180 allocs/issue`).
  - `UpsertIssueBundleTx` (3,000 issues) & `InsertChangelogBatch` (3,000 rows).
  - `metrics.Builder.BuildAll` (3k and 50k cohorts, including peak RSS).
  - `metrics.Service.Compute(MetricCFD)` at 90d / 365d / 730d (target `433 ms → <5 ms` at 730d) and `MetricWIP` at 365d (target `182 ms → <5 ms`).
  - `metrics.ExportDashboard` at 365d (target `717 ms → <50 ms`).
  - Live dashboard concurrent `/q` throughput (8 concurrent requests, cold vs warm cache) and forced-timeout recovery / goroutine-count stability.

#### Task 7.2 — Re-Verify `EXPLAIN QUERY PLAN` & Scale Profile
- Re-run all 10 `EXPLAIN QUERY PLAN` checks from `docs/performance-assessment.md` §2.3 against schema v28 and confirm zero unexpected `SCAN issues`, `SCAN fact_*`, or `USE TEMP B-TREE FOR ORDER BY` plans remain.
- Run `make check` and `make test-race` (`go test -tags fts5 -race ./...`) to confirm zero data races under new concurrency pools (`BulkFetch*Iter`, `SyncDevInfo`, DuckDB worker pool, `*store.DB` metadata cache).
- *(Optional, if live Jira credentials are available)* Re-run the `docs/sync-perf-optimization.md` full-sync wall-clock test to measure end-to-end two-stage full sync speedup.

#### Task 7.3 — Publish Before/After Comparison Report
- Add a **Before vs. After Scorecard** section to `docs/performance-assessment.md` (or a dated follow-up `docs/performance-results.md`) recording:
  - Exact baseline vs. optimized numbers (`ms`, `MB`, `allocs`, `RSS`, query count, binary size, index count) and multiplier speedups.
  - Any workstreams that missed their target metric, with CPU/heap `pprof` diagnosis and follow-up items.

- **Acceptance:** Every P0/P1 metric meets or beats its target in §4 (or has a documented `pprof`-backed explanation); `make check` and `make test-race` pass cleanly; before/after table is committed in `docs/`.
---

## 4. Summary Execution Matrix

| Phase / Workstream | Priority | Effort | Parallelizable With | Primary Target Metric |
|---|---|---|---|---|
| **0.1–0.2** Benchmark & Query-Plan Harness | P0 | S (0.5d) | — (prerequisite) | 100% hot-path benchmark + `EXPLAIN` coverage |
| **1.1** Live Dashboard Stability & Cache | P0 | M (1d) | 1.2, 1.3, 1.4 | 0 leaks/pipe desync; repeat `/q` <1 ms |
| **1.2** Sweep-Line CFD/WIP & Occupancy | P0 | S (0.5d) | 1.1, 1.3, 1.4 | CFD 365d: 226 ms → <5 ms; -99% allocs |
| **1.3** CLI & MCP Startup / Auto-Sync | P0 | S (0.5d) | 1.1, 1.2, 1.4 | Stale CLI read: 0 foreground HTTP calls; MCP startup <50 ms |
| **1.4** `DeleteIssuesTx` & Summary N+1 | P0 | S (0.5d) | 1.1, 1.2, 1.3 | 0 `fact_*` full scans on delete; $O(1)$ `field_map` query |
| **2.1** Migration v28 (Indexes & `users`) | P1 | M (1d) | 2.4 | -5 redundant indexes; +3 targeted indexes; `users` table |
| **2.2** JQL SQL & Memoized IDs | P1 | M (1d) | 2.3, 2.4 | 0 `SCAN issues` on `priority`/`!=`; <1 ms ID resolve |
| **2.3** Snippets & CLI/MCP N+1 Fixes | P1 | M (1.5d) | 2.2, 2.4 | 1 PUT/UPDATE on `update`; 1 SQL on `deps`/`fields --suggest` |
| **2.4** `UpsertIssueBundleTx` & DevLinks | P1 | M (1d) | 2.1, 2.2, 2.3 | 3× → 1× issue & FTS writes per synced issue |
| **3.1** Single-Pass Denormalize & Fast ADF | P1 | L (2d) | 3.2, 3.4 | Extraction: 140 ms → <25 ms / 1k issues (-80% allocs) |
| **3.2** HTTP Keep-Alive & Cooperative 429 | P1 | M (1d) | 3.1 | 100% conn reuse; zero 429 storms; paginated sprints |
| **3.3** Streaming Bulk & Two-Stage Sync | P1/P2 | L (2d) | 3.4 | Flat <150 MB bulk RSS; 5–10× faster full sync |
| **3.4** Column Reconcile & Parallel DevInfo | P2 | M (1d) | 3.3 | ~1000× less reconcile I/O; 8× faster devinfo |
| **4.1** Single-Load Dashboard & SQL Snapshots | P1 | L (2d) | 4.2, 4.3 | `ExportDashboard`: 717 ms → <50 ms |
| **4.2** Batched `BuildAll` & Chunked Prune | P2 | M (1.5d) | 4.1, 4.3 | Flat <150 MB build RSS; <20 ms prune lock |
| **4.3** Live Dashboard Pool & Pushdown | P2 | M (1.5d) | 4.1, 4.2 | 3–4× concurrent panel throughput |
| **5.1** Context Cancellation & `flock` | P2 | M (1.5d) | 5.2, 5.3 | <50 ms query abort; 0 leaked goroutines |
| **5.2** Streaming Query/Output & MCP Caps | P2 | M (1.5d) | 5.1, 5.3 | -66% export RAM; hard 500-row MCP cap |
| **5.3** `OpenOptions`, Lazy Pool & Cache | P2 | S (1d) | 5.1, 5.2 | Configurable RAM budget; 0 repeat `PRAGMA`/`field_map` |
| **7.1–7.3** Final Perf Re-Assessment & Comparison | P0 | S (0.5d) | — (final gate) | Full `benchstat` + `EXPLAIN` before/after scorecard; `test-race` clean |
