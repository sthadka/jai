# SQLite Write Batching, `ON CONFLICT` Comments, and Metrics Build/Query Optimization Plan

## Overview

Address SQLite write amplification, `INSERT OR REPLACE` correctness violations, redundant full metrics rebuilds, and missing query-index coverage across `pkg/store`, `pkg/sync`, and `pkg/metrics`, plus closely related unbatched write paths discovered during the codebase audit.

### Cross-Cutting Constraints
- **`v7` API compatibility (`pkg/store/store.go`)**: `store.Store` is a public embedding seam. Adding required methods to `store.Store` is a breaking change for external implementations. All new batch methods are added to concrete `*store.DB` alongside additive optional capability interfaces (e.g., `SprintBatchStore`, `CommentBatchStore`, `FieldMappingBatchStore`) that `pkg/sync` type-asserts with clean single-row fallbacks.
- **Schema migrations (`pkg/store/migrations.go`)**: New index changes ship as migration **v26** so both fresh and existing databases upgrade automatically.
- **SQLite bind-variable safety**: Multi-row `INSERT` and `IN (...)` batch sizes stay strictly below 999 parameters per statement so they work across all SQLite build configurations.

---

## Core Scope

### 1. Batch `sprints` Upserts in a Single Transaction

**Problem**
- `pkg/store/boards.go:16-24` (`UpsertSprint`) executes one autocommit `db.Exec` per call.
- `pkg/sync/sprint.go:63-76` (`syncProjectSprints`) loops over all sprints for a board calling `e.db.UpsertSprint(...)` one row at a time, producing hundreds of autocommit write transactions and write-pool lock contention during sprint sync.

**Changes**
1. **`pkg/store/boards.go`**:
   - Extract shared `upsertSprintSQL`:
     ```sql
     INSERT INTO sprints (id, board_id, name, state, start_date, end_date, complete_date, goal, synced_at)
     VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
     ON CONFLICT(id) DO UPDATE SET
         board_id      = excluded.board_id,
         name          = excluded.name,
         state         = excluded.state,
         start_date    = excluded.start_date,
         end_date      = excluded.end_date,
         complete_date = excluded.complete_date,
         goal          = excluded.goal,
         synced_at     = excluded.synced_at
     ```
   - Add `type Sprint struct` (`ID, BoardID int; Name, State, StartDate, EndDate, CompleteDate, Goal string`).
   - Add optional interface:
     ```go
     type SprintBatchStore interface {
         UpsertSprintsBatch(ctx context.Context, sprints []Sprint) error
     }
     ```
   - Implement `(*DB).UpsertSprintsBatch(ctx context.Context, sprints []Sprint) error`:
     - Return `nil` if `len(sprints) == 0`.
     - Open one `db.BeginTx(ctx, nil)` + `defer tx.Rollback()`.
     - `tx.PrepareContext(ctx, upsertSprintSQL)` + `defer stmt.Close()`.
     - Compute `syncedAt := time.Now().UTC().Format(time.RFC3339)` once, execute all rows via `stmt.ExecContext`, and `tx.Commit()`.
   - Keep `(*DB).UpsertSprint` backed by `upsertSprintSQL`.
2. **`pkg/sync/sprint.go`**:
   - In `syncProjectSprints`, convert each board's `[]jira.Sprint` to `[]db.Sprint` and commit them in one call via `SprintBatchStore.UpsertSprintsBatch(ctx, batch)` (falling back to per-row `UpsertSprint` for external `store.Store` implementations that do not implement `SprintBatchStore`).
   - After persisting the board's sprints, iterate active sprints (`sprint.State == "active"`) to run `syncSprintIssues`.

**Tests**
- `pkg/store`: `TestUpsertSprintsBatch` — upsert 50 sprints, assert commit count == 1 (via SQLite commit hook or tx counter), verify all 50 rows persisted, then re-upsert modified rows and assert idempotent `ON CONFLICT(id) DO UPDATE`.
- `pkg/sync`: verify `SyncSprints` batches sprint writes per Scrum board and continues updating active-sprint issue membership.

---

### 2. Replace `INSERT OR REPLACE INTO comments` with `ON CONFLICT` + Transactional Batching

**Problem**
1. Two sites use `INSERT OR REPLACE INTO comments`, which performs `DELETE` + `INSERT`, breaking `rowid` stability and firing delete/insert triggers:
   - `pkg/store/comments.go:19` (`UpsertComment`)
   - `pkg/store/issues.go:321` (`UpsertIssueBundleTx`)
