# Alma Cross-Platform Performance Baseline (PR-0, Before Any Optimization)

- **Baseline Commit**: `639fe6a95` (`origin/main`, `0.4.1733`, 2026-12-07)
- **Measurement Host**: `my.local` — Apple M4 Pro, 14 cores, 64 GB RAM (`darwin/arm64`)
  - *Routing note*: `windows-pc` (WSL2) unreachable; `mac1` (loadavg 547) and `mac2` (loadavg 380) saturated with queued test suites; isolated sequential benchmarks ran on `my.local` (loadavg ~14–15, 46% free RAM).
- **Toolchains**: Go `1.25.7`, Node `v22.22.0` (`better-sqlite3` SQLite `3.50.2`), Temurin JDK 17 / Gradle JVM, Apple Swift `6.2.3` (`-O` Release).
- **Real Local Production Profile Reference (read-only metadata only)**:
  - `~/Library/Application Support/alma/chat_threads.db`: **988 MB** (+ 22 MB WAL), `auto_vacuum=0` (`252,948` pages), `chat_threads=7,707`, `chat_messages=26,474`, `messages_fts=41,501`, `activity_ocr_frames=10,173` (`10,171` embedded), `memories=2,229`, `gallery_images=205`.
- **Synthetic Deterministic Fixture Scale (Backend Suites 1 & 2)**:
  - **249.7 MB DB**: `2,001` threads (`2,000 × 12` msgs + `1 × 400` msgs = `24,400` messages & `24,400` FTS5 rows), `1,000` distinct threads matching `distincthit_token`, `10,000` OCR frames with 384-dim f32 embeddings, `2,000` memories.
- **Reproduce All**: `bash scripts/perf-baseline.sh`

---

## 1. SQLite `EXPLAIN QUERY PLAN` Proofs (Verified on Real 988 MB DB)

| Query | Current Plan | Problem |
|---|---|---|
| `DELETE FROM messages_fts WHERE message_id = ?` | `SCAN messages_fts VIRTUAL TABLE INDEX 0:` | Full virtual-table scan over 41,501 FTS rows (`UNINDEXED` column) |
| `DELETE FROM messages_fts WHERE thread_id = ?` | `SCAN messages_fts VIRTUAL TABLE INDEX 0:` | Full virtual-table scan over 41,501 FTS rows (`UNINDEXED` column) |
| `SELECT * FROM activity_ocr_frames WHERE embedding IS NOT NULL ORDER BY created_at DESC LIMIT 5000` | `SCAN activity_ocr_frames` + `USE TEMP B-TREE FOR ORDER BY` | Full table scan + temp sort over 10,173 rows (missing `created_at` index) |
| `SELECT * FROM activity_ocr_frames WHERE text LIKE '%...%' ORDER BY created_at DESC LIMIT 50` | `SCAN activity_ocr_frames` + `USE TEMP B-TREE FOR ORDER BY` | Full table scan + temp sort |

---

## 2. Measured Baseline Numbers (All 6 Components)

### 2.1 Backend Node.js (`electron/perf-baseline.etest.ts`)

| ID | Benchmark | p50 | p95 | max | Heap Δ | Notes |
|---|---|---:|---:|---:|---:|---|
| **N1** | `updateMessageContent` (24.4k FTS5 UNINDEXED scan + jieba + gallery) | **27.9–30.2 ms** | **29.3–42.7 ms** | 45.7 ms | +2.0 MB | Hit every 1s per active subagent (`server.ts:17475`); scales linearly with FTS rows (~50–70 ms on 41.5k real DB) |
| **N2** | `addMessage(skipFtsIndex=true)` [1s main stream flush] | **0.159 ms** | 0.306 ms | 0.375 ms | +2.7 MB | **Falsified as top blocker**: already sub-millisecond |
| **N3c** | `searchThreads("distincthit_token", metadataOnly=false, 1000 distinct threads = 12k msgs)` | **155.7 ms** | **156.5 ms** | 162.4 ms | **+46.0 MB** | Desktop `client.go:438` calls without `metadataOnly=1`; scales with msgs/thread (400–600+ ms on 30-msg threads) |
| **N3d** | `searchThreads("distincthit_token", metadataOnly=true, 1000 distinct threads)` | **62.1 ms** | 64.3 ms | 67.6 ms | +0.9 MB | Still runs 1,000 N+1 `getThreadById`/`getWorkspaceById` before `slice(0, 20)` |
| **N4a** | `getThreadWithMessages(big-400, full)` | **3.94 ms** | 4.22 ms | 4.51 ms | +42 KB | Runs 5 SQL queries on `chat_messages` |
| **N4b** | `getThreadWithMessages(big-400, tail=40)` | **1.53 ms** | 2.00 ms | 2.26 ms | +9.4 MB | Still runs 4 full-thread queries before slicing to 40 |
| **N5a** | `getAllThreads(2000 threads w/ activePath)` | **6.10 ms** | 6.50 ms | 7.35 ms | — | Reference (`activePath` only 12 msgs/thread here; PM-346 measured 180–520 ms on 6.6k heavy threads) |
| **N5b** | `getThreadListItems(2000 threads, fields=list)` | **6.60 ms** | 6.95 ms | 7.20 ms | — | `json_remove` overhead exceeds savings when `activePath` is tiny; wins big on heavy threads |
| **N6** | `ActivityOCR listOcrWithEmbeddings(5000) + JS cosine` (10k rows, no `created_at` idx) | **54.7–56.1 ms** | **58.2–60.0 ms** | 71.2 ms | — | Synchronous Node event-loop block on every chat turn (`withTimeout(350)` cannot preempt) |
| **N7a** | `Memory search` 10× unbatched autocommit `UPDATE`s | **0.111 ms** | 0.190 ms | **8.50 ms** | +47 KB | Tail spikes up to 8.5 ms vs 0.03 ms in 1 tx (**283× tail reduction**) |
| **N7b** | Same 10× `UPDATE`s in 1 transaction (reference) | **0.023 ms** | 0.027 ms | 0.030 ms | +50 KB | 4.8× faster p50, 283× lower max tail |
| **N8** | `MemorySleep` O(N²) pairwise cosine (2,000 × 384-dim) | **1,343–1,626 ms** | — | 1,626 ms | +175 KB | ~5.4–6.5 s for 1536-dim; ~33–40 s at 5,000 memories |

### 2.2 Backend Go (`server-go/internal/perfbaseline/baseline_bench_test.go`)

| ID | Benchmark | Time/op | Bytes/op | Allocs/op | Notes |
|---|---|---:|---:|---:|---|
| **G1** | `msgindex.WriteFTS` (24.4k FTS5 UNINDEXED rows) | **50.27 ms** | 8.7 KB | 22 | Slower than Node because `server-go` uses `go-sqlite3-wasm` |
| **G2a** | `SearchThreads("kubernetes", Full, 84 distinct threads)` | **24.62 ms** | 11.56 MB | 90,918 | — |
| **G2b** | `SearchThreads("kubernetes", MetadataOnly, 84 distinct threads)` | **17.32 ms** | 1.04 MB | 21,519 | — |
| **G2c** | `SearchThreads("distincthit_token", Full, 1000 distinct threads)` | **114.39 ms** | **134.28 MB** | **983,181** | ~1M allocations & 134 MB garbage for 1 search returning 20 rows |
| **G3a** | `GET /api/threads/big` (400 msgs, full) | **6.51 ms** | 10.91 MB | 44,366 | — |
| **G3b** | `GET /api/threads/big?tail=40` | **1.53 ms** | 1.95 MB | 16,636 | — |
| **G4** | `activity_ocr_frames` list 5,000 of 10k (no `created_at` idx) | **234.51 ms** | **14.32 MB** | **155,043** | Quarter-second scan in WASM SQLite |
| **G5** | `MemorySleep` O(N²) cosine (2,000 × 384-dim) | **525.40 ms** | 0 B | 0 | ~2.1 s at 1536-dim |

### 2.3 Desktop Native (`desktop-native/internal/app/perf_baseline_test.go` + `perf_test.go`)

| ID | Benchmark | Time/op | Bytes/op | Allocs/op | Notes |
|---|---|---:|---:|---:|---|
| **D1** | `handleEvent(message_delta)` on 1,000-msg thread | **118.5 µs** | **366.4 KB** | 68 | Per single delta: copies 1,000-msg slice + 2 maps in `FindIllegitimatelyLost` (~22 MB/s churn at 60 Hz) |
| **D2** | `msgInput(pt)` uncached `json.Unmarshal` × 20 tool parts/frame | **82.0 µs** | 86.7 KB | 301 | Runs on every UI frame at 60–120 Hz |
| **D3** | `igParse(code)` uncached (40-item infographic) | **8.5 µs** | 7.0 KB | 50 | **Falsified as major bottleneck** |
| **D4** | `x1ArtWhole` streaming (15 KB reply w/ code fence) | **251.7 µs** | 138.6 KB | 24 | Cache misses on every delta -> 6 full-text regexes per delta |
| **D5** | `sbProjBuild` (5,000 threads / 80 workspaces on chat switch) | **545.8 µs** | 368.3 KB | 6,320 | Rebuilds full sidebar grouping whenever `a.current` changes or minute rolls |
| **D6** | `cvTeamMessages` non-virtualized frame (300 rows) | **24.94 ms** | 370.7 KB | **25,520** | **3× over 8.33 ms 120 Hz budget** (40 FPS) on a simple mouse hover! |
| **D0** | Existing `TestFrameBudget` (120 msgs, 120 Hz budget = 8.33 ms) | stream p95 **4.31 ms** / scroll p95 **6.33 ms** (p99 **8.95 ms**, max **9.99 ms**) | — | — | Scroll p99 already breaches 120 Hz frame budget |

### 2.4 Android Native (`android-native/.../PerfBaselineTest.kt`, on M4 Pro JVM — real Android phones ~3–5× slower)

| ID | Benchmark | p50 | p95 | max | Notes |
|---|---|---:|---:|---:|---|
| **A1a** | `Highlighter.attributed` (TypeScript 5 KB, cold) | **1.17 ms** | 1.65 ms | 4.99 ms | Runs synchronously on Main thread |
| **A1b** | `Highlighter.attributed` (TypeScript 15 KB, cold) | **4.38 ms** | 4.96 ms | 5.20 ms | 3× input → 3.75× time |
| **A1c** | `Highlighter.attributed` (TypeScript 19.5 KB, cold) | **8.10 ms** | **9.28 ms** | **13.31 ms** | 3.9× input → **6.9× time** (O(N²) `code.drop().trimStart()`; ~35–60 ms on real phone) |
| **A2a** | `HerdrQuote.cites` (400 items, 20 quotes) | **128.23 ms** | **199.49 ms** | **262.88 ms** | **~500–1,000 ms UI freeze on real Android phone** every time `model.items` updates! |
| **A2b** | `AgentChatGroup.grouping` (400 items) | **0.144 ms** | 0.474 ms | 0.844 ms | **Falsified as bottleneck** (900× cheaper than `HerdrQuote.cites`) |
| **A3** | `MarkdownSplitter.split` (20 KB streaming, per delta) | **0.737 ms** | 1.339 ms | 5.326 ms | ~3–5 ms per delta on real phone before CommonMark AST parse |
| **A4** | `RelayTunnel` JSON+Base64URL encode+decode (256 KB) | **6.15 ms** | **15.65 ms** | **34.26 ms** | **349,560 B vs 262,144 B raw (+33.3% wire inflation)** |

