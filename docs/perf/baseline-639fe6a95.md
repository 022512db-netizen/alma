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