2. `pkg/sync/reconcile.go:487-495` (`applyIssueSideEffects`, invoked by `refetchAndUpsert` at `reconcile.go:374` and `HydrateIssueDetails` at `delta.go:583`) loops over extracted comments calling autocommit `e.db.UpsertComment(c)` one row at a time. (`pkg/sync/engine.go:628-640` and `pkg/sync/delta.go:490-501` already batch comments inside `UpsertIssueBundleTx`.)

**Changes**
1. **`pkg/store/comments.go` & `pkg/store/issues.go`**:
   - Define shared `upsertCommentSQL`:
     ```sql
     INSERT INTO comments (id, issue_key, author, author_email, body, created, updated)
     VALUES (?, ?, ?, ?, ?, ?, ?)
     ON CONFLICT(id) DO UPDATE SET
         issue_key    = excluded.issue_key,
         author       = excluded.author,
         author_email = excluded.author_email,
         body         = excluded.body,
         created      = excluded.created,
         updated      = excluded.updated
     ```
   - Replace `INSERT OR REPLACE INTO comments` with `upsertCommentSQL` in both `(*DB).UpsertComment` and `(*DB).UpsertIssueBundleTx`.
   - Add optional interface `CommentBatchStore`:
     ```go
     type CommentBatchStore interface {
         UpsertCommentsBatch(ctx context.Context, comments []*Comment) error
     }
     ```
   - Implement `(*DB).UpsertCommentsBatch(ctx context.Context, comments []*Comment) error` using `BeginTx(ctx, nil)` + `PrepareContext(ctx, upsertCommentSQL)` + `Commit()`.
2. **`pkg/sync/reconcile.go` & `pkg/sync/delta.go`**:
   - Update `applyIssueSideEffects(ctx context.Context, key string, rawBytes []byte)` to batch all comments for an issue in one transaction via `CommentBatchStore.UpsertCommentsBatch(ctx, comments)` (falling back to per-comment `UpsertComment` only for custom `store.Store` implementations).
   - In `HydrateIssueDetails` (`pkg/sync/delta.go:580-584`), commit issue + comments + `UpdateCommentsText` + links + attachments in a single `UpsertIssueBundleTx` call instead of separate per-table transactions.

**Tests**
- `pkg/store`: `TestUpsertComment_PreservesRowID` — insert a comment, capture `SELECT rowid FROM comments WHERE id = ?`, update it through `UpsertComment`, `UpsertCommentsBatch`, and `UpsertIssueBundleTx`; assert `rowid` is preserved and updated columns match.
- `pkg/store`: `TestUpsertCommentsBatch` — verify multi-comment batch commits in 1 transaction with idempotent conflict updates.
- Repo-wide check: zero occurrences of `INSERT OR REPLACE INTO comments`.

---

### 3. Metrics: Coalesced `EnsureBuilt`, Fingerprint/Watermark Stability, Covering Index, Multi-Row `fact_*` INSERTs, and Dead-Generation Pruning

#### 3A. Audit Findings (Root Causes of Redundant Rebuilds)
1. **No coalesced `EnsureBuilt` entry point (`pkg/metrics/build.go`)**: `Builder` exposes only unconditional `BuildAll` and `Incremental`. Callers performing check-then-build — including `pkg/sync/metrics.go:72-75` (`Incremental` releases `AcquireLock` on `ErrFullRebuildRequired`, then calls `BuildAll`) — have a TOCTOU race where concurrent callers serialize on `AcquireLock` and execute back-to-back full rebuilds (`2.0x` rows).
2. **`source_watermark` regression in `Builder.Incremental` (`pkg/metrics/build.go:286, 301`)**:
   ```sql
   UPDATE metrics_generation
      SET issue_count = ?, source_watermark = COALESCE(?, source_watermark)
    WHERE generation = ?
   ```
   Touching an issue whose `updated` timestamp is older than the active generation's existing `source_watermark` overwrites `source_watermark` **backwards**. Any freshness check comparing `active.SourceWatermark` to `MAX(issues.updated)` then falsely flags the generation as stale and triggers a full rebuild even when no full sync occurred.