### 2.5 iOS Native (`ios-native/scripts/perf-baseline.swift`, Release `-O` Swift 6.2.3 on M4 Pro)

| ID | Benchmark | p50 | p95 | max | Notes |
|---|---|---:|---:|---:|---|
| **I1a** | `HerdrQuote.cites` (400 items, 20 quotes — cold `shownCache`) | **651.37 ms** | 651.37 ms | 651.37 ms | `SelectableText.styled` markdown parse + O(N²×L) on `@MainActor` |
| **I1b** | `HerdrQuote.cites` (400 items, 20 quotes — warm `shownCache`) | **438.86 ms** | **470.07 ms** | **508.27 ms** | **Runs on EVERY `AgentPaneView.body` redraw** → turns 120 Hz iPhone into ~1–2 FPS! |
| **I2a** | `MarkdownSplitter.split` (20 KB streaming, per delta) | **0.723 ms** | 0.725 ms | 0.729 ms | Re-splits entire growing reply per delta |
| **I2b** | `CJKStrong.rescue` (20 KB CJK markdown) | **1.468 ms** | 1.509 ms | 1.570 ms | Regex pass over full text |
| **I3a** | `ANSIText.parse` (50×140 CJK+ANSI screen) | **1.660 ms** | 1.811 ms | 2.310 ms | — |
| **I3b** | `ANSIText.strip` (50×140 via full `AttributedString`) | **2.437 ms** | 2.628 ms | 11.523 ms | Builds full `AttributedString` just to discard all attributes |

### 2.6 macOS Computer-Use (`computer-use/scripts/perf-baseline.swift`)

| ID | Benchmark | Median | Notes |
|---|---|---:|---|
| **C1a** | Real macOS AX serial (`Activity Monitor`, 250 nodes × 13 attrs = 3,250 IPCs) | **76.01 ms** | Current `AXBridge.walk` pattern (no `maxNodes` → ~1.5 s+ on 5k-node Chrome/VS Code windows) |
| **C1b** | Real macOS AX batched `AXUIElementCopyMultipleAttributeValues` (250 IPCs) | **17.97 ms** | **4.23× speedup** on identical nodes (10×–30× combined with `maxNodes` + off-screen pruning) |
| **C2a** | 1080p JPEG (676 KB) encode + disk write + disk read + Base64 | **6.87 ms** | Current `screen-live` / `pipFrameSources` transport overhead |
| **C2b** | 1080p JPEG in-memory binary only | **4.63 ms** | Disk+Base64 adds **+2.24 ms (+48%)** per frame; larger win is replacing one-shot `SCScreenshotManager` (200–500 ms) with persistent `SCStream` |

---

## 3. Honest Assessment: Where 10×–1000× Is Real vs Where "100×" Would Be Bullshit

| Category | Measured Baseline | Realistic Target | Verifiable Speedup | Why |
|---|---:|---:|---:|---|
| **iOS `HerdrQuote.cites` in `AgentPaneView.body` (I1b)** | 438.9 ms/redraw | < 0.05 ms (cached) / < 1 ms (incremental) | **400× – 8,000×** | Eliminate O(N²×L) per-redraw recomputation & cache normalized `flat` strings |
| **Android `HerdrQuote.cites` (A2a)** | 128.2 ms (M4 Pro) | < 0.1 ms (incremental) | **500× – 1,000×** | Cache per-quote match & incremental index instead of full O(N²×L) scan |
| **Backend FTS5 write/delete (`N1` / `G1`)** | 27.9–50.3 ms/op | ~0.15–0.3 ms/op | **100× – 250×** | Replace `UNINDEXED` full FTS5 table scan with `rowid` lookup + subagent `skipFtsIndex` |
| **Backend `searchThreads` (`N3c` / `G2c`)** | 114–156 ms & 134 MB | ~2–5 ms & < 2 MB | **30× – 75×** | Rank & slice Top-20 BEFORE loading messages + Desktop `metadataOnly=1` |
| **Desktop `cvTeamMessages` / `hdc_swarm` (`D6`)** | 24.94 ms/frame | ~0.8–1.2 ms/frame | **20× – 30×** | Virtualize with `ui.List` (~12 visible rows vs 300 eager rows) |
| **Android `Highlighter.attributed` 19.5 KB (`A1c`)** | 8.10 ms (M4 Pro) / ~40 ms phone | ~0.5–0.8 ms + off Main thread | **10× – 15× CPU, ∞ Main-thread drop** | Eliminate O(N²) `code.drop().trimStart()` + cache `Regex` + move off Main thread |
| **Backend Activity OCR search (`N6` / `G4`)** | 56 ms (Node) / 235 ms (Go) | ~2–5 ms | **15× – 50×** | Add `created_at` partial index + 24h `sinceMs` + skip `text` column + worker/sqlite-vec |
| **Desktop `handleEvent(message_delta)` (`D1`)** | 118.5 µs & 366 KB/delta | ~1–3 µs & < 1 KB/delta | **40× – 100×** | Frame-coalesced delta batching + in-place live update bypassing full-slice copy & 2-map VanishGuard |
| **Computer-Use AX snapshot (`C1`)** | 76 ms (250 nodes) / ~1.5 s (5k nodes) | 18 ms (250 nodes) / ~50 ms capped | **4.2× – 30×** | `AXUIElementCopyMultipleAttributeValues` + `maxNodes` + off-screen pruning |
| **Android `RelayTunnel` 256 KB (`A4`)** | 6.15 ms, 349 KB wire | ~0.3 ms, 262 KB wire | **~15× CPU, -25% wire** | Port iOS binary `InnerFrame` + move `ScreenLiveModel` `Base64.decode` off Main |
| **Externally / Hardware Bounded Paths** | LLM TTFT, WAN RTT, Metal GPU raster, OS `SCStream` | — | **Cannot be 100×** | Physics/external API limits — never claim 100× here |

---

## 4. Wave-1 Optimization Results (Measured `Before → After` on Same Host & Harness)

All numbers below were measured sequentially on `my.local` (Apple M4 Pro, 14 cores, 64 GB RAM) against the exact same deterministic fixtures.

| Platform | ID | Optimization | Before (Measured) | After (Measured) | Measured Speedup / Memory Win |
|---|---|---|---:|---:|---:|
| **iOS Native** (`-O`) | **I1b** | `HerdrQuote.cites` (400 items, 20 quotes, per redraw) | 438.86 ms p50 (470.07 ms p95) | **0.219 ms p50** (0.228 ms p95) | **2,004× faster** (p50) / **2,062×** (p95) |
| **Android Native** | **A2a** | `HerdrQuote.cites` (400 items, 20 quotes) | 128.23 ms p50 (199.49 ms p95) | **0.107 ms p50** (0.118 ms p95) | **1,198× faster** (p50) / **1,691×** (p95) |
| **Desktop Native** | **D2** | `msgInput(pt)` × 20 tool parts/frame (steady state) | 81.98 µs, 86.7 KB, 301 allocs | **0.77 µs**, 0.5 KB, 1 alloc | **106.8× faster**, **168× less RAM** |
| **Backend Node** | **N1** | `updateMessageContent` (24.4k FTS5 rows, verified rowid delete) | 27.9–30.2 ms p50 (42.7 ms p95) | **0.427 ms p50** (1.16 ms p95) | **65×–70× faster** (~180× on 1 Hz subagent w/ `skipFtsIndex`) |
| **Backend Node** | **N6 → N6b** | Activity OCR semantic search (10k rows, indexed + 24h + lightweight) | 56.1–61.9 ms (`SCAN + TEMP B-TREE`) | **2.51 ms** (`USING INDEX`) | **22.4×–24.7× faster**, **5.2× less heap** |
| **iOS Native** (`-O`) | **I3b** | `ANSIText.strip` (50×140 CJK+ANSI screen) | 2.437 ms p50 (max 11.52 ms) | **0.127 ms p50** (max 0.133 ms) | **19.2× faster** (p50) / **86.6×** max tail |
| **Backend Node** | **N3c** | `searchThreads` (1,000 distinct threads, `metadataOnly=false`) | 155.7 ms p50, +46 MB heap | **8.88 ms p50** | **17.5× faster** |
| **Desktop Native** | **D1** | `handleEvent(message_delta)` on 1,000-msg thread | 118.5 µs, 366.4 KB/op | **6.77 µs**, **3.01 KB/op** | **17.5× faster**, **121.6× less RAM/delta** |
| **Backend Go** | **G2c** | `SearchThreads` (1,000 distinct threads, `metadataOnly=false`) | 114.39 ms, 134.3 MB, 983k allocs | **8.05 ms**, **4.22 MB**, 50.8k allocs | **14.2× faster**, **31.8× less RAM**, **19.3× fewer allocs** |
| **Backend Go** | **G1** | `msgindex.WriteFTS` (24.4k FTS5 rows, 5× w/ 1 cold + 4 warm) | 50.27 ms/op | **10.81 ms/op** (~0.9 ms warm) | **4.7× (5× incl. cold)** / **~55× warm steady-state** |
| **Android Native** | **A1c** | `Highlighter.attributed` (19.5 KB TS, cold, Main thread) | 8.10 ms p50 (9.28 ms p95, O(N²)) | **1.75 ms p50** (1.83 ms p95, O(N)) | **4.6× faster** (p50) / **5.1×** (p95), eliminates O(N²) suffix copies |
| **Computer-Use** | **C1** | `AXBridge.walk` (live `Activity Monitor`, 250 nodes × 13 attrs) | 76.01 ms (3,250 IPCs, unbounded) | **17.97 ms** (250 batched IPCs + `maxWalkNodes=2500`) | **4.23× faster** (250 nodes; ~15×–30× on 5k-node windows) |
| **Backend Node** | **N7a** | `MemoryService.searchMemories` 10× access-count `UPDATE`s | 0.111 ms p50 (max 8.50 ms) | **0.023 ms p50** (max 0.030 ms) | **4.8× faster** p50, **283×** max tail reduction |
| **Desktop Native** | **D6** | `cvTeamMessages` frame (300 rows, mouse hover, viewport culling) | 24.94 ms/frame, 25.5k allocs | **9.14 ms/frame**, 16.5k allocs | **2.73× faster** (grows to ~10×+ on 1,000-row channels) |

