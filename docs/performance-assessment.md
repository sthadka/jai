# `jai` Performance Assessment Report

**Scope:** Full-stack performance audit of the `jai` CLI, TUI, MCP server, live metrics dashboard, and embeddable Go library (`github.com/sthadka/jai/v7`).  
**Method:** Forensic source audit across all 15 packages (147 Go source files, 99 test files), verified with live `EXPLAIN QUERY PLAN` analysis against schema v27 and micro-benchmarks on Apple Silicon (`darwin/arm64`, Go `1.27.4`, SQLite3 WAL + FTS5).
> **Update:** Following this assessment, the unused TUI (`internal/tui/`, `internal/cli/tui.go`) and its Charmbracelet dependencies (`bubbletea`, `bubbles`, `lipgloss`, plus 20 transitive modules) were removed, reducing `go.mod` from 37 → 14 dependencies and the release binary from `19 MB` → `18.4 MB`. See [`docs/performance-optimization-plan.md`](performance-optimization-plan.md) for the detailed hierarchical remediation plan.

---

## 1. Executive Summary

`jai` has a strong architectural foundation: SQLite WAL mode with a separated single-writer / multi-reader pool (`pkg/store/db.go`), chunked multi-row `INSERT`s for changelogs and metrics facts, streaming search pagination (`SearchAll`) with automatic 5,000-issue narrow projections, singleflight + cross-process `flock` coalescing on metric builds, and non-blocking `tea.Cmd` I/O in the TUI.

However, at **enterprise Jira Cloud scale (10k–100k issues, 500k+ changelog rows, 200+ custom fields)** — and even on interactive single-user workloads — the codebase exhibits **critical performance and scalability bottlenecks** across every major layer:

### Subsystem Health Scorecard

| Subsystem | Rating | Primary Bottleneck | Worst-Case Scaling |
|---|---|---|---|
| **`pkg/store`** | **Fair** | 21 indexes on `issues` (5 redundant across tables), standalone FTS5 3–4× text duplication & triple trigger firing per bundle, N+1 `field_map` queries in `GetIssuesSummaryByIDs`, full table scans on `fact_*` during `DeleteIssuesTx` | $O(\text{chunks} \cdot |F|)$ on deletes; $O(N)$ extra SQL queries on summary reads |
| **`pkg/sync`** | **Poor** | 1 `json.Marshal` + 10 full-issue `json.Unmarshal`s per issue (measured **62.5 KB & 883 allocs/issue**), serial cursor-chained full search without pipelining, `reconcileScan` reading/parsing full `issue_blobs.raw_json`, serial `SyncDevInfo` | ~6.25 GB transient heap / 100k issues; ~17 min for 10k serial devinfo calls |
| **`pkg/jira`** | **Fair** | Unbounded RAM buffering & serial batching in `BulkFetchChangelogs`/`BulkFetchIssues`, undrained HTTP bodies breaking keep-alive, 30s hard total `http.Client.Timeout`, double `UnmarshalJSON` on `Issue` and ADF, per-call `goldmark.New()` | 500 MB–3 GB peak RAM on 100k bulk fetches; cascading 429 storms |
| **`pkg/metrics`** | **Poor** | `cfd`/`wip` call `ix.Keys()` (alloc+sort all keys) inside the daily loop (**433 ms & 82.6 MB on just 3k issues × 730d**), `ExportDashboard` fires 20–50+ redundant full scans (**717 ms on 3k issues**), ignores pre-materialized `flow_occupancy` | $O(D \cdot N(\log N + \bar{I}))$ for CFD/WIP; 15–25s+ dashboard export at 50k issues |
| **`pkg/metrics/dashboard/live`** | **Critical** | All HTTP requests serialized on 1 mutex + 1 DuckDB subprocess pipe, zero response caching, goroutine leak & pipe desync on timeout, unbounded `stderr` memory leak, 150 ms global lock stall on empty results, `raw_json LIKE '%id%'` scans | 1-request-at-a-time throughput; permanent pipe corruption on timeout |
| **`pkg/query` & `pkg/jql` & `pkg/output`** | **Fair** | Index-defeating `COALESCE` in `!=`/`NOT IN`, unindexed `LOWER(priority)`, $O(R \cdot K)$ `json_each` OR-chains, unmemoized `IDResolver`, 3× memory buffering in `query.Execute` & `output.Table`/`CSV`/`JSON`, $O(T^2\text{–}T^3)$ `time_in_status` snippet | Full scans on common JQL filters; 3× dataset RAM on large exports |
| **`internal/cli`** | **Poor** | Synchronous Jira `VerifyAuth` HTTP round-trip on "non-blocking" auto-sync + immediately killed background goroutine + leaked `Store.Close()`, N+1 queries in `deps` & `fields --suggest`, full-blob `LIKE` in local JQL | +200–1000 ms latency (or offline hang) on every stale CLI read |
| **`pkg/mcp`** | **Poor** | Synchronous Jira HTTP calls block MCP server startup, N+1 PUTs/SQL in `jai_update`, unbounded payloads on `jai_view`/`jira://query/*`, un-cancellable SQLite query leaks past `jai_metrics` timeout | Startup handshake timeouts; agent context blowups; leaked DB queries |
| **`internal/tui`** | **Removed** | *(Removed after assessment; all TUI findings retired.)* | — |

### Top 10 Highest-Impact Findings

1. **Broken `DetailPane.Render()` cache (`internal/tui/detail.go:80-82`)**: Unmarshals `raw_json` and re-renders ADF word-by-word on *every single frame/scroll tick*.
2. **`cfd`/`wip` quadratic-ish daily loop (`pkg/metrics/flow.go:88-99`, `wip.go:68-76`, `cohorts.go:100-127`)**: $O(D \cdot N(\log N + \bar{I}))$ instead of $O(N \cdot \bar{I} + D)$ sweep-line — **433 ms / 82.6 MB / 1.98M allocs** on only 3,000 issues × 730 days.
3. **Live Dashboard DuckDB bottleneck & leaks (`pkg/metrics/dashboard/live/engine.go`)**: Global mutex over one subprocess, zero generation-keyed caching, goroutine leak + stdout stream desync on timeout, unbounded `stderr` memory leak, and 150 ms lock stall on empty queries.
4. **11× JSON round-trip per synced issue (`pkg/sync/engine.go:652-699`, `denormalize.go`)**: 1 `json.Marshal` + 10 `json.Unmarshal`s (+ 30–100 speculative sprint unmarshals + 4 round-trips per issue link) = **62.5 KB & 883 allocs/issue**.
5. **Synchronous `VerifyAuth` on CLI auto-sync (`internal/cli/root.go:162-199`) & MCP startup (`internal/cli/serve.go:48-55`)**: Blocks CLI reads and MCP handshake on live HTTP calls, then kills the CLI background worker on exit without closing SQLite.
6. **`ExportDashboard` 20–50× query amplification (`pkg/metrics/dashboard.go:108-174, 248-289`)**: Re-scans `fact_issue_flow` per month bucket and reloads `issues`/`fact_field_interval` repeatedly (**717 ms on 3k issues** — 14× slower than rebuilding all facts).
7. **Unbounded memory + serial batching in `BulkFetchChangelogsWithOptions` & `BulkFetchIssues` (`pkg/jira/client.go:349-400`, `bulk.go:88-123`)**: Buffers 500 MB–3 GB in RAM at 100k issues and serializes 100–1,000 HTTP calls.
8. **`DeleteIssuesTx` full table scans on `fact_*` (`pkg/store/sync_meta.go:269-273`)**: `WHERE issue_key IN (...)` has no leading `issue_key` index on `fact_field_interval`, `fact_issue_flow`, or `fact_issue_membership` — 3 full table scans per 200 deleted issues.
9. **`reconcileScan` & `jqlIDResolver` full `issue_blobs.raw_json` scans (`pkg/sync/reconcile.go:252`, `internal/cli/query.go:336`, `live/explore.go:539`)**: Reads and parses gigabytes of raw JSON blobs to diff 1 scalar field (`rank`) or resolve 1 user ID.
10. **Index-defeating JQL SQL (`pkg/jql/translate.go:462-511`) & `GetIssuesSummaryByIDs` N+1 (`pkg/store/issues.go:898-915`)**: `COALESCE` wrappers and unindexed `LOWER(priority)` force full `issues` scans; `GetIssuesSummaryByIDs` runs 1 `field_map` SQL query per returned row.