3. **Policy fingerprint drift on equivalent configs (`pkg/metrics/config.go:467-519`)**:
   - `CompilePolicy(nil).Fingerprint()` hashes `"nil"` while `CompilePolicy(&config.MetricsConfig{}).Fingerprint()` hashes empty sections — different hashes for identical compiled `Policy` values.
   - `fingerprint()` hashes raw `cfg` fields prior to `CompilePolicy` normalization (`WIPStages: nil` vs `["active"]`, whitespace/duplicate entries, `Ratio.Cohort: ""` vs `"completed"`, `SLA.Security.OnMissingSeverity: ""` vs `"exclude"`).
4. **Order-sensitive scope serialization (`pkg/metrics/build.go:148`)**: `strings.Join(projects, ",")` does not sort or dedupe project keys before persisting or comparing scope.

#### 3B. `Builder.EnsureBuilt`, Monotonic Watermark, and Normalized Fingerprint
1. **`pkg/metrics/build.go`**:
   - Add `normalizeScope(projects []string) []string` (trim, dedupe, sort) and `scopeEqual(a, b []string) bool`; use normalized scope in `BuildAll` and `EnsureBuilt`.
   - Add `(*Builder).EnsureBuilt(asOf time.Time, projects []string) (*BuildResult, error)`:
     - **Fast path**: read `b.store.ActiveGeneration()` on `ReadDB`; if `active != nil && active.Fingerprint == b.pol.Fingerprint() && scopeEqual(active.Scope, normProjects)`, return `*BuildResult` immediately (no lock, no writes).
     - **In-process coalescing**: package-level singleflight tracker keyed by `(LockPath(b.store.dbPath), b.pol.Fingerprint(), scopeKey)` so concurrent goroutines on a cold/stale store coalesce into a single build and share `(*BuildResult, error)`.
     - **Cross-process double-checked lock**: acquire `AcquireLock(b.store.dbPath)`, re-read `b.store.ActiveGeneration()`, and return the active generation if another caller/process published a matching one while waiting on the lock; otherwise execute shared `buildLocked(asOf, normProjects)`.
   - Fix `(*Builder).Incremental` (`pkg/metrics/build.go:285-302`): compute `effectiveWatermark := maxTimePtr(active.SourceWatermark, watermark)` so `source_watermark` is monotonically non-decreasing in both SQLite and the returned `BuildResult`.
2. **`pkg/metrics/config.go`**:
   - Compute `fingerprint()` from normalized compiled `Policy` state so `CompilePolicy(nil)` and `CompilePolicy(&config.MetricsConfig{})` (and equivalent whitespace/default/order configs) hash identically while remaining sensitive to every semantic policy change.
3. **`pkg/sync/metrics.go`**:
   - Update `refreshTouched` on `ErrFullRebuildRequired` to use `EnsureBuilt` (and if `EnsureBuilt` reused a concurrently built generation rather than building fresh, run one follow-up `Incremental` pass for `keys` so newly synced keys are never dropped).

#### 3C. Covering Order Index on `fact_issue_flow`
- **`pkg/store/migrations.go`**: Add migration **v26**:
  ```sql
  CREATE INDEX IF NOT EXISTS idx_fif_gen_project_issue_key
      ON fact_issue_flow(generation, project, issue_key);
  DROP INDEX IF EXISTS idx_fif_gen_project;
  ```
  - `(generation, project)` is a strict prefix of `(generation, project, issue_key)`. Dropping the redundant narrower index avoids maintaining two overlapping B-trees on every `fact_issue_flow` insert while allowing `WHERE generation = ? AND project IN (?) ORDER BY project, issue_key` (and unscoped `WHERE generation = ? ORDER BY project, issue_key`) to scan directly in order without `USE TEMP B-TREE`.

#### 3D. Multi-Row Batched `INSERT`s for `fact_*` Tables
- **`pkg/metrics/build.go` (`writeStagedInTx`)**:
  - Replace per-row `stmt.Exec(...)` loops with multi-row `INSERT INTO ... VALUES (...), (...), ...` statements sized under SQLite's 999-parameter floor:
    - `fact_field_interval` (12 cols): **80 rows/stmt** (960 bind params)
    - `fact_issue_membership` (10 cols): **90 rows/stmt** (900 bind params)
    - `fact_issue_flow` (16 cols): **60 rows/stmt** (960 bind params)
  - Prepare one statement per table for the full chunk size per `writeStagedInTx` call, reuse a single pre-sized `args` slice (`args = args[:0]`), and issue one tail multi-row `INSERT` for the remainder (`len % batchSize`).
  - Covers both `BuildAll` (chunked into `maxFactBatch = 5000`-row transactions) and `Incremental`.