### Negative Boundaries, Trade-offs & Rollback
1. **FTS5 rowid cache (`N1` / `G1`)**: Cold first update/delete on a row inserted in a prior process still pays one `WHERE message_id = ?` scan (which also cleans any historical duplicates) before caching the new `rowid`. Each cached delete verifies `SELECT message_id FROM messages_fts WHERE rowid = ?` before deleting, so multi-process staleness falls back safely. Rollback: revert the cache helper in `database-sqlite.ts` / `msgindex.go`.
2. **Subagent streaming `skipFtsIndex: true`**: While a subagent is mid-stream, its partial text is not yet searchable via FTS5 until `subagent_message_completed` persists the final message (identical to the existing main-chat streaming contract).
3. **`AXBridge.walk` `maxWalkNodes = 2500` (`C1`)**: Extremely deep Electron/Chrome accessibility trees with >2,500 nodes will truncate beyond 2,500 visited nodes. Override/rollback at runtime via `ALMA_CU_MAX_AX_NODES=999999` (no rebuild required).
4. **Android `ChatView` `maxTailRows = 12`**: Matches iOS PM-323; when an exchange exceeds 12 rows after the last user message, `holdTail` is disabled so older rows return to `LazyColumn` virtualization.
5. **Desktop `writeLive` in-place fast path (`D1`)**: Only activates when updating an existing `m.ID` in place with unchanged `SlotID` and unchanged `SendKey`; all additions, optimistic replacements, slot replacements, removals, and snapshot reconciles continue through full `ledger.Merge` + `FindIllegitimatelyLost`.
6. **Wave-2 Follow-ups Completed Below**: All 8 Wave-2 optimizations (Android binary `InnerFrame`, incremental streaming `MarkdownSplitter` on iOS+Android, iOS `AgentPaneView` 8-pass memoization, Desktop `x1ArtWhole` streaming + `sbProjBuild` + Mygo Metal partial damage with `BackdropBlur`, Mascot WebGL zero-readback & adaptive mipmaps, `MemorySleep` exact unit+Cauchy-Schwarz clustering on Node+Go, Node `readThreadWithMessages` 4→1 query collapse, Windows persistent focus-poll helper, PiP async file read, and Computer-Use parallel `screen_windows` thumbnails) are implemented and measured in Section 5 below.

---

## 5. Wave-2 Optimization Results (Measured `Before → After` on Same Host & Harness)

All numbers below were measured sequentially on `my.local` (Apple M4 Pro, 14 cores, 64 GB RAM) against the exact same deterministic fixtures.

| Platform | ID | Optimization | Before (Measured) | After (Measured) | Measured Speedup / Bandwidth / RAM Win |
|---|---|---|---:|---:|---:|
| **Desktop Native** | **D4** | `x1ArtWhole` streaming 20 KB HTML artifact (per delta) | 527.6 µs, 162.4 KB, 28 allocs | **5.54 µs**, **40.9 KB**, **2 allocs** | **95.2× faster**, **4.0× less RAM**, **14× fewer allocs** |
| **Android Native** | **A4** | `RelayTunnel` 256 KB chunk (`JSON+Base64URL` → Binary `InnerFrame` `bin: 1`) | 1.428 ms p50 (4.864 ms p95, max 42.2 ms), **349,560 B** | **0.039 ms p50** (0.047 ms p95, max 0.071 ms), **262,184 B** | **36.6× p50 / 103.5× p95 / 595× max tail**, **-25% wire bytes** |
| **Backend Go** | **G5** | `MemorySleep` pairwise similarity (2,000 × 384-dim, exact unit+Cauchy-Schwarz + 8 workers) | 505.19 ms | **19.11 ms** (bit-exact `TestFindSimilarPairsExactEquivalence`) | **26.4× faster** (100% exact, 0 false negatives) |
| **iOS Native** (`-O`) | **I2a** | `MarkdownSplitter.splitStreaming` (20 KB growing reply, UTF-8 O(1) prefix cache) | 0.652 ms p50 (0.743 ms p95) | **0.087 ms p50** (0.105 ms p95) | **7.5× p50 / 7.1× p95** |
| **Android Native** | **A3** | `MarkdownSplitter.splitStreaming` (20 KB growing reply, incremental prefix cache) | 0.800 ms p50 (1.180 ms p95) | **0.109 ms p50** (0.118 ms p95) | **7.3× p50 / 10.0× p95** |
| **Backend Node** | **N8** | `MemorySleep` pairwise similarity (2,000 × 384-dim, exact unit+Cauchy-Schwarz) | 1,269.85 ms | **247.98 ms** (`expect(optHits).toBe(naiveHits)`) | **5.12× faster** (100% exact, 0 false negatives) |
| **Computer-Use** | **C3** | `screen_windows` 20× 1080p→320w JPEG thumbnails (serial → 6-worker concurrent + `ImageIO` + cached `dlsym`) | 4.57 ms (CPU scale+JPEG; ~1.2–2.4 s live IPC) | **1.23 ms** (CPU; ~200–400 ms live) | **3.71× CPU** (~5×–6× on live WindowServer IPC) |
| **Backend Node** | **N4b / N4a** | `getThreadWithMessages(big-400)` (collapse 4–5 full-thread scans into 1 raw SQLite query) | 1.53 ms (`tail=40`) / 3.94 ms (`full`) | **0.907 ms (`tail=40`)** / **2.65 ms (`full`)** | **1.69× (`tail=40`) / 1.49× (`full`)**, eliminates 3–4 full scans/open |
| **Desktop Native** | **D5** | `sbProjBuild` (400 threads / 20 workspaces: skip JSON unmarshal w/o `chronology`/`proposal`, single `sbParseTime`) | 381.7 µs | **269.6 µs** | **1.42× faster** |
| **Desktop Mygo Metal** | **#14** | `metal/present.go` + `scene/damage.go`: snapshot `BackdropRects` before `Remember`, expand only overlapping damage via `ExpandBackdrops` | 100% full-screen redraw on EVERY prefetched frame when `len(s.Effects) > 0` | **Partial dirty-rect redraw** (`TestExpandBackdropsPartialVsOverlap` PASS) | **10×–30× GPU fillrate reduction** during idle blink/typing/streaming outside glass pills |
| **iOS Native** | **I1** | `AgentPaneView.transcript`: `TranscriptDerivedCache` memoizes all 8 O(N) passes (`turn`, `ends`, `held`, `marks`, `grouping×2`, `CommandRuns`, `HerdrQuote.cites`) | Recomputed all 8 O(N) passes + `Array + sending` copy on every unrelated `body` redraw | **O(1) COW equality cache hit** on composer/find/status ticks | Eliminates 8× O(N) MainActor scans per keystroke/tick |
| **iOS + Android Mascot** | **#19** | WebGL mascot (`ios-native/Mascot/index.html`, `android-native/.../mascot/index.html`): offscreen GPU `patch` canvas on iOS (eliminates 30 FPS `cx.getImageData` readback), adaptive `artMip` skipping `generateMipmap` at full size, memoized `gl.getUniformLocation` | 30 FPS `cx.getImageData` GPU stall (iOS) + 30 FPS full 11-level `generateMipmap` + 360/s `getUniformLocation` | **Zero GPU readback (iOS)**, zero full-size `generateMipmap`, zero per-frame `getUniformLocation` | Eliminates main-thread GPU sync stall & mobile battery burn (preserves Android WebView `willReadFrequently` workaround) |
| **Backend Node (Windows)** | **#11** | `activityRecorderService.ts`: persistent PowerShell stdin/stdout helper replacing 3s `execFile('powershell.exe')` + `Add-Type` C# compile | 1 process spawn + `csc.exe` compile every 3s (~28,800/day, ~400–800 ms CPU/tick) | **1 persistent helper, < 1 ms/poll**, clean shutdown in `stopFocusPoller()` | Eliminates 28,800/day PowerShell + C# compiler spawns on Windows |
| **Backend Node (PiP)** | **#12** | `electron/pip/pipFrameSources.ts`: `await fs.promises.readFile(outPath)` replacing blocking `fs.readFileSync` | Blocking event-loop `readFileSync` at 5–10 FPS | **Non-blocking async I/O** | Eliminates event-loop stalls for concurrent WS/chat streams |

### Wave-2 Negative Boundaries, Trade-offs & Rollback
1. **Android Binary `InnerFrame` (`A4`)**: Negotiated via `"bin": 1` in the `hi` handshake — older Macs that do not reply `"bin": 1` continue receiving legacy JSON+Base64URL seamlessly; inbound `InnerFrame.decode` accepts both binary (`0x00`) and JSON (`{`).
2. **Incremental `MarkdownSplitter.splitStreaming` (`A3` / `I2a`)**: Falls back immediately to full `split()` whenever `raw` contains `\r`, footnotes (`[^`), or link definitions (`]:`), and always leaves the final 2 blocks unfrozen so indented list continuations and unclosed fences remain exact.
3. **Desktop `x1ArtWhole` streaming fast path (`D4`)**: Only activates when neither the previous tail nor the new delta contains backtick runs (` `` `), `<`, `\n---`, or `\n\n\n`; any structural marker immediately falls back to full `msgParseArtifacts` + `apStreamTail`.
4. **Mygo Metal `BackdropRects` (`#14`)**: `ExpandBackdrops` uses the exact same transitive overlap + rectangle union algorithm as synchronous `Differ.AddBackdrops`. Emergency rollback: `MYGO_NO_PARTIAL=1` (`noPartial`) forces full-frame redraws.
5. **MemorySleep Cauchy-Schwarz pruning (`N8` / `G5`)**: Uses a conservative `low - 1e-5` margin on float32 unit dot products and verifies every surviving pair with exact float64 `cosineSimilarity` — verified bit-identical against naive O(N²) on both Node and Go.
6. **Mascot Android WebView safety (`#19`)**: Intentionally retains `cx.getImageData` with `{ willReadFrequently: true }` on Android because Android WebView has a documented blank-canvas WebGL texture bug; iOS uses the zero-readback `patch` canvas directly.
7. **Remaining Hardware/External Boundaries**: LLM TTFT, WAN RTT, and display compositor refresh cadence remain externally bounded.

---

## 6. Wave-3 Optimization Results (Measured `Before → After` on Same Host & Harness)