---

## 2. Empirical Baselines & Query Plan Verification

### 2.1 Codebase & Binary Footprint

- **Go packages:** 15 packages, 147 non-test `.go` files, 99 `_test.go` files, **0 `func Benchmark*` (`*testing.B`) benchmarks** in the entire repository.
- **Release binary (`-tags fts5 -trimpath -ldflags "-s -w"`):** `19 MB` (CGO SQLite3 + FTS5 + Bubbletea/Lipgloss + `mcp-go` + `goldmark` + embedded dashboard/ECharts assets).
- **Cold CLI startup (no DB/network):**
  - `jai --help`: median **12.8 ms** (min 12.6 ms)
  - `jai db path`: median **13.3 ms** (min 12.9 ms)
- **SQLite `store.Open` / `Close` (empty file DB, schema v27):**
  - Cold open (create + 27 migrations): **15.28 ms**
  - Warm open (9 write pragmas + migration check + read pool open & ping): **1.05 ms** (avg of 5)
  - Warm close (close read pool + `PRAGMA optimize` + close writer): **0.28 ms** (avg of 5 on empty DB; can spike on large DBs when `PRAGMA optimize` triggers `ANALYZE`)

### 2.2 Measured Micro-Benchmarks (`darwin/arm64`)

| Workload | Cohort / Parameters | Wall Time | Throughput | Memory Allocated | Heap Allocs |
|---|---|---:|---:|---:|---:|
| Sync extraction (`Marshal` + `Denormalize` + `Extract*`) | 1,000 issues, 200-entry `fieldMap` | **140 ms** | 7,144 issues/s | **61.0 MB** (62.5 KB/issue) | **882,877** (883/issue) |
| `UpsertIssueBundleTx` (1 tx, minimal fields) | 3,000 issues | **112 ms** | 26,786 issues/s | — | — |
| `InsertChangelogBatch` (90-row multi-insert) | 3,000 rows | **11 ms** | 272,727 rows/s | — | — |
| `metrics.Builder.BuildAll` | 3,000 issues, 6,000 intervals | **50 ms** | 60,000 issues/s | — | — |
| `TestGate_EndToEndReconciledBenchmark` (`Compute` ×4) | 3,000 issues (`cycle`, `throughput`, `net_flow`, `aged_open`) | **35 ms** | — | — | — |
| `metrics.Service.Compute(MetricCFD)` | 3,000 issues × **90 days** | **67 ms** | — | **22.1 MB** | **502,441** |
| `metrics.Service.Compute(MetricCFD)` | 3,000 issues × **365 days** | **226 ms** | — | **51.9 MB** | **1,327,999** |
| `metrics.Service.Compute(MetricCFD)` | 3,000 issues × **730 days** | **433 ms** | — | **82.6 MB** | **1,978,240** |
| `metrics.Service.Compute(MetricWIP)` | 3,000 issues × **365 days** | **182 ms** | — | — | — |
| `metrics.ExportDashboard` | 3,000 issues × **365 days** | **717 ms** | — | — | — |

### 2.3 Verified `EXPLAIN QUERY PLAN` Results (Schema v27)

Executed directly against a live DB initialized by `store.Open`:

| Query Source | SQLite Plan | Assessment |
|---|---|---|
| `DeleteIssuesTx` → `fact_field_interval` | `SCAN fact_field_interval` | **Full table scan** per 200-key chunk |
| `DeleteIssuesTx` → `fact_issue_flow` | `SCAN fact_issue_flow` | **Full table scan** per 200-key chunk |
| `DeleteIssuesTx` → `fact_issue_membership` | `SCAN fact_issue_membership` | **Full table scan** per 200-key chunk |
| `pkg/jql` `ciNeq` (`lower(COALESCE(status,'')) NOT IN ...`) | `SCAN issues` | Defeats `idx_issues_status_lower` |
| `pkg/jql` `ciEq` (`lower(priority) = lower('High')`) | `SCAN issues` | Defeats `idx_issues_priority` & `idx_issues_type_lower_prio` |
| `pkg/jql` `ORDER BY priority` | `SCAN issues` + `CORRELATED SCALAR SUBQUERY 1` + `SEARCH p` + `USE TEMP B-TREE FOR ORDER BY` | `priorities` has no index on `name` |
| `pkg/jql` `arrayIn` (`OR` of `EXISTS json_each`) | `SCAN issues` + $K\times$ `CORRELATED SCALAR SUBQUERY` + `SCAN json_each` | Parses JSON array $K$ times per row |
| `metrics.loadAllEvents` (`ORDER BY issue_key, changed_at`) | `SEARCH changelog USING INDEX idx_changelog_field_issue_time` + `USE TEMP B-TREE FOR ORDER BY` | Redundant 500k-row temp B-tree sort (Go re-sorts) |
| `metrics.pruneObsoleteGenerations` | `SCAN fact_field_interval USING COVERING INDEX idx_ffi_gen_issue` | Full index scan across active generation |
| `jqlIDResolver` (`WHERE b.raw_json LIKE '%...%'`) | `SCAN i USING INDEX idx_issues_assignee` + `SEARCH b USING INDEX sqlite_autoindex_issue_blobs_1` | Reads & substring-scans **every** `raw_json` blob |

---

## 3. Subsystem Deep Dives

### 3.1 Storage Layer (`pkg/store/`)

#### Strengths
- **WAL + Read/Write Pool Separation** (`pkg/store/db.go:17-88, 162-180`): Writer locked to `SetMaxOpenConns(1)` to avoid `SQLITE_BUSY` write contention; separate read-only pool (`mode=ro&_query_only=1`) scales to `min(8, max(4, NumCPU))` concurrent readers with `PRAGMA temp_store=MEMORY` and `mmap_size=256MB`.
- **Vertical Partitioning** (`pkg/store/migrations.go:571-642`): Heavy `raw_json` and `comments_text` columns were moved out of `issues` into `issue_blobs`, keeping the core `issues` B-tree compact for scans.
- **Multi-Row Changelog Batching** (`pkg/store/changelog.go:42-100`): Packs 90 rows (900 bind params) per `INSERT OR IGNORE` statement inside one transaction (**272k rows/s**).
- **`ON CONFLICT` Rowid Stability** (`pkg/store/comments.go:9-17`, `issues.go:154-162`): Avoids `INSERT OR REPLACE` delete+insert churn.

#### Bottlenecks & Findings

