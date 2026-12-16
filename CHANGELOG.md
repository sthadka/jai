# Changelog

## [8.2.0](https://github.com/sthadka/jai/compare/v8.1.0...v8.2.0) (2026-12-16)


### Features

* **jira,sync:** migrate sprint issues to token-paginated Software 1.0 API ([4cbac6b](https://github.com/sthadka/jai/commit/4cbac6b2bde767d05dc4a29358b4b4ac2b1235f1))
* **jira:** add board discovery, full configuration, filter, and context sub-resource APIs ([d7b2d08](https://github.com/sthadka/jai/commit/d7b2d0859ef31c6ad391d03602bb14cf14309fb9))
* **jira:** add MoveIssuesToBoard write helper with 50-issue validation and 207 handling ([1004a25](https://github.com/sthadka/jai/commit/1004a25334d211403c1c5bb69b8611ab1457b928))
* **store:** add schema v30 and board metadata/membership repositories ([cf7c0b5](https://github.com/sthadka/jai/commit/cf7c0b538b33a74c2f8009111857256eb62446cb))
* **sync:** add incremental board-scoped delta sync (DeltaBoard) ([da92471](https://github.com/sthadka/jai/commit/da92471df29c8bab8692fb0b783eae88d64e7a3e))
* **sync:** add Kanban subQuery/Software 1.0 fallback to ReconcileBoard and on-demand SyncBoardMetadata ([53cb4f5](https://github.com/sthadka/jai/commit/53cb4f5db5bf66303089e76ee293df2e980e1fe8))


### Bug Fixes

* **sync:** avoid UTF-8 slice panic in splitTopLevelOrderBy and preserve board location_type when omitted ([0023568](https://github.com/sthadka/jai/commit/0023568bd81980ca7673f453ec27c64567a2ff11))

## [8.1.0](https://github.com/sthadka/jai/compare/v8.0.0...v8.1.0) (2026-12-15)


### Features

* **store:** add UpdateSyncMetaBatch for transactional sync_metadata updates ([ae4c5fd](https://github.com/sthadka/jai/commit/ae4c5fdfee01b9d36dd8c28c4f0fe30b1b8e31ba))


### Performance

* **store:** add schema v29 time-range indexes on comments and changelog ([67369bc](https://github.com/sthadka/jai/commit/67369bc714f330badda22654f9ea1497b43357ec))
* **store:** cache field_map in memory and invalidate on mutations ([5c58607](https://github.com/sthadka/jai/commit/5c586073ad3b28fa6ad767e64977805d0445c04e))
* **store:** deduplicate UpsertUsersBatch and guard no-op user updates ([0f17f04](https://github.com/sthadka/jai/commit/0f17f046c50678f376e831b14a63a33b7d9b7774))
* **store:** diff child rows in UpsertIssueBundleTx and guard no-op upserts ([c99d54f](https://github.com/sthadka/jai/commit/c99d54fd9b87906dcaab31f979ffd9a82ded47f1))
* **sync:** deduplicate users per sync pass and chunk delta bulkfetch ([bea87b7](https://github.com/sthadka/jai/commit/bea87b7cd37ecb98494a80dbdc37d8e843fabb29))

## [8.0.0](https://github.com/sthadka/jai/compare/v7.1.0...v8.0.0) (2026-12-10)


### ⚠ BREAKING CHANGES

* Module path bumped to github.com/sthadka/jai/v8; TUI removed (cmd/jai/tui, internal/tui, HierarchyConfig, DetailConfig, ColorRule); adds ExecuteContext/QueryEachContext, ComputeContext, AcquireLockContext, streaming WriteCSV/WriteTSV, OpenWithOptions with lazy readDB, and 500-row MCP resource caps.
* removes the `jai tui` subcommand and `internal/tui` package. Drops bubbletea, bubbles, lipgloss, and 20 transitive dependencies (go.mod 37 -> 14 modules, binary 19 MB -> 18.4 MB).

### Features

* bump module to v8 with context propagation, streaming query/output, MCP caps, and OpenWithOptions ([62ba17a](https://github.com/sthadka/jai/commit/62ba17a76569be1f25b9ce5c4b9f44e40419a2c6))
* remove unused TUI and charmbracelet dependencies ([90de8dc](https://github.com/sthadka/jai/commit/90de8dc4c0871da7b73a7ad66358566f171ac31c))


### Bug Fixes

* **cli:** remove dead bgWorker and add hanging-Jira negative-boundary tests ([fbbe6c7](https://github.com/sthadka/jai/commit/fbbe6c7c37678256b299ea818c76c9973e6b7310))
* **dashboard:** fix timeout pipe race, deep-copy embedded specs, add e2e cache tests ([5f89936](https://github.com/sthadka/jai/commit/5f899368a3f201fa03d26a417180f221ee1a5834))
* **jira,sync:** FlexID attachment IDs, shared-builder ADFToMarkdown depth guard, user extraction, and bundle tests ([7482a31](https://github.com/sthadka/jai/commit/7482a31dd74678de642360fb6e5b67b1e83ffc5f))
* **jira,sync:** parallel bulk iterators, cancel-safe pipeline, text fast path, and streaming tests ([47cc82c](https://github.com/sthadka/jai/commit/47cc82cf0384bdaa93e573d5621542bb152e9a77))
* **jira,sync:** preserve incremental HWM on cancel and yield ctx.Err() in parallel bulk iterators ([8b50394](https://github.com/sthadka/jai/commit/8b5039456838f19ba8efce23b9b3a6596c0f44d1))
* **metrics:** SQL snapshot aggregations, bounded DuckDB pool, batched loadSources, and staged invisibility test ([1082343](https://github.com/sthadka/jai/commit/108234391bdee651c86b3baef82ddb8e791e030c))
* **store,cli,mcp:** preserve deps cycle back-edge, filter IsColumn in batched UPDATE, fix attachment_count default ([c6f4744](https://github.com/sthadka/jai/commit/c6f4744152d8e1a2e33b8e3fa6bf33610337eab2))
* **store,jql,cli:** add changelog to_value index, UpsertUser consumer, and v28/JQL/resolver tests ([cf43775](https://github.com/sthadka/jai/commit/cf437759bd0c88a42be8871139e2857c1ab0587a))
* **store,sync,cli:** wire UpsertUsersBatch in sync, make changelog index covering, test v27-&gt;v28 upgrade ([e9eb2d2](https://github.com/sthadka/jai/commit/e9eb2d27d80fa53d5af7d4aff48fae644e8a392a))
* **test:** isolate TestRunAutoSyncNonBlockingSkipsNetwork and synchronize changelog streaming test ([7d59d57](https://github.com/sthadka/jai/commit/7d59d5749a01883422b4f72e38751d8750507e09))


### Performance

* **cli,mcp:** remove blocking VerifyAuth on CLI reads and async MCP startup ([23b6a59](https://github.com/sthadka/jai/commit/23b6a596085abb83a3a1c4b631a6bb1e72096b00))
* **dashboard:** respawn DuckDB on timeout, bound stderr, add generation LRU cache ([fc226b9](https://github.com/sthadka/jai/commit/fc226b9b1391e19999e644315d0726d9b016a415))
* **jira,sync:** HTTP keep-alive, cooperative 429, streaming bulk, pipelined sync, and column reconcile ([fd51348](https://github.com/sthadka/jai/commit/fd5134851368764e4dbf06c9ea1a7e368837ab57))
* **jira,sync:** single-pass DenormalizeBundle, FlexID, fast ADF, goldmark singleton ([a664cd9](https://github.com/sthadka/jai/commit/a664cd909f448bfcd1a6f693f5a46e699ff6a520))
* **metrics:** single-pass monthly percentiles, fast parseDBTime, JOIN ActiveGeneration, batched BuildAll, and ISO pushdown ([8de1883](https://github.com/sthadka/jai/commit/8de1883add0f420ea281bd021f354a8f9c82db65))
* **metrics:** sweep-line CFD/WIP, binary-search IntervalIndex, persisted flow_occupancy ([9d7fdb3](https://github.com/sthadka/jai/commit/9d7fdb3f663e4172a2ed4c61ef1011acca3124c9))
* **store,cli,mcp:** eliminate N+1 queries/writes, rewrite snippets, consolidate UpsertIssueBundleTx ([bb7b049](https://github.com/sthadka/jai/commit/bb7b0494d7767b74fcaa4b6d63ec4ab3da67bc3c))
* **store,jql:** ship migration v28, index-friendly JQL SQL, and users lookup ([2337a98](https://github.com/sthadka/jai/commit/2337a9825dbda51d01931dc30f425afdc955d5bd))
* **store:** scope DeleteIssuesTx fact deletes by generation and fix GetIssuesSummaryByIDs N+1 ([e59d213](https://github.com/sthadka/jai/commit/e59d2137782640a83bb899558bb1c0036ceeb1f8))


### Documentation

* add performance assessment report and optimization plan ([56d6aca](https://github.com/sthadka/jai/commit/56d6aca305a58dad531a98dddd2c3b2c211518bc))

## [7.1.0](https://github.com/sthadka/jai/compare/v7.0.1...v7.1.0) (2026-12-09)


### Features

* **metrics:** order live-dashboard priority slices/segments by Jira rank ([98ae41b](https://github.com/sthadka/jai/commit/98ae41b4f92c4e725ad132ce15c655dd0f59b6e2))
* **sync:** fetch Jira priority list into a priorities table ([8ca088e](https://github.com/sthadka/jai/commit/8ca088ec236b59a041c491622c2cf0f7c7ce5cd0))


### Bug Fixes

* address PR [#64](https://github.com/sthadka/jai/issues/64) code review findings ([908e22c](https://github.com/sthadka/jai/commit/908e22ce9d0c12367be0cf1b3baa74c3d9f0a1ec))
* **jql:** ORDER BY priority ranks by Jira's configured order, not alphabetically ([7c5f5dd](https://github.com/sthadka/jai/commit/7c5f5dd4f11a02a1c865eae9404df5a2633f74ac))
* **metrics:** rank-order priority charts on curated dashboard panels ([28df69d](https://github.com/sthadka/jai/commit/28df69dceb0dfa344a7a13f4b410dc55dfcfefe9))

## [7.0.1](https://github.com/sthadka/jai/compare/v7.0.0...v7.0.1) (2026-12-08)


### Bug Fixes

* **cli:** guard nil Metrics config in dashboard capabilities ([b0dbe2c](https://github.com/sthadka/jai/commit/b0dbe2c13f87e134cc50049cb27acafec8eaca85))
* **metrics:** avoid caller slice aliasing in normalizeScope, trim SLA keys before sort, drop unused writeMultiMap ([e35f4ff](https://github.com/sthadka/jai/commit/e35f4ff0129dd6f8f51962ef44df4b341122f3e3))
* **metrics:** fall back delivered cohort to all-resolved when done_resolutions unconfigured ([df4ffc7](https://github.com/sthadka/jai/commit/df4ffc7ac166da1b7eea61811e5a79b420537860))
* **metrics:** type empty DuckDB lists as VARCHAR[] and preserve CohortOptions API ([0a61060](https://github.com/sthadka/jai/commit/0a6106030a1ca03ec83c55b7096b3a91b42f9399))


### Performance

* **metrics:** add coalesced EnsureBuilt, stable fingerprint/watermark, multi-row fact_* INSERTs, and dead-gen pruning ([84550c0](https://github.com/sthadka/jai/commit/84550c0750385b393f838b65bff3ad457e56be46))
* **store:** add migration v26, batched upserts, ON CONFLICT comments, and multi-row changelog inserts ([f672c94](https://github.com/sthadka/jai/commit/f672c94f26bd72c63bec8f73260972c264f9a47d))
* **sync:** wire batched store upserts across sprints, comments, fields, projects, devinfo, and changelog ([dd09c46](https://github.com/sthadka/jai/commit/dd09c46562240740de2edf14e892dbbb61ee57fa))


### Documentation

* add SQLite batching and metrics perf optimization plan ([285423c](https://github.com/sthadka/jai/commit/285423c6d449ed41df8cd3fca5fff07222d4ebc4))

## [7.0.0](https://github.com/sthadka/jai/compare/v6.3.0...v7.0.0) (2026-11-24)


### ⚠ BREAKING CHANGES

* Go module path moved to github.com/sthadka/jai/v7. raw_json and comments_text moved from issues to issue_blobs (migration v25 migrates existing DBs automatically). store.Store gains DeleteIssuesTx, Optimize, GetIssueSummary, GetIssuesSummaryByIDs, and UpsertIssueBundleTx.

### Features

* vertically partition issue_blobs, extract start_date, and bump module to v7 ([90d2031](https://github.com/sthadka/jai/commit/90d2031c81f4c2a8eefa0c26540e51ffd2e08b09))


### Bug Fixes

* **ci,mcp,jql:** allow next-major module path in CI, route readCurrentArray to ReadDB, handle comments_text in issue_blobs ([3520c1a](https://github.com/sthadka/jai/commit/3520c1ac57b0142de6096d28294bbbb8643efc04))
* **store,metrics,mcp,sync:** fix changelog precedence, &gt;999 bind limit, MCP columns, and orphan deletes ([aa3a3a5](https://github.com/sthadka/jai/commit/aa3a3a5702364851e8d7c48edf6158e4739937f7))


### Performance

* **jql,mcp,cli:** emit index-friendly SQL for keys/numerics, add FTS5 hook, join FTS on rowid ([89e8d5a](https://github.com/sthadka/jai/commit/89e8d5af1f672609f38044dc534bcd56d9cdd758))
* **store,metrics,sync,mcp:** scope FTS trigger, route reads to ReadDB, add PRAGMAs and v24 indexes ([98ba3cc](https://github.com/sthadka/jai/commit/98ba3cc7c8975517a94a3883d86a8cc6dc43b898))
* **store,sync,metrics,mcp:** batch sync writes, optimize metrics builds/queries, eliminate N+1 scans ([fe3215e](https://github.com/sthadka/jai/commit/fe3215edf2ec3afb90c915b27a3cb0a1e47e803f))

## [6.3.0](https://github.com/sthadka/jai/compare/v6.2.0...v6.3.0) (2026-11-23)


### Features

* **store:** expose separate read-only WAL connection pool via ReadDB ([0fea7af](https://github.com/sthadka/jai/commit/0fea7afe8d4824374b4934c0055cdbc20d8ebb49))


### Performance

* **store:** add case-insensitive and composite indexes for JQL hot paths ([ccf72df](https://github.com/sthadka/jai/commit/ccf72dfc088c58ccaf1b7d30ff03223cc9e74905))
* **store:** make idx_issues_id unconditional using NULL for absent ids ([e39ebef](https://github.com/sthadka/jai/commit/e39ebef400b195e547e06e87eb9ba2f8b8ca8ca7))

## [6.2.0](https://github.com/sthadka/jai/compare/v6.1.1...v6.2.0) (2026-11-22)


### Features

* **jira,store,sync:** add two-stage delta sync, bulk REST v3 APIs, and rate-limit observability ([3ecfd41](https://github.com/sthadka/jai/commit/3ecfd41655848f174645af3736a149b4ffc6fb79))

## [6.1.1](https://github.com/sthadka/jai/compare/v6.1.0...v6.1.1) (2026-11-20)


### Bug Fixes

* **sync:** stop re-backfilling promoted fields every sync ([6ede66a](https://github.com/sthadka/jai/commit/6ede66ad472c821489b6205e3bb72fe844a450c9))

## [6.1.0](https://github.com/sthadka/jai/compare/v6.0.0...v6.1.0) (2026-11-17)


### Features

* **cli:** add `jai prime` agent-context command (jai-2a7) ([229cc0c](https://github.com/sthadka/jai/commit/229cc0cca6a8bdf320a43fc3e6a9fd9446b02295))
* **cli:** colorize help section/group headers ([3c6391b](https://github.com/sthadka/jai/commit/3c6391b00a42700246750e293f30ffb7c8a14bd8))
* **cli:** group commands in help and reword prime short text ([8f1c354](https://github.com/sthadka/jai/commit/8f1c3546179acaf71e8a31c22bf249d5d7c3d0c2))


### Bug Fixes

* **cli:** add rank command to Sync & Data help group ([df72007](https://github.com/sthadka/jai/commit/df720077761567fabd4680b013d82fd3c319d42f))
* **cli:** use if/else for prime auth check (staticcheck QF1002) ([6828b48](https://github.com/sthadka/jai/commit/6828b48f6188fb2faf5e2ab5c51c9b42dd1690f1))


### Documentation

* **agents:** add release-versioning guidance for release-please ([9250534](https://github.com/sthadka/jai/commit/92505348a1b41a4f42fbe3ab82d2d11c3e207cc9))

## [6.0.0](https://github.com/sthadka/jai/compare/v5.0.0...v6.0.0) (2026-11-17)


### ⚠ BREAKING CHANGES

* the Go module path is now github.com/sthadka/jai/v6 and importers must update their import paths. v6 also ships the hybrid custom-field storage: custom fields move from per-field columns to the custom_fields JSON column (existing databases must be rebuilt with `jai db reset && jai sync --full`), and store.Store gains PromoteField, which external implementations must provide.
* the `jai sync --changelogs` flag has been removed. Changelog history is now synced automatically on every `jai sync`; use `jai sync --force` to force a full changelog re-fetch.
* `jai get` (and `jai get --json`) now returns only a curated subset of fields by default, matching the front-matter table view, instead of every column in the issues table. Scripts relying on the previous all-columns default must pass --fields all to get the old behavior back.
* `jai set` and `jai comment` now push changes to Jira immediately instead of queuing them locally. `jai transition` no longer side-pushes all queued changes. Use `--queue` / `-q` to restore the old queue-first behavior.
* store array fields as JSON arrays instead of comma-separated text

### Features

* add --add and --remove flags to jai set for array fields ([38afeef](https://github.com/sthadka/jai/commit/38afeef8e8cd74c40e1b15edabf082d3d620a6fe))
* add --comments flag to jai get ([9dad24e](https://github.com/sthadka/jai/commit/9dad24e3e56a45126768f0bad63eb72d35a5f9d0))
* add --jql flag to jai query for live Jira queries ([436e703](https://github.com/sthadka/jai/commit/436e7037811bc2a45a07f91a34ac821ea4a27cfe))
* add --raw flag to dump full Jira API JSON ([3906b14](https://github.com/sthadka/jai/commit/3906b14c82daa63e8227cda31ce022c68dba1dd0))
* add --resume flag to jai sync --full ([cd3ad6b](https://github.com/sthadka/jai/commit/cd3ad6b317862784c44c20d3e53c56e04a9250ae))
* add --stats flag to jai fields for population counts ([9f7176a](https://github.com/sthadka/jai/commit/9f7176a0ca71ccda1500b3c5d3150c6559ba53b5))
* add attachment metadata sync ([6357e4b](https://github.com/sthadka/jai/commit/6357e4bfe527bb5f998c58e9923ea758159a8235))
* add built-in and parameterized template variables ([e842b69](https://github.com/sthadka/jai/commit/e842b6968cea791ed0e4cba61785e37186cc4ff4))
* add bulk set with --query flag and comma-separated keys ([c46323b](https://github.com/sthadka/jai/commit/c46323b9c69134356390581f96068dd4fcaf6c40))
* add bulk transition support ([ea3f704](https://github.com/sthadka/jai/commit/ea3f70436e740e22d595990c8c1817baab1fe7c2))
* add changelog query interface with built-in snippets ([1ed1a6d](https://github.com/sthadka/jai/commit/1ed1a6d44677eb00869923a5aa71ebce043ccf52))
* add Claude Code skill file for jai ([c3771d4](https://github.com/sthadka/jai/commit/c3771d4760636e35f0045a8983ba2a01ab2829ce))
* add composite jai update command ([8f5f91f](https://github.com/sthadka/jai/commit/8f5f91f31e2eb915edd938eca8e557d94b61c30e))
* add cross-project dependency analysis ([ab484a2](https://github.com/sthadka/jai/commit/ab484a28c96c63f4edc7b1a0e7a45721b3ed8fce))
* add CSV/TSV/Markdown export formats ([3b458d7](https://github.com/sthadka/jai/commit/3b458d75947438d9880916135903dba4f9b66d64))
* add development info sync ([1464abe](https://github.com/sthadka/jai/commit/1464abe604849072d24c43fa1920feebc3704d8a))
* add field search and suggestion helpers plus value counts ([88a4a35](https://github.com/sthadka/jai/commit/88a4a35f19ac5c9a0e460fd353f1d0bb2d6f1fe6))
* add issue_links table, resolution, due_date, time tracking, subtask_keys ([8da4519](https://github.com/sthadka/jai/commit/8da451966dd02e172ceeaa8c07a966a6cf9405c4))
* add jai clone command for issue cloning with overrides ([3bc0efe](https://github.com/sthadka/jai/commit/3bc0efee9bf9831669318796bb4a18bda979adfd))
* add jai create command for creating Jira issues ([ae6b804](https://github.com/sthadka/jai/commit/ae6b804211ff49fb89b46b6fdef457f2bed387e8))
* add jai db command group (reset, path, info) ([e832e32](https://github.com/sthadka/jai/commit/e832e328d12cd5da918e45b2c04f6a21458e8a0d))
* add jai link command for issue link creation ([9005231](https://github.com/sthadka/jai/commit/90052311b857269a0637a9bd6ceece8426343125))
* add jai transition CLI command ([8882a51](https://github.com/sthadka/jai/commit/8882a51306a9914f04923ca72d2b2462dc002e38))
* add JQL support to MCP jai_query tool ([d32e1e1](https://github.com/sthadka/jai/commit/d32e1e1225f80455bc02be5f9a0ac8e7043726b4))
* add MCP response efficiency helpers and default field sets ([8edf582](https://github.com/sthadka/jai/commit/8edf5821051b031c4715b07f25e2e1e0eb5eadc2))
* add MCP server core with stdio transport ([f7756a3](https://github.com/sthadka/jai/commit/f7756a37392a65303d72f58398e36e430ca02893))
* add migration 10 for agent integration tables ([62ac12e](https://github.com/sthadka/jai/commit/62ac12edcfa567e2518699c07af19dd2286cccdc))
* add non-blocking auto-sync with background worker ([a234a3d](https://github.com/sthadka/jai/commit/a234a3df61393bd5b6f349db3f3842cb06fbe7a0))
* add open command to open issues in browser or print URL ([c6a3e23](https://github.com/sthadka/jai/commit/c6a3e239aa50943fce1c84dbf23c5becd24f00e9))
* add shell completions command for bash, zsh, fish, and powershell ([55f4035](https://github.com/sthadka/jai/commit/55f4035e92e0f31e06cb60e11fdc1e30f6b0d322))
* add sprint and board data sync from Jira Agile API ([81a0d43](https://github.com/sthadka/jai/commit/81a0d438b29f6ea1890660a58b995813067e5b3d))
* add templates and snippets library ([6146cd0](https://github.com/sthadka/jai/commit/6146cd0ec068a3534449c904e0372b3066fd59d5))
* add tiered schema discovery for MCP token efficiency ([86347fd](https://github.com/sthadka/jai/commit/86347fd22616d94351827e7058ce3ab5b086f769))
* add user-defined SQL snippets with recursive expansion ([bc334d4](https://github.com/sthadka/jai/commit/bc334d4e4ae153fbd39d65ac8a53aa883ac8b1c6))
* add watch/unwatch commands and remote link support in jira client ([f058468](https://github.com/sthadka/jai/commit/f0584685ad9a4faefdb9148b93c00f84ebe5515a))
* apply token efficiency to all MCP tools and update descriptions ([df4c962](https://github.com/sthadka/jai/commit/df4c9622e2f10072383e5969fe4641cf271c06d1))
* bulk changelog sync via POST /changelog/bulkfetch ([262d059](https://github.com/sthadka/jai/commit/262d059c86f32c414396dc4740d834231a383d87))
* **cli:** auto-detect bare JQL in jai query, translate to local SQL ([94bc084](https://github.com/sthadka/jai/commit/94bc0846b8fc5df4f40e5ca381e838d1382fe063))
* convert Markdown to structured ADF on rich-text writes ([1262b35](https://github.com/sthadka/jai/commit/1262b3531f0e8c3fd60754479d469d6028f08d71))
* **dashboard:** query JSON custom fields via json_extract_string ([2cec793](https://github.com/sthadka/jai/commit/2cec793272c01ad3674a7cb5b3b074fa02ff134d))
* deprecate jira.projects, add jai schema db + schema values ([ede9cde](https://github.com/sthadka/jai/commit/ede9cde6ece1a31093561bd3a70542dcb27d07a8))
* extend link command to support remote URL links ([a7709c1](https://github.com/sthadka/jai/commit/a7709c16cafbe6b85aca0da81af55233d61ec334))
* extend MCP toolset system with full toolset map and env var overrides ([681bcf1](https://github.com/sthadka/jai/commit/681bcf193c1714838bb01619368519a4ac444ad7))
* fall back to Jira API in jai get when issue not in local DB ([483006f](https://github.com/sthadka/jai/commit/483006fc1385672b7c45369c5b788ddaedac3fa4))
* implement group_by rendering in TUI table + plan view ([0069460](https://github.com/sthadka/jai/commit/0069460303dcfdf72e7d88d791c6c201b336e332))
* implement MCP config tool for managing jai configuration ([260aab5](https://github.com/sthadka/jai/commit/260aab58600b5917ca09e4321b99d9d4b568b83b))
* implement MCP prompt templates ([f615c64](https://github.com/sthadka/jai/commit/f615c648944cd00bfb55d402c1f23e5da43957ad))
* implement MCP read and schema tools ([cb93e6f](https://github.com/sthadka/jai/commit/cb93e6fe4850af585a1d070198f5defa4acb48c8))
* implement MCP resource registration ([10690ed](https://github.com/sthadka/jai/commit/10690ed7b97101ab2f6d2c78394bc70ccd9ce09e))
* implement MCP write and sync tools ([83bbb3a](https://github.com/sthadka/jai/commit/83bbb3a3e7829ef9b528c5492340f8b2861b0182))
* implement Phase 1 foundation — sync, query, get core loop ([c4b6270](https://github.com/sthadka/jai/commit/c4b627097d73f0a12a6d0dba15406f0e99d9788b))
* implement Phase 2 (agent mode) + Phase 4 (write path) ([d0bfece](https://github.com/sthadka/jai/commit/d0bfecef4b8dbc39ed654dfc90e4b1f36cd5a8b5))
* implement Phase 3 (TUI) and Phase 5 polish ([067f86a](https://github.com/sthadka/jai/commit/067f86a5aa3ca2e7a9df7488307d521c4b932373))
* implement Phase 5 polish — init wizard, deletion detection, color rules, tests ([5747782](https://github.com/sthadka/jai/commit/574778247a47b7b4917d9feaa8b28ca5fb60206c))
* implement Phase 6 — goreleaser, CI/CD, changelog sync ([59db59f](https://github.com/sthadka/jai/commit/59db59f181aa76961d4f1a97c230e8d3db205adc))
* include jira_name in schema db output ([6fc51f4](https://github.com/sthadka/jai/commit/6fc51f46ecdaa26ecda83485bbafcbf2218423f6))
* incremental changelog sync ([894e628](https://github.com/sthadka/jai/commit/894e6281b0687a1de633d7de0f2838faaf49b90c))
* **jql:** accept multi-word bare values in scalar/IN positions ([360b7e4](https://github.com/sthadka/jai/commit/360b7e49c390661adcaf7bc34318870bf8fc0532))
* **jql:** add JQL lexer, parser, AST and resolvers ([f90c241](https://github.com/sthadka/jai/commit/f90c241d6cd64a5f752cc4e9f593bd5918fd59e1))
* **jql:** add SQLite + DuckDB emitters and Translate API ([56e1440](https://github.com/sthadka/jai/commit/56e1440a6c1ef9ed7f38d64b7f830b384159ee6b))
* **jql:** case-insensitive value matching for textual fields ([4774783](https://github.com/sthadka/jai/commit/477478303a2648e77fc09d315709b153b660b4ec))
* **jql:** resolve non-promoted custom fields via json_extract ([9dd036d](https://github.com/sthadka/jai/commit/9dd036d8682a14becba315ee64ee22d8f9e0e40c))
* **metrics:** add /explore/jql endpoint and JQL sub-tab ([8c684f0](https://github.com/sthadka/jai/commit/8c684f01b9ba334c7795e028bfd15a368db95563))
* **metrics:** add honest blocker-ageing proxies (relationship-age + waiting-dwell) ([a408691](https://github.com/sthadka/jai/commit/a4086912173b5f8579a5f8e60677766380791656))
* **metrics:** add kind:query panel fields + UserDashboardDir to dashboard specs ([5248413](https://github.com/sthadka/jai/commit/52484133760b924610bf66d4ce65c343cd2f8576))
* **metrics:** add policy-driven security remediation timing and SLA reporting ([2ce01f2](https://github.com/sthadka/jai/commit/2ce01f2bc3a31d6c2a9669897c4d4687a8b39523))
* **metrics:** add read-only /explore/sql endpoint with SELECT-only guard + CSRF ([db6dc04](https://github.com/sthadka/jai/commit/db6dc04634dc4d6caf4db31d2b590fc23ba1598e))
* **metrics:** add SQL Query sub-tab to dashboard Explore ([c5bb7b8](https://github.com/sthadka/jai/commit/c5bb7b848175fb4a7f2a1cc8873aa267077e20a0))
* **metrics:** batteries-included dashboard specs + custom local loading ([5def36d](https://github.com/sthadka/jai/commit/5def36d13edbbd92486343d6af191b2b3efb3fb4))
* **metrics:** dashboard Team dimension + drill-through to affected issues ([4b54e9e](https://github.com/sthadka/jai/commit/4b54e9e7cdf2411ac0e589009bdc6b0ffad7e392))
* **metrics:** deterministic status-only interval replay ([e0306ef](https://github.com/sthadka/jai/commit/e0306ef7d5781f7d3a1b2df19cee7597fb6e95aa))
* **metrics:** ECharts dashboard redesign (tiles, global filters, human labels) ([c73b603](https://github.com/sthadka/jai/commit/c73b603bbf5cd72c09de5f4c9cd178b1350f840e))
* **metrics:** event-time cohorts + assignee workload attribution ([56bae69](https://github.com/sthadka/jai/commit/56bae69a9082bbce8518116ddaa7a839a955b975))
* **metrics:** export offline static dashboard ([2c67df9](https://github.com/sthadka/jai/commit/2c67df9c38f44818ce3f9e68e614cfe17f0758dd))
* **metrics:** expose metrics, coverage and rebuild via CLI ([b856289](https://github.com/sthadka/jai/commit/b85628906d7c1340e4d700b05d309f9b83e35976))
* **metrics:** expose shared metrics service through MCP ([40ac327](https://github.com/sthadka/jai/commit/40ac32784b20dfde686c2895a46467b9e2e60799))
* **metrics:** generalize scalar interval replay to tracked fields ([43d581d](https://github.com/sthadka/jai/commit/43d581d73e576803f6eb570f573466ca8faba7e3))
* **metrics:** generate shared SQL fragments and wire metrics into view/snippet ([39138e9](https://github.com/sthadka/jai/commit/39138e9c841dfa6e47623607f2e188a412a8a65e))
* **metrics:** harden DuckDB engine session for free-form explore SQL ([381b95f](https://github.com/sthadka/jai/commit/381b95f3ac528715c147f6bd0616ac6144439bd1))
* **metrics:** integrate changelog sync and prune with metric refresh ([a2de4c4](https://github.com/sthadka/jai/commit/a2de4c42de0dcbf9d656a26566d982209ea9eccd))
* **metrics:** issues-only net flow, ageing, resolution mix and configured ratio ([8e92899](https://github.com/sthadka/jai/commit/8e92899e8e48e60bc44039c3062d65a351e5320f))
* **metrics:** live interactive dashboard server ([f5bfc59](https://github.com/sthadka/jai/commit/f5bfc59beeddb97244babd208df4f7c7176cf096))
* **metrics:** model Sprint/label/component membership intervals ([dd8e3fa](https://github.com/sthadka/jai/commit/dd8e3fa414ceef9fbe292c60b4d49064a92b4764))
* **metrics:** per-project history and source-data coverage ([72cc246](https://github.com/sthadka/jai/commit/72cc24672aec1ebbb796712d423d0e0dd99ad8f7))
* **metrics:** persist fact_issue_membership ([85ded31](https://github.com/sthadka/jai/commit/85ded311cee103e58a38e8f51e51b5e68a68fba2))
* **metrics:** persist flow_occupancy/estimate + attach.sql views + parquet recipe ([36c87f0](https://github.com/sthadka/jai/commit/36c87f05a3a6bdeb657e752345dd936b5b9c8025))
* **metrics:** persist status facts with atomic generations and cross-process locking ([d774e9b](https://github.com/sthadka/jai/commit/d774e9bb583f00aba3561465ec7aad2671f1ed4e))
* **metrics:** portable metrics config and fail-closed validation ([9917300](https://github.com/sthadka/jai/commit/9917300f2d5d4043eb7809c2ae388da5f9cf29f3))
* **metrics:** POST /explore/panel to save Explore widgets as dashboard specs ([47d9c23](https://github.com/sthadka/jai/commit/47d9c239b60a0effc283e3338f7c0283270cf157))
* **metrics:** priority/rank/reassignment/triage signals via changelog index ([15c6958](https://github.com/sthadka/jai/commit/15c695834d86bc353406d2e6a5bdc5733fc89a6c))
* **metrics:** read-only TUI metrics pane ([31082c0](https://github.com/sthadka/jai/commit/31082c0802da49aa31affd28859f696139e65484))
* **metrics:** reconcile current WIP correctness gate ([c33606f](https://github.com/sthadka/jai/commit/c33606f0e5fddd3805e60e2fc6feec7ffcd23749))
* **metrics:** render kind:query dashboard panels + Save/Copy Explore widget ([3522b47](https://github.com/sthadka/jai/commit/3522b4755f2b1abd54704990d9f595cb9902d6c8))
* **metrics:** shared snapshot delivery service and duration distributions ([0c90283](https://github.com/sthadka/jai/commit/0c90283652828cfdc8a012f72fb5a9abeeafdcf2))
* **metrics:** sprint eventual resolution of ever-members ([bfbe06f](https://github.com/sthadka/jai/commit/bfbe06f9c08ebd116dae14a6115b3137c2b892e8))
* **metrics:** view tab buttons + split Explore into Curated/JQL/SQL tabs ([c3315bf](https://github.com/sthadka/jai/commit/c3315bfc529da161e20a20fdb047f1f105e3a409))
* **metrics:** WIP, CFD, dwell, reopen and flow-occupancy metrics ([caa7541](https://github.com/sthadka/jai/commit/caa7541413d47b7877be3047dc0068472d2b82dc))
* **metrics:** wire sync and deletions into the metric writer ([156f9e4](https://github.com/sthadka/jai/commit/156f9e41f47e13eaf9eb3fdde9685e604ae5f23b))
* move module path to v6 ([92d3ff0](https://github.com/sthadka/jai/commit/92d3ff0185862a23e0b428233348b6955f807ae4))
* output jai get as YAML front matter + markdown document ([5b84fa6](https://github.com/sthadka/jai/commit/5b84fa6ba4306c078831edc6057452306b9996f4))
* polish init wizard, improve Makefile, fix sync denormalization bug ([a94c3ec](https://github.com/sthadka/jai/commit/a94c3ec7ee16aefa1efb9f3847cf0a8dd7d0fce7))
* publish importable engine under /v5 module path ([afd3ce7](https://github.com/sthadka/jai/commit/afd3ce75ce273236798a64a00ba658f54da4fc38))
* reconcile rank and other silently-changed fields on every sync ([d155879](https://github.com/sthadka/jai/commit/d15587957164b49779029eeb698a6487ebb7eeb6))
* render description and comment bodies as markdown in jai get ([37cc218](https://github.com/sthadka/jai/commit/37cc2184954d39a7f46739854ba0e8715520f740))
* rich TUI detail view, field editor, hierarchy config, ADF renderer ([ed4e9da](https://github.com/sthadka/jai/commit/ed4e9da4268d78f8e00eec6ed8f8ec9f19444b6f))
* show jira_name column in jai fields human output ([b660403](https://github.com/sthadka/jai/commit/b66040368c3e1f2e6d36ae7c4dbf0d9f5c91ba13))
* store array fields as JSON arrays instead of comma-separated text ([5f5baca](https://github.com/sthadka/jai/commit/5f5baca7b08f149e29a159c9115ac5166678c533))
* **store:** promote-on-demand for JSON custom fields ([b466eab](https://github.com/sthadka/jai/commit/b466eabef7f362618bee3956bf225c66eb6c17df))
* **store:** sparse custom_fields JSON storage + stop column explosion ([c10a179](https://github.com/sthadka/jai/commit/c10a179b9a729f35420c43d63294f930a434ddb8))
* **store:** stable numeric id identity + cross-project move detection ([61f3f80](https://github.com/sthadka/jai/commit/61f3f8071ea9f2e20a8b6f84fc972352bbb1d523))
* sync and store Jira changelog/status transition history ([7bc6f2c](https://github.com/sthadka/jai/commit/7bc6f2c6ed9127f72be0339e7a371a90270d5abb)), closes [#5](https://github.com/sthadka/jai/issues/5)
* **sync:** add `jai sync prune` and stop warning for removed sources ([c52ed71](https://github.com/sthadka/jai/commit/c52ed710f08222a3d4888c2597ebf45f153e8841))
* **sync:** config-driven promotion of custom fields to columns ([cc24008](https://github.com/sthadka/jai/commit/cc240080d509256c1d7af944fd37c8e30726b47d))
* **sync:** dedicated columns for more system fields + JSON safety net ([15b9804](https://github.com/sthadka/jai/commit/15b98045473e0d0e3de5132614179f9078a40332))
* warn on field name collisions during sync ([33125fd](https://github.com/sthadka/jai/commit/33125fdbf2514c66631f54af3dde13d86870d7d1))
* write-through to Jira by default for set, comment, transition ([6e871b8](https://github.com/sthadka/jai/commit/6e871b83a29560357f3a66fcdd8a7c212808e4c5))


### Bug Fixes

* address PR [#32](https://github.com/sthadka/jai/issues/32) review — reconcile error visibility, dedup, tests ([a824cae](https://github.com/sthadka/jai/commit/a824caef12a233e373df9f521fa6bfa1b80116dd))
* address PR review feedback on changelog sync ([a995bc4](https://github.com/sthadka/jai/commit/a995bc40ea4cfe8b75f8e9a9ef0c40c07444dad4))
* align Go version to 1.24 to fix golangci-lint CI failure ([90ab26c](https://github.com/sthadka/jai/commit/90ab26ce7d6d8f45bb57b7c871b1913ec20d2c9c))
* apply --fields filter to human text output in jai get ([0056f02](https://github.com/sthadka/jai/commit/0056f0223e78dc1d46f0d75b91c5234499d3305c))
* auto-rebuild FTS index when out of sync in jai search ([8c1fdbe](https://github.com/sthadka/jai/commit/8c1fdbe85fd4604793522e29e47fb329722e1570))
* changelog sync backfill finding zero candidates ([ccf3da3](https://github.com/sthadka/jai/commit/ccf3da3a3949458872088c9f4f2c568f87f066d4))
* **ci:** upgrade golangci-lint to v2.12.2 for Go 1.25+ support ([fd2051e](https://github.com/sthadka/jai/commit/fd2051eed6664b1fd737ef8d9fbe42695eb8a7a2))
* continuous spinner and delta-based rate in sync progress display ([e259720](https://github.com/sthadka/jai/commit/e259720ba5c4ed8bbe5abd464b6f93eb511c1230))
* convert rich-text fields to ADF on set/update writes ([aca49ce](https://github.com/sthadka/jai/commit/aca49ce1ca934aeb9f8b83e6e82b1edec5fac4b1))
* convert sync cursor to user's Jira timezone before JQL query ([c279a80](https://github.com/sthadka/jai/commit/c279a80bf138a332c27ac72b9bc5caa6f9d8c9eb))
* correct jai set value serialization and bulk local-update gaps ([f3ba1bd](https://github.com/sthadka/jai/commit/f3ba1bd1e7388209ff40eaa91897f485fa5e9552))
* correct set help text, link type resolution, and empty array display ([15de7cb](https://github.com/sthadka/jai/commit/15de7cb1827f8d2bfd5ae3b1d0fa849ddded0b2f))
* derive {{projects}} template variable from jql-based sync sources ([31ba89d](https://github.com/sthadka/jai/commit/31ba89d8b581167f62cfdcb9f7d20e1e505e4de0))
* drop FTS triggers during v6 array migration to prevent hang ([08bb0ef](https://github.com/sthadka/jai/commit/08bb0efd16cc2ad74ceea5c68526823e72f6a70d))
* error out when unauthenticated instead of swallowing the failure ([e5c47cf](https://github.com/sthadka/jai/commit/e5c47cfeda2d14e524d981ac7fe6b58e1be1f320))
* expand summary column to fill available terminal width in TUI ([b81c3e7](https://github.com/sthadka/jai/commit/b81c3e781455270972837ec6a485c237f70a2746))
* field picker and value modals now accept keyboard input + value suggestions ([8cb77c2](https://github.com/sthadka/jai/commit/8cb77c2cbfd3889301d0cecaf4cb251883e27be4))
* group_by viewport and spurious header bugs ([e3baa1b](https://github.com/sthadka/jai/commit/e3baa1b4d2a9019714418df6d232231f4c47b906))
* handle Jira Team field objects in text-type denormalization ([3a9f772](https://github.com/sthadka/jai/commit/3a9f772e2f3c6e665dcf4cc53a863323abbc4023))
* handle pre-existing id column in migration 8 ([f48f330](https://github.com/sthadka/jai/commit/f48f330d7c30688f48e939f3243ed630ec5df0b3))
* honor --format and --fields in jai get ([85fbfe2](https://github.com/sthadka/jai/commit/85fbfe2a64cdc328e5b1a2fc24844da1fad1aed3))
* **jql:** keep built-in Entity flag when injected FieldMap overrides a field ([db43466](https://github.com/sthadka/jai/commit/db434662a988dcb72ce5821fe0dbd4b19ed49659))
* load all issue ID mappings to avoid SQL variable limit ([f9e95a7](https://github.com/sthadka/jai/commit/f9e95a774d0b3b2b7050260757e9143bfb92c5b1))
* lower go.mod directive to 1.24.0 to unblock golangci-lint (CI toolchain stays 1.26.1) ([76d633a](https://github.com/sthadka/jai/commit/76d633affe15d648abcf11d214728dc6e53c0262))
* lowercase error string to satisfy staticcheck ST1005 ([ff5911a](https://github.com/sthadka/jai/commit/ff5911ab1b4a4b75b6012b2ab02abdda1c88ac36))
* make field discovery non-fatal in serve command ([4cd52bc](https://github.com/sthadka/jai/commit/4cd52bcc75b866972f199ac74c70cc50573107c3))
* make jai sync --changelogs incremental instead of full refetch ([202de37](https://github.com/sthadka/jai/commit/202de37bf50bcc2b7883396514982efb1a8ac190))
* match Jira bulk changelog API response shape ([7fff592](https://github.com/sthadka/jai/commit/7fff592d2beb1c5df2b8c0ad1053f991c2a7a67c))
* **metrics:** dashboard open-cohort filters (date basis + event-time dim fallback) ([c76bd62](https://github.com/sthadka/jai/commit/c76bd624c5186ad5dee536066d5299f033928ecc))
* **metrics:** live dashboard renders data (container width, live generation + sort) ([5686a9c](https://github.com/sthadka/jai/commit/5686a9c5f3fc44394c8f9ef427737d56d7a3bc56))
* **metrics:** treat empty DATETIME (zero time) as absent in fact loaders ([0e3d47c](https://github.com/sthadka/jai/commit/0e3d47c31c63128da447cd357bd344a9bd5b7885))
* nicer auto-sync spinner and rename Projects to Sources in status ([26a0319](https://github.com/sthadka/jai/commit/26a031925818b4d44ded0e296c0307ad6969eb7e))
* normalize Jira dates to RFC3339 to prevent zero-time display ([068f299](https://github.com/sthadka/jai/commit/068f299d31acc5199effb9190db774f39958368c))
* populate issue numeric ID so bulk changelog sync works ([c8dbba6](https://github.com/sthadka/jai/commit/c8dbba6b20a553e7b932c81bb62a567a5b209aea))
* preserve description links in CLI get --json and JQL queries ([0591080](https://github.com/sthadka/jai/commit/0591080daf52c3e9691c0b3535406bd98353a136))
* preserve smart-link/hyperlink URLs in MCP jai_get description ([4879c27](https://github.com/sthadka/jai/commit/4879c2721527026a0e86b55a6a368bdcf7571449))
* prevent slice aliasing bug causing duplicate rows in TUI filter ([ee0eff5](https://github.com/sthadka/jai/commit/ee0eff588cde11e5102fe1b27901987906b1efae))
* qualify FTS5 rank column to resolve ambiguity in search JOIN ([d226d26](https://github.com/sthadka/jai/commit/d226d26efcadfee7c8b8d980b195a1153113f387))
* reconcile silent-field drift on jai sync --full ([d4e3629](https://github.com/sthadka/jai/commit/d4e3629506825fe569009237da9e35d3e48cff55))
* refresh local DB after jai transition ([fc84f2f](https://github.com/sthadka/jai/commit/fc84f2f21bc031b3b2ac4e35a7147a526ec9cf2b))
* remove unnecessary nil check before range in changelog sync ([b148542](https://github.com/sthadka/jai/commit/b148542a8da985a24aecac098e15a82ef8eb7690))
* repair jai status and incremental sync ([f18f702](https://github.com/sthadka/jai/commit/f18f702075d3fc1b61f93fae259ae99cc444629c))
* resolve all golangci-lint issues ([7e7c21a](https://github.com/sthadka/jai/commit/7e7c21a56277efe1bfe6ec8bb114f0fbeca3d50e))
* resolve assignee email to account ID in create and clone ([20d9b72](https://github.com/sthadka/jai/commit/20d9b72c6f41bdcf9bd957d83ed9bbec0c6621c1))
* resolve comment dates showing 'Jan 01, 0001' ([5555cb0](https://github.com/sthadka/jai/commit/5555cb0e87cbe87010c3bf358380940190c4b091))
* resolve email to account ID before adding/removing watchers ([9137f6f](https://github.com/sthadka/jai/commit/9137f6fb1099fda8f0e8518756ef847486eea637))
* resolve golangci-lint staticcheck/unused findings ([32222d7](https://github.com/sthadka/jai/commit/32222d727543c5e78c7dece3a34b365954dd676d))
* resolve jai init failures and add named sync sources ([d27748e](https://github.com/sthadka/jai/commit/d27748e247c6856ff5073f2ef10199be305ae854))
* resolve staticcheck SA5011 lint warnings in test files ([ed49a7d](https://github.com/sthadka/jai/commit/ed49a7d3d46ef323b1dff959248b8e8b912ec0cb))
* restrict jai query to SELECT/WITH statements only ([308a5e5](https://github.com/sthadka/jai/commit/308a5e5626b97badef24c15052d9452e69e3d23b))
* run go mod tidy to align go.mod with 1.26.1 toolchain (resolves build failure) ([33db1c5](https://github.com/sthadka/jai/commit/33db1c54bf1146f1db451600a5089ef2f3b923cc))
* skip Jira Rank field when cloning issues ([8eb7a7d](https://github.com/sthadka/jai/commit/8eb7a7dc35216a8c3688fcbbb25fb7b0c049f222))
* skip unchanged issues during incremental sync ([e2e727f](https://github.com/sthadka/jai/commit/e2e727fdf02829fd1544db4af601b79758996681))
* status command shows correct issue count and pending changes ([4eb33aa](https://github.com/sthadka/jai/commit/4eb33aaf9e5a87acd3043c015343b7615415df78))
* stop incremental sync watermark from freezing and stranding issues ([4190bd7](https://github.com/sthadka/jai/commit/4190bd792e6f0df7ea49c31cce1d17650de80946))
* strip seconds from JQL datetime in cursorToJQL ([1db77f5](https://github.com/sthadka/jai/commit/1db77f562115d2f0c93184358812cd62bbf7b13d))
* suppress repeated field collision warnings on subsequent syncs ([e616051](https://github.com/sthadka/jai/commit/e6160519d1c091528dfba1d8884eb8c55ba3028a))
* **sync:** apply reconcile drift directly above the refetch cap ([ad80150](https://github.com/sthadka/jai/commit/ad80150f4656cfd4509d17890465dc16383916a5))
* **sync:** avoid SQL-variable overflow in metric refresh on full sync ([6ba16e9](https://github.com/sthadka/jai/commit/6ba16e954c13e1d94bba23ccd9a92345aeb8262b))
* **sync:** discover custom fields in background sync and extract user arrays ([e04c0cd](https://github.com/sthadka/jai/commit/e04c0cdbb0bcc2e2306a9b00cdc8a6228bf8b57c))
* **sync:** keep custom_fields JSON fully sparse ([bfefe64](https://github.com/sthadka/jai/commit/bfefe6413994a0b52258ae3f4ac10fb884c2799d))
* **sync:** request the new system fields from Jira ([9b85e19](https://github.com/sthadka/jai/commit/9b85e19f96f75ce91c6db2169b141da38bb75d0b))
* text selection, comment dates, and live field value suggestions ([2132352](https://github.com/sthadka/jai/commit/21323529d015b3b2e20567838141a27455c47903))
* warn and prompt when existing token is an unresolved env var in jai init ([99a793a](https://github.com/sthadka/jai/commit/99a793a179444c09684b48cc8252284804c75b63))
* wire --config flag through init wizard and expand tilde in db path ([844e10e](https://github.com/sthadka/jai/commit/844e10e0f411009d85a2a4b598bfbfed4aa1291c))


### Performance

* **store:** dedup duplicate ids in a single scan ([13fd839](https://github.com/sthadka/jai/commit/13fd83941543d00338fa0b11ed3ab56fade6dc53))
* **sync:** parallelize changelog + sources, decouple inline fetch ([eb7ab04](https://github.com/sthadka/jai/commit/eb7ab043b9e2ee67e612612008bf80461175b046))


### Refactoring

* generic object fallback in field value extraction ([6d5409b](https://github.com/sthadka/jai/commit/6d5409b59cf7cef797b280bf69fa23acd448cdc2))
* interface seams, pkg/core engine, remove var g globals ([6c33d7b](https://github.com/sthadka/jai/commit/6c33d7bab0a7766a5214c0127113360e06bdd0f6))
* **metrics:** demote static renderer to --snapshot ([d0474da](https://github.com/sthadka/jai/commit/d0474daa608408583bf02a4084b1618da32c2152))
* **metrics:** remove throwaway validation exporter ([eac0395](https://github.com/sthadka/jai/commit/eac0395e3f146f7b7620b611bd3afda303b6791c))
* move db to pkg/store, rename package, add Store interface ([4a79239](https://github.com/sthadka/jai/commit/4a79239c01b8bff99a1e4b7d75cd097373a01bdd))
* move jira to pkg/jira and add pluggable auth seam ([2a4e2ce](https://github.com/sthadka/jai/commit/2a4e2ce60fd9c59b3b8584447415a0d6ad4226f2))
* move jql to pkg/jql ([b465eb1](https://github.com/sthadka/jai/commit/b465eb1af1cc3330b9693d40bce484557b27714b))
* move mcp and fieldwrap to pkg; pkg is now internal-free ([190ef20](https://github.com/sthadka/jai/commit/190ef20d794f0d2d5559502502e8da4ff45f19ff))
* move metrics to pkg/metrics ([241e1e1](https://github.com/sthadka/jai/commit/241e1e1d2233e4efc735bfbc4a6a6387af4056ee))
* move output to pkg/output ([b588729](https://github.com/sthadka/jai/commit/b588729999d3caea5b1c2ec4d3ed94dfbff04381))
* move query to pkg/query ([21832c8](https://github.com/sthadka/jai/commit/21832c8911d490ba9f14a37a7d04ef5c3fd00f09))
* move sync to pkg/sync; add Clock and change-event seams ([415b9ee](https://github.com/sthadka/jai/commit/415b9ee77bd5a50253e10013bb29616ad5e79668))
* restructure Claude Code skill into directory with progressive disclosure ([33180b5](https://github.com/sthadka/jai/commit/33180b51dc13a34fe36f17b10c0fe509e8f5cc77))
* split config into pkg/config and internal/cli/configloader ([815f542](https://github.com/sthadka/jai/commit/815f5423a7d033d508013c6907919724fa0de23a))
* **sync:** finish routing warnings through the sink ([68b104f](https://github.com/sthadka/jai/commit/68b104f60b8cd20f724769541aad7706856d8160))
* **sync:** route engine warnings through an injectable Warnf sink ([40bc109](https://github.com/sthadka/jai/commit/40bc1095256b1f4c0f5ae87560b36013c457915d))


### Documentation

* Add init docs ([3600cdc](https://github.com/sthadka/jai/commit/3600cdc3f3dbae90143b57a6d7f9a5fb81d7f4e7))
* add jira-cli assessment and feature adoption recommendations ([0df3abd](https://github.com/sthadka/jai/commit/0df3abdda68815be277b8a3c40fd08eec347fb1b))
* add MCP token efficiency and composability recommendations ([26bf7ae](https://github.com/sthadka/jai/commit/26bf7aecba02fcfe9b2aa262dc062bef0d8cab59))
* add multiple Jira instances section to README ([8a83231](https://github.com/sthadka/jai/commit/8a8323174288f87ad3da41ad6608d25fee1db08a))
* add SSH-to-HTTPS fallback for git push in CLAUDE.md ([707cb10](https://github.com/sthadka/jai/commit/707cb10ed1342483e40b4fc07dd558b2f6057d9d))
* document --changelogs flag and changelog table in README ([121a115](https://github.com/sthadka/jai/commit/121a11551d37bee5dd6b1b2be41cadf5e775eb9f))
* document dashboard options; add embeddability example module ([3f723de](https://github.com/sthadka/jai/commit/3f723de81b528fc16db30322bd901fb1f9e250e0))
* document JSON-array and user-array formats for jai set ([fe16f9c](https://github.com/sthadka/jai/commit/fe16f9c8325d605fbcfd7b3c5d1849b73e7606d7))
* enhance HTTP/SSE transport method documentation ([6336e2c](https://github.com/sthadka/jai/commit/6336e2c1b101534bbf88365b44235fc144c9ee3f))
* **metrics:** duckdb reconciliation of membership + event-time drills ([8dd1fdb](https://github.com/sthadka/jai/commit/8dd1fdbcd6bbcac2c63b068c38e8fbe78baf59e1))
* **metrics:** flow-metrics user guide, readme and changelog ([8f6b75e](https://github.com/sthadka/jai/commit/8f6b75ebde941ff91442394fbacab95844858885))
* **metrics:** lock Phase-0 replay contract and fixture cohorts ([e7c2aa2](https://github.com/sthadka/jai/commit/e7c2aa2e7661f820fc174b00b2c7ca71515b5df4))
* **metrics:** make config.example metrics block jira-agnostic ([1a15469](https://github.com/sthadka/jai/commit/1a154693ad98e023cb67bc8ed5f74250184d2ce7))
* review metrics feasibility proposal inline ([f389c1a](https://github.com/sthadka/jai/commit/f389c1a5c452b2afd3851c9b6babbf6938f2f09e))
* review product strategy and engineering quality ([d816d37](https://github.com/sthadka/jai/commit/d816d37a7916b1ebba378e93fd3c52af03a9b633))
* rewrite CLAUDE.md for effectiveness ([3a82a1c](https://github.com/sthadka/jai/commit/3a82a1c7776d414c4dc5989e228788e61899a09f))
* update README and add user guide for new commands ([27d9f26](https://github.com/sthadka/jai/commit/27d9f2691a3e8c6db782fa1db9303d17a7c59ef9))
* update README and config.example.yaml — sync_sources replaces jira.projects, fix brew tap owner ([9807c7c](https://github.com/sthadka/jai/commit/9807c7cd0cf047c02b404a0c00adaa2d93ebb9cb))
* update README and user guide for agent integration features ([1dbc890](https://github.com/sthadka/jai/commit/1dbc8904688bb923e1b406bc887aec0e56a795c8))
* update README and user guide with new commands and features ([62566b0](https://github.com/sthadka/jai/commit/62566b02c0c27ba8c83d4718b910a2188f7d9a29))
* update write path documentation for write-through default ([f6e2b76](https://github.com/sthadka/jai/commit/f6e2b767393ea9ff52b9ae417dfe8671803e7cb6))

## [5.2.0](https://github.com/sthadka/jai/compare/v5.1.0...v5.2.0) (2026-11-16)


### Features

* **cli:** auto-detect bare JQL in jai query, translate to local SQL ([94bc084](https://github.com/sthadka/jai/commit/94bc0846b8fc5df4f40e5ca381e838d1382fe063))
* **jql:** accept multi-word bare values in scalar/IN positions ([360b7e4](https://github.com/sthadka/jai/commit/360b7e49c390661adcaf7bc34318870bf8fc0532))
* **jql:** add JQL lexer, parser, AST and resolvers ([f90c241](https://github.com/sthadka/jai/commit/f90c241d6cd64a5f752cc4e9f593bd5918fd59e1))
* **jql:** add SQLite + DuckDB emitters and Translate API ([56e1440](https://github.com/sthadka/jai/commit/56e1440a6c1ef9ed7f38d64b7f830b384159ee6b))
* **jql:** case-insensitive value matching for textual fields ([4774783](https://github.com/sthadka/jai/commit/477478303a2648e77fc09d315709b153b660b4ec))
* **metrics:** add /explore/jql endpoint and JQL sub-tab ([8c684f0](https://github.com/sthadka/jai/commit/8c684f01b9ba334c7795e028bfd15a368db95563))
* **metrics:** add honest blocker-ageing proxies (relationship-age + waiting-dwell) ([a408691](https://github.com/sthadka/jai/commit/a4086912173b5f8579a5f8e60677766380791656))
* **metrics:** add kind:query panel fields + UserDashboardDir to dashboard specs ([5248413](https://github.com/sthadka/jai/commit/52484133760b924610bf66d4ce65c343cd2f8576))
* **metrics:** add policy-driven security remediation timing and SLA reporting ([2ce01f2](https://github.com/sthadka/jai/commit/2ce01f2bc3a31d6c2a9669897c4d4687a8b39523))
* **metrics:** add read-only /explore/sql endpoint with SELECT-only guard + CSRF ([db6dc04](https://github.com/sthadka/jai/commit/db6dc04634dc4d6caf4db31d2b590fc23ba1598e))
* **metrics:** add SQL Query sub-tab to dashboard Explore ([c5bb7b8](https://github.com/sthadka/jai/commit/c5bb7b848175fb4a7f2a1cc8873aa267077e20a0))
* **metrics:** batteries-included dashboard specs + custom local loading ([5def36d](https://github.com/sthadka/jai/commit/5def36d13edbbd92486343d6af191b2b3efb3fb4))
* **metrics:** dashboard Team dimension + drill-through to affected issues ([4b54e9e](https://github.com/sthadka/jai/commit/4b54e9e7cdf2411ac0e589009bdc6b0ffad7e392))
* **metrics:** deterministic status-only interval replay ([e0306ef](https://github.com/sthadka/jai/commit/e0306ef7d5781f7d3a1b2df19cee7597fb6e95aa))
* **metrics:** ECharts dashboard redesign (tiles, global filters, human labels) ([c73b603](https://github.com/sthadka/jai/commit/c73b603bbf5cd72c09de5f4c9cd178b1350f840e))
* **metrics:** event-time cohorts + assignee workload attribution ([56bae69](https://github.com/sthadka/jai/commit/56bae69a9082bbce8518116ddaa7a839a955b975))
* **metrics:** export offline static dashboard ([2c67df9](https://github.com/sthadka/jai/commit/2c67df9c38f44818ce3f9e68e614cfe17f0758dd))
* **metrics:** expose metrics, coverage and rebuild via CLI ([b856289](https://github.com/sthadka/jai/commit/b85628906d7c1340e4d700b05d309f9b83e35976))
* **metrics:** expose shared metrics service through MCP ([40ac327](https://github.com/sthadka/jai/commit/40ac32784b20dfde686c2895a46467b9e2e60799))
* **metrics:** generalize scalar interval replay to tracked fields ([43d581d](https://github.com/sthadka/jai/commit/43d581d73e576803f6eb570f573466ca8faba7e3))
* **metrics:** generate shared SQL fragments and wire metrics into view/snippet ([39138e9](https://github.com/sthadka/jai/commit/39138e9c841dfa6e47623607f2e188a412a8a65e))
* **metrics:** harden DuckDB engine session for free-form explore SQL ([381b95f](https://github.com/sthadka/jai/commit/381b95f3ac528715c147f6bd0616ac6144439bd1))
* **metrics:** integrate changelog sync and prune with metric refresh ([a2de4c4](https://github.com/sthadka/jai/commit/a2de4c42de0dcbf9d656a26566d982209ea9eccd))
* **metrics:** issues-only net flow, ageing, resolution mix and configured ratio ([8e92899](https://github.com/sthadka/jai/commit/8e92899e8e48e60bc44039c3062d65a351e5320f))
* **metrics:** live interactive dashboard server ([f5bfc59](https://github.com/sthadka/jai/commit/f5bfc59beeddb97244babd208df4f7c7176cf096))
* **metrics:** model Sprint/label/component membership intervals ([dd8e3fa](https://github.com/sthadka/jai/commit/dd8e3fa414ceef9fbe292c60b4d49064a92b4764))
* **metrics:** per-project history and source-data coverage ([72cc246](https://github.com/sthadka/jai/commit/72cc24672aec1ebbb796712d423d0e0dd99ad8f7))
* **metrics:** persist fact_issue_membership ([85ded31](https://github.com/sthadka/jai/commit/85ded311cee103e58a38e8f51e51b5e68a68fba2))
* **metrics:** persist flow_occupancy/estimate + attach.sql views + parquet recipe ([36c87f0](https://github.com/sthadka/jai/commit/36c87f05a3a6bdeb657e752345dd936b5b9c8025))
* **metrics:** persist status facts with atomic generations and cross-process locking ([d774e9b](https://github.com/sthadka/jai/commit/d774e9bb583f00aba3561465ec7aad2671f1ed4e))
* **metrics:** portable metrics config and fail-closed validation ([9917300](https://github.com/sthadka/jai/commit/9917300f2d5d4043eb7809c2ae388da5f9cf29f3))
* **metrics:** POST /explore/panel to save Explore widgets as dashboard specs ([47d9c23](https://github.com/sthadka/jai/commit/47d9c239b60a0effc283e3338f7c0283270cf157))
* **metrics:** priority/rank/reassignment/triage signals via changelog index ([15c6958](https://github.com/sthadka/jai/commit/15c695834d86bc353406d2e6a5bdc5733fc89a6c))
* **metrics:** read-only TUI metrics pane ([31082c0](https://github.com/sthadka/jai/commit/31082c0802da49aa31affd28859f696139e65484))
* **metrics:** reconcile current WIP correctness gate ([c33606f](https://github.com/sthadka/jai/commit/c33606f0e5fddd3805e60e2fc6feec7ffcd23749))
* **metrics:** render kind:query dashboard panels + Save/Copy Explore widget ([3522b47](https://github.com/sthadka/jai/commit/3522b4755f2b1abd54704990d9f595cb9902d6c8))
* **metrics:** shared snapshot delivery service and duration distributions ([0c90283](https://github.com/sthadka/jai/commit/0c90283652828cfdc8a012f72fb5a9abeeafdcf2))
* **metrics:** sprint eventual resolution of ever-members ([bfbe06f](https://github.com/sthadka/jai/commit/bfbe06f9c08ebd116dae14a6115b3137c2b892e8))
* **metrics:** view tab buttons + split Explore into Curated/JQL/SQL tabs ([c3315bf](https://github.com/sthadka/jai/commit/c3315bfc529da161e20a20fdb047f1f105e3a409))
* **metrics:** WIP, CFD, dwell, reopen and flow-occupancy metrics ([caa7541](https://github.com/sthadka/jai/commit/caa7541413d47b7877be3047dc0068472d2b82dc))
* **metrics:** wire sync and deletions into the metric writer ([156f9e4](https://github.com/sthadka/jai/commit/156f9e41f47e13eaf9eb3fdde9685e604ae5f23b))
* publish importable engine under /v5 module path ([afd3ce7](https://github.com/sthadka/jai/commit/afd3ce75ce273236798a64a00ba658f54da4fc38))


### Bug Fixes

* **jql:** keep built-in Entity flag when injected FieldMap overrides a field ([db43466](https://github.com/sthadka/jai/commit/db434662a988dcb72ce5821fe0dbd4b19ed49659))
* **metrics:** dashboard open-cohort filters (date basis + event-time dim fallback) ([c76bd62](https://github.com/sthadka/jai/commit/c76bd624c5186ad5dee536066d5299f033928ecc))
* **metrics:** live dashboard renders data (container width, live generation + sort) ([5686a9c](https://github.com/sthadka/jai/commit/5686a9c5f3fc44394c8f9ef427737d56d7a3bc56))
* **metrics:** treat empty DATETIME (zero time) as absent in fact loaders ([0e3d47c](https://github.com/sthadka/jai/commit/0e3d47c31c63128da447cd357bd344a9bd5b7885))


### Refactoring

* interface seams, pkg/core engine, remove var g globals ([6c33d7b](https://github.com/sthadka/jai/commit/6c33d7bab0a7766a5214c0127113360e06bdd0f6))
* **metrics:** demote static renderer to --snapshot ([d0474da](https://github.com/sthadka/jai/commit/d0474daa608408583bf02a4084b1618da32c2152))
* **metrics:** remove throwaway validation exporter ([eac0395](https://github.com/sthadka/jai/commit/eac0395e3f146f7b7620b611bd3afda303b6791c))
* move db to pkg/store, rename package, add Store interface ([4a79239](https://github.com/sthadka/jai/commit/4a79239c01b8bff99a1e4b7d75cd097373a01bdd))
* move jira to pkg/jira and add pluggable auth seam ([2a4e2ce](https://github.com/sthadka/jai/commit/2a4e2ce60fd9c59b3b8584447415a0d6ad4226f2))
* move jql to pkg/jql ([b465eb1](https://github.com/sthadka/jai/commit/b465eb1af1cc3330b9693d40bce484557b27714b))
* move mcp and fieldwrap to pkg; pkg is now internal-free ([190ef20](https://github.com/sthadka/jai/commit/190ef20d794f0d2d5559502502e8da4ff45f19ff))
* move metrics to pkg/metrics ([241e1e1](https://github.com/sthadka/jai/commit/241e1e1d2233e4efc735bfbc4a6a6387af4056ee))
* move output to pkg/output ([b588729](https://github.com/sthadka/jai/commit/b588729999d3caea5b1c2ec4d3ed94dfbff04381))
* move query to pkg/query ([21832c8](https://github.com/sthadka/jai/commit/21832c8911d490ba9f14a37a7d04ef5c3fd00f09))
* move sync to pkg/sync; add Clock and change-event seams ([415b9ee](https://github.com/sthadka/jai/commit/415b9ee77bd5a50253e10013bb29616ad5e79668))
* split config into pkg/config and internal/cli/configloader ([815f542](https://github.com/sthadka/jai/commit/815f5423a7d033d508013c6907919724fa0de23a))
* **sync:** finish routing warnings through the sink ([68b104f](https://github.com/sthadka/jai/commit/68b104f60b8cd20f724769541aad7706856d8160))
* **sync:** route engine warnings through an injectable Warnf sink ([40bc109](https://github.com/sthadka/jai/commit/40bc1095256b1f4c0f5ae87560b36013c457915d))


### Documentation

* document dashboard options; add embeddability example module ([3f723de](https://github.com/sthadka/jai/commit/3f723de81b528fc16db30322bd901fb1f9e250e0))
* **metrics:** duckdb reconciliation of membership + event-time drills ([8dd1fdb](https://github.com/sthadka/jai/commit/8dd1fdbcd6bbcac2c63b068c38e8fbe78baf59e1))
* **metrics:** flow-metrics user guide, readme and changelog ([8f6b75e](https://github.com/sthadka/jai/commit/8f6b75ebde941ff91442394fbacab95844858885))
* **metrics:** lock Phase-0 replay contract and fixture cohorts ([e7c2aa2](https://github.com/sthadka/jai/commit/e7c2aa2e7661f820fc174b00b2c7ca71515b5df4))
* **metrics:** make config.example metrics block jira-agnostic ([1a15469](https://github.com/sthadka/jai/commit/1a154693ad98e023cb67bc8ed5f74250184d2ce7))
* review metrics feasibility proposal inline ([f389c1a](https://github.com/sthadka/jai/commit/f389c1a5c452b2afd3851c9b6babbf6938f2f09e))
* review product strategy and engineering quality ([d816d37](https://github.com/sthadka/jai/commit/d816d37a7916b1ebba378e93fd3c52af03a9b633))

## [Unreleased]


### Features

* **metrics:** add a portable flow-metrics suite — `metrics:` config block (status→stage map, WIP/done resolutions, type classes, ratio, tracked fields, blocker links, SLA) with fail-closed per-metric validation, status + scalar interval replay, set-valued membership, staged generations with atomic activation and cross-process locking, and ~24 metric providers behind one shared service.
* **metrics:** add `jai metrics` CLI (`list`, `<name>`, `coverage`, `rebuild`, `dashboard`), generated `jai view`/`jai snippet` fragments, MCP `jai_metrics` tool, a read-only TUI metrics pane (key `m`), and a self-contained offline HTML dashboard (`jai metrics dashboard`).

## [5.1.0](https://github.com/sthadka/jai/compare/v5.0.0...v5.1.0) (2026-10-09)


### Features

* **sync:** add `jai sync prune` and stop warning for removed sources ([c52ed71](https://github.com/sthadka/jai/commit/c52ed710f08222a3d4888c2597ebf45f153e8841))

## [5.0.0](https://github.com/sthadka/jai/compare/v4.1.0...v5.0.0) (2026-09-25)


### ⚠ BREAKING CHANGES

* the `jai sync --changelogs` flag has been removed. Changelog history is now synced automatically on every `jai sync`; use `jai sync --force` to force a full changelog re-fetch.

### Features

* reconcile rank and other silently-changed fields on every sync ([d155879](https://github.com/sthadka/jai/commit/d15587957164b49779029eeb698a6487ebb7eeb6))


### Bug Fixes

* address PR [#32](https://github.com/sthadka/jai/issues/32) review — reconcile error visibility, dedup, tests ([a824cae](https://github.com/sthadka/jai/commit/a824caef12a233e373df9f521fa6bfa1b80116dd))
* reconcile silent-field drift on jai sync --full ([d4e3629](https://github.com/sthadka/jai/commit/d4e3629506825fe569009237da9e35d3e48cff55))
* **sync:** apply reconcile drift directly above the refetch cap ([ad80150](https://github.com/sthadka/jai/commit/ad80150f4656cfd4509d17890465dc16383916a5))
* **sync:** discover custom fields in background sync and extract user arrays ([e04c0cd](https://github.com/sthadka/jai/commit/e04c0cdbb0bcc2e2306a9b00cdc8a6228bf8b57c))


### Performance

* **sync:** parallelize changelog + sources, decouple inline fetch ([eb7ab04](https://github.com/sthadka/jai/commit/eb7ab043b9e2ee67e612612008bf80461175b046))


### Documentation

* document JSON-array and user-array formats for jai set ([fe16f9c](https://github.com/sthadka/jai/commit/fe16f9c8325d605fbcfd7b3c5d1849b73e7606d7))

## [4.1.0](https://github.com/sthadka/jai/compare/v4.0.1...v4.1.0) (2026-09-21)


### Features

* convert Markdown to structured ADF on rich-text writes ([1262b35](https://github.com/sthadka/jai/commit/1262b3531f0e8c3fd60754479d469d6028f08d71))


### Bug Fixes

* convert rich-text fields to ADF on set/update writes ([aca49ce](https://github.com/sthadka/jai/commit/aca49ce1ca934aeb9f8b83e6e82b1edec5fac4b1))
* make jai sync --changelogs incremental instead of full refetch ([202de37](https://github.com/sthadka/jai/commit/202de37bf50bcc2b7883396514982efb1a8ac190))
* match Jira bulk changelog API response shape ([7fff592](https://github.com/sthadka/jai/commit/7fff592d2beb1c5df2b8c0ad1053f991c2a7a67c))
* preserve description links in CLI get --json and JQL queries ([0591080](https://github.com/sthadka/jai/commit/0591080daf52c3e9691c0b3535406bd98353a136))
* preserve smart-link/hyperlink URLs in MCP jai_get description ([4879c27](https://github.com/sthadka/jai/commit/4879c2721527026a0e86b55a6a368bdcf7571449))
* stop incremental sync watermark from freezing and stranding issues ([4190bd7](https://github.com/sthadka/jai/commit/4190bd792e6f0df7ea49c31cce1d17650de80946))

## [4.0.1](https://github.com/sthadka/jai/compare/v4.0.0...v4.0.1) (2026-09-02)


### Bug Fixes

* convert sync cursor to user's Jira timezone before JQL query ([c279a80](https://github.com/sthadka/jai/commit/c279a80bf138a332c27ac72b9bc5caa6f9d8c9eb))
* lowercase error string to satisfy staticcheck ST1005 ([ff5911a](https://github.com/sthadka/jai/commit/ff5911ab1b4a4b75b6012b2ab02abdda1c88ac36))

## [Unreleased]

### Bug Fixes

* convert sync cursors to the authenticated Jira user's timezone before evaluating incremental JQL

## [4.0.0](https://github.com/sthadka/jai/compare/v3.1.0...v4.0.0) (2026-08-26)


### ⚠ BREAKING CHANGES

* `jai get` (and `jai get --json`) now returns only a curated subset of fields by default, matching the front-matter table view, instead of every column in the issues table. Scripts relying on the previous all-columns default must pass --fields all to get the old behavior back.

### Features

* add attachment metadata sync ([6357e4b](https://github.com/sthadka/jai/commit/6357e4bfe527bb5f998c58e9923ea758159a8235))
* add bulk transition support ([ea3f704](https://github.com/sthadka/jai/commit/ea3f70436e740e22d595990c8c1817baab1fe7c2))
* add changelog query interface with built-in snippets ([1ed1a6d](https://github.com/sthadka/jai/commit/1ed1a6d44677eb00869923a5aa71ebce043ccf52))
* add Claude Code skill file for jai ([c3771d4](https://github.com/sthadka/jai/commit/c3771d4760636e35f0045a8983ba2a01ab2829ce))
* add composite jai update command ([8f5f91f](https://github.com/sthadka/jai/commit/8f5f91f31e2eb915edd938eca8e557d94b61c30e))
* add cross-project dependency analysis ([ab484a2](https://github.com/sthadka/jai/commit/ab484a28c96c63f4edc7b1a0e7a45721b3ed8fce))
* add CSV/TSV/Markdown export formats ([3b458d7](https://github.com/sthadka/jai/commit/3b458d75947438d9880916135903dba4f9b66d64))
* add development info sync ([1464abe](https://github.com/sthadka/jai/commit/1464abe604849072d24c43fa1920feebc3704d8a))
* add field search and suggestion helpers plus value counts ([88a4a35](https://github.com/sthadka/jai/commit/88a4a35f19ac5c9a0e460fd353f1d0bb2d6f1fe6))
* add JQL support to MCP jai_query tool ([d32e1e1](https://github.com/sthadka/jai/commit/d32e1e1225f80455bc02be5f9a0ac8e7043726b4))
* add MCP response efficiency helpers and default field sets ([8edf582](https://github.com/sthadka/jai/commit/8edf5821051b031c4715b07f25e2e1e0eb5eadc2))
* add MCP server core with stdio transport ([f7756a3](https://github.com/sthadka/jai/commit/f7756a37392a65303d72f58398e36e430ca02893))
* add migration 10 for agent integration tables ([62ac12e](https://github.com/sthadka/jai/commit/62ac12edcfa567e2518699c07af19dd2286cccdc))
* add non-blocking auto-sync with background worker ([a234a3d](https://github.com/sthadka/jai/commit/a234a3df61393bd5b6f349db3f3842cb06fbe7a0))
* add sprint and board data sync from Jira Agile API ([81a0d43](https://github.com/sthadka/jai/commit/81a0d438b29f6ea1890660a58b995813067e5b3d))
* add templates and snippets library ([6146cd0](https://github.com/sthadka/jai/commit/6146cd0ec068a3534449c904e0372b3066fd59d5))
* add tiered schema discovery for MCP token efficiency ([86347fd](https://github.com/sthadka/jai/commit/86347fd22616d94351827e7058ce3ab5b086f769))
* apply token efficiency to all MCP tools and update descriptions ([df4c962](https://github.com/sthadka/jai/commit/df4c9622e2f10072383e5969fe4641cf271c06d1))
* extend MCP toolset system with full toolset map and env var overrides ([681bcf1](https://github.com/sthadka/jai/commit/681bcf193c1714838bb01619368519a4ac444ad7))
* implement MCP config tool for managing jai configuration ([260aab5](https://github.com/sthadka/jai/commit/260aab58600b5917ca09e4321b99d9d4b568b83b))
* implement MCP prompt templates ([f615c64](https://github.com/sthadka/jai/commit/f615c648944cd00bfb55d402c1f23e5da43957ad))
* implement MCP read and schema tools ([cb93e6f](https://github.com/sthadka/jai/commit/cb93e6fe4850af585a1d070198f5defa4acb48c8))
* implement MCP resource registration ([10690ed](https://github.com/sthadka/jai/commit/10690ed7b97101ab2f6d2c78394bc70ccd9ce09e))
* implement MCP write and sync tools ([83bbb3a](https://github.com/sthadka/jai/commit/83bbb3a3e7829ef9b528c5492340f8b2861b0182))


### Bug Fixes

* changelog sync backfill finding zero candidates ([ccf3da3](https://github.com/sthadka/jai/commit/ccf3da3a3949458872088c9f4f2c568f87f066d4))
* honor --format and --fields in jai get ([85fbfe2](https://github.com/sthadka/jai/commit/85fbfe2a64cdc328e5b1a2fc24844da1fad1aed3))
* make field discovery non-fatal in serve command ([4cd52bc](https://github.com/sthadka/jai/commit/4cd52bcc75b866972f199ac74c70cc50573107c3))
* resolve golangci-lint staticcheck/unused findings ([32222d7](https://github.com/sthadka/jai/commit/32222d727543c5e78c7dece3a34b365954dd676d))


### Refactoring

* restructure Claude Code skill into directory with progressive disclosure ([33180b5](https://github.com/sthadka/jai/commit/33180b51dc13a34fe36f17b10c0fe509e8f5cc77))


### Documentation

* add MCP token efficiency and composability recommendations ([26bf7ae](https://github.com/sthadka/jai/commit/26bf7aecba02fcfe9b2aa262dc062bef0d8cab59))
* add multiple Jira instances section to README ([8a83231](https://github.com/sthadka/jai/commit/8a8323174288f87ad3da41ad6608d25fee1db08a))
* enhance HTTP/SSE transport method documentation ([6336e2c](https://github.com/sthadka/jai/commit/6336e2c1b101534bbf88365b44235fc144c9ee3f))
* update README and user guide for agent integration features ([1dbc890](https://github.com/sthadka/jai/commit/1dbc8904688bb923e1b406bc887aec0e56a795c8))

## [3.1.0](https://github.com/sthadka/jai/compare/v3.0.0...v3.1.0) (2026-08-25)


### Features

* add --raw flag to dump full Jira API JSON ([3906b14](https://github.com/sthadka/jai/commit/3906b14c82daa63e8227cda31ce022c68dba1dd0))


### Bug Fixes

* error out when unauthenticated instead of swallowing the failure ([e5c47cf](https://github.com/sthadka/jai/commit/e5c47cfeda2d14e524d981ac7fe6b58e1be1f320))


### Documentation

* rewrite CLAUDE.md for effectiveness ([3a82a1c](https://github.com/sthadka/jai/commit/3a82a1c7776d414c4dc5989e228788e61899a09f))

## [3.0.0](https://github.com/sthadka/jai/compare/v2.3.0...v3.0.0) (2026-08-03)


### ⚠ BREAKING CHANGES

* `jai set` and `jai comment` now push changes to Jira immediately instead of queuing them locally. `jai transition` no longer side-pushes all queued changes. Use `--queue` / `-q` to restore the old queue-first behavior.

### Features

* write-through to Jira by default for set, comment, transition ([6e871b8](https://github.com/sthadka/jai/commit/6e871b83a29560357f3a66fcdd8a7c212808e4c5))


### Bug Fixes

* suppress repeated field collision warnings on subsequent syncs ([e616051](https://github.com/sthadka/jai/commit/e6160519d1c091528dfba1d8884eb8c55ba3028a))


### Documentation

* add SSH-to-HTTPS fallback for git push in CLAUDE.md ([707cb10](https://github.com/sthadka/jai/commit/707cb10ed1342483e40b4fc07dd558b2f6057d9d))
* update write path documentation for write-through default ([f6e2b76](https://github.com/sthadka/jai/commit/f6e2b767393ea9ff52b9ae417dfe8671803e7cb6))

## [2.3.0](https://github.com/sthadka/jai/compare/v2.2.0...v2.3.0) (2026-07-23)


### Features

* add built-in and parameterized template variables ([e842b69](https://github.com/sthadka/jai/commit/e842b6968cea791ed0e4cba61785e37186cc4ff4))
* add jai clone command for issue cloning with overrides ([3bc0efe](https://github.com/sthadka/jai/commit/3bc0efee9bf9831669318796bb4a18bda979adfd))
* add open command to open issues in browser or print URL ([c6a3e23](https://github.com/sthadka/jai/commit/c6a3e239aa50943fce1c84dbf23c5becd24f00e9))
* add shell completions command for bash, zsh, fish, and powershell ([55f4035](https://github.com/sthadka/jai/commit/55f4035e92e0f31e06cb60e11fdc1e30f6b0d322))
* add user-defined SQL snippets with recursive expansion ([bc334d4](https://github.com/sthadka/jai/commit/bc334d4e4ae153fbd39d65ac8a53aa883ac8b1c6))
* add watch/unwatch commands and remote link support in jira client ([f058468](https://github.com/sthadka/jai/commit/f0584685ad9a4faefdb9148b93c00f84ebe5515a))
* extend link command to support remote URL links ([a7709c1](https://github.com/sthadka/jai/commit/a7709c16cafbe6b85aca0da81af55233d61ec334))


### Bug Fixes

* correct jai set value serialization and bulk local-update gaps ([f3ba1bd](https://github.com/sthadka/jai/commit/f3ba1bd1e7388209ff40eaa91897f485fa5e9552))
* derive {{projects}} template variable from jql-based sync sources ([31ba89d](https://github.com/sthadka/jai/commit/31ba89d8b581167f62cfdcb9f7d20e1e505e4de0))
* refresh local DB after jai transition ([fc84f2f](https://github.com/sthadka/jai/commit/fc84f2f21bc031b3b2ac4e35a7147a526ec9cf2b))
* resolve assignee email to account ID in create and clone ([20d9b72](https://github.com/sthadka/jai/commit/20d9b72c6f41bdcf9bd957d83ed9bbec0c6621c1))
* resolve email to account ID before adding/removing watchers ([9137f6f](https://github.com/sthadka/jai/commit/9137f6fb1099fda8f0e8518756ef847486eea637))
* resolve staticcheck SA5011 lint warnings in test files ([ed49a7d](https://github.com/sthadka/jai/commit/ed49a7d3d46ef323b1dff959248b8e8b912ec0cb))
* skip Jira Rank field when cloning issues ([8eb7a7d](https://github.com/sthadka/jai/commit/8eb7a7dc35216a8c3688fcbbb25fb7b0c049f222))


### Documentation

* add jira-cli assessment and feature adoption recommendations ([0df3abd](https://github.com/sthadka/jai/commit/0df3abdda68815be277b8a3c40fd08eec347fb1b))
* update README and user guide with new commands and features ([62566b0](https://github.com/sthadka/jai/commit/62566b02c0c27ba8c83d4718b910a2188f7d9a29))

## [2.2.0](https://github.com/sthadka/jai/compare/v2.1.0...v2.2.0) (2026-07-22)


### Features

* add --add and --remove flags to jai set for array fields ([38afeef](https://github.com/sthadka/jai/commit/38afeef8e8cd74c40e1b15edabf082d3d620a6fe))
* add bulk set with --query flag and comma-separated keys ([c46323b](https://github.com/sthadka/jai/commit/c46323b9c69134356390581f96068dd4fcaf6c40))
* add jai db command group (reset, path, info) ([e832e32](https://github.com/sthadka/jai/commit/e832e328d12cd5da918e45b2c04f6a21458e8a0d))
* add jai link command for issue link creation ([9005231](https://github.com/sthadka/jai/commit/90052311b857269a0637a9bd6ceece8426343125))
* add jai transition CLI command ([8882a51](https://github.com/sthadka/jai/commit/8882a51306a9914f04923ca72d2b2462dc002e38))
* incremental changelog sync ([894e628](https://github.com/sthadka/jai/commit/894e6281b0687a1de633d7de0f2838faaf49b90c))


### Bug Fixes

* correct set help text, link type resolution, and empty array display ([15de7cb](https://github.com/sthadka/jai/commit/15de7cb1827f8d2bfd5ae3b1d0fa849ddded0b2f))
* resolve all golangci-lint issues ([7e7c21a](https://github.com/sthadka/jai/commit/7e7c21a56277efe1bfe6ec8bb114f0fbeca3d50e))
* wire --config flag through init wizard and expand tilde in db path ([844e10e](https://github.com/sthadka/jai/commit/844e10e0f411009d85a2a4b598bfbfed4aa1291c))


### Documentation

* update README and add user guide for new commands ([27d9f26](https://github.com/sthadka/jai/commit/27d9f2691a3e8c6db782fa1db9303d17a7c59ef9))

## [2.1.0](https://github.com/sthadka/jai/compare/v2.0.0...v2.1.0) (2026-07-22)


### Features

* bulk changelog sync via POST /changelog/bulkfetch ([262d059](https://github.com/sthadka/jai/commit/262d059c86f32c414396dc4740d834231a383d87))
* sync and store Jira changelog/status transition history ([7bc6f2c](https://github.com/sthadka/jai/commit/7bc6f2c6ed9127f72be0339e7a371a90270d5abb)), closes [#5](https://github.com/sthadka/jai/issues/5)


### Bug Fixes

* address PR review feedback on changelog sync ([a995bc4](https://github.com/sthadka/jai/commit/a995bc40ea4cfe8b75f8e9a9ef0c40c07444dad4))
* **ci:** upgrade golangci-lint to v2.12.2 for Go 1.25+ support ([fd2051e](https://github.com/sthadka/jai/commit/fd2051eed6664b1fd737ef8d9fbe42695eb8a7a2))
* handle pre-existing id column in migration 8 ([f48f330](https://github.com/sthadka/jai/commit/f48f330d7c30688f48e939f3243ed630ec5df0b3))
* load all issue ID mappings to avoid SQL variable limit ([f9e95a7](https://github.com/sthadka/jai/commit/f9e95a774d0b3b2b7050260757e9143bfb92c5b1))
* populate issue numeric ID so bulk changelog sync works ([c8dbba6](https://github.com/sthadka/jai/commit/c8dbba6b20a553e7b932c81bb62a567a5b209aea))
* remove unnecessary nil check before range in changelog sync ([b148542](https://github.com/sthadka/jai/commit/b148542a8da985a24aecac098e15a82ef8eb7690))


### Documentation

* document --changelogs flag and changelog table in README ([121a115](https://github.com/sthadka/jai/commit/121a11551d37bee5dd6b1b2be41cadf5e775eb9f))

## [2.0.0](https://github.com/sthadka/jai/compare/v1.1.0...v2.0.0) (2026-06-09)


### ⚠ BREAKING CHANGES

* store array fields as JSON arrays instead of comma-separated text

### Features

* add --stats flag to jai fields for population counts ([9f7176a](https://github.com/sthadka/jai/commit/9f7176a0ca71ccda1500b3c5d3150c6559ba53b5))
* include jira_name in schema db output ([6fc51f4](https://github.com/sthadka/jai/commit/6fc51f46ecdaa26ecda83485bbafcbf2218423f6))
* output jai get as YAML front matter + markdown document ([5b84fa6](https://github.com/sthadka/jai/commit/5b84fa6ba4306c078831edc6057452306b9996f4))
* render description and comment bodies as markdown in jai get ([37cc218](https://github.com/sthadka/jai/commit/37cc2184954d39a7f46739854ba0e8715520f740))
* show jira_name column in jai fields human output ([b660403](https://github.com/sthadka/jai/commit/b66040368c3e1f2e6d36ae7c4dbf0d9f5c91ba13))
* store array fields as JSON arrays instead of comma-separated text ([5f5baca](https://github.com/sthadka/jai/commit/5f5baca7b08f149e29a159c9115ac5166678c533))
* warn on field name collisions during sync ([33125fd](https://github.com/sthadka/jai/commit/33125fdbf2514c66631f54af3dde13d86870d7d1))


### Bug Fixes

* auto-rebuild FTS index when out of sync in jai search ([8c1fdbe](https://github.com/sthadka/jai/commit/8c1fdbe85fd4604793522e29e47fb329722e1570))
* drop FTS triggers during v6 array migration to prevent hang ([08bb0ef](https://github.com/sthadka/jai/commit/08bb0efd16cc2ad74ceea5c68526823e72f6a70d))
* skip unchanged issues during incremental sync ([e2e727f](https://github.com/sthadka/jai/commit/e2e727fdf02829fd1544db4af601b79758996681))

## [1.1.0](https://github.com/sthadka/jai/compare/v1.0.1...v1.1.0) (2026-04-23)


### Features

* add --comments flag to jai get ([9dad24e](https://github.com/sthadka/jai/commit/9dad24e3e56a45126768f0bad63eb72d35a5f9d0))
* add jai create command for creating Jira issues ([ae6b804](https://github.com/sthadka/jai/commit/ae6b804211ff49fb89b46b6fdef457f2bed387e8))
* fall back to Jira API in jai get when issue not in local DB ([483006f](https://github.com/sthadka/jai/commit/483006fc1385672b7c45369c5b788ddaedac3fa4))


### Bug Fixes

* apply --fields filter to human text output in jai get ([0056f02](https://github.com/sthadka/jai/commit/0056f0223e78dc1d46f0d75b91c5234499d3305c))
* handle Jira Team field objects in text-type denormalization ([3a9f772](https://github.com/sthadka/jai/commit/3a9f772e2f3c6e665dcf4cc53a863323abbc4023))
* strip seconds from JQL datetime in cursorToJQL ([1db77f5](https://github.com/sthadka/jai/commit/1db77f562115d2f0c93184358812cd62bbf7b13d))
* warn and prompt when existing token is an unresolved env var in jai init ([99a793a](https://github.com/sthadka/jai/commit/99a793a179444c09684b48cc8252284804c75b63))


### Refactoring

* generic object fallback in field value extraction ([6d5409b](https://github.com/sthadka/jai/commit/6d5409b59cf7cef797b280bf69fa23acd448cdc2))

## [1.0.1](https://github.com/sthadka/jai/compare/v1.0.0...v1.0.1) (2026-04-08)


### Bug Fixes

* repair jai status and incremental sync ([f18f702](https://github.com/sthadka/jai/commit/f18f702075d3fc1b61f93fae259ae99cc444629c))

## 1.0.0 (2026-03-25)


### Features

* add --jql flag to jai query for live Jira queries ([436e703](https://github.com/sthadka/jai/commit/436e7037811bc2a45a07f91a34ac821ea4a27cfe))
* add --resume flag to jai sync --full ([cd3ad6b](https://github.com/sthadka/jai/commit/cd3ad6b317862784c44c20d3e53c56e04a9250ae))
* add issue_links table, resolution, due_date, time tracking, subtask_keys ([8da4519](https://github.com/sthadka/jai/commit/8da451966dd02e172ceeaa8c07a966a6cf9405c4))
* deprecate jira.projects, add jai schema db + schema values ([ede9cde](https://github.com/sthadka/jai/commit/ede9cde6ece1a31093561bd3a70542dcb27d07a8))
* implement group_by rendering in TUI table + plan view ([0069460](https://github.com/sthadka/jai/commit/0069460303dcfdf72e7d88d791c6c201b336e332))
* implement Phase 1 foundation — sync, query, get core loop ([c4b6270](https://github.com/sthadka/jai/commit/c4b627097d73f0a12a6d0dba15406f0e99d9788b))
* implement Phase 2 (agent mode) + Phase 4 (write path) ([d0bfece](https://github.com/sthadka/jai/commit/d0bfecef4b8dbc39ed654dfc90e4b1f36cd5a8b5))
* implement Phase 3 (TUI) and Phase 5 polish ([067f86a](https://github.com/sthadka/jai/commit/067f86a5aa3ca2e7a9df7488307d521c4b932373))
* implement Phase 5 polish — init wizard, deletion detection, color rules, tests ([5747782](https://github.com/sthadka/jai/commit/574778247a47b7b4917d9feaa8b28ca5fb60206c))
* implement Phase 6 — goreleaser, CI/CD, changelog sync ([59db59f](https://github.com/sthadka/jai/commit/59db59f181aa76961d4f1a97c230e8d3db205adc))
* polish init wizard, improve Makefile, fix sync denormalization bug ([a94c3ec](https://github.com/sthadka/jai/commit/a94c3ec7ee16aefa1efb9f3847cf0a8dd7d0fce7))
* rich TUI detail view, field editor, hierarchy config, ADF renderer ([ed4e9da](https://github.com/sthadka/jai/commit/ed4e9da4268d78f8e00eec6ed8f8ec9f19444b6f))


### Bug Fixes

* align Go version to 1.24 to fix golangci-lint CI failure ([90ab26c](https://github.com/sthadka/jai/commit/90ab26ce7d6d8f45bb57b7c871b1913ec20d2c9c))
* continuous spinner and delta-based rate in sync progress display ([e259720](https://github.com/sthadka/jai/commit/e259720ba5c4ed8bbe5abd464b6f93eb511c1230))
* expand summary column to fill available terminal width in TUI ([b81c3e7](https://github.com/sthadka/jai/commit/b81c3e781455270972837ec6a485c237f70a2746))
* field picker and value modals now accept keyboard input + value suggestions ([8cb77c2](https://github.com/sthadka/jai/commit/8cb77c2cbfd3889301d0cecaf4cb251883e27be4))
* group_by viewport and spurious header bugs ([e3baa1b](https://github.com/sthadka/jai/commit/e3baa1b4d2a9019714418df6d232231f4c47b906))
* lower go.mod directive to 1.24.0 to unblock golangci-lint (CI toolchain stays 1.26.1) ([76d633a](https://github.com/sthadka/jai/commit/76d633affe15d648abcf11d214728dc6e53c0262))
* nicer auto-sync spinner and rename Projects to Sources in status ([26a0319](https://github.com/sthadka/jai/commit/26a031925818b4d44ded0e296c0307ad6969eb7e))
* normalize Jira dates to RFC3339 to prevent zero-time display ([068f299](https://github.com/sthadka/jai/commit/068f299d31acc5199effb9190db774f39958368c))
* prevent slice aliasing bug causing duplicate rows in TUI filter ([ee0eff5](https://github.com/sthadka/jai/commit/ee0eff588cde11e5102fe1b27901987906b1efae))
* qualify FTS5 rank column to resolve ambiguity in search JOIN ([d226d26](https://github.com/sthadka/jai/commit/d226d26efcadfee7c8b8d980b195a1153113f387))
* resolve comment dates showing 'Jan 01, 0001' ([5555cb0](https://github.com/sthadka/jai/commit/5555cb0e87cbe87010c3bf358380940190c4b091))
* resolve jai init failures and add named sync sources ([d27748e](https://github.com/sthadka/jai/commit/d27748e247c6856ff5073f2ef10199be305ae854))
* restrict jai query to SELECT/WITH statements only ([308a5e5](https://github.com/sthadka/jai/commit/308a5e5626b97badef24c15052d9452e69e3d23b))
* run go mod tidy to align go.mod with 1.26.1 toolchain (resolves build failure) ([33db1c5](https://github.com/sthadka/jai/commit/33db1c54bf1146f1db451600a5089ef2f3b923cc))
* status command shows correct issue count and pending changes ([4eb33aa](https://github.com/sthadka/jai/commit/4eb33aaf9e5a87acd3043c015343b7615415df78))
* text selection, comment dates, and live field value suggestions ([2132352](https://github.com/sthadka/jai/commit/21323529d015b3b2e20567838141a27455c47903))


### Documentation

* Add init docs ([3600cdc](https://github.com/sthadka/jai/commit/3600cdc3f3dbae90143b57a6d7f9a5fb81d7f4e7))
* update README and config.example.yaml — sync_sources replaces jira.projects, fix brew tap owner ([9807c7c](https://github.com/sthadka/jai/commit/9807c7cd0cf047c02b404a0c00adaa2d93ebb9cb))