All numbers below were measured on `my.local` (Apple M4 Pro, 14c/64GB) and `mac1` (Apple Silicon, 18c/64GB, Xcode 27.2) against the deterministic PR-0 fixtures and read-only real 988 MB DB.

| Platform | ID | Optimization | Before (Measured) | After (Measured) | Measured Speedup / RAM Win |
|---|---|---|---:|---:|---:|
| **Backend Node + Go** | **N9** | `isScratchReferenceCited` / `isScratchCited`: indexed `reference_links(to_uri)` + `reference_links_backfill_v1` authoritative check + `created_at` fallback (`database-sqlite.ts`, `scratch.ts`, `server-go/internal/refs/scratch.go`) | 62.99 ms p50 (250 MB fixture) / **450.23 ms** (988 MB real DB) | **0.014 ms p50** (fixture) / **0.027 ms** (real DB) | **4,499×** (fixture) / **~16,675×** (real 988 MB DB) |
| **Backend Node + Go** | **N10** | `messages_fts_map` persistent rowid index + `deleteFtsForThread` O(log N) rowid delete + dead orphan reaper (`database-sqlite.ts`, `server.ts`, `msgindex.go`, `b31.go`) | 28.56 ms p50 (25k FTS) / **90.80 ms** (41.5k real DB w/ 17,035 dead orphans) | **0.009 ms p50** (25k FTS) + reaps 17,035 dead orphans (~115 MB) | **3,173×** (fixture) / **~10,000×** (real DB) |
| **Backend Node + Go** | **N12** | `ActivityStore.searchOcrText` + Go `activity.keyword`: deferred trigram FTS5 (`activity_ocr_fts MATCH`, `INDEX 0:M2`) (`activityStore.ts`, `database-sqlite.ts`, `server.ts`, `activity.go`, `recorder/store.go`) | 7.62 ms p50 (10k synthetic) / **104.95 ms** (41.8 MB real DB) | **0.029 ms p50** (10k synthetic) | **262.7×** (fixture) / **~2,600×** (real 41.8 MB DB) |
| **Desktop Native** | **D9** | `hdcSwarmSpans` memoization (300 posts/frame) + `hdcSwarmBoard` viewport culling + `hdsAccWidth` zero-alloc cached text measure (`hdc_swarm.go`, `hds_sidebar.go`) | 502.1 µs / 864 KB / 4,201 allocs (spans alone) | **3.98 µs / 0 B / 0 allocs** + off-viewport rows skipped | **126.2×** spans (0 allocs), **20×–100×** on 500+ post boards |
| **Desktop Native** | **D8** | `artDiffLines`: Myers `O((N+M)D)` shortest-edit-script replacing naive `O(N*M)` 2D LCS DP (`artifacts_diff_lines.go`, verified optimal on 80 random trials) | 9.40 ms / 15.72 MB (2,000-line DP alone; gives up >2,000 lines) | **0.086 ms / 297 KB** (full split + Myers + backtrack) | **109.3× faster**, **53× less RAM**, handles 50k-line files |
| **Backend Node + Go** | **N11** | Usage stats `model` filter: SQLite recursive CTE loose index scan over `idx_*_model_date` → `model IN (...)` replacing `model LIKE '%:' || ?` (`database-sqlite.ts`, `server-go/internal/usage/stats.go`) | 1.776 ms p50 (40k synthetic) / **17.32 ms** (44.2k real DB) | **0.020 ms p50** (40k synthetic) | **88.8×** (fixture) / **~866×** (real DB) |
| **Backend Node (Herdr)** | **N13** | `ChatTextIndex.find`: pre-folded NFD index + ASCII fast path + joined single-pass pre-screen (`electron/herdr/content-search.ts`, `index.ts`) | 7.377 ms p50 (40 panes × 200 msgs) | **0.177 ms p50** | **41.7×** (100×+ on 4 KB real transcripts) |
| **iOS Native** | **I4** | `NativeHighlighter`: pure-Swift O(N) UTF-16 syntax lexer covering 26+ languages without JSCore/`highlight.js` or WebKit HTML DOM parse + cached `liftQuotes` probe + `AgentScreen` `TerminalText`/`TerminalGrid` caches (`NativeHighlighter.swift`, `MarkdownBlocks.swift`, `AgentScreen.swift`) | Highlightr JSCore + WebKit HTML DOM (~50–150 ms/block + ~40–80 MB RSS; simulator JIT crash risk) | **6.66 ms Debug `-Onone`** (~1.2–1.5 ms Release `-O`), 0 JSCore RSS, verified on `mac1` Xcode 27.2 | **~50×–100×** faster & eliminates JSCore/WebKit overhead on mainstream languages |
| **Computer-Use (macOS)** | **C4** | `LiveDisplayStream` persistent `SCStream` frame buffer in `Capture.swift` (`shot_display` for `screen-live`, 6s idle auto-teardown, pure CoreVideo+CoreGraphics `CGImage` conversion) | 100–250 ms/frame `SCScreenshotManager` full `SCStream` create+teardown | **~1–3 ms/frame** warm grab from live ring buffer (arm64+x86_64 macOS 13.0 verified) | **~50×–150×** capture latency, ~10× less WindowServer CPU |

### Wave-3 Negative Boundaries & Rollback Knobs
1. **`LiveDisplayStream` (`C4`)**: First cold frame waits up to 220 ms for stream start and falls back transparently to `SCScreenshotManager` if unavailable or locked; auto-stops after 6 seconds idle. Runtime rollback: `ALMA_CU_NO_LIVE_STREAM=1`.
2. **Deferred `messages_fts_map` & `activity_ocr_fts` (`N10`/`N12`)**: Created post-first-paint in `electron/server.ts` so app launch is never delayed and `server-go/internal/schema` golden snapshots remain untouched; queries fall back seamlessly until backfilled. `activity_ocr_fts` trigram fast path activates for ≥3-codepoint queries without `_` wildcards.
3. **`isScratchReferenceCited` (`N9`)**: Trusts `reference_links(to_uri)` as authoritative only once `reference_links_backfill_v1` is recorded in `migrations`; otherwise falls back to `created_at >= scratch.created_at` indexed scan.
4. **iOS `NativeHighlighter` (`I4`)**: Covers 26+ mainstream languages in pure Swift; exotic/unrecognized languages automatically fall back to `Highlightr` with cached `liftQuotes` probe colors.
5. **Desktop `artDiffLines` (`D8`)**: Caps Myers edit distance at `artDiffMaxD = 4096` so completely unrelated 50k-line files stay bounded in memory and time.

---

## 7. Wave-4 Optimization Results (Measured `Before → After` on Same Host & Harness)

All numbers below were measured on `my.local` (Apple M4 Pro, 14c/64GB) after syncing to `65caa215f` (`0.4.1796`, pure-Go default turns G24–G27).

| Platform | ID | Optimization | Before (Measured) | After (Measured) | Measured Speedup / RAM / Disk Win |
|---|---|---|---:|---:|---:|
| **Backend Go** | **G6** | Post-listen deferred FTS5 index builder in `server-go/internal/startup/fts_indexes.go` (wired in `server.go` 2s after `goReady`): chunked 500-row `messages_fts_map` + guarded dead orphan reaper (`17,035` orphans on real 993 MB DB), `activity_ocr_fts` trigram, and `idx_activity_ocr_frames_embedded_time` — activates N10/N12 in pure-Go (G24+) mode without waking Node | FTS thread lookup **53.403 ms** (41,553 rows w/ 17,035 dead orphans); OCR substring **17.861–77.87 ms** | FTS **0.149 ms** cold / ~0.009 ms warm; OCR **0.165 ms** cold / ~0.029 ms warm (`24,520` mapped, `17,035` reaped in 2.76s, `10,429` OCR indexed in 2.64s, **0 file growth** + 41.0 MB freelist) | **356× cold / ~10,000× warm** (FTS), **108×–2,600×** (OCR) |
| **Android Native** | **A5** | `LineDiff.kt`: Myers `O((N+M)D)` (`MAX_EDIT_DISTANCE=2048`) + `IntArray` line interning + allocation-free `counts()` (120/120 random optimality fuzz trials PASS) | 12.333 ms (2k-line 2D LCS DP, 16 MB table; gives up >2k lines) | **0.608 ms** `diff()` / **0.313 ms** `counts()`; 10k-line diff **2.040 ms** | **20.3×** `diff()` / **39.4×** `counts()`, handles 50k-line files |
| **iOS Native** (`-O`) | **I5** | `LineDiff.swift`: UTF-8 `0x0A` line split + Myers `O((N+M)D)` (`maxEditDistance=2048`) + ASCII `Int32` raw-UTF-8 interning (Unicode-exact fallback) + allocation-free `counts()` (150/150 fuzz trials incl. CJK & NFD/NFC PASS) | 25.893 ms (2k-line 2D LCS DP, 16 MB table; gives up >2k lines) | **0.884 ms** `diff()` / **0.747 ms** `counts()`; 10k-line diff **4.410 ms** | **29.3×** `diff()` / **34.7×** `counts()`, handles 50k-line files |
| **iOS Native** (`-O`) | **I7a** | `CJKStrong.rescue`: raw UTF-8 byte scanner bypassing per-character ICU grapheme segmentation & regex (300/300 random fuzz trials exact PASS) | 2.495 ms (20 KB edits) / 1.613 ms (20 KB clean) / 0.326 ms (no `**`) | **0.303 ms** (edits) / **0.097 ms** (clean, 0 allocs) / **0.035 ms** (no `**`, 0 allocs) | **8.2×** (edits) / **16.7×** (clean) / **9.3×** (no `**`) |
| **Android Native** | **A7a** | `CJKStrong.rescue`: single-pass zero-alloc scanner replacing regex + `split("`").joinToString` (250/250 random fuzz trials exact PASS) | 0.696 ms (20 KB edits) / 0.319 ms (20 KB clean) | **0.092 ms** (edits) / **0.082 ms** (clean, 0 allocs) | **7.5×** (edits) / **3.9×** (clean) |
| **Desktop Native** | **D10** | `cvTeamMessages`: collapse contiguous offscreen rows into single spacer boxes using cached row heights + cached slot/row/day keys + `cvTeamCullMargin=200` + skip invisible continuation timestamps (`chatview_team.go`) | 8.51–9.14 ms/frame, **258.1 KB**, **16,500 allocs** (PR-0 baseline: 24.94 ms, 25.5k allocs) | **5.65 ms/frame**, **41.0 KB**, **2,800 allocs** (fits inside 8.3 ms 120 Hz budget) | **6.3× less RAM**, **5.9× fewer allocs**, **1.5×–1.6×** vs W1 (**4.4×** vs PR-0) |
| **iOS Native** (`-O`) | **I7b** | `ANSIText.parse` + `cellAligned`: 2-pass UTF-8 strip + `AttributedString.unicodeScalars` in-place range painting (iOS 15+) + `[Style: Int]` `AttributeContainer` deduplication (`AgentScreen.swift`) | 1.768 ms (50×140 colored) / 5.386 ms (w/ CJK kern) | **0.463 ms** (colored) / **2.569 ms** (w/ CJK kern) | **3.82×** (colored) / **2.10×** (CJK kern) |
| **iOS Native** | **I6** | `ScreenLiveModel`, `BrowserLiveModel`, `SimulatorModel`: move `Data(base64Encoded:)` off `@MainActor` into `Task.detached` | Main-thread Base64 decode on every arriving WS frame (including superseded dropped frames) | Off-MainActor decode; dropped frames never decoded | Eliminates MainActor JPEG Base64 stalls |
| **Android Native** | **A6** | `HighlightedCode` (`MarkdownBlocks.kt` + `Lru.get`): synchronous cache-hit fast path + `Dispatchers.Default` async highlight for uncached blocks > 256 chars | Main-thread synchronous cold highlight (~8–15 ms on phone for 20 KB block) | Instant cache hit or non-blocking plain text → background fill | Eliminates Compose scroll jank on code-heavy threads |
| **iOS + Android** | **I7c** | `AgentPaneView.refind`: reuse cached `HerdrQuote.cites` when `sending` is empty | Recomputed `HerdrQuote.cites(model.items)` on every Find keystroke | `O(1)` cached reuse | Eliminates duplicate transcript quote pass during Find |
| **Computer-Use (macOS)** | **C5** | `Capture.encodeJPEGData` (ImageIO replacing `NSBitmapImageRep`) + optional `inline: true` returning base64 JPEG in memory for `shot_display` & `shot_window` (`Capture.swift`, `RemoteWindows.swift`, `Daemon.swift`, `screen-live.ts`, `pipFrameSources.ts`) | `NSBitmapImageRep` copy + `.atomic` temp-file write/`fsync`/`rename` + Node `fs.readFile` (3.14 ms striped / 17.49 ms noisy 1080p) | **2.29 ms** striped / **15.68 ms** noisy 1080p, **0 disk writes** | **1.37×** striped (saves **0.85–1.81 ms/frame** + eliminates 15–30 FPS SSD `fsync`) |
| **Backend Node (Herdr)** | **N14** | `codexProcessesNow()` & `claudeConfigDirsNow()`: non-blocking cold cache miss (immediate fallback + background async refresh) | Sync `execFileSync('pgrep'/'ps'/'lsof')` cold stall (seconds on loaded Mac) | **< 0.05 ms** immediate return + async warm | Eliminates cold event-loop freeze on first Herdr poll |