#### 3E. Deterministic Obsolete Generation Pruning
- **`pkg/metrics/build.go` (`BuildAll` Step 4, lines 196-207)**:
  - Currently runs one monolithic `cleanTx` deleting `WHERE generation != ?` across all 4 tables and silently drops every error (`Begin`, `Exec`, `Commit`), risking unnoticed dead-generation accumulation.
  - Extract `(*Builder).pruneObsoleteGenerations(activeGen int64) error`:
    - Enumerate distinct obsolete generation IDs from `metrics_generation` plus any orphaned rows (`generation != activeGen`) in `fact_field_interval`, `fact_issue_flow`, and `fact_issue_membership`.
    - Delete each obsolete generation in a bounded transaction using PK-prefix `WHERE generation = ?` (`fact_field_interval`, `fact_issue_flow`, `fact_issue_membership`, then `metrics_generation`).
    - Propagate/surface errors cleanly instead of silently ignoring them (keeping the already-committed activation intact).

**Tests**
- `pkg/metrics`:
  - `TestEnsureBuilt_CoalescesConcurrentCallers`: N concurrent goroutines on a cold store → exactly 1 build executed, all callers receive the same `Generation`.
  - `TestEnsureBuilt_ReusesMatchingGeneration`: repeated call with same policy/scope performs 0 rebuilds; policy change triggers rebuild.
  - `TestIncremental_WatermarkMonotonic`: incremental refresh on an older issue must not move `ActiveGeneration().SourceWatermark` backwards.
  - `TestFingerprint_NilAndEmptyEquivalent` + normalized default equivalence tests in `pkg/metrics/config_test.go`.
  - `TestWriteStagedInTx_MultiRowBatches`: boundary counts (`0`, `1`, `batchSize-1`, `batchSize`, `batchSize+1`, `>2*batchSize`) across all three `fact_*` tables.
  - `TestBuildAll_PrunesOrphanedAndObsoleteGenerations`: seed a prior active generation + an unactivated orphaned generation across all 4 tables; run `BuildAll`; verify 0 obsolete rows remain.
- `pkg/store/indexes_test.go`:
  - `TestMigration26FactIssueFlowIndex`: assert `idx_fif_gen_project_issue_key` exists, `idx_fif_gen_project` is dropped, and `EXPLAIN QUERY PLAN` for `SELECT ... FROM fact_issue_flow WHERE generation = ? AND project IN (?) ORDER BY project, issue_key` (both literal `?` and active-generation subquery) uses `idx_fif_gen_project_issue_key` and does **not** contain `USE TEMP B-TREE`.

---

## Additional Batching & SQLite Write Opportunities (Codebase Audit)

Auditing all write paths across `pkg/store` and `pkg/sync` surfaced six additional unbatched write loops / single-row `Exec` hotspots with high ROI:

