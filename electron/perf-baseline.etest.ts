/**
 * PR-0 Reproducible Performance Baseline — Backend Sidecar (Node.js / better-sqlite3)
 *
 * ZERO behavior change. Measures current real wall-clock latency (p50/p95/mean),
 * SQL query plans, and heap allocations on deterministic production-shaped SQLite
 * fixtures scaled to mirror real heavy Alma profiles (~2,000 threads, 25,000 messages,
 * 25,000 FTS5 rows, 10,000 OCR frames w/ 384-dim embeddings, 2,000 memories).
 *
 * Run:
 *   ALMA_PERF_BASELINE=1 pnpm exec vitest run --config vitest.native.config.ts electron/perf-baseline.etest.ts
 */

import { describe, it, expect, beforeAll, afterAll } from 'vitest';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { performance } from 'perf_hooks';
import type { UIMessage } from 'ai';
import { DatabaseService } from './database-sqlite';
import { ActivityStore } from './services/activityStore';
import { ChatTextIndex, findInMessages } from './herdr/content-search';

const RUN_BASELINE = process.env.ALMA_PERF_BASELINE === '1';

interface BenchResult {
    id: string;
    name: string;
    iters: number;
    p50Ms: number;
    p95Ms: number;
    meanMs: number;
    maxMs: number;
    heapDeltaKB?: number;
    note?: string;
}

function stats(samples: number[]): { p50Ms: number; p95Ms: number; meanMs: number; maxMs: number } {
    const sorted = [...samples].sort((a, b) => a - b);
    const pct = (p: number) => sorted[Math.min(sorted.length - 1, Math.floor((sorted.length - 1) * p))] ?? 0;
    const mean = sorted.reduce((a, b) => a + b, 0) / Math.max(sorted.length, 1);
    return {
        p50Ms: Number(pct(0.5).toFixed(3)),
        p95Ms: Number(pct(0.95).toFixed(3)),
        meanMs: Number(mean.toFixed(3)),
        maxMs: Number((sorted[sorted.length - 1] ?? 0).toFixed(3)),
    };
}

function measure(id: string, name: string, warmup: number, iters: number, fn: () => void, note?: string): BenchResult {
    for (let i = 0; i < warmup; i++) fn();
    const heapBefore = process.memoryUsage().heapUsed;
    const samples: number[] = [];
    for (let i = 0; i < iters; i++) {
        const t0 = performance.now();
        fn();
        samples.push(performance.now() - t0);
    }
    const heapAfter = process.memoryUsage().heapUsed;
    return {
        id,
        name,
        iters,
        ...stats(samples),
        heapDeltaKB: Math.round((heapAfter - heapBefore) / 1024),
        note,
    };
}

function cosineSimilarity(a: Float32Array, b: Float32Array): number {
    let dot = 0;
    let na = 0;
    let nb = 0;
    for (let i = 0; i < a.length; i++) {
        dot += a[i] * b[i];
        na += a[i] * a[i];
        nb += b[i] * b[i];
    }
    const d = Math.sqrt(na) * Math.sqrt(nb);
    return d === 0 ? 0 : dot / d;
}