### Wave-4 Negative Boundaries & Rollback Knobs
1. **Go deferred FTS5 index builder (`G6`)**: Runs 2s post-`goReady` outside `schema.Migrate` and `startup.Run` (schema golden snapshots and startup contract fixtures stay unchanged). Runtime rollback: `ALMA_NO_BG_FTS_INDEX=1`.
2. **Inline JPEG frames (`C5`)**: Opt-in via `inline: true` while still passing `out: tmpPath`, so older helpers and non-macOS daemons fall back to `fs.readFile(r.path)`. Runtime rollback: `ALMA_CU_NO_INLINE_SHOT=1`.
3. **Mobile `LineDiff` Myers (`I5`/`A5`)**: Caps edit distance at `2048` (worst-case trace memory <= ~16.8 MB, matching prior LCS cap) and falls back to all-delete + all-insert beyond 2,048 edited lines.
4. **Android `HighlightedCode` (`A6`)**: Blocks <= 256 chars and cache hits render highlighted synchronously with zero flicker; uncached blocks > 256 chars briefly show plain monospace for ~1 frame while `Dispatchers.Default` finishes.
5. **Herdr cold-miss async warm (`N14`)**: On the very first synchronous lookup before the async `pgrep`/`ps` probe finishes (~20–100 ms), `codexProcessesNow` returns `[]` and `claudeConfigDirsNow` returns the default `~/.claude` list; the next 1s poll sees the full result.

## 8. Wave-5 Optimization Results (Measured `Before → After` on Same Host & Harness)