| Priority | Location | Current Behavior | Proposed Optimization |
|---|---|---|---|
| **High** | `pkg/sync/engine.go:243-292` (`DiscoverFields`) & `pkg/store/fields.go:30-43` | Loops over all Jira fields (often 300–1,500+ custom fields) executing one autocommit `UpsertFieldMapping` per field. Runs on startup and hourly in `BackgroundWorker`. | Add `(*DB).UpsertFieldMappingsBatch(ctx, []*FieldMapping) error` (+ optional `FieldMappingBatchStore`) in 1 tx with `PrepareContext`. On batch error, fall back per-row to preserve non-fatal isolation on malformed fields. |
| **High** | `pkg/sync/engine.go:931-935` (`SyncChangelogsWithOptions` fallback) & `pkg/store/changelog.go:36-62` (`InsertChangelogBatch`) | 1) Fallback per-issue loop calls single-row autocommit `e.db.InsertChangelog(entry)` even though `InsertChangelogBatch` already exists (and `syncChangelogsPerIssue` at line 1007 uses it). 2) `InsertChangelogBatch` runs single-row `stmt.Exec` in a loop for up to 10,000 entries per bulk API page. | 1) Replace the per-entry loop at `engine.go:932-934` with `e.db.InsertChangelogBatch(dbEntries)`. 2) Switch `InsertChangelogBatch` to multi-row `INSERT OR IGNORE` (90 rows/stmt × 10 cols = 900 params ≤ 999) — zero public API changes, ~90× fewer CGO/SQLite steps. |
| **Medium** | `pkg/sync/sprint.go:82-96` (`syncSprintIssues`) & `pkg/sync/sprint.go:41-50` (`UpsertBoard`) | `syncSprintIssues` runs 1 autocommit `UPDATE issues SET sprint_id = ?, sprint_name = ? WHERE key = ?` per issue in every active sprint. `syncProjectSprints` runs 1 autocommit `UpsertBoard` per board. | Add `(*DB).UpdateIssuesSprintInfoBatch(ctx, sprintID int, sprintName string, issueKeys []string) error` using chunked `WHERE key IN (?, ...)` (500 keys/chunk) inside 1 tx (mirroring `MarkChangelogSynced`), and `UpsertBoardsBatch(ctx, []Board)` for all boards in a project. |
| **Medium** | `pkg/sync/reconcile.go:369-376` (`refetchAndUpsert` Phase 3) & `pkg/store/issues.go:370, 955` (`issue_links`) | Phase 3 loops over drifted issues running 4 separate transactions per issue (`comments`, `comments_text`, `issue_links`, `attachments`). Also `issue_links` still uses `INSERT OR REPLACE` after `DELETE`. | Batch `refetchAndUpsert` Phase 3 side effects into one transaction across drifted issues (falling back per-issue on error), and switch `INSERT OR REPLACE INTO issue_links` to `INSERT INTO issue_links ... ON CONFLICT(id) DO UPDATE` for consistency. |
| **Medium** | `pkg/sync/devinfo.go:55-66` (`SyncDevInfo`) & `pkg/store/dev_links.go:22-32` | Calls `e.db.UpsertDevLinks(issue.key, links)` once per issue (1 write tx per issue with dev links). | Buffer extracted `dev_links` results in chunks (e.g., 50 issues) and flush in 1 transaction via `UpsertDevLinksBatch` reusing `UpsertDevLinksTx`. |
| **Low-Med** | `pkg/sync/engine.go:195-225` (`SyncProjects`) & `pkg/store/projects.go:4-11` | Fetches 50 projects in a single batched `SearchProjects` API call, then writes them via 50 separate autocommit `UpsertProject` calls. | Add `(*DB).UpsertProjectsBatch(ctx, []Project) error` (+ optional `ProjectBatchStore`) to commit each 50-project page in 1 transaction. |

### Intentionally Out of Scope (Do Not Batch)
- **`pkg/sync/writer.go:56-98` (`Writer.ProcessQueue`)**: `MarkSynced(c.ID)` / `RecordRetryError(c.ID, ...)` runs immediately after each remote Jira write mutation. Keeping per-item commit durability prevents duplicate remote Jira mutations if the process crashes mid-queue, and queues are typically small.

---

## Execution Order & Verification

### Recommended Implementation Phases
1. **Phase 1 — Core Store & Migration (`pkg/store`)**:
   - Migration v26 (`idx_fif_gen_project_issue_key`, drop redundant `idx_fif_gen_project`).
   - `UpsertSprintsBatch` + `SprintBatchStore` (and optionally `UpdateIssuesSprintInfoBatch`, `UpsertBoardsBatch`).
   - `ON CONFLICT(id) DO UPDATE` for `comments` (`comments.go` + `issues.go`) + `UpsertCommentsBatch` + `CommentBatchStore`.
   - Multi-row `InsertChangelogBatch` (90 rows/stmt) + `UpsertFieldMappingsBatch` + `UpsertProjectsBatch`.
   - Unit + `EXPLAIN QUERY PLAN` tests.
2. **Phase 2 — Core Sync Callers (`pkg/sync`)**:
   - Wire `syncProjectSprints` → `UpsertSprintsBatch` (and `syncSprintIssues` → `UpdateIssuesSprintInfoBatch`).
   - Wire `applyIssueSideEffects` → `UpsertCommentsBatch`; consolidate `HydrateIssueDetails` onto `UpsertIssueBundleTx`.
   - Wire `DiscoverFields` → `UpsertFieldMappingsBatch`, `SyncChangelogsWithOptions` fallback → `InsertChangelogBatch`, `SyncProjects` → `UpsertProjectsBatch`, `SyncDevInfo` → chunked `UpsertDevLinksBatch`.
   - Wire `refreshTouched` fallback → `Builder.EnsureBuilt`.
   - Sync unit tests.