| Sev | Location & Symbol | Issue & Impact | Recommendation |
|---|---|---|---|
| **Critical** | `pkg/store/sync_meta.go:228-239, 269-273` (`DeleteIssuesTx`, `PruneProjects`) | **Full table scans on all 3 metrics fact tables per 200-key chunk.** `DELETE FROM fact_field_interval / fact_issue_flow / fact_issue_membership WHERE issue_key IN (...)` has **no index leading with `issue_key`** (all PKs/indexes lead with `generation`). Pruning 10k issues (50 chunks) triggers 150 full scans of fact tables. | Either query the small set of existing generations (`SELECT generation FROM metrics_generation`) and delete with `WHERE generation IN (...) AND issue_key IN (...)` (hits the existing `(generation, issue_key)` PKs with zero new indexes!), or add `issue_key` indexes. Also skip explicit deletes on `comments`/`issue_blobs` that already `ON DELETE CASCADE` (or delete them once without double work). |
| **High** | `pkg/store/issues.go:866-927` (`GetIssuesSummaryByIDs`, `mergeCustomFields`, `summaryColumns`) | **N+1 `field_map` query per row + repeated `PRAGMA table_info`.** Inside `for rows.Next()`, calls `db.mergeCustomFields(res)` → `db.fieldNamesByJiraID(ids)` (`SELECT jira_id, name FROM field_map WHERE jira_id IN (...)`) **once per issue**. Fetching 500 summaries executes 501 SQL queries + 1 `PRAGMA table_info(issues)`. | Load `field_map` once before the loop (or cache `field_map` and `summaryColumns` on `*DB` with invalidation on `UpsertFieldMapping`/`EnsureColumn`). |
| **High** | `pkg/store/schema.go:40-48`, `pkg/store/migrations.go:502-562, 668-726` | **Index bloat (21 indexes on `issues`, 6 on `changelog`) + 5 strictly redundant indexes + 3–4× FTS5 storage amplification.**<br>• **Redundant indexes** (leftmost prefixes of existing indexes):<br>  1. `idx_issues_project(project)` ⊂ `idx_issues_proj_cl_sync(project, changelog_synced_at, updated)`<br>  2. `idx_comments_issue(issue_key)` ⊂ `idx_comments_issue_created_desc(issue_key, created DESC, id DESC)`<br>  3. `idx_changelog_issue(issue_key)` ⊂ `idx_changelog_issue_time_desc(issue_key, changed_at DESC, id DESC)`<br>  4. `idx_ffi_gen_issue(generation, issue_key)` ⊂ `PK(generation, issue_key, field, seq)`<br>  5. `idx_fim_gen_issue(generation, issue_key)` ⊂ `PK(generation, issue_key, dimension, seq)`<br>• **FTS5 duplication:** Migration 25 recreated `issues_fts` as a standalone content-storing FTS5 table, duplicating `summary`, `description`, `comments_text`, and `labels` inside `issues_fts_content` — 4× storage for comment text (`comments.body` → `issue_blobs.comments_text` → `issues_fts_content` → `issues_fts_data`) and 3× for descriptions. | Drop all 5 strictly redundant indexes in migration v28 (immediate write speedup and smaller DB/WAL on `issues`, `changelog`, `comments`, and `fact_*`). Evaluate `content=''` (contentless) or external-content FTS5 (`content='issues'` + separate comments FTS or contentless with `contentless_delete=1` in SQLite 3.43+) to cut DB size by 30–50%. |
| **High** | `pkg/store/issues.go:258-420` (`UpsertIssueBundleTx`, `buildUpsertIssue`) | **3× `UPDATE issues` + 3× `issues_fts` trigger firings + per-row SQL string rebuild.** For each issue with comments & attachments in a bundle:<br>1. `buildUpsertIssue` allocates 4 slices + ~60 `fmt.Sprintf` strings + `sort.Strings` on every single row just to build a ~2 KB map key `issueStmts[query]`.<br>2. Initial upsert fires `issues_fts_insert`/`update` (with subquery to `issue_blobs`).<br>3. `issue_blobs` upsert fires `issue_blobs_fts_insert`/`update` (FTS write #2).<br>4. `UpdateCommentsText` runs `GROUP_CONCAT` over `comments`, updates `issue_blobs` (FTS write #3!), then runs `UPDATE issues SET synced_at = ?` (already set in step 2!).<br>5. `UpdateAttachments` runs a 3rd `UPDATE issues SET attachment_count = ?`. | 1. Include `attachment_count` directly in `Issue` / `buildUpsertIssue`.<br>2. Delete the redundant `UPDATE issues SET synced_at` in `UpdateCommentsText` inside `UpsertIssueBundleTx`.<br>3. Compute `comments_text` in Go from `b.Comments` (when full comments are present) and pass it in the single `issue_blobs` upsert, eliminating the `GROUP_CONCAT` query and 2 redundant FTS5 writes.<br>4. Cache `buildUpsertIssue` SQL by a lightweight key (sorted extra-column names joined by `,` or a fixed struct schema) instead of formatting 60 `SET` clauses per row. |
| **Medium** | `pkg/store/dev_links.go:51-115` (`UpsertDevLinksBatch`, `UpsertDevLinksTx`) | **Re-prepares `INSERT INTO dev_links` per issue inside batch tx.** Calls `UpsertDevLinksTx` in a loop, which calls `tx.Prepare` + `defer stmt.Close()` and un-prepared `DELETE`/`UPDATE` for every single issue. | Hoist `delStmt`, `insStmt`, and `updStmt` preparation once outside the loop in `UpsertDevLinksBatch`. |
| **Medium** | `pkg/store/db.go:48-131` (`Open`, `openReadPool`, `Close`) | **Eager read pool + 9 pragmas + `PRAGMA optimize` on every short-lived CLI open/close.** `Open` opens 2 SQLite connections (`Ping()` forces immediate read-pool connect) and sets `_cache_size=-16000` (16 MB × 8 conns = up to 128 MB cache in long-lived servers, plus 64 MB writer cache = 192 MB). | Lazy-initialize `readDB` via `sync.Once` on first `ReadDB()` call (or provide `OpenReadOnly` / `OpenSingleConn` option for short-lived CLI commands). |

---

### 3.2 Sync Engine (`pkg/sync/`)

#### Strengths
- **Two-Stage Delta Sync (`pkg/sync/delta.go:285-554`)**: Probes `fields=["updated"]` at `maxResults=5000`, batch-diffs against SQLite, and hydrates only changed IDs via `BulkFetchIssues`.
- **Parallel Multi-Source & Parallel Bulk Changelog Sync** (`pkg/sync/engine.go:467-478, 893-968`): Proven 1.55×–1.65× speedup in `docs/sync-perf-optimization.md`.
- **Slim Field Projection Option** (`pkg/sync/delta.go:56-85`): Avoids heavy `attachment`/`worklog`/unconfigured custom fields when configured.

#### Bottlenecks & Findings

| Sev | Location & Symbol | Issue & Impact | Recommendation |
|---|---|---|---|
| **Critical** | `pkg/sync/engine.go:650-701`, `delta.go:466-499`, `denormalize.go:63-293, 470-697` | **1 `json.Marshal` + 10 full-issue `json.Unmarshal`s per issue (+ 30–100 speculative sprint unmarshals + 4 marshal/unmarshals per link).**<br>1. `apiIssue` is already decoded from HTTP; `syncSource` re-marshals it (`json.Marshal(apiIssue)`).<br>2. `Denormalize` unmarshals `raw` → `apiIssue`, `Fields` → `IssueFields`, `Fields` → `rawFields` (3×).<br>3. `extractSprintFromRawFields` runs `json.Unmarshal(rawVal, &sprints)` on **every** `customfield_*` key (30–100 failing unmarshals per issue!).<br>4. `extractStartDate` scans the **entire** `fieldMap` (200–2000 entries) calling `strings.ToLower(strings.TrimSpace(...))` twice per entry on every issue.<br>5. Custom field loop iterates all of `fieldMap` instead of the much smaller `rawFields`.<br>6. `ExtractIssueLinks` (2×), `ExtractComments` (2×), and `ExtractAttachments` (3×, including a completely unused `fields` unmarshal at `denormalize.go:646`!) each re-unmarshal `raw` from scratch.<br>7. `extractLinkedSummary` & `extractLinkedStatus` (`denormalize.go:522-569`) do **4 `json.Marshal`/`Unmarshal` round-trips per link** on an already-typed Go struct!<br>**Measured:** **140 ms, 61.0 MB, 882,877 allocs** per 1,000 issues (**62.5 KB & 883 allocs/issue**). | Introduce a single-pass `DenormalizeBundle(apiIssue *jira.Issue, compiled *CompiledFieldMap) (*db.IssueBundle, error)`:<br>• Precompile `CompiledFieldMap` once per sync (pre-resolved `sprintFieldID`, `startDateFieldIDs`, non-system custom fields).<br>• Unmarshal `apiIssue.Fields` **once** into `rawFields` (or one struct + `rawFields`), extract issue, links, comments, and attachments in one pass.<br>• Access `InwardIssue.Fields.Summary` / `.Status.Name` directly with typed fields on `jira.LinkedIssue` (0 JSON round-trips).<br>• Iterate `rawFields` (sparse) instead of `fieldMap` (dense).<br>**Expected speedup:** **5–8× faster extraction, ~80% fewer allocations.** |
| **High** | `pkg/sync/engine.go:619-724` (`syncSource`) | **Full sync serializes cursor-chained search + CPU extraction + SQLite write.** `docs/sync-perf-optimization.md` proved the serial search phase (146s for 9.7k issues) is the #1 remaining wall-clock bottleneck. Two compounding issues:<br>1. Page $N$ extraction & `UpsertIssueBundleTx` block before requesting page $N+1$.<br>2. Full sync fetches full payloads via `/search/jql` (`maxResults=100`, 100 serial cursor-chained requests per 10k issues) instead of two-stage full sync (Stage 1: `fields=["key"]` at `maxResults=5000` = 2 requests; Stage 2: parallel `BulkFetchIssues` across 8–16 workers). | 1. **Quick win:** Pipeline `SearchAll` with a 2-buffered page channel so HTTP fetch of page $N+1$ overlaps extraction + SQLite write of page $N$.<br>2. **Major win (5–15× faster full sync):** Implement two-stage full sync (`SearchAllWithOptions` narrow `maxResults=5000` ID scan → parallel `BulkFetchIssues` worker pool), reusing the same path as `DeltaSync`. |
| **High** | `pkg/sync/reconcile.go:252-276, 395-481, 528-561` (`reconcileScan`, `applyReconcileValues`, `rawFieldEqual`) | **Multi-GB `raw_json` reads & unbounded RAM on rank reconcile.**<br>1. `reconcileScan` calls `GetIssuesRawJSON(keys)` and full-unmarshals `raw_json` for **every scanned issue** just to compare 1 scalar column (`rank`). On 50k issues × 20 KB = **1 GB read + 100k JSON unmarshals**.<br>2. `rawFieldEqual` calls `normalizeRaw` (`json.Unmarshal` + `json.Marshal`) on both sides even when `bytes.Equal(a, b)` is already true.<br>3. `applyReconcileValues` buffers ALL drifted issues (`var items []*db.IssueUpsert`, full `RawJSON` included) in memory before upserting in one giant transaction — **1–2 GB RAM** during a LexoRank rebalance. | 1. Fast-path `if bytes.Equal(a, b) { return true }` in `rawFieldEqual`.<br>2. Read promoted reconcile columns directly (`SELECT key, "rank" FROM issues WHERE key IN (...)`) or `json_extract(custom_fields, ...)` instead of `issue_blobs.raw_json` (~1000× less I/O).<br>3. Update only the reconciled column(s) in SQL (or stream-patch in bounded 500-row chunks) when above `maxReconcileRefetch`. |
| **High** | `pkg/sync/devinfo.go:13-88` (`SyncDevInfo`) | **Strictly sequential HTTP calls over ALL issues in project.** Queries every issue with an ID (even closed issues untouched for years) and calls `client.GetDevInfo(ctx, issue.id)` sequentially. At 100 ms RTT × 10k issues = **1,000 s (~17 min)**. | Parallelize across `e.concurrency()` workers (respecting rate limiter) and filter to issues updated since last devinfo sync (or open issues). |
| **Medium** | `pkg/sync/sprint.go:28-124` (`SyncSprints`), `pkg/sync/background.go:113` (`runSync`), `pkg/sync/engine.go:1142` (`inferColumnName`) | **Serial sprint/board sync, per-tick priority sync, per-call regex compile.**<br>• `SyncSprints` fetches boards, sprints, and active sprint issues sequentially.<br>• `BackgroundWorker.runSync` calls `SyncPriorities` (HTTP GET + full table replace) on every tick, unlike `DiscoverFields` (1h TTL).<br>• `inferColumnName` compiles `regexp.MustCompile("[^a-z0-9]+")` on every call. | Parallelize board/sprint fetches with `e.concurrency()`; gate `SyncPriorities` with the 1h metadata TTL; hoist `nonAlnumRe` to package level. |

---

### 3.3 Jira HTTP Client & ADF/Markdown (`pkg/jira/`)

#### Strengths
- Streaming `SearchAll` / `SearchAllWithOptions` push-iterator with automatic `maxResults=5000` narrow-field detection (`client.go:487-585`).
- Single-request `SearchApproximateCount` (`client.go:589-603`) and smart `BulkFetchBatchLimit` (1,000 scalar vs 100 full, `bulk.go:47-81`).
- Non-blocking `x/time/rate.Limiter` with zero-cost observer fast path (`ratelimit.go:57-70`), gzip support, and zero `regexp` usage.

#### Bottlenecks & Findings

| Sev | Location & Symbol | Issue & Impact | Recommendation |
|---|---|---|---|
| **Critical** | `pkg/jira/client.go:349-400` (`BulkFetchChangelogsWithOptions`) | **Unbounded RAM buffering + strictly sequential batching.** Accumulates all `BulkChangelogEntry` structs across all 1,000-issue batches and pages into an un-preallocated `var all []BulkChangelogEntry` before returning. At 100k issues (1.5M–3M entries) = **500 MB–1.5+ GB RAM** before SQLite persistence. | Add a streaming iterator `BulkFetchChangelogsIter` (analogous to `SearchAll`) and parallelize independent batches with a bounded worker pool. |
| **Critical** | `pkg/jira/types.go:292-550` (`ADFToPlaintext`, `ADFToMarkdown`) | **Double full-ADF `json.Unmarshal` + unused `Marks`/`Attrs` allocs + $O(N \cdot \text{depth})$ `strings.Builder` copying.** Always tries `json.Unmarshal(raw, &s)` first (scanning entire `{...}` ADF JSON before failing), then parses again into `adfNode` (allocating `Marks`/`Attrs` unused by plaintext). Each recursive node creates a new `strings.Builder` and returns `.String()`, copying child text at every nesting level. | Peek first non-whitespace byte (`'"'` vs `'{'`) to eliminate the failed unmarshal. Use a lightweight `adfPlainNode` struct without `Marks`/`Attrs` for plaintext. Thread a single `*strings.Builder` through recursive calls ($O(N)$ total). |
| **High** | `pkg/jira/bulk.go:88-123` (`BulkFetchIssues`) | **Sequential chunking + un-preallocated full-result accumulation.** 10k full issues = 100 serial calls (~30–50s); 100k full issues = 1,000 serial calls (5–8 min) and **500 MB–3 GB** peak RAM. | Preallocate `make([]*Issue, 0, len(idsOrKeys))`; add streaming batch iterator + concurrent worker pool respecting `c.limiter`. |
| **High** | `pkg/jira/client.go:83-91, 173, 196, 240, 260`, `write.go:147, 165, 183` | **Broken HTTP/1.1 keep-alive reuse + hard 30s total `Client.Timeout` + `MaxIdleConnsPerHost: 2`.** Undrained `resp.Body` on 429/5xx retries, 2xx writes, and post-`json.Decoder` trailing bytes forces TCP+TLS reconnects (+50–200 ms). Hard 30s total timeout can abort large multi-MB 5,000-issue or 10,000-changelog responses mid-transfer. | Drain `io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))` before `Close()`. Clone `http.DefaultTransport` with `MaxIdleConnsPerHost: 32`, `ResponseHeaderTimeout: 30s`, and context-driven or ≥120s total timeout. |
| **High** | `pkg/jira/client.go:169-192` (`doRequest`) | **Uncoordinated 429 backoff.** Only the single goroutine hitting HTTP 429 sleeps for `Retry-After`; sibling workers keep hammering Jira and exhaust `maxRetries = 3`. | Add a shared `pauseUntil atomic.Int64` on `Client` checked before `c.limiter.Wait(ctx)` so all workers honor `Retry-After` cooperatively. |
| **High** | `pkg/jira/types.go:26-55` (`Issue.UnmarshalJSON`, `flexID`) | **Double full-issue JSON scan + 3rd `json.Unmarshal` per ID.** `Issue.UnmarshalJSON` forces `encoding/json` to buffer and re-scan the entire multi-KB issue object; `flexID` calls `json.Unmarshal` again on every quoted ID. | Remove `Issue.UnmarshalJSON`; make `type FlexID string` with a fast zero-reflection `UnmarshalJSON` (strip surrounding quotes directly). |
| **High** | `pkg/jira/markdown.go:21-38` (`MarkdownToADF`) | **Rebuilds `goldmark.New(WithExtensions(GFM))` on every call** + allocates `map[string]interface{}` AST nodes. | Hoist `gfmMarkdown` to a concurrency-safe package-level var; use typed ADF output structs. |
| **High** | `pkg/jira/client.go:650-671` (`GetSprints`, `GetSprintIssues`) | **Missing pagination** (correctness + completeness limit at Agile's 50-item page cap). | Loop `startAt` until `isLast` / empty page, matching `GetBoards`. |

---

### 3.4 Metrics Engine & Live Dashboard (`pkg/metrics/`, `pkg/metrics/dashboard/live/`)

#### Strengths
- **Coalesced Builds** (`build.go:175-236`): Lock-free `ReadDB` fast path, in-process singleflight, cross-process `flock` double-check, chunked 5,000-row write transactions with 60–90-row multi-row `INSERT`s (**50 ms** for 3,000 issues / 6,000 intervals).
- **Recursive Skip-Scan** (`coverage.go:336-344`) for distinct changelog fields and pre-materialized `fact_issue_membership` fast path for sprints (`sprints.go:176-182`).

#### Bottlenecks & Findings — Core Metrics (`pkg/metrics/`)

| Sev | Location & Symbol | Issue & Impact | Recommendation |
|---|---|---|---|
| **Critical** | `pkg/metrics/flow.go:88-99`, `wip.go:68-76`, `cohorts.go:100-127` (`cfdProvider`, `wipProvider`, `IntervalIndex.Keys`/`At`) | **$O(D \cdot N(\log N + \bar{I}))$ daily loop.** Both providers call `ix.Keys()` — which allocates and `sort.Strings`-sorts all $N$ keys — **inside** `for _, day := range DailySamples(from, to)`, and `ix.At` linearly scans each issue's intervals.<br>**Measured (3k issues):** 90d = **67 ms / 22.1 MB**, 365d = **226 ms / 51.9 MB**, 730d = **433 ms / 82.6 MB / 1.98M allocs**. At 50k issues × 730d → **10+ seconds & >1.5 GB allocated** per query. | Replace with an **$O(N \cdot \bar{I} + D)$ difference-array sweep-line**: map each interval `[EnteredAt, ExitedAt)` to day indices `[s, e)`, increment `diff[stage][s]++` / `diff[stage][e]--`, and prefix-sum. Expected speedup: **50–100× faster, >99% fewer allocations.** |
| **Critical** | `pkg/metrics/dashboard.go:108-174, 248-289` (`ExportDashboard`, `monthlyPercentileSection`) | **20–50+ redundant full table scans per export.** Calls `svc.Compute` in a per-month loop for `cycle_time` and `lead_time` (reloading all of `fact_issue_flow` 12–480 times!), plus 5 separate full `issues` scans, 2 full `Intervals` scans, and 3 metadata queries per `Compute`.<br>**Measured (3k issues × 365d):** **717 ms** (14× slower than `BuildAll`). | Load `FlowRows`, `issues`, and `Intervals` **once** per `ExportDashboard` (or introduce a shared `Snapshot` compute context). Group `FlowRows` into `YYYY-MM` buckets in a single pass. |
| **High** | `pkg/metrics/flow.go:170-213` (`flowOccupancyProvider.Compute`) | **Ignores pre-materialized `fact_issue_flow.flow_occupancy`.** Loads all 500k+ `status` rows from `fact_field_interval`, builds an `IntervalIndex`, and recomputes occupancy in Go even though `build.go:793-813` already persisted `flow_occupancy` on `fact_issue_flow`. | Read `fr.FlowOccupancy` directly from `FlowRows` (already loaded on line 172). |
| **High** | `pkg/metrics/build.go:240-310, 331-405` (`buildLocked`, `pruneObsoleteGenerations`) | **Double-buffering in RAM during rebuild + unbounded single-tx DELETE.** `loadSources` + `replaySources` hold all `issues`, `changelog`, and `stagedFacts` simultaneously (hundreds of MB to >1 GB at 100k issues). `pruneObsoleteGenerations` runs 3 full index scans (`SELECT DISTINCT generation`) and deletes 500k–1M rows in **one** write-blocking transaction. | Partition `buildLocked` by batches of 5,000 issues (staged rows are invisible until atomic swap). Use recursive skip-scan to find obsolete generations and delete in `LIMIT 5000` chunked transactions. |
| **High** | `pkg/metrics/wip.go:80-108`, `snapshot.go:46-334`, `coverage.go:278-286` | **Full `issues` loads into Go for simple SQL aggregates + correlated `EXISTS`.** `snapshotWIP`, `netFlow`, `agedOpen`, `resolutionMix`, `ratio`, and `workload` hydrate all 100k rows into Go structs just to `COUNT`/`GROUP BY`. `ReportCoverage` runs correlated `EXISTS(SELECT 1 FROM changelog ...)` per issue. | Push `GROUP BY` / `COUNT` aggregations into SQL using `GenerateFragments` / `idx_issues_project`. Replace `ReportCoverage` correlated `EXISTS` with `LEFT JOIN (SELECT DISTINCT issue_key FROM changelog)` + SQL `GROUP BY project`. |
| **High** | `pkg/metrics/coverage.go:420-427` (`parseDBTime`) | **Trial-and-error `time.Parse` loop in tight scan loops.** Called 300k–1M+ times per scan across 3 layouts; misses allocate parse errors. | Scan `DATETIME` columns into `sql.NullTime` or fast-path check string shape (`len`/`T`/`Z`) before `time.Parse`. |
| **Medium** | `pkg/metrics/build.go:1007-1025` (`loadAllEvents`), `build.go:467-470` (`Incremental`), `service.go:88-163`, `sla.go:303-366` | • `loadAllEvents` incurs `USE TEMP B-TREE FOR ORDER BY` over 500k changelog rows despite Go re-sorting.<br>• `Incremental` runs `SELECT COUNT(*) FROM fact_issue_flow` on every 1-issue update.<br>• `ActiveGeneration` runs 2 `QueryRow`s per `Compute`.<br>• `loadSecurityIssues` scans 100% of issues and discards ~98% in Go. | Drop `ORDER BY` in `loadAllEvents`; track `issue_count` delta via `RowsAffected()`; combine `ActiveGeneration` into 1 `JOIN`; filter `WHERE type IN (...)` in `loadSecurityIssues`. |

#### Bottlenecks & Findings — Live Dashboard Server (`pkg/metrics/dashboard/live/`)

| Sev | Location & Symbol | Issue & Impact | Recommendation |
|---|---|---|---|
| **Critical** | `live/engine.go:78-85, 195-202, 270-299` (`Engine.Query`, `Engine.mu`) | **Global mutex serialization + goroutine leak & stdout stream corruption on timeout.** Every HTTP request funnels serially through **one** DuckDB subprocess under `e.mu.Lock()`. A page load's 6–12 parallel `/q` calls + 4 sequential `/meta` queries serialize completely. Worse, on `queryTimeout`, `query()` returns while `readUntilMarker` stays blocked on stdout — leaking the goroutine and desynchronizing the pipe for every subsequent request! | Kill & lazily respawn the DuckDB subprocess on timeout so pipe desync is impossible. Pool 2–4 read-only DuckDB workers (or serve standard `/q` panels directly from SQLite `ReadDB()`). |
| **Critical** | `live/server.go:199-227`, `live/engine.go:167-169`, `live/query.go:220-355` | **Zero caching + `sqlite_all_varchar=true` defeats predicate pushdown.** No cache exists despite fact generations being immutable between rebuilds. `sqlite_all_varchar=true` forces `TRY_CAST(f.resolved AS TIMESTAMP) >= DATE '...'`, preventing SQLite index pushdown and forcing full table scans on every panel refresh. Every query also prepends a `SET VARIABLE g = ...` round-trip. | Add an LRU cache in `Server` keyed by `(activeGeneration, QueryParams)` (instant <1 ms repeat loads, auto-invalidated on rebuild). Compare RFC3339 timestamps as ISO strings (`f.resolved >= 'YYYY-MM-DD'`) to enable SQLite pushdown. |
| **High** | `live/engine.go:219-237, 245-268` (`syncBuffer`, `QueryCheck`) | **Unbounded `stderr` memory leak + 150 ms global lock stall on every empty result.** `e.stderr` grows monotonically forever and is dumped whole into every error. `QueryCheck` sleeps up to 150 ms in 2 ms increments **while holding `e.mu`** whenever any explore query returns 0 rows. | Replace `syncBuffer` with a 64 KB ring buffer. Emit an explicit stderr sentinel (or drop the sleep when `DESCRIBE` succeeded) instead of sleeping under `e.mu`. |
| **High** | `live/explore.go:539-558` (`makeIDResolver`) | **Full `issue_blobs.raw_json LIKE '%id%'` scan over SQLite→DuckDB bridge** for every JQL entity ID lookup. | Query an indexed user/account lookup table (or `changelog` indexed by `field`) and memoize `(field, id) -> name` in `Server`. |
| **Medium** | `live/explore.go:194-260, 349-374`, `live/server.go:121-147`, `specs/specs.go:180-220` | • `inferType` runs up to 6 `time.Parse` layouts across **all 5,000 rows × C columns** (300k parses/request).<br>• `/dashboards` reparses all embedded & disk YAML on every request.<br>• `http.Server` lacks `ReadTimeout`/`WriteTimeout`/`IdleTimeout`; POST endpoints lack `http.MaxBytesReader` and gzip compression. | Sample only first 100–200 non-null rows (or trust `DESCRIBE` column types); cache embedded YAML via `sync.Once`; add HTTP timeouts, 1 MB `MaxBytesReader`, and gzip middleware. |

---

### 3.5 Query Engine, JQL Compiler, Output & Config (`pkg/query/`, `pkg/jql/`, `pkg/output/`, `pkg/fieldwrap/`, `pkg/config/`)

#### Strengths
- All regexes precompiled at package init; `pkg/query` executes on `ReadDB()`; `pkg/jql` preserves `PRIMARY KEY`/`idx_issues_*` for canonical keys (`key = UPPER(...)`) and direct numeric/date ranges, supports FTS5 rewriting, and stays zero-DB-dependency; `pkg/output/json.go` emits compact JSON.

#### Bottlenecks & Findings

| Sev | Location & Symbol | Issue & Impact | Recommendation |
|---|---|---|---|
| **High** | `pkg/jql/translate.go:462-511` (`ciEq`, `ciIn`, `ciNeq`, `ciNotIn`, `keyNeq`, `keyNotIn`) | **Index-defeating `COALESCE` + missing `LOWER(priority)` index.** Verified via `EXPLAIN QUERY PLAN`: `lower(COALESCE(status,'')) NOT IN (...)` and `lower(priority) = lower('High')` both force **`SCAN issues`**, bypassing `idx_issues_status_lower`, `idx_issues_priority`, and `idx_issues_type_lower_prio`. | Emit `(col IS NOT NULL AND col != '' AND lower(col) != lower(...))` instead of `COALESCE`. Add expression indexes for `LOWER(priority)` (and `LOWER(resolution)`, `LOWER(team)` if queried frequently) or use `COLLATE NOCASE`. |
| **High** | `pkg/jql/emit_sqlite.go:44-46`, `translate.go:426-435` (`arrayIn`), `resolver.go:466-481` (`resolveStringValue`) | **$O(R \cdot K)$ repeated `json_each` scans + unmemoized N+1 `IDResolver`.** `labels IN ('a','b','c')` emits $K$ separate `EXISTS (SELECT 1 FROM json_each(labels) ...)` subqueries (parsing each row's JSON $K$ times). `resolveStringValue` calls `opts.ResolveID` on every AST node with no memoization (causing duplicate full `raw_json` scans). | Emit one `EXISTS (SELECT 1 FROM json_each(col) WHERE value IN (...))`. Memoize `(field, id)` inside `resolver.Resolve`. |
| **High** | `pkg/query/engine.go:63-77` (`Execute`), `pkg/output/table.go:10-79`, `json.go:6-48`, `export.go:9-115` | **3× memory footprint + redundant per-row/per-cell allocations.** `Execute` allocates `vals`, `ptrs`, AND a redundant `copy(row, vals)` per row (3R slice allocs) and buffers everything in RAM. `output.Table` holds `rows`, `strRows`, and an un-presized `strings.Builder` while calling `fmt.Fprintf` per cell; `output.CSV`/`TSV`/`Markdown`/`OKQuery` buffer entire outputs into memory instead of streaming to `io.Writer`; `query.Results.Table` converts values twice per cell. | Hoist `ptrs` outside `rows.Next()` and append `vals` directly (3R → R+1 allocs). Add streaming `QueryRows(ctx, ...)` and `WriteTable`/`WriteCSV`/`WriteOKQuery(w io.Writer, ...)`. Pre-size `strings.Builder`, replace `fmt.Fprintf` with static-space padding, use typed JSON envelopes, and fast-path `int64`/`float64`/`bool` in `ValueStr` with `strconv`. |
| **Medium–High** | `pkg/config/defaults.go:48-57` (`defaultSnippets["time_in_status"]`) | **Quadratic/cubic SQL in built-in snippet.** Correlated `LEFT JOIN` + `NOT EXISTS` anti-join over `changelog` scales as $O(\sum T_i^2\text{–}T_i^3)$. | Rewrite using `LEAD(changed_at) OVER (PARTITION BY issue_key ORDER BY changed_at)` ($O(S \log S)$ single pass). |
| **Medium** | `pkg/jql/emit_sqlite.go:51-53` (`priorityRankExpr`), `pkg/fieldwrap/fieldwrap.go:79-89` (`WrapArrayItems`) | • `ORDER BY priority` emits correlated `(SELECT MIN(p.rank) FROM priorities p WHERE p.name = priority)` with **no index on `priorities(name)`**.<br>• `WrapArrayItems` calls `ResolveAccountID` sequentially without deduplicating repeated users. | Add `CREATE INDEX idx_priorities_name ON priorities(name, rank)`. Memoize `seen` inside `WrapArrayItems`. |
| **Low** | `pkg/query/engine.go:88-94, 215-256`, `pkg/jql/resolver.go:591-601` | Unconditional template/time formatting when SQL has no `{{`; full-query `strings.ToUpper` in `requireReadOnly`; $O(N^2)$ slice copy in `collectConjuncts`. | Guard with `strings.Contains(sql, "{{")`; use `strings.EqualFold` on 6-byte prefix; pass accumulator slice to `collectConjuncts`. |

---

### 3.6 Runtime Surfaces: CLI, MCP Server & TUI (`cmd/jai/`, `internal/cli/`, `pkg/mcp/`, `internal/tui/`)

#### A. CLI (`internal/cli/`)

| Sev | Location & Symbol | Issue & Impact | Recommendation |
|---|---|---|---|
| **Critical** | `internal/cli/root.go:162-199, 335-342` (`runAutoSync`, `Execute`) | **Synchronous Jira HTTP `VerifyAuth` blocks "non-blocking" CLI reads + orphaned worker + leaked `Store.Close()`.** When any sync source is stale, `runAutoSync` synchronously calls `VerifyAuth(ctx)` (+200–1000 ms live HTTP call or offline hang) *before* checking `waitSync`, then launches an in-process `BackgroundWorker` that dies milliseconds later when `main()` exits! Also `Execute()` never calls `app.engine.Store.Close()`. | Move `VerifyAuth` inside the background path; for non-blocking CLI auto-sync, spawn a detached `jai sync` subprocess (or skip in-process worker on one-shot reads). Add `defer app.engine.Close()` in `Execute()`. |
| **High** | `internal/cli/query.go:329-358` (`jqlIDResolver`), `deps.go:205-260` (`buildDepsTree`), `fields.go:100-147` (`handleFieldsSuggest`), `prime.go:118-126` (`gatherPrime`) | • `jqlIDResolver` runs `WHERE b.raw_json LIKE '%'||?||'%'` scanning every blob.<br>• `buildDepsTree` does recursive N+1 full-blob `GetIssue` queries while holding up to 5 nested `sql.Rows` open.<br>• `handleFieldsSuggest` runs 1 `SELECT 1` per promoted custom column (50–200 queries for 1 issue).<br>• `gatherPrime` makes a synchronous `Client.MySelf(ctx)` HTTP call despite being in `noAutoSync`. | Add indexed `users(account_id, display_name, email)` table populated during sync. Replace `buildDepsTree` with a single `WITH RECURSIVE` CTE (without `issue_blobs`). Fetch all custom columns in one `SELECT` in `handleFieldsSuggest`. Add 2s timeout or `--check-auth` opt-in in `prime`. |
| **Medium** | `internal/cli/get.go:40-96`, `update.go:154-239`, `set.go:420-530`, `query.go:399-468` | Unconditional `issue_blobs` join in `get`; N+1 Jira PUTs + SQLite UPDATEs for multi-`--set` in `update`; unbounded live JQL memory in `query --raw`. | Join `issue_blobs` only when `description` is requested; batch multi-field `--set` into 1 Jira PUT + 1 SQLite `UPDATE`; add `--limit` / JSONL streaming to live JQL. |

#### B. MCP Server (`pkg/mcp/` & `internal/cli/serve.go`)

| Sev | Location & Symbol | Issue & Impact | Recommendation |
|---|---|---|---|
| **Critical** | `internal/cli/serve.go:48-55` (`serveCmd.RunE`) | **Synchronous `DiscoverFields` + `SyncPriorities` HTTP calls block MCP server startup** before binding stdio/HTTP/SSE, risking MCP `initialize` handshake timeouts on slow/offline networks. | Run both asynchronously inside the background worker after the transport starts listening. |
| **High** | `pkg/mcp/tools_write.go:349-360, 520-564, 1322-1421` (`handleJaiUpdate`, `setBulk`) | **N+1 `field_map` scans, Jira PUTs, and SQLite UPDATEs + `ResolveAccountID` inside bulk loop.** `handleJaiUpdate` loops over `set` calling `handleJaiSet` per field. In `setBulk`, non-`"set"` operations call `WrapArrayItem` (firing a Jira `ResolveAccountID` HTTP call) **for every single issue** for the same value. | Batch all `set` fields in `handleJaiUpdate` into 1 `FieldMapByJiraID()` + 1 Jira PUT + 1 SQLite `UPDATE`. Hoist `WrapArrayItem` outside the `for _, key := range keys` loop in `setBulk` and wrap local updates in one tx. |
| **High** | `pkg/mcp/tools_read.go:196-200, 235, 324, 392`, `resources.go:240-264, 367-395` | **Unbounded MCP payloads & missing read-only guard on `jira://query/{sql}`.** `handleView`, `handleViewResource`, and `handleQueryResource` have no row cap; `handleSQLQuery`'s naive `!strings.Contains(sqlUpper, "LIMIT")` check is bypassed by subqueries and has no max cap. | Enforce a hard row ceiling (e.g., 500 rows with `truncated: true`) at the execution/serialization layer and enforce read-only validation in `handleQueryResource`. |
| **High** | `pkg/mcp/tools_metrics.go:160-183` (`computeMetricBounded`), `tools_sync.go:92-190` (`handleJaiSync`) | **Un-cancellable SQLite query leaks past timeout + blocking multi-minute `jai_sync`.** `computeMetricBounded` runs `svc.Compute(q)` without `ctx`; after timeout, the query keeps burning CPU and a `ReadDB` slot. `jai_sync` blocks the MCP handler synchronously through full sync + reconcile + changelog backfill. | Thread `context.Context` into `metrics.Service.Compute` (`QueryContext`). Support async job/status mode or bounded timeout with progress in `jai_sync`. |
| **Medium** | `pkg/mcp/tools_read.go:453-475` (`jqlIssueToRow`), `tools_sync.go:195`, `tools_write.go:1264-1305`, `tools_config.go:154-250` | Double marshal+unmarshal per issue in `jqlIssueToRow`; uncached `MySelf`/`GetLinkTypes` HTTP calls; unsynchronized YAML file read-modify-write under HTTP/SSE concurrency. | Accept `*jira.Issue` directly in `jqlIssueToRow`; cache `GetLinkTypes` and `FieldMapByJiraID`; guard config file writes with a `sync.Mutex` + atomic rename. |

#### C. TUI (`internal/tui/`)

| Sev | Location & Symbol | Issue & Impact | Recommendation |
|---|---|---|---|
| **Critical** | `internal/tui/detail.go:80-82, 137-138`, `adf.go:295-300` (`DetailPane.Render`, `wrapSpans`) | **Full `raw_json` unmarshal + word-by-word ADF `lipgloss` rendering on EVERY frame.** `DetailPane.Render` checks `lipgloss.Width(d.leftLines[0]) != leftW` — because `leftLines[0]` is an unpadded breadcrumb, this condition is **almost always true**, triggering `d.rebuild(width)` (full `raw_json` unmarshal + ADF parse + `lipgloss.NewStyle()...Render()` **per word**) on every scroll keypress and tick! | Store `lastWidth int` on `DetailPane` and check `d.lastWidth != width || len(d.leftLines) == 0`. Hoist static `lipgloss.Style`s to package vars and batch contiguous identically-styled words in `wrapSpans`. |
| **High** | `internal/tui/metrics.go:118-156`, `app.go:530-534` (`MetricsPane.ScrollDown`/`Render`) | **Rebuilds all metric lines 20× on `Ctrl+D` and on every scroll keypress/frame.** `ScrollDown()` calls `p.lines()` → `buildPaneLines(...)`; `HalfDown` calls `ScrollDown()` in a loop `tableHeight()/2` times. | Cache `cachedLines []string` + `cachedWidth int` on `MetricsPane` and add O(1) `ScrollBy(delta)`. |
| **High** | `internal/tui/table.go:212-405`, `app.go:404-410, 453-455` (`TableModel.Render`, `ModeFilter`) | • `TableModel.Render` rescans 200 rows in `computeWidths()` and allocates `lipgloss.NewStyle()` per row + renders per cell on every frame.<br>• `ModeFilter` re-runs linear `SetFilter` across every row & cell on **every cursor-blink tick (~530 ms)** even when the input string is unchanged. | Cache `widths []int` (invalidate on data/width change); hoist static `lipgloss.Style`s and skip styling unselected plain rows; guard `SetFilter` with `if next == t.FilterText() { return }`. |
| **Medium** | `internal/tui/app.go:128-193, 265-296`, `detail.go:470-488` | Un-debounced `SELECT DISTINCT ... LIKE '%...%'` per keystroke in `ModeFieldValue` (with out-of-order race); unbounded view row loading with double `[][]string` copy; up to 5 sequential full-blob `GetIssue` queries in `BuildParentChain`. | Debounce 150 ms with monotonic request ID; apply safety row cap & single-pass projection; replace `BuildParentChain` with 1 recursive CTE over `issues` (no `issue_blobs`). |

---

## 4. Library Embedder Assessment (`pkg/core` & `pkg/*`)

External Go applications embedding `github.com/sthadka/jai/v7` via `pkg/core.New` face five API-level performance and operational constraints:

1. **Missing `context.Context` cancellation on CPU/SQLite hot paths:**
   - `query.Engine.Execute(sql string)` (`pkg/query/engine.go:38`) and `metrics.Service.Compute(q Query)` (`pkg/metrics/service.go`) do not accept `context.Context`. Long-running user SQL or heavy metric queries cannot be aborted via `sqlite3_interrupt` when an HTTP/RPC caller disconnects, causing goroutine and `ReadDB` connection leaks (directly observed in `pkg/mcp/tools_metrics.go:160-183`).
   - `metrics.Builder.BuildAll` / `EnsureBuilt` / `Incremental` acquire OS `syscall.Flock(fd, LOCK_EX)` (`pkg/metrics/lock.go:40-75`) without context/timeout, risking indefinite stalls in server processes.
2. **No streaming read/export APIs:**
   - `query.Engine.Execute` returns `(*Results, error)` with all rows materialized in `[][]interface{}`.
   - `jira.Client.BulkFetchIssues` and `BulkFetchChangelogsWithOptions` return fully materialized slices (`[]*Issue`, `[]BulkChangelogEntry`) rather than push iterators (`iter.Seq2`), forcing multi-GB heap spikes for large embedded syncs.
3. **Hidden memory overhead of `store.Open`:**
   - Each `store.Open` allocates up to 64 MB cache on the writer + `min(8, max(4, NumCPU))` × 16 MB on `readDB` (up to **192 MB SQLite page cache** per open DB) plus 256 MB `mmap_size` per connection. Embedders opening multiple databases in one process should have an `OpenOptions` struct to tune pool sizes and cache budgets.
4. **No built-in `field_map` / schema caching on `*store.DB`:**
   - Repeated `GetIssueSummary`, `GetIssuesSummaryByIDs`, `Denormalize`, and MCP calls re-query `field_map` and `PRAGMA table_info(issues)` on every call. An in-memory cache on `*store.DB` (invalidated on `UpsertFieldMapping`/`EnsureColumn`/`PromoteField`) benefits every consumer transparently.
5. **v7 Additive Compatibility Pattern:**
   - Optional batch capability interfaces (`CommentBatchStore`, `SprintBatchStore`, etc.) preserve v7 source compatibility while unlocking batched writes — the same pattern can expose `ContextExecutor`, `StreamingBulkClient`, and `BatchFieldMapReader` without breaking v7 embedders.

---

## 5. Prioritized Optimization Roadmap

### P0 — Critical Bugs, Leaks & Worst-Case Scaling Fixes (Immediate, Low–Medium Effort)

| # | Target | Fix | Expected Impact |
|---|---|---|---|
| 1 | `internal/tui/detail.go:80-82` | Fix width cache check (`d.lastWidth != width`) + hoist `adf.go` styles | Eliminates per-frame `raw_json` parse & word-by-word ADF re-render (>20× faster scrolling) |
| 2 | `pkg/metrics/flow.go:88`, `wip.go:68` | Replace daily `ix.Keys()` + `ix.At` loop with $O(N \cdot \bar{I} + D)$ difference-array sweep-line | **50–100× faster** CFD/WIP (`433 ms → <5 ms` on 3k issues; `>10s → <100 ms` on 50k) & **-99% allocs** |
| 3 | `pkg/metrics/dashboard/live/engine.go` | Kill/respawn DuckDB on timeout; bound `stderr` to 64 KB ring buffer; remove 150 ms sleep under `e.mu`; add generation-keyed LRU cache in `server.go` | Fixes memory leak, goroutine leak, pipe corruption, and makes repeat dashboard loads **<1 ms** |
| 4 | `internal/cli/root.go:162-199`, `serve.go:48-55` | Remove sync `VerifyAuth` from non-blocking CLI auto-sync + close `Store` on exit; move MCP `DiscoverFields`/`SyncPriorities` off synchronous startup | Eliminates 200–1000 ms CLI latency / offline hangs and MCP handshake timeouts |
| 5 | `pkg/store/sync_meta.go:269-273` | Scope `DeleteIssuesTx` fact-table deletes by `generation IN (...) AND issue_key IN (...)` | Eliminates 3 full table scans per 200 deleted issues (**100×+ faster** `prune` / deletion sync) |

### P1 — High-Impact Throughput, Memory & Query Wins (Short Term)

| # | Target | Fix | Expected Impact |
|---|---|---|---|
| 6 | `pkg/sync/denormalize.go`, `engine.go:650-701` | Single-pass `DenormalizeBundle` + precompiled `CompiledFieldMap` + direct typed `LinkedIssue` fields + `ADFToPlaintext` first-byte peek & shared `strings.Builder` | **5–8× faster** issue extraction, **~80% fewer allocations** (62.5 KB → ~12 KB/issue) |
| 7 | `pkg/metrics/dashboard.go:108-289`, `flow.go:170` | Single-load `ExportDashboard` + single-pass monthly grouping; read persisted `flow_occupancy` directly | **10–20× faster** `ExportDashboard` (`717 ms → <50 ms` on 3k issues) |
| 8 | `pkg/store/issues.go:258-420, 866-927`, `migrations.go` | Fix `GetIssuesSummaryByIDs` N+1 (`field_map` cache); drop 5 redundant indexes (v28); collapse 3× `UPDATE issues` & 3× FTS triggers in `UpsertIssueBundleTx` | Eliminates N+1 on summary reads; **20–40% faster** sync DB writes & smaller WAL/DB |
| 9 | `pkg/jql/translate.go:462-511`, `emit_sqlite.go` | Remove index-defeating `COALESCE` wrappers; add `LOWER(priority)` & `priorities(name, rank)` indexes; collapse `arrayIn` to 1 `json_each` `EXISTS`; memoize `IDResolver` | Converts full `issues` scans to index seeks on common JQL filters & sorts |
| 10 | `pkg/jira/client.go`, `bulk.go`, `markdown.go` | Drain HTTP bodies for keep-alive; tune `http.Transport` + shared 429 `pauseUntil`; add streaming + parallel `BulkFetchChangelogsIter`/`BulkFetchIssues`; hoist `goldmark.New()` singleton; fix `Issue.UnmarshalJSON` | Eliminates multi-GB bulk RAM spikes, reconnect latency, 429 storms, and per-call goldmark builds |
| 11 | `pkg/mcp/tools_read.go`, `tools_write.go`, `resources.go` | Enforce hard row cap & read-only check on MCP reads/resources; batch `handleJaiUpdate`; hoist `WrapArrayItem` outside `setBulk` loop | Prevents agent OOM/context blowups and $K\times$ redundant Jira PUT/resolve calls |

### P2 — Architectural Scaling & Library Ergonomics (Medium Term)

| # | Target | Fix | Expected Impact |
|---|---|---|---|
| 12 | `pkg/sync/engine.go:619`, `reconcile.go`, `devinfo.go` | Pipeline `SearchAll` pages (and/or two-stage full sync via narrow 5,000-key scan + parallel `BulkFetchIssues`); read scalar columns directly in `reconcileScan`; parallelize `SyncDevInfo` | **5–15× faster** full syncs; **~1000× less I/O** on rank reconcile; **8× faster** devinfo sync |
| 13 | `pkg/query/engine.go`, `pkg/metrics/service.go`, `pkg/output/` | Add `context.Context` (`ExecuteContext`, `ComputeContext`) + streaming `QueryRows` / `WriteTable`/`WriteCSV`/`WriteOKQuery`; fix 3× slice allocs in `Execute` | Eliminates leaked SQLite queries on timeout & cuts peak export RAM by **~66%** |
| 14 | `pkg/metrics/build.go`, `snapshot.go`, `coverage.go`, `config/defaults.go` | Batch `buildLocked` by 5k issues; chunk `pruneObsoleteGenerations` deletes; push snapshot metrics to SQL `GROUP BY`; rewrite `time_in_status` with `LEAD() OVER (...)` | Caps rebuild RSS to O(batch size); eliminates write-lock stalls during GC & $O(T^2)$ snippet |
| 15 | `internal/cli/query.go`, `deps.go`, `fields.go`, `live/explore.go` | Add indexed `users(account_id, display_name, email)` table (replacing `raw_json LIKE '%id%'`); CTE for `deps` & `BuildParentChain`; single-query `fields --suggest` | Eliminates multi-hundred-MB `issue_blobs` scans during JQL/CLI/dashboard usage |
| 16 | `internal/tui/metrics.go`, `table.go`, `app.go` | Cache `MetricsPane` lines & `TableModel` widths; hoist `lipgloss.Style`s; guard `ModeFilter` against blink ticks; debounce `loadFieldValuesCmd` | Smooth 60 FPS TUI interaction and near-zero idle CPU |

### P3 — Continuous Performance Regression Protection

Currently the repository has **zero Go `Benchmark*` tests**. Add deterministic `*testing.B` benchmarks (run with `-benchmem` in CI or release checks) covering:
- `pkg/sync`: `BenchmarkDenormalizeBundle` (1,000 issues, 200-field map — tracks `B/op` & `allocs/op`).
- `pkg/store`: `BenchmarkUpsertIssueBundleTx`, `BenchmarkGetIssuesSummaryByIDs`, `BenchmarkDeleteIssuesTx` (at 10k issues + 50k fact rows).
- `pkg/metrics`: `BenchmarkBuildAll`, `BenchmarkCFD_365d`, `BenchmarkWIP_365d`, `BenchmarkExportDashboard` (at 10k issues).
- `pkg/jql`: `BenchmarkTranslateAndExplain` (asserting `EXPLAIN QUERY PLAN` uses indexes — zero unexpected `SCAN issues` regressions).
- `pkg/jira`: `BenchmarkADFToPlaintext`, `BenchmarkADFToMarkdown`, `BenchmarkMarkdownToADF`, `BenchmarkIssueUnmarshal`.