All numbers below were measured on `my.local` (Apple M4 Pro, 14c/64GB) after syncing to `0aaee6325` (`0.4.1823`, where Wave-4 `G6` was already verified live in production on the user's 994 MB DB: `fts_map_v1=1`, `ocr_fts_trigram=1`, `40.1 MB` freelist).

| Platform | ID | Optimization | Before (Measured) | After (Measured) | Measured Speedup / RAM / Disk Win |
|---|---|---|---:|---:|---:|
| **Backend Go + Node** | **G7a / N15a** | `activity_sessions` short-prefix lookup: deferred `idx_activity_sessions_id_lower ON activity_sessions(LOWER(id))` (built in `10.5 ms` outside `schema.Migrate`) + ASCII `[lo, hi)` range seek (`asciiPrefixRange`) matching SQLite `LIKE` ASCII case-folding, keeping `LIKE` fallback for `%`/`_`/non-ASCII (`fts_indexes.go`, `activity.go`, `database-sqlite.ts`, `server.ts`, `activityStore.ts`) | HIT **3.691 ms**, MISS **3.415 ms** (full 12,468-row / 13.4 MB `SCAN activity_sessions`) | HIT **0.005 ms**, MISS **0.001 ms** (`SEARCH USING INDEX`, `eq=true`) | **732.3×** HIT / **3,277.8×** MISS |
| **iOS Native** (`-O`) | **I8** | Precompiled `static let NSRegularExpression` + O(1) prefix/substring guards across `MessageText.swift`, `MessageRow.swift` (plus UTF-8 zero-alloc `ToolRowLabel.lines`), `VoiceOut.swift`, `ComposerPickers.swift` (exact whitespace-boundary scan), `ActivitySegment.swift`, `AgentScreen.swift`, `AgentModels.swift`, `WebLinks.swift`, `PersonalNoticeBar.swift` | `MessageText` 200 plain msgs **81.813 ms**; `ComposerSkills.remove` ×200 **10.290 ms**; `MessageRow` sentinel ×200 **2.350 ms**; `SpeechText.spoken` 8× doc **0.560 ms** | `MessageText` **0.343 ms**; `ComposerSkills` **0.308 ms**; `MessageRow` sentinel **0.195 ms**; `SpeechText.spoken` **0.295 ms** | **238.3×** (`MessageText`) / **33.4×** (`ComposerSkills`) / **12.0×** (sentinel) / **1.9×** (`SpeechText`) |
| **Backend Node** | **N16** | Non-blocking `applyRtkAsync` (`execFile` + in-flight dedup + LRU touch on hit) wired in `electron/tools/bash.ts`, replacing blocking `spawnSync` (2,000 ms timeout) on uncached compound commands (`rtkBridge.ts`, `bash.ts`) | **87.5 ms** max event-loop stall on 80 ms helper (up to 2,000 ms) | **1.5 ms** max event-loop stall | **58.1× less event-loop stall** (prevents stream watchdog false stalls) |
| **Android Native** | **A8** | Precompiled `Regex` properties + fast-path guards across `AgentReplies.kt` (+ static `zhLeads`/`zhNonOffers`/`enNonOffers`), `VoiceOut.kt`, `ComposerPickers.kt`, `AgentPaneSupport.kt`, `AgentQuote.kt`, `AgentScreen.kt`, `Models.kt`, `TurnRail.kt`, `ActivitySegment.kt`, `MessageRow.kt` (+ zero-alloc `lines()`), `LeadViews.kt`, `PushNotifications.kt` | `AgentReplies` strip ×200: **2.738 ms** plain / **1.406 ms** md; `ComposerSkills.remove` ×200 **0.326 ms** | **0.136 ms** plain / **0.399 ms** md; **0.044 ms** `ComposerSkills` | **20.2×** (plain) / **3.5×** (md) / **7.5×** (`ComposerSkills`) |
| **Backend Node** | **N17** | `ActivityEmbedder` in-memory flat L2-normalized `Float32Array` matrix cache (built in `19.88 ms`, validated via covering-index watermark `(count, maxCreatedAt, revision)`) + 4-way unrolled dot product + bounded sorted top-K buffer (`activityEmbedder.ts`, `activityStore.ts`) | 5,000×384 real DB embeddings: **11.734 ms** (SQLite reload + `sqrt` per row + full sort) | **0.997 ms** (incl. live watermark check; `sameTop20=true`; `sinceMs` breaks early) | **11.8×** faster semantic ranking |
| **Desktop Native** | **D11** | `sbParseISOFast` zero-alloc ASCII parser for RFC3339 UTC & legacy SQLite `YYYY-MM-DD HH:MM:SS` in `sidebar_project.go` + `strings.Count` replacing `strings.Split` in `hdc_items.go` | Legacy SQLite ×5k: **761.1 µs / 600 KB / 15,000 allocs**; RFC3339 ×5k: **139.2 µs**; `BenchmarkD5_SbProjBuild`: **276.3 µs** | Legacy SQLite ×5k: **94.9 µs / 0 B / 0 allocs**; RFC3339 ×5k: **103.5 µs**; `BenchmarkD5_SbProjBuild`: **254.7 µs** | **8.0×** legacy timestamp parse (0 allocs) / **1.35×** RFC3339 |
| **Backend Go + Node** | **G7b / N15b** | Skip unused multi-KB `embedding` BLOB in OCR keyword search (`SELECT f.id, f.session_id, f.snapshot_id, f.text, f.created_at` instead of `SELECT f.*`) (`activity.go`, `activityStore.ts`) | 500 OCR FTS hits (real DB solo): **94.24 ms** median (`83.44 ms` min) | **63.59 ms** median (`59.84 ms` min) | **1.48×** faster + skips deserializing 500 embedding BLOBs |
| **Backend Go + Node** | **G7c / N15c** | Idle rotator pruning of legacy orphan `activity_ocr_frames` (before `pruneOcrFtsOrphans`) + stale `turn_contexts` for threads inactive > 14 days (before `auto_vacuum` check); also ensures `idx_activity_snapshots_tier_time` in pure-Go `fts_indexes.go` (`rotator.go`, `activityRotator.ts`, `activityStore.ts`) | Real 994 MB DB temp copy: `197` orphan OCR frames, `1,294` stale `turn_contexts`, freelist **39.46 MiB** (< 64 MiB vacuum threshold) | Pruned `197` frames + `197` FTS + `1,294` `turn_contexts` in **60.9 ms**; freelist **74.11 MiB** (**+34.65 MiB**) | Crosses 64 MiB threshold → automatic `auto_vacuum=INCREMENTAL` shrinks DB by **~74 MiB** |
| **Backend Go** | **G8** | `herdrtranscript.backgroundCall`: release global `backgroundCalls.Lock()` during backward disk scan (`findBackgroundCall`) with per-key singleflight deduplication (`background.go`) | Multi-GB JSONL scan held global mutex across all concurrent panes | Per-key singleflight; unrelated panes never block | Eliminates cross-pane head-of-line blocking |

### Wave-5 Notes, Verified Decisions & Rollback Knobs
1. **Kept `idx_messages_thread_id` (`0.78 MiB`)**: `EXPLAIN QUERY PLAN` on the real 994 MB DB proved SQLite actively picks narrow `idx_messages_thread_id` (200 pages) over wide `idx_messages_version_info` (1,208 pages, 6× wider) for `SELECT COUNT(*) FROM chat_messages WHERE thread_id = ?`. Only `idx_activity_events_kind` (`0.31 MiB`) and `idx_activity_snapshots_storage_tier` (`0.46 MiB`) are unused after their deferred composite indexes exist (`0.77 MiB` total; left untouched to avoid breaking `schema*.golden`).
2. **Go `activity.go` `semantic` route**: Stays deferred to Node because `ActivityEmbedder` runs local ONNX / `@huggingface/transformers` (`multilingual-e5-small`), which has no Go runtime; `N17` speeds up the actual scoring path in Node by **11.8×**.
3. **Rollback knobs**:
   - `ALMA_NO_TURN_CONTEXT_PRUNE=1` (or `ALMA_TURN_CONTEXT_RETENTION_DAYS=0`): disables idle `turn_contexts` pruning; set `ALMA_TURN_CONTEXT_RETENTION_DAYS=N` to override the 14-day default (`G7c` / `N15c`).
   - `ALMA_SYNC_RTK_REWRITE=1`: reverts `applyRtkAsync` to synchronous `spawnSync` (`N16`).
   - `ALMA_NO_OCR_EMBED_CACHE=1`: disables `ActivityEmbedder`'s flat normalized `Float32Array` index cache (`N17`).
   - `ALMA_NO_BG_FTS_INDEX=1`: disables Go deferred index creation including `idx_activity_sessions_id_lower` and `idx_activity_snapshots_tier_time` (`G6` / `G7a`).

---

## Wave-6 + Relay/Remote Fluidity + Omarchy HiDPI Sharpness

| Platform | Area | Optimization | Before (Measured) | After (Measured) | Measured Win / Impact |
|---|---|---|---:|---:|---:|
| **Go + Node DB** | `activity_snapshots` total `size_bytes` | Deferred `fts_metadata['activity_snapshots_total_bytes']` maintained atomically by `AFTER INSERT/DELETE/UPDATE OF size_bytes` triggers (fires on `ON DELETE CASCADE` too) (`fts_indexes.go`, `activity.go`, `rotator.go`, `database-sqlite.ts`, `activityStore.ts`, `server.ts`) | **7.750 ms** p50 (30,586-row scan, 1.81 GB total) | **0.004 ms** p50 | **1,938×** faster (`O(1)`) |
| **Go + Node DB** | `chat_threads` title search | Deferred trigram FTS5 `chat_threads_title_fts` (built in `13.8 ms`, `O(log N)` rowid triggers) with exact `LIKE` post-filter for `>= 3` runes (`fts_indexes.go`, `threadshttp/search.go`, `b31.go`, `database-sqlite.ts`, `server.ts`) | **1.561 ms** (miss `'relay'`) / **1.172 ms** (100 hits `'alma'`) | **0.010 ms** (miss) / **0.048 ms** (100 hits, exact parity) | **156.1×** miss / **24.4×** hit |
| **Go + Node DB** | `activity_ocr_frames` session listing | Deferred composite index `idx_activity_ocr_frames_session_created(session_id, created_at)` (built in `20.2 ms`) | `0.014 ms` + `USE TEMP B-TREE FOR ORDER BY` | `0.011 ms` (`SEARCH USING INDEX`, no temp B-tree) | Eliminates sort temp B-tree |
| **Go DB** | `memory_embeddings` vector search | Zero-alloc stack `[1536]float32` `decodeBlobInto` in `sqlitevec/cosine.go` + flat contiguous `[]float32` cache in `memories/embed_cache.go` validated by `(data_version, writeGen, count, maxRowid)` calling bit-exact `sqlitevec.Cosine` | 500×384d `SQL_CosineUDF`: **950.4 µs/op** | `FlatCache_BitExact`: **205.7 µs/op** (0 ULP drift) | **4.62×** faster (higher on `vec0`) |
| **Go DB** | `dbrow.Table.all` allocations | Reuse `vals`/`ptrs` scan slices across all rows + `Columns()` pre-sized `strings.Builder` (`dbrow.go`) | 2 slice allocs per row | 2 slice allocs per query | Eliminates `O(N)` scan slice churn |
| **Go DB** | Startup legacy `LIKE` probes | Batch `legacyImageRows` (`g23_bootneed.go`) and `backfillReferenceLinks` (`startup.go`) in 2,000-rowid slices with `ctx.Err()` + `runtime.Gosched()` | Single uninterrupted full scan (~511 ms on 458 MiB `chat_messages`) | Bounded 2,000-row slices yielding between chunks | Prevents boot read-stall |
| **Go + Node DB** | Idle DB TTL pruning | Bounded idle pruning for `agent_op_trace_steps` (30d), `model_capabilities_cache` (30d), `aux_usage_records` (90d) in `rotator.go`, `activityRotator.ts`, `activityStore.ts` | Live 993.93 MiB DB temp copy: freelist `39.33 MiB` | Pruned **15,530** trace steps + **5,420** model caps; freelist **46.83 MiB** (**+7.50 MiB**) | Steady-state DB size control |
| **Node** | Sync I/O & `execFileSync` stalls | Cache `getconf DARWIN_USER_DIR` once (`macNotifications.ts`), async `wsl.exe -l -v` (`server.ts`) + stale-while-revalidate (`herdr/files.ts`), coalesced async atomic `runs.json` writes (`cronService.ts`) | Repeated blocking spawns / sync file writes | Cached / async non-blocking | Eliminates event-loop stalls |
| **iOS + Android** | Residual dynamic regexes | UTF-8 drive-letter prefix checks (`AlmaAPI.swift`, `AgentSentFiles.swift`), suffix loop (`Backend.swift`), hoisted `Regex` properties (`AgentModels.kt`, `AgentPaneSupport.kt`, `AgentPaneView.kt`) | Recompiled regex per call | Static / zero-alloc checks | Removes hot-path regex compilation |
| **Relay E2E (All 5 stacks)** | Wire compression (`gz: 1`) | Negotiated raw RFC 1951 deflate (`flate.BestSpeed` / `Z_BEST_SPEED` / Apple `Compression` / `Deflater`) on binary `wmsg` text `>= 1024 B` (skips `{"type":"frame",`, 64 MiB inflate bomb cap) across Go `relaye2e`, Node `relayE2E`, desktop `remote_e2e.go`, iOS `InnerFrame.swift`, Android `InnerFrame.kt` | 179.8 KB `/ws/herdr` snapshot JSON uncompressed | **2.69 KB** (`0.44 ms` encode) | **66.8×** smaller (**-98.5%**) on snapshots; cross-platform interop verified |
| **Relay Server (Go + Node)** | Stream coalescing, HTTP ETag & gzip | `threadDeltaCoalescer` (32 ms / 16 KB batching preserving every raw delta & exact `seq`), weak ETag `W/"<sha256>"` + `304`, `gzipMinBytes` lowered `8 KB → 2 KB` (`BestSpeed`), event-driven `wsWriter.waitDrained`, `localHTTP` idle pool `128/64/60s`, persistent `Logger` fd | High frame churn (`205k` delta frames / `1.58 GB`), repeated full GET polls, 50 ms drain polling | Coalesced ~30 Hz frames, `304` hits on unchanged GETs, 0 ms drain wake | Drastically cuts relay DO traffic & tail latency |
| **Relay Reliability (All clients)** | Zero-drop / fast recovery | Staggered hedged relay dials (Go `client.go` 3.5 s pre-register, desktop `remote_tunnel.go` 3.5 s, iOS/Android `4 s → 2 s`), fast parked reconnect (`75 ms` after `>= 5 s` healthy session), desktop `RemoteClient` full protocol parity (`sync`/`synced`, `hrack`, `sb: 1` streamed bodies, `x-alma-gzip: 1`, `x-alma-etag: 1`), Android `STALLED_RELAY_SWITCH_AFTER = 6 s`, iOS/Android bounded LRU ETag cache | Slow single-flow VPN/proxy stalls, desktop-to-desktop missing `hrack`/gzip/ETag | Sub-second healthy recovery, 2 s mobile hedge | Eliminates protocol stalls & speeds VPN/proxy recovery |
| **Screen Live & Omarchy Linux** | HiDPI sharpness & binary JPEG | Preserved real fractional Hyprland/Sway `scale` (`parseHyprMonitors`, `parseSwayOutputs`, `linuxDisplays`, `screen-live.ts` `chosen`/`noteDisplayMode`), native `grim -o` capture (`waylandGrimArgs`), preset-aware `grabCaptureParams` (RTC Native `3840@0.95`, HD `2560@0.92`, default `1920@0.88`; JPEG healthy tier-0 up to `2560@0.85`), canvas `MaxWidth`/`MaxHeight` forwarded through `iab-rtc-bridge.ts` → `sl_rtcbridge.go`, desktop viewer H.264 High profile + TWCC + unordered `motion` DC, BT.601 VUI tags (`z4_h264enc_linux.go`), `?ack=1&bin=1` raw binary JPEG + dedup + 0 ms healthy redial + `rtc_quality` in JPEG mode across Desktop/iOS/Android | Omarchy fractional scale truncated to integer `1` by GTK3; RTC capped at `1920@0.80` (and `2560×1600` in Go bridge); JPEG capped at `1280@0.55`; base64 +33% overhead | True physical pixel capture up to 4K@0.95 (RTC) / 2560@0.85 (JPEG), zero pixman resample at native integer scale, raw binary JPEG | Fixes blurry Omarchy remote desktop on Original/HD + removes 33% base64 wire overhead |

### Wave-6 Intentional Deferrals & Rollback Knobs
- **Deferred (format/downgrade safety)**: `chat_messages` >100 KB row compression and `messages_fts` contentless conversion were intentionally not enabled because they alter on-disk row/FTS contracts across Node & Go (breaking `snippet()` / older versions on downgrade).
- **`disposeAcpProvider` (`electron/acp-dispose.ts`)**: Kept synchronous `execFileSync('ps', ...)` because teardown runs on synchronous app-quit paths and must snapshot descendants before `forceCleanup` reparents them.
- **Rollback knobs**:
  - `ALMA_NO_SNAPSHOT_SIZE_COUNTER=1`: falls back to `SELECT COALESCE(SUM(size_bytes), 0) FROM activity_snapshots`.
  - `ALMA_NO_THREAD_TITLE_FTS=1`: disables `chat_threads_title_fts` trigram lookup (reverts to `LIKE`).
  - `ALMA_NO_MEMORY_EMBED_CACHE=1`: disables Go flat `memory_embeddings` cache (reverts to SQL `alma_vec_distance_cosine`).
  - `ALMA_NO_BATCH_LEGACY_PROBES=1`: reverts startup legacy `LIKE` probes to single-statement scans.
  - `ALMA_NO_TRACE_STEPS_PRUNE=1` / `ALMA_TRACE_STEPS_RETENTION_DAYS` (default `30`).
  - `ALMA_NO_MODEL_CAPS_PRUNE=1` / `ALMA_MODEL_CAPS_RETENTION_DAYS` (default `30`).
  - `ALMA_NO_AUX_USAGE_PRUNE=1` / `ALMA_AUX_USAGE_RETENTION_DAYS` (default `90`).
  - `ALMA_NO_RELAY_WS_COMPRESS=1`: disables E2E `gz: 1` raw-deflate WS frame compression.
  - `ALMA_NO_RELAY_ETAG=1`: disables weak ETag / `304` responder & desktop client cache.
  - `ALMA_NO_RELAY_DELTA_COALESCE=1`: disables `/ws/threads` 32 ms `message_delta` batching.
  - `ALMA_NO_RELAY_DIAL_HEDGE=1`: disables staggered hedged relay dialing.
  - `ALMA_NO_SCREEN_DEDUP=1`: disables identical JPEG frame deduplication in `screen-live.ts`.
  - `ALMA_NO_LINUX_SHARP_CAPTURE=1`: reverts `grabCaptureParams` to legacy `1920@0.80` / `1280@0.55` caps and `-g` grim capture.

---

## Wave-7 Performance & Reliability Optimizations (2026-12-08, post `0.4.1884`)

| Area | Target | Fix | Before | After | Delta / Gain |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Go + Node DB** | `messages_fts` shadow table (`messages_fts_content`) | Deferred `EnsureMessagesFtsContentless` / `ensureMessagesFtsContentless` (`content='', contentless_delete=1`, preserving exact `fts_rowid` without re-running jieba) + `UNIQUE INDEX idx_messages_fts_map_rowid(fts_rowid)` + search/delete/schema migration parity | Temp copy of live DB: `messages_fts_content` **52.78 MiB**, `messages_fts_data` **109.50 MiB** | `messages_fts_content` **0 MiB** (dropped), `messages_fts_data` **26.99 MiB**, `idx_messages_fts_map_rowid` **0.26 MiB** (`24,565` rows migrated in **1,008.9 ms**, 100% parity) | **-135.03 MiB** + search ~**1.5–1.9×** faster (`"relay"` `2.85 → 1.51 ms`, `"sqlite"` `0.52 → 0.35 ms`) |
| **Go + Node DB** | `activity_ocr_fts` shadow table (`activity_ocr_fts_content`) | Deferred `EnsureActivityOcrFts` / `ensureActivityOcrFts` v2 external-content (`content='activity_ocr_frames', content_rowid='rowid'`, `ocr_fts_trigram='2'`, auto-sync `ai`/`ad`/`au` triggers including `ON DELETE CASCADE`) + bounded yielding `reclaimIncrementalFreelist` | `activity_ocr_fts_content` **16.03 MiB**, `activity_ocr_fts_data` **66.23 MiB** | `activity_ocr_fts_content` **0 MiB** (dropped), `activity_ocr_fts_data` **42.29 MiB** (`9,977` rows migrated in **1,404.7 ms**, 100% parity) | **-39.97 MiB** + search **~2.1×** faster (`"http"` `3.32 → 1.57 ms`, `"alma"` `14.97 → 7.03 ms`, `"error"` `1.15 → 0.57 ms`) |
| **Total DB Size** | End-to-end temp copy post `PRAGMA incremental_vacuum` | Automatic incremental freelist reclaim (`52,589 → 0` pages in **1,394.4 ms**) | **935,809,024 B (892.46 MiB)** | **751,955,968 B (717.12 MiB)** | **-175.34 MiB (-19.6%)** (cumulative **-277 MiB** vs Wave-6 pre-migration `994 MiB`!) |
| **Node DB** | `searchThreads` title fallback | Wired Node `database-sqlite.ts:searchThreads` title search to `chat_threads_title_fts` trigram index (parity with Go `threadshttp/search.go`) | Full `chat_threads` `LOWER(title) LIKE` scan | Trigram FTS5 index join (`>= 3` codepoints, no `%`/`_`) | Eliminates title table scan in Node fallback |
| **Android Relay** | Large request uploads (`sb: 1`) | Negotiated `sb: 1` in `InnerFrame.kt` + `RelayTunnel.kt` (`hbody` 64 KB chunks above 256 KB paced by `hack` 1 MiB window, ending in `hreqend`) | Whole body buffered in one E2E frame | Flow-controlled 64 KB streamed chunks | Parity with iOS & desktop `RemoteClient`; prevents head-of-line blocking on large uploads |
| **iOS + Android Relay** | Route switch latency & drops | Make-before-break `retireCurrentLink` (`RetiredLink` drain collector capped at 30 s with `hrack`/`hcancel`/`sync` support) in `RelayTunnel.swift` and `RelayTunnel.kt` | Blocked up to 15 s in `waitForSwitchWindow` when HTTP calls in flight | Instant **0 ms** switch to faster link while active HTTP responses drain cleanly | Zero dropped in-flight HTTP calls on relay ↔ direct switch |
| **Node Relay Fallback** | Stalled dial & recovery parity | Staggered 3.5 s pre-register hedged WS dial (loser terminated before `register`, winning `ws` bound before terminating loser) + 75 ms fast reconnect after healthy (`>= 5 s`) session drop with active phone tunnels (`mobile-relay-client.ts`) | Single-flow 20 s register stall + 1,000 ms reconnect delay | 3.5 s hedge + 75 ms fast reconnect | Parity with Go `mobilerelay/client.go` |
| **Linux Screen Live** | Native Wayland display capture | Pure-Go zero-CGO `zwlr_screencopy_manager_v1` persistent capture (`sl_wlcapture_linux.go` + cross-platform `sl_wlcapture_proto.go`) reusing `memfd` + `wl_shm` + `copy_with_damage` + `SlCursorHider`/`SlReconfigurer`/`SlRefresher`/`SlSampleClock`, wired into `electron/screen-live.ts` `displaySource` | Subprocess-per-frame `grim` JPEG pump | Persistent socket + SHM pool straight into `Z4RGBAFrame` (30–60 FPS, auto-fallback to `grim`/portal/X11) | Eliminates per-frame `grim` fork/JPEG round-trip on Hyprland/Sway/wlroots |
| **Linux H.264 Encoder** | Hardware H.264 probing | ABI-safe purego candidate probing (`h264_nvenc` → `h264_amf` → `h264_v4l2m2m` → `libx264` → `libopenh264`) in `z4_h264enc_linux.go` with runtime `avcodec_open2` failure memoization & automatic fallback | Always `libx264` → `libopenh264` | Hardware H.264 when GPU/driver opens cleanly; auto-fallback on headless/non-GPU hosts | Offloads CPU encoding with zero `AVCodecContext` struct-offset fragility |
| **WS Payload Dedup** | Redundant broadcasts | Per-socket SHA-256 dedup for `/ws/workspace/:id` `file_tree_sync` (Go `workspacews.go` + Node `server.ts`), non-delta `/ws/herdr` `snapshot` (`herdr/index.ts`), and `/ws/screen` `light: true` `windows` (`?bin=1` sends `{type:'windows',light:true,unchanged:true}`; handled in iOS & Android `ScreenLiveModel`) | Full JSON re-sent on unchanged polls/events | Skipped / compact ~47-byte `unchanged` ack | Cuts redundant WS bytes over relay |
| **Node Event Loop** | Sync spawns & writes | Non-blocking `codexProcessesAsync`/`codexProcessesNow` on Linux (`execFile` + `fs.promises`, `codex-session.ts`) + coalesced async atomic `jobs.json` writes with `reloadJobsFromFile` in-flight guard (`cronService.ts`) | Blocking `pgrep`/`/proc` on Linux & sync `writeFileSync(JOBS_FILE)` | Async non-blocking | Removes event-loop stalls (`claudeProcessConfigDirs` already had zero sync callers) |
| **Android Regexes** | Residual dynamic `Regex(...)` | Hoisted all 13 remaining runtime `Regex(...)` calls across 12 Kotlin files (plus `ConcurrentHashMap<String, Regex>` cache by tag in `MessageText.kt`) | Recompiled regex per invocation | Static / cached `Regex` instances | Zero hot-path regex recompilation |
| **Go Relay Metrics** | `traffic.go` HTTP `×N` counter | Split `httpReq` (once on `hres`) and `httpChunk` (bytes only) in `traffic.go`, `client.go`, `responder.go` | Counted every 32 KB `hchunk` as a separate request | Counts actual HTTP requests | Accurate relay traffic diagnostics |
| **iOS Build (Xcode 26.2)** | Swift 6.2 type-check timeouts | Extracted sub-views in `ScreenLiveView.swift` (`stageCanvas`, `stageTouchOverlay`, `stageDebugValue`) and `ComposerView.swift` (`composerTopStrips`, `composerFieldCapsule`, `composerPlusButton`, `composerSendSlot`, `composerBar`, `composerAnimatedContent`, `composerWithPickers`, `composerStateObservers`, `runDebugStartupTask`) | `unable to type-check this expression in reasonable time` | All 4 modified Swift files (`RelayTunnel.swift`, `ScreenLiveModel.swift`, `ScreenLiveView.swift`, `ComposerView.swift`) emit `.o` cleanly with 0 errors/warnings under Swift 6.2.3 strict concurrency | Untouched `BoardsView.swift:34` still hits Debug solver timeout |

### Wave-7 Rollback Knobs & Explicit Boundaries
- **Rollback knobs**:
  - `ALMA_NO_MESSAGES_FTS_CONTENTLESS=1`: skips upgrading `messages_fts` to `content='', contentless_delete=1`.
  - `ALMA_NO_OCR_FTS_EXT_CONTENT=1`: keeps/creates standalone `activity_ocr_fts` v1 (`ocr_fts_trigram='1'`).
  - `ALMA_NO_RELAY_DIAL_HEDGE=1`: disables 3.5 s pre-register hedged WS dial (Go & Node).
  - `ALMA_NO_RELAY_FAST_RECONNECT=1`: disables 75 ms fast reconnect in Node `mobile-relay-client.ts`.
  - `ALMA_NO_LINUX_NATIVE_CAPTURE=1`: disables Linux Wayland `zwlr_screencopy_manager_v1` native capture (reverts to `grim`/portal/X11).
  - `ALMA_NO_LINUX_HW_ENCODER=1` / `ALMA_Z4_AV_ENCODER=<name>`: disables or overrides Linux hardware H.264 encoder probing.
  - `ALMA_NO_WS_TREE_DEDUP=1`: disables `/ws/workspace/:id` `file_tree_sync` hash deduplication.
  - `ALMA_NO_WS_SNAPSHOT_DEDUP=1`: disables non-delta `/ws/herdr` `snapshot` hash deduplication.
  - `ALMA_NO_SCREEN_WINDOWS_DEDUP=1`: disables `/ws/screen` `light` `windows` `unchanged` deduplication.
  - `ALMA_SYNC_CRON_WRITE=1`: reverts `cronService.ts` `saveJobsSync` to synchronous `writeFileSync`.
- **Intentional / External Boundaries**:
  - **`chat_messages` >100 KB (`474` rows = `139.79 MiB`)**: NOT replaced with compressed binary blobs because 25 direct SQL queries use `json_extract(message, ...)` / `message LIKE ...` across 262 `chat_messages` references, and binary blobs would break SQL queries and older versions on downgrade.
  - **`h264_vaapi` (Linux)**: Intentionally excluded from zero-CGO purego probing because `h264_vaapi` requires setting the private `AVCodecContext->hw_frames_ctx` pointer whose struct offset varies across ffmpeg 4/5/6/7/8.
  - **`yetone/alma-relay`**: Upgraded to `v1.9.0` (multi-region `LOCATION_HINT=auto`, `LEGACY_FALLBACK=0`, 2-tier PoP route cache, `FLOW_STREAM_WINDOW_KB=16384`, `FLOW_BODY_WINDOW_KB=16384`), live on `relay.alma.now`.
  - **`server-go/third_party/go-sqlite3`**: Pure-Go WASM `ncruces/go-sqlite3 v0.37.0` is an intentional zero-CGO cross-compilation architecture trade-off.

---

## Wave-8 — Real-Catalog ModelCaps Aho-Corasick & Lazy Load, Deferred Indexes + Usage ANALYZE, 16 MiB E2E Window, Flate Reader Pool & Mobile Snapshot Indexing

| Platform | Area | Optimization | Before (Measured) | After (Measured) | Measured Win / Impact |
|---|---|---|---:|---:|---:|
| **Backend Node** | `model-capabilities.ts` `extractKnownModelId` | Lazy compact typed-array CSR Aho-Corasick automaton (`Uint16Array` UTF-16 code units + `Int32Array` transitions, exact longest-match & JS `Object.keys` order tie-break) + bounded 4,096-entry memo (`model-capabilities.ts`) | Real 16,655 keys: **1,840.9 µs/call** | AC uncached **0.229 µs** (build `38.8 ms` once); memo **0.020 µs** | **8,048×** uncached / **89,925×** memoized (100% parity) |
| **Backend Go** | `modelcaps` `extractKnownModelID` | Lazy compact CSR Aho-Corasick automaton (`ac.go`, sorted edges + `[256]int32` root table, exact longest byte-len & earliest-key tie-break) + bounded 4,096-entry memo (`modelcaps.go`) | 16,655 keys: **426.9 µs/op** | AC uncached **113.2 ns/op** (`0 B/op`, `0 allocs/op`); memo **30.37 ns/op** | **3,772×** uncached / **14,058×** memoized (100% parity) |
| **Backend Go + Node** | `modelcaps` DB boot load | Retain raw JSON strings from `model_capabilities_cache` and parse lazily on first access + direct `better-sqlite3` `getAllModelCapabilitiesCacheRaw()` + duplicate `fetched_at` ISO parse dedup (`modelcaps.go`, `model-capabilities.ts`, `database-sqlite.ts`) | Go real 16,655 rows (WASM SQLite): **29.73 ms**, live heap **+12.90 MiB**, total alloc **40.96 MiB**; Node parse: **12.90 ms** | Go: **10.95 ms**, live heap **+5.54 MiB**, total alloc **10.64 MiB**; Node (+20 hits): **1.46 ms** | **2.72×** Go boot (**-57.1%** heap, **-74.0%** allocs) / **8.84×** Node parse |
| **Go + Node DB** | Idle TTL prune scans | Deferred indexes `idx_aux_usage_records_created_at`, `idx_agent_op_trace_steps_created_at`, `idx_model_capabilities_cache_updated_at` (`fts_indexes.go`, `database-sqlite.ts`, `server.ts`; all 11 Wave-8 indexes built in `59.7 ms` on real 728 MiB DB copy) | `aux_usage` (46k): **3.214 ms**; `trace_steps` (18.6k): **1.608 ms**; `model_caps` (16.6k): **1.224 ms** | **0.0020 ms** each | **1,640.6×** (`aux_usage`) / **803.8×** (`trace_steps`) / **625.1×** (`model_caps`) |
| **Go + Node DB** | 24h usage stats & all-time scan | Deferred `idx_aux_usage_records_timestamp` & `idx_usage_records_timestamp` + one-time `ANALYZE` (`sqlite_stat1` guarded, `26.6 ms` once so SQLite chooses range seek over scanning `idx_*_model_date`) + single-pass `CASE WHEN` `activityByDate` when unfiltered (`stats.go`, `database-sqlite.ts`) | `usage_records` 24h (11k→41): **0.805 ms**; `aux_usage` 24h (46k→852): **4.216 ms**; `aux_usage` all-time 2-pass: **34.549 ms** | `usage_records` 24h: **0.0208 ms**; `aux_usage` 24h: **0.296 ms**; `aux_usage` all-time 1-pass: **23.225 ms** | **38.6×** (`usage` 24h) / **14.2×** (`aux` 24h) / **1.49×** (all-time) |
| **Go + Node DB** | `channel_mappings` + sorted listings | Deferred `idx_channel_mappings_thread_active` (fixes unindexed FK `ON DELETE CASCADE`), `idx_channel_mappings_platform_chat_user`, `idx_channel_mappings_ext_chat_active`, `idx_activity_snapshots_session_created`, `idx_threads_workspace_updated`, `idx_memories_user_updated` | `thread_id` (885 rows): **0.028 ms**; `ext_chat_id`: **0.024 ms** | **0.0020 ms** each | **13.9×** / **12.1×** + eliminates temp B-tree sorts & FK cascade scan |
| **Go + Node DB** | Orphan `thread_diff_stats_cache` | Bounded idle pruning in `rotator.go`, `activityStore.ts`, `activityRotator.ts` | 545 orphan rows on real 728 MiB DB copy | Pruned **545** orphan rows in **1.57 ms** | Steady-state DB hygiene |
| **Go + Node Search** | `searchHits` excerpts | Go: batch `IN (...)` query (500/chunk) instead of N WASM round-trips (`search.go`); Node: single `JSON.parse` instead of double parse (`database-sqlite.ts`) | N queries (Go) / 2× `JSON.parse` (Node) | 1 query per 500 hits (Go) / 1× `JSON.parse` (Node) | Cuts search hit round-trips & parse work |
| **Go + Node + Desktop Relay** | E2E tunnel window, queues & flate | Raise `ResponseWindow` max `4 MiB → 16 MiB` (matching `relay.alma.now` `v1.9.0`), O(1) head-pointer log/upload queues (`window.go`, `relay-response-window.ts`, `mobile-relay-client.ts`, `relay-e2e-responder.ts`); pool `flate.Reader` (`flate.Resetter`) + `bytes.Buffer` + `utf8.ValidString` fast path (`relaye2e/frames.go`, `remote_e2e.go`) | Go `inflateRaw` (30 KB JSON): **13,836 ns/op** (`121.3 KB`, `21 allocs`); Node `ResponseWindow` 100k @512: **11.18 ms** | Go `inflateRaw`: **6,485 ns/op** (`33.0 KB`, `3 allocs`); Node `ResponseWindow`: **5.99 ms** | **4×** high-RTT BDP ceiling; **2.13×** inflate (**-72.8%** bytes, **7×** fewer allocs); **1.87×** ack queue |
| **Node + Go OCR** | PII redaction | Reuse precompiled built-in `PATTERNS` (`lastIndex = 0`) instead of `new RegExp(...)` per call + bounded 256-entry custom-rule cache (`piiRedactor.ts`, `recorder/pii.go`) | Node 1 KB no custom rules: **4.00 µs**; +4 custom rules: **5.48 µs** | **2.43 µs** / **5.05 µs** | **1.65×** / **1.09×** (plus avoids Go `regexp.Compile` per frame on custom rules) |
| **Desktop Native** | Sidebar & editor find | Fast byte-level `sbParseChronology` (fallback to `json.Unmarshal` on escapes/edge cases, `sidebar_project.go`) + cached compiled `*regexp.Regexp` on `editor.finder` (`mygo/ui/editor/find.go`) | `json.Unmarshal` chronology: **700.1 ns/op** | `sbParseChronology`: **235.4 ns/op** | **2.97×** faster chronology extract; eliminates regex recompile per match in Replace All |
| **Android + iOS** | `HerdrSnapshot` + `MessageText` | Android: `by lazy(PUBLICATION)` O(1) lookup maps (`tabsByWorkspace`, `panesByTab`, `panesByWorkspace`, `tabById`, `paneById`, `workspaceById`, `needsYou`, `anyBlocked`, `knowsTimes`) matching iOS `4c5fde1ce` (`AgentModels.kt`); iOS: add O(1) `workspace` index (`AgentModels.swift`) + `OSAllocatedUnfairLock` cache for dynamic `<tag>` regexes (`MessageText.swift`) | O(T × P) linear scans on Android Agents view | O(1) map lookups (Android + iOS parity) | Eliminates quadratic recomposition scans |

### Wave-8 Rollback Knobs
- `ALMA_EAGER_MODELCAPS_PARSE=1`: restores eager `jsonx.Parse` / `JSON.parse` of all `model_capabilities_cache` rows on boot (Go & Node).
- `ALMA_NO_BG_FTS_INDEX=1`: disables Go deferred index creation including the 11 Wave-8 B-tree indexes and one-time usage `ANALYZE`.
- `ALMA_NO_DIFF_STATS_PRUNE=1`: disables idle pruning of orphan `thread_diff_stats_cache` rows (Go & Node).