3. **Phase 3 — Metrics Engine (`pkg/metrics`)**:
   - Normalized `Policy.Fingerprint()` (`pkg/metrics/config.go`).
   - Monotonic `source_watermark` in `Builder.Incremental`.
   - Coalesced `Builder.EnsureBuilt` (lock-free fast path + in-process singleflight + cross-process double-checked `AcquireLock`).
   - Multi-row batched `INSERT`s in `writeStagedInTx` (80/90/60 rows/stmt).
   - Deterministic `pruneObsoleteGenerations` after atomic swap.
   - Concurrency, watermark, batch-boundary, and orphan-pruning tests.

### Verification Checklist
- [ ] `go test -tags fts5 -race ./pkg/store/... ./pkg/metrics/... ./pkg/sync/...` passes with 0 races.
- [ ] `make check` (`go vet` + full test suite with `-tags fts5`) passes.
- [ ] `grep -rn "INSERT OR REPLACE INTO comments" .` returns 0 matches.
- [ ] `EXPLAIN QUERY PLAN` for `SELECT ... FROM fact_issue_flow WHERE generation = ? AND project IN (?) ORDER BY project, issue_key` (and active-generation subquery form) uses `idx_fif_gen_project_issue_key` and contains no `USE TEMP B-TREE`.
- [ ] Single-transaction assertions pass for `UpsertSprintsBatch` (50 sprints → 1 commit) and `UpsertCommentsBatch` (`rowid` preserved + 1 commit).
- [ ] Concurrent `EnsureBuilt` test proves N concurrent callers trigger exactly 1 generation build.

---

## SpecGate Contract Manifest