describe.skipIf(!RUN_BASELINE)('Backend Node.js Performance Baseline (PR-0)', () => {
    let tmpDir: string;
    let dbPath: string;
    let db: DatabaseService;
    let activityStore: ActivityStore;
    const results: BenchResult[] = [];

    // Production-shaped scale (fast enough to seed in ~3-5s, heavy enough to reveal O(N)/O(N^2) stalls)
    const THREAD_COUNT = 2000;
    const MSGS_PER_THREAD = 12; // 24,000 messages across normal threads
    const MATCHING_THREADS = 1000; // 1,000 threads matching common keyword "kubernetes"
    const BIG_THREAD_ID = 'bench-big-400';
    const BIG_THREAD_MSGS = 400;
    const OCR_FRAMES = 10_000;
    const OCR_DIM = 384;
    const MEMORY_COUNT = 2000;
    const MEMORY_DIM = 384;

    beforeAll(async () => {
        tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-perf-node-'));
        dbPath = path.join(tmpDir, 'bench.db');
        db = new DatabaseService();
        (db as unknown as { dbPath: string }).dbPath = dbPath;
        await db.initialize();

        const sqlite = db.getSqlite()!;
        activityStore = new ActivityStore(sqlite);

        const baseText = 'kubernetes rollout latency cache index migration sqlite websocket renderer streaming performance profiling benchmark '.repeat(22); // ~2.6 KB
        const otherText = 'compiler architecture layout text shaping metal pipeline allocation garbage collection scheduler telemetry '.repeat(22);

        const insThread = sqlite.prepare(`INSERT INTO chat_threads (id, title, model, metadata, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`);
        const insMsg = sqlite.prepare(
            `INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, depth, message, timestamp, metadata, created_at, updated_at)
             VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
        );
        const insFts = sqlite.prepare(`INSERT INTO messages_fts (message_id, thread_id, content) VALUES (?, ?, ?)`);

        const seedAll = sqlite.transaction(() => {
            const tsBase = Date.parse('2026-11-01T00:00:00.000Z');
            for (let t = 0; t < THREAD_COUNT; t++) {
                const tid = `t-${String(t).padStart(4, '0')}`;
                const ts = new Date(tsBase + t * 60_000).toISOString();
                const ids: string[] = [];
                for (let m = 0; m < MSGS_PER_THREAD; m++) ids.push(`${tid}--m${m}`);
                insThread.run(tid, `Thread ${tid}`, 'openai:gpt-5', JSON.stringify({ activePath: ids, _activePathRebuilt: true }), ts, ts);
                let parent: string | null = null;
                for (let m = 0; m < MSGS_PER_THREAD; m++) {
                    const mid = ids[m];
                    const mts = new Date(tsBase + t * 60_000 + m * 1000).toISOString();
                    const role = m % 2 === 0 ? 'user' : 'assistant';
                    const text = t < MATCHING_THREADS ? baseText : otherText;
                    const msgText = t < MATCHING_THREADS && m === 0 ? `${text} distincthit_token` : text;
                    const ui = JSON.stringify({ id: `m${m}`, role, parts: [{ type: 'text', text: msgText }] });
                    insMsg.run(mid, tid, parent, mid, m, ui, mts, '{}', mts, mts);
                    insFts.run(mid, tid, msgText);
                    parent = mid;
                }
            }

            // One long 400-message settled thread
            const bigIds: string[] = [];
            for (let m = 0; m < BIG_THREAD_MSGS; m++) bigIds.push(`${BIG_THREAD_ID}--m${m}`);
            const bigTs = new Date(tsBase + 999_999_000).toISOString();
            insThread.run(
                BIG_THREAD_ID,
                'Long conversation benchmark',
                'anthropic:claude-sonnet-4-6',
                JSON.stringify({ activePath: bigIds, _activePathRebuilt: true }),
                bigTs,
                bigTs
            );
            let parent: string | null = null;
            for (let m = 0; m < BIG_THREAD_MSGS; m++) {
                const mid = bigIds[m];
                const mts = new Date(tsBase + 999_999_000 + m * 1000).toISOString();
                const role = m % 2 === 0 ? 'user' : 'assistant';
                const ui = JSON.stringify({ id: `m${m}`, role, parts: [{ type: 'text', text: baseText }] });
                insMsg.run(mid, BIG_THREAD_ID, parent, mid, m, ui, mts, '{}', mts, mts);
                insFts.run(mid, BIG_THREAD_ID, baseText);
                parent = mid;
            }

            // 10,000 OCR frames with 384-dim embeddings (mirrors real 10,173-frame DB)
            sqlite
                .prepare(
                    `INSERT INTO activity_sessions (id, started_at, ended_at, duration_ms, app_names, analysis_status, created_at, updated_at)
                     VALUES ('sess-1', ?, ?, 600000, '["Code"]', 'analyzed', ?, ?)`
                )
                .run(tsBase, tsBase + 600_000, tsBase, tsBase);
            sqlite
                .prepare(
                    `INSERT INTO activity_snapshots (id, session_id, timestamp, trigger, file_path, created_at)
                     VALUES ('snap-1', 'sess-1', ?, 'heartbeat', '/tmp/s.jpg', ?)`
                )
                .run(tsBase, tsBase);
            const insOcr = sqlite.prepare(
                `INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, char_count, token_count, embedding, embedding_model, embedding_dim, created_at)
                 VALUES (?, 'snap-1', 'sess-1', ?, ?, ?, ?, 'e5-small', ?, ?)`
            );
            const ocrText = 'Visual Studio Code — alma/electron/database-sqlite.ts — TypeScript SQLite FTS5 query optimization '.repeat(10);
            const embBuf = Buffer.allocUnsafe(OCR_DIM * 4);
            for (let d = 0; d < OCR_DIM; d++) embBuf.writeFloatLE(((d % 17) - 8) / 16, d * 4);
            for (let i = 0; i < OCR_FRAMES; i++) {
                insOcr.run(`ocr-${i}`, ocrText, ocrText.length, Math.ceil(ocrText.length / 4), embBuf, OCR_DIM, tsBase + i * 1000);
            }

            // 2,000 memories (no sqlite-vec extension needed for write/sleep benchmarks)
            sqlite.exec(
                `CREATE TABLE IF NOT EXISTS memories (
                    id TEXT PRIMARY KEY,
                    content TEXT NOT NULL,
                    thread_id TEXT,
                    message_id TEXT,
                    user_id TEXT,
                    metadata TEXT DEFAULT '{}',
                    created_at TEXT NOT NULL,
                    updated_at TEXT NOT NULL
                )`
            );
            const insMem = sqlite.prepare(`INSERT INTO memories (id, content, metadata, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`);
            for (let i = 0; i < MEMORY_COUNT; i++) {
                const mts = new Date(tsBase + i * 1000).toISOString();
                insMem.run(`mem-${i}`, `User preference number ${i} about distributed systems`, JSON.stringify({ accessCount: 0 }), mts, mts);
            }
        });
        seedAll();

        // Warm chronology on big thread so getThreadWithMessages measures steady-state reads
        db.getThreadWithMessages(BIG_THREAD_ID);

        const sizeMB = (fs.statSync(dbPath).size / (1024 * 1024)).toFixed(1);
        console.log(
            `[NodeBaseline] Seeded DB=${sizeMB}MB threads=${THREAD_COUNT + 1} msgs=${THREAD_COUNT * MSGS_PER_THREAD + BIG_THREAD_MSGS} fts=${THREAD_COUNT * MSGS_PER_THREAD + BIG_THREAD_MSGS} ocr=${OCR_FRAMES} memories=${MEMORY_COUNT}`
        );
    }, 60_000);

    afterAll(() => {
        console.log('\n=== NODE BACKEND BASELINE JSON ===');
        console.log(JSON.stringify(results, null, 2));
        try {
            db.close();
        } catch {
            /* ignore */
        }
        try {
            fs.rmSync(tmpDir, { recursive: true, force: true });
        } catch {
            /* ignore */
        }
    });

    it('runs full backend baseline suite and prints metrics', () => {
        const sqlite = db.getSqlite()!;

        // N1: updateMessageContent (called every 1s by subagent streaming — hits FTS5 UNINDEXED DELETE + jieba + gallery sync)
        const targetMsgId = `${BIG_THREAD_ID}--m${BIG_THREAD_MSGS - 1}`;
        let step = 0;
        const rN1 = measure(
            'N1',
            'updateMessageContent (24.4k FTS5 UNINDEXED scan + jieba + gallery)',
            2,
            15,
            () => {
                step++;
                const ui: UIMessage = {
                    id: `m${BIG_THREAD_MSGS - 1}`,
                    role: 'assistant',
                    parts: [
                        {
                            type: 'text',
                            text: `Streaming update ${step}: 正在优化 Alma 全平台性能与 SQLite FTS5 查询路径。` + 'kubernetes latency '.repeat(60),
                        },
                    ],
                } as UIMessage;
                db.updateMessageContent(targetMsgId, ui);
            },
            'EXPLAIN: SCAN messages_fts VIRTUAL TABLE INDEX 0'
        );
        results.push(rN1);

        // N2: addMessage with skipFtsIndex=true (1s main-chat streaming flush — still runs syncGalleryImagesForMessage)
        const rN2 = measure('N2', 'addMessage(skipFtsIndex=true) [1s stream flush w/ gallery sync]', 3, 30, () => {
            step++;
            const ui: UIMessage = {
                id: `m${BIG_THREAD_MSGS - 1}`,
                role: 'assistant',
                parts: [{ type: 'text', text: `Main stream flush ${step} ` + 'token '.repeat(120) }],
            } as UIMessage;
            db.addMessage(BIG_THREAD_ID, ui, { skipFtsIndex: true });
        });
        results.push(rN2);

        // N3a: searchThreads (metadataOnly=false — Desktop native default!)
        const rN3a = measure(
            'N3a',
            'searchThreads("kubernetes", metadataOnly=false, 1000 matching threads)',
            1,
            5,
            () => {
                const hits = db.searchThreads('kubernetes', { limit: 20, metadataOnly: false });
                expect(hits.length).toBe(20);
            },
            'Desktop client.go:438 calls without metadataOnly=1'
        );
        results.push(rN3a);

        // N3b: searchThreads (metadataOnly=true)
        const rN3b = measure('N3b', 'searchThreads("kubernetes", metadataOnly=true, 84 distinct threads)', 1, 10, () => {
            const hits = db.searchThreads('kubernetes', { limit: 20, metadataOnly: true });
            expect(hits.length).toBe(20);
        });
        // N3c: Worst-case searchThreads where LIMIT 1000 FTS hits span 1,000 DISTINCT threads (12,000 full msgs loaded!)
        const rN3c = measure(
            'N3c',
            'searchThreads("distincthit_token", metadataOnly=false, 1000 DISTINCT threads = 12k msgs)',
            1,
            5,
            () => {
                const hits = db.searchThreads('distincthit_token', { limit: 20, metadataOnly: false });
                expect(hits.length).toBe(20);
            },
            'True worst case: 1,000 distinct threads hydrated before slice(0, 20)'
        );
        const rN3d = measure('N3d', 'searchThreads("distincthit_token", metadataOnly=true, 1000 DISTINCT threads)', 1, 5, () => {
            const hits = db.searchThreads('distincthit_token', { limit: 20, metadataOnly: true });
            expect(hits.length).toBe(20);
        });
        results.push(rN3b, rN3c, rN3d);

        // N4a: getThreadWithMessages (400 msgs, full)
        const rN4a = measure('N4a', 'getThreadWithMessages(big-400, full)', 2, 15, () => {
            const t = db.getThreadWithMessages(BIG_THREAD_ID);
            expect(t?.messages.length).toBe(BIG_THREAD_MSGS);
        });
        results.push(rN4a);

        // N4b: getThreadWithMessages (400 msgs, ?tail=40 — still runs 4 full-thread scans!)
        const rN4b = measure('N4b', 'getThreadWithMessages(big-400, tail=40)', 2, 20, () => {
            const t = db.getThreadWithMessages(BIG_THREAD_ID, { tail: 40 });
            expect(t?.messages.length).toBe(40);
        });
        results.push(rN4b);

        // N5: getAllThreads vs getThreadListItems (2,000 threads)
        const rN5a = measure('N5a', 'getAllThreads(2000 threads w/ activePath)', 2, 15, () => {
            expect(db.getAllThreads().length).toBe(THREAD_COUNT + 1);
        });
        const rN5b = measure('N5b', 'getThreadListItems(2000 threads, fields=list)', 2, 15, () => {
            expect(db.getThreadListItems().length).toBe(THREAD_COUNT + 1);
        });
        results.push(rN5a, rN5b);

        // N6: ActivityStore.listOcrWithEmbeddings(5000) + JS cosine on 10,000 OCR frames
        const qVec = new Float32Array(OCR_DIM);
        for (let d = 0; d < OCR_DIM; d++) qVec[d] = ((d % 13) - 6) / 12;
        const rN6 = measure(
            'N6',
            'ActivityOCR listOcrWithEmbeddings(5000) + JS cosine (10k rows, no created_at idx)',
            1,
            8,
            () => {
                const frames = activityStore.listOcrWithEmbeddings(5000);
                let best = -1;
                for (const f of frames) {
                    if (!f.embedding) continue;
                    const s = cosineSimilarity(qVec, f.embedding);
                    if (s > best) best = s;
                }
                expect(frames.length).toBe(5000);
            },
            'Synchronous event-loop block; withTimeout(350) cannot preempt'
        );
        results.push(rN6);

        // N6b: Optimized ActivityOCR path (deferred partial index + lightweight embedding projection + 24h window + zero-copy Float32Array)
        db.ensureActivityOcrEmbeddedTimeIndex();
        const ocrPlan = sqlite
            .prepare(
                'EXPLAIN QUERY PLAN SELECT id, session_id, created_at, embedding FROM activity_ocr_frames WHERE embedding IS NOT NULL AND created_at >= ? ORDER BY created_at DESC LIMIT 5000'
            )
            .all(Date.parse('2026-11-01T00:00:00.000Z') + (OCR_FRAMES - 1000) * 1000) as Array<{ detail: string }>;
        const planSummary = ocrPlan.map(r => r.detail).join(' | ');
        const since24h = Date.parse('2026-11-01T00:00:00.000Z') + (OCR_FRAMES - 1000) * 1000;
        let qNorm = 0;
        for (let d = 0; d < OCR_DIM; d++) qNorm += qVec[d] * qVec[d];
        const qMag = Math.sqrt(qNorm);
        const rN6b = measure(
            'N6b',
            'ActivityOCR indexed listOcrEmbeddingsForSearch(5000, 24h) + hydrate top-20',
            1,
            15,
            () => {
                const rows = activityStore.listOcrEmbeddingsForSearch(5000, since24h);
                const scored: Array<{ id: string; score: number }> = [];
                for (const f of rows) {
                    let dot = 0;
                    let nb = 0;
                    for (let d = 0; d < qVec.length; d++) {
                        dot += qVec[d] * f.embedding[d];
                        nb += f.embedding[d] * f.embedding[d];
                    }
                    scored.push({ id: f.id, score: dot / (qMag * Math.sqrt(nb)) });
                }
                scored.sort((a, b) => b.score - a.score);
                const hydrated = activityStore.getOcrFramesByIds(scored.slice(0, 20).map(s => s.id));
                expect(hydrated.size).toBe(20);
            },
            `EXPLAIN: ${planSummary}`
        );
        results.push(rN6b);

        // N7a: MemoryService searchMemories 10x unbatched autocommit UPDATEs (current pattern)
        const updMem = sqlite.prepare(`UPDATE memories SET metadata = ?, updated_at = ? WHERE id = ?`);
        const rN7a = measure('N7a', 'Memory search access-count 10x unbatched autocommit UPDATEs', 2, 20, () => {
            const now = new Date().toISOString();
            for (let i = 0; i < 10; i++) {
                updMem.run(JSON.stringify({ accessCount: step + i, lastAccessedAt: now }), now, `mem-${i}`);
            }
        });
        // N7b: Same 10 UPDATEs in one transaction (reference)
        const txUpd = sqlite.transaction((now: string, base: number) => {
            for (let i = 0; i < 10; i++) {
                updMem.run(JSON.stringify({ accessCount: base + i, lastAccessedAt: now }), now, `mem-${i}`);
            }
        });
        const rN7b = measure('N7b', 'Memory search access-count 10x UPDATEs in 1 tx (target ref)', 2, 20, () => {
            txUpd(new Date().toISOString(), step);
        });
        results.push(rN7a, rN7b);

        // N8: MemorySleep O(N^2) pairwise cosine vs unit-normalized + Cauchy-Schwarz pruning (2,000 x 384-dim realistic embeddings)
        const memVecs: Float32Array[] = [];
        let seed = 0x12345678;
        const nextRand = () => {
            seed = (Math.imul(seed, 1664525) + 1013904223) | 0;
            return (seed >>> 0) / 0x100000000 - 0.5;
        };
        for (let i = 0; i < MEMORY_COUNT; i++) {
            const v = new Float32Array(MEMORY_DIM);
            if (i > 0 && i % 50 === 0) {
                // Inject near-duplicate pairs (cosine ~0.98)
                const base = memVecs[i - 1];
                for (let d = 0; d < MEMORY_DIM; d++) v[d] = base[d] + nextRand() * 0.05;
            } else {
                for (let d = 0; d < MEMORY_DIM; d++) v[d] = nextRand();
            }
            memVecs.push(v);
        }
        let naiveHits = 0;
        const rN8 = measure('N8a', 'MemorySleep naive O(N^2) cosine (2000 x 384-dim, low=0.75)', 0, 1, () => {
            let hits = 0;
            for (let i = 0; i < memVecs.length; i++) {
                for (let j = i + 1; j < memVecs.length; j++) {
                    if (cosineSimilarity(memVecs[i], memVecs[j]) >= 0.75) hits++;
                }
            }
            naiveHits = hits;
            expect(hits).toBeGreaterThan(0);
        });
        let optHits = 0;
        const rN8b = measure('N8b', 'MemorySleep unit+CauchySchwarz exact (2000 x 384-dim, low=0.75)', 0, 1, () => {
            const n = memVecs.length;
            const unitVecs: Float32Array[] = new Array(n);
            const s0 = new Float64Array(n);
            const s1 = new Float64Array(n);
            const s2 = new Float64Array(n);
            const p0 = MEMORY_DIM >> 2;
            const p1 = MEMORY_DIM >> 1;
            const p2 = p0 + p1;
            for (let i = 0; i < n; i++) {
                const raw = memVecs[i];
                let normSq = 0;
                for (let k = 0; k < MEMORY_DIM; k++) normSq += raw[k] * raw[k];
                const inv = 1 / Math.sqrt(normSq);
                const u = new Float32Array(MEMORY_DIM);
                for (let k = 0; k < MEMORY_DIM; k++) u[k] = raw[k] * inv;
                unitVecs[i] = u;
                let t2 = 0;
                for (let k = p2; k < MEMORY_DIM; k++) t2 += u[k] * u[k];
                let t1 = t2;
                for (let k = p1; k < p2; k++) t1 += u[k] * u[k];
                let t0 = t1;
                for (let k = p0; k < p1; k++) t0 += u[k] * u[k];
                s0[i] = Math.sqrt(t0);
                s1[i] = Math.sqrt(t1);
                s2[i] = Math.sqrt(t2);
            }
            const low = 0.75;
            const pruneLow = low - 1e-5;
            let hits = 0;
            for (let i = 0; i < n; i++) {
                const ui = unitVecs[i];
                const s0i = s0[i],
                    s1i = s1[i],
                    s2i = s2[i];
                for (let j = i + 1; j < n; j++) {
                    const uj = unitVecs[j];
                    let dot = 0;
                    let k = 0;
                    for (; k + 3 < p0; k += 4) dot += ui[k] * uj[k] + ui[k + 1] * uj[k + 1] + ui[k + 2] * uj[k + 2] + ui[k + 3] * uj[k + 3];
                    for (; k < p0; k++) dot += ui[k] * uj[k];
                    if (dot + s0i * s0[j] < pruneLow) continue;
                    for (; k + 3 < p1; k += 4) dot += ui[k] * uj[k] + ui[k + 1] * uj[k + 1] + ui[k + 2] * uj[k + 2] + ui[k + 3] * uj[k + 3];
                    for (; k < p1; k++) dot += ui[k] * uj[k];
                    if (dot + s1i * s1[j] < pruneLow) continue;
                    for (; k + 3 < p2; k += 4) dot += ui[k] * uj[k] + ui[k + 1] * uj[k + 1] + ui[k + 2] * uj[k + 2] + ui[k + 3] * uj[k + 3];
                    for (; k < p2; k++) dot += ui[k] * uj[k];
                    if (dot + s2i * s2[j] < pruneLow) continue;
                    for (; k + 3 < MEMORY_DIM; k += 4) dot += ui[k] * uj[k] + ui[k + 1] * uj[k + 1] + ui[k + 2] * uj[k + 2] + ui[k + 3] * uj[k + 3];
                    for (; k < MEMORY_DIM; k++) dot += ui[k] * uj[k];
                    if (dot < pruneLow) continue;
                    if (cosineSimilarity(memVecs[i], memVecs[j]) >= low) hits++;
                }
            }
            optHits = hits;
            expect(optHits).toBe(naiveHits);
        });
        results.push(rN8, rN8b);

        // N9: isScratchReferenceCited (Before: 250 MB chat_messages LIKE scan vs After: reference_links index)
        const scratchUri = 'alma://scratch/scr_nonexistent_w3_bench';
        const rN9a = measure('N9a', 'isScratchReferenceCited BEFORE (chat_messages LIKE full scan)', 1, 5, () => {
            const like = `%${scratchUri}%`;
            const hit = !!sqlite.prepare("SELECT 1 FROM chat_messages WHERE message LIKE ? ESCAPE '\\' LIMIT 1").get(like);
            expect(hit).toBe(false);
        });
        sqlite.prepare("INSERT OR REPLACE INTO migrations (name, executed_at) VALUES ('reference_links_backfill_v1', ?)").run(new Date().toISOString());
        const rN9b = measure('N9b', 'isScratchReferenceCited AFTER (reference_links covering idx)', 5, 50, () => {
            expect(db.isScratchReferenceCited(scratchUri)).toBe(false);
        });
        results.push(rN9a, rN9b);

        // N10: deleteFtsForThread (Before: UNINDEXED FTS5 full scan vs After: messages_fts_map rowid lookup)
        const rN10a = measure('N10a', 'deleteFtsForThread BEFORE (UNINDEXED messages_fts scan, 25k rows)', 1, 8, () => {
            sqlite.prepare('DELETE FROM messages_fts WHERE thread_id = ?').run('thr-nonexistent-fts-bench');
        });
        const mapStats = db.ensureMessagesFtsMap();
        expect(mapStats.mapped).toBeGreaterThan(20_000);
        const rN10b = measure('N10b', 'deleteFtsForThread AFTER (messages_fts_map indexed rowid lookup)', 5, 50, () => {
            const rows = sqlite.prepare('SELECT message_id, fts_rowid FROM messages_fts_map WHERE thread_id = ?').all('thr-nonexistent-fts-bench');
            expect(rows.length).toBe(0);
        });
        results.push(rN10a, rN10b);

        // N11: aux_usage_records model filter (40,000 rows: Before LIKE '%:'||? vs After recursive CTE + IN)
        const insAux = sqlite.prepare(
            `INSERT INTO aux_usage_records (id, purpose, model, provider_id, thread_id, date, input_tokens, output_tokens, total_tokens, timestamp, created_at)
             VALUES (?, 'title', ?, 'prov-1', NULL, '2026-04-15', 100, 50, 150, '2026-04-15T12:00:00.000Z', '2026-04-15T12:00:00.000Z')`
        );
        const auxModels = ['prov-1:auto/claude-haiku', 'prov-1:auto/deepseek-flash', 'prov-1:auto/gpt-mini', 'prov-1:auto/gemini-flash'];
        sqlite.transaction(() => {
            for (let i = 0; i < 40_000; i++) {
                insAux.run(`aux-b-${i}`, auxModels[i & 3]);
            }
        })();
        const rN11a = measure('N11a', 'aux_usage_records 40k rows BEFORE (model LIKE "%:"||? full scan)', 2, 15, () => {
            const r = sqlite
                .prepare("SELECT COUNT(*) as c FROM aux_usage_records WHERE (model LIKE '%:' || ? OR model = ?)")
                .get('claude-sonnet-4-5', 'claude-sonnet-4-5') as { c: number };
            expect(r.c).toBe(0);
        });
        const rN11b = measure('N11b', 'aux_usage_records 40k rows AFTER (recursive CTE loose index scan)', 5, 50, () => {
            const distinct = sqlite
                .prepare(
                    `WITH RECURSIVE dm(m) AS (
                        SELECT MIN(model) FROM aux_usage_records WHERE model IS NOT NULL
                        UNION ALL
                        SELECT (SELECT MIN(model) FROM aux_usage_records WHERE model > dm.m) FROM dm WHERE dm.m IS NOT NULL
                    ) SELECT m FROM dm WHERE m IS NOT NULL`
                )
                .all() as Array<{ m: string }>;
            const matched = distinct.filter(r => r.m === 'claude-sonnet-4-5' || r.m.endsWith(':claude-sonnet-4-5'));
            expect(matched.length).toBe(0);
        });
        results.push(rN11a, rN11b);

        // N12: ActivityStore.searchOcrText (10k OCR frames: Before LIKE + TEMP B-TREE vs After trigram FTS5)
        const rN12a = measure('N12a', 'ActivityStore.searchOcrText BEFORE (10k rows LIKE + TEMP B-TREE)', 2, 10, () => {
            const rows = activityStore.searchOcrText('kubernetes cluster unique', 50);
            expect(Array.isArray(rows)).toBe(true);
        });
        const ocrIndexed = db.ensureActivityOcrFts();
        expect(ocrIndexed).toBeGreaterThan(5_000);
        const rN12b = measure('N12b', 'ActivityStore.searchOcrText AFTER (10k rows trigram FTS5 MATCH)', 5, 40, () => {
            const rows = activityStore.searchOcrText('kubernetes cluster unique', 50);
            expect(Array.isArray(rows)).toBe(true);
        });
        results.push(rN12a, rN12b);

        // N13: Herdr ChatTextIndex search (40 panes x 200 messages w/ accents & CJK, per keystroke)
        const herdrPanes = Array.from({ length: 40 }, (_, p) => ({
            path: `/tmp/herdr-pane-${p}.jsonl`,
            items: Array.from({ length: 200 }, (__, m) => ({
                id: `${p}-${m}`,
                kind: (m % 2 === 0 ? 'user' : 'assistant') as 'user' | 'assistant',
                text: `Café résumé 性能优化日志 pane=${p} msg=${m} — checking deployment latency and reconciliation metrics across nodes.`,
            })),
        }));
        const chatIdx = new ChatTextIndex();
        const rawByPane = herdrPanes.map(p => chatIdx.messages(p.path, 1, 1000, () => p.items));
        const rN13a = measure('N13a', 'Herdr findInMessages BEFORE (40 panes x 200 msgs NFD per keystroke)', 2, 10, () => {
            let hits = 0;
            for (const msgs of rawByPane) {
                if (findInMessages(msgs, 'nonexistent_needle_xyz')) hits++;
            }
            expect(hits).toBe(0);
        });
        const rN13b = measure('N13b', 'Herdr ChatTextIndex.find AFTER (40 panes x 200 msgs pre-folded)', 5, 40, () => {
            let hits = 0;
            for (const p of herdrPanes) {
                if (chatIdx.find(p.path, 1, 1000, () => p.items, 'nonexistent_needle_xyz')) hits++;
            }
            expect(hits).toBe(0);
        });
        results.push(rN13a, rN13b);

        expect(results.length).toBeGreaterThan(0);
    }, 120_000);
});