```specgate
{
  "name": "sqlite-batching-metrics-perf",
  "ignore_dirty_globs": [
    ".beads.gate.lock",
    "code-review.md"
  ],
  "test_harness_notes": [
    "All go test and go vet commands MUST include -tags fts5 (SQLite FTS5 virtual tables require CGO + fts5 build tag).",
    "store.Store in pkg/store/store.go is a v7 public embedding seam; new batch methods MUST be added on *DB with additive optional interfaces rather than adding required methods to store.Store."
  ],
  "phases": [
    {
      "id": "phase-1-store",
      "title": "Store migration v26, batched upserts, ON CONFLICT comments, and multi-row changelog inserts",
      "execution_mode": "direct",
      "max_files": 12,
      "strict_gate_cmd": "go vet -tags fts5 ./pkg/store/... && go test -tags fts5 -race ./pkg/store/...",
      "requirements": [
        {
          "id": "REQ-STORE-INDEX",
          "summary": "Migration v26 MUST create idx_fif_gen_project_issue_key ON fact_issue_flow(generation, project, issue_key) and drop redundant idx_fif_gen_project so ORDER BY project, issue_key queries execute without USE TEMP B-TREE.",
          "must_define": ["idx_fif_gen_project_issue_key"],
          "counterpart_files": ["pkg/store/migrations.go", "pkg/store/schema.go", "pkg/metrics/store.go"],
          "counterparts": [
            "pkg/store/indexes_test.go asserts EXPLAIN QUERY PLAN for fact_issue_flow WHERE generation = ? AND project IN (?) ORDER BY project, issue_key uses idx_fif_gen_project_issue_key and does not contain USE TEMP B-TREE"
          ],
          "negative_boundaries": [
            "Do not leave redundant idx_fif_gen_project alongside idx_fif_gen_project_issue_key"
          ]
        },
        {
          "id": "REQ-STORE-SPRINTS",
          "summary": "pkg/store MUST expose Sprint, SprintBatchStore, and (*DB).UpsertSprintsBatch(ctx, sprints) executing all sprint upserts in a single BeginTx + PrepareContext + Commit transaction with ON CONFLICT(id) DO UPDATE, plus UpdateIssuesSprintInfoBatch and UpsertBoardsBatch.",
          "must_define": ["UpsertSprintsBatch", "SprintBatchStore", "UpdateIssuesSprintInfoBatch", "UpsertBoardsBatch"],
          "counterpart_files": ["pkg/store/boards.go", "pkg/store/store.go"],
          "counterparts": [
            "TestUpsertSprintsBatch upserts 50 sprints in 1 SQLite transaction and verifies idempotent ON CONFLICT(id) DO UPDATE semantics"
          ],
          "negative_boundaries": [
            "Do not add required methods to the v7 store.Store interface",
            "Do not execute per-row autocommit writes inside UpsertSprintsBatch"
          ]
        },
        {
          "id": "REQ-STORE-COMMENTS",
          "summary": "pkg/store MUST replace all INSERT OR REPLACE INTO comments with INSERT INTO comments ... ON CONFLICT(id) DO UPDATE and expose CommentBatchStore and (*DB).UpsertCommentsBatch(ctx, comments) executing in one transaction.",
          "must_define": ["UpsertCommentsBatch", "CommentBatchStore"],
          "must_not_exist": [
            {
              "pattern": "INSERT\\s+OR\\s+REPLACE\\s+INTO\\s+comments",
              "paths": ["pkg/", "internal/"],
              "reason": "comments MUST use ON CONFLICT(id) DO UPDATE to preserve rowid stability"
            }
          ],
          "counterpart_files": ["pkg/store/comments.go", "pkg/store/issues.go", "pkg/store/store.go"],
          "counterparts": [
            "TestUpsertComment_PreservesRowID verifies rowid is unchanged after updating an existing comment via UpsertComment, UpsertCommentsBatch, and UpsertIssueBundleTx"
          ],
          "negative_boundaries": [
            "Do not use INSERT OR REPLACE INTO comments anywhere in pkg/ or internal/"
          ]
        },
        {
          "id": "REQ-STORE-OTHER-BATCHES",
          "summary": "pkg/store MUST batch InsertChangelogBatch with multi-row INSERT OR IGNORE (<=999 bind params per stmt), replace INSERT OR REPLACE INTO issue_links with ON CONFLICT(id) DO UPDATE, and expose UpsertFieldMappingsBatch, UpsertProjectsBatch, and UpsertDevLinksBatch.",
          "must_define": ["UpsertFieldMappingsBatch", "UpsertProjectsBatch", "UpsertDevLinksBatch"],
          "counterpart_files": ["pkg/store/changelog.go", "pkg/store/fields.go", "pkg/store/projects.go", "pkg/store/dev_links.go", "pkg/store/issues.go"],
          "counterparts": [
            "Tests cover multi-row InsertChangelogBatch boundary counts and single-tx commits for field mappings, projects, and dev links"
          ],
          "negative_boundaries": [
            "Do not exceed 999 SQLite bind parameters in any multi-row INSERT statement"
          ]
        }
      ]
    },
    {
      "id": "phase-2-sync",
      "title": "Wire pkg/sync callers to batched store transactions",
      "execution_mode": "direct",
      "max_files": 10,
      "strict_gate_cmd": "go vet -tags fts5 ./pkg/sync/... && go test -tags fts5 -race ./pkg/sync/...",
      "requirements": [
        {
          "id": "REQ-SYNC-SPRINTS",
          "summary": "pkg/sync/sprint.go MUST batch board upserts per project, sprint upserts per board via UpsertSprintsBatch, and active-sprint issue updates via UpdateIssuesSprintInfoBatch.",
          "must_consume_in_non_test": [
            {"symbol": "UpsertSprintsBatch", "min_files": 2},
            {"symbol": "UpdateIssuesSprintInfoBatch", "min_files": 2}
          ],
          "counterpart_files": ["pkg/sync/sprint.go", "pkg/store/boards.go"],
          "counterparts": [
            "SyncSprints tests verify boards, sprints, and active-sprint issue assignments are persisted via batched store methods"
          ],
          "negative_boundaries": [
            "Do not loop per-sprint autocommit UpsertSprint calls when the store implements SprintBatchStore"
          ]
        },
        {
          "id": "REQ-SYNC-COMMENTS",
          "summary": "pkg/sync/reconcile.go applyIssueSideEffects MUST upsert issue comments via UpsertCommentsBatch and pkg/sync/delta.go HydrateIssueDetails MUST commit issue and side-effect rows in one UpsertIssueBundleTx transaction.",
          "must_consume_in_non_test": [
            {"symbol": "UpsertCommentsBatch", "min_files": 2}
          ],
          "counterpart_files": ["pkg/sync/reconcile.go", "pkg/sync/delta.go", "pkg/store/comments.go"],
          "counterparts": [
            "Reconcile and HydrateIssueDetails tests verify comments are upserted in a batch and comments_text is updated"
          ],
          "negative_boundaries": [
            "Do not loop per-comment autocommit UpsertComment calls in applyIssueSideEffects when the store implements CommentBatchStore"
          ]
        },
        {
          "id": "REQ-SYNC-OTHER-BATCHES",
          "summary": "pkg/sync MUST wire DiscoverFields to UpsertFieldMappingsBatch, SyncProjects to UpsertProjectsBatch, SyncDevInfo to chunked UpsertDevLinksBatch, and SyncChangelogsWithOptions fallback to InsertChangelogBatch.",
          "must_consume_in_non_test": [
            {"symbol": "UpsertFieldMappingsBatch", "min_files": 2},
            {"symbol": "UpsertProjectsBatch", "min_files": 2},
            {"symbol": "UpsertDevLinksBatch", "min_files": 2}
          ],
          "counterpart_files": ["pkg/sync/engine.go", "pkg/sync/devinfo.go", "pkg/store/fields.go", "pkg/store/projects.go", "pkg/store/dev_links.go"],
          "counterparts": [
            "DiscoverFields, SyncProjects, SyncDevInfo, and changelog fallback tests verify batched writes and non-fatal per-row fallback on malformed items"
          ],
          "negative_boundaries": [
            "Do not call single-row InsertChangelog in a loop in SyncChangelogsWithOptions fallback"
          ]
        }
      ]
    },
    {
      "id": "phase-3-metrics",
      "title": "Metrics EnsureBuilt coalescing, stable fingerprint/watermark, multi-row fact_* INSERTs, and dead-generation pruning",
      "execution_mode": "direct",
      "max_files": 10,
      "strict_gate_cmd": "go vet -tags fts5 ./pkg/metrics/... ./pkg/sync/... && go test -tags fts5 -race ./pkg/metrics/... ./pkg/sync/...",
      "requirements": [
        {
          "id": "REQ-METRICS-ENSUREBUILT",
          "summary": "pkg/metrics MUST expose (*Builder).EnsureBuilt(asOf, projects) with lock-free fast path, in-process singleflight coalescing, and cross-process double-checked AcquireLock so concurrent callers on a cold or stale store execute exactly one full rebuild; pkg/sync/metrics.go refreshTouched MUST use EnsureBuilt on ErrFullRebuildRequired.",
          "must_define": ["EnsureBuilt"],
          "must_consume_in_non_test": [
            {"symbol": "EnsureBuilt", "min_files": 2}
          ],
          "counterpart_files": ["pkg/metrics/build.go", "pkg/metrics/lock.go", "pkg/sync/metrics.go"],
          "counterparts": [
            "TestEnsureBuilt_CoalescesConcurrentCallers verifies N concurrent goroutines on a cold store trigger exactly 1 build and return the same Generation"
          ],
          "negative_boundaries": [
            "Do not trigger back-to-back full rebuilds when concurrent callers arrive on a cold or stale generation"
          ]
        },
        {
          "id": "REQ-METRICS-STABILITY",
          "summary": "Policy.Fingerprint() MUST hash normalized compiled policy state (CompilePolicy(nil) == CompilePolicy(&config.MetricsConfig{})) and Builder.Incremental MUST advance source_watermark monotonically without regressing on older touched issues.",
          "counterpart_files": ["pkg/metrics/config.go", "pkg/metrics/build.go"],
          "counterparts": [
            "TestFingerprint_NilAndEmptyEquivalent and TestIncremental_WatermarkMonotonic verify stable fingerprint and monotonic source_watermark"
          ],
          "negative_boundaries": [
            "Do not regress metrics_generation.source_watermark backwards during Incremental"
          ]
        },
        {
          "id": "REQ-METRICS-BATCH-INSERT",
          "summary": "writeStagedInTx MUST insert fact_field_interval, fact_issue_membership, and fact_issue_flow using multi-row batched INSERT statements (<=999 bind params per stmt) and BuildAll MUST deterministically prune obsolete and orphaned fact_* generations after atomic swap.",
          "counterpart_files": ["pkg/metrics/build.go", "pkg/metrics/store.go"],
          "counterparts": [
            "TestWriteStagedInTx_MultiRowBatches verifies boundary counts across all three fact_* tables and TestBuildAll_PrunesOrphanedAndObsoleteGenerations verifies zero dead rows remain"
          ],
          "negative_boundaries": [
            "Do not execute single-row INSERT loops in writeStagedInTx",
            "Do not silently leave dead fact_* generations behind after atomic swap"
          ]
        }
      ]
    }
  ]
}
```
