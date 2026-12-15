import * as fs from 'fs';
import { createRequire } from 'module';
import * as os from 'os';
import * as path from 'path';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('../memory-service', () => ({ memoryService: { isReady: () => false } }));
vi.mock('../local-embedding-service', () => ({ localEmbeddingService: {} }));
vi.mock('../tool-model', () => ({ getEffectiveToolModel: vi.fn(async () => ({ model: '' })) }));
vi.mock('../ai-model', () => ({ getAIModelByProviderId: vi.fn(async () => null) }));

const { ActivityStore } = await import('./activityStore');
const { ActivityRotator, DEFAULT_ROTATOR_CONFIG } = await import('./activityRotator');
const { ActivityAnalyzer, DEFAULT_ANALYZER_CONFIG, retryDelayMs } = await import('./activityAnalyzer');

// node:sqlite (Node 22+) stands in for better-sqlite3, which is built for Electron.
const { DatabaseSync } = createRequire(import.meta.url)('node:sqlite') as { DatabaseSync: new (path: string) => any };

const SCHEMA = `
CREATE TABLE activity_sessions (
    id TEXT PRIMARY KEY, started_at INTEGER NOT NULL, ended_at INTEGER, duration_ms INTEGER,
    trigger_kind TEXT NOT NULL DEFAULT 'idle', app_names TEXT NOT NULL DEFAULT '[]',
    event_count INTEGER NOT NULL DEFAULT 0, snapshot_count INTEGER NOT NULL DEFAULT 0, total_bytes INTEGER NOT NULL DEFAULT 0,
    analysis_status TEXT NOT NULL DEFAULT 'pending', analysis_title TEXT, analysis_description TEXT, analysis_model TEXT,
    analysis_error TEXT, analyzed_at INTEGER, worth_memory INTEGER NOT NULL DEFAULT 0, worth_knowledge INTEGER NOT NULL DEFAULT 0,
    is_meeting INTEGER NOT NULL DEFAULT 0, storage_tier TEXT NOT NULL DEFAULT 'hot', entities TEXT NOT NULL DEFAULT '{}',
    topics TEXT NOT NULL DEFAULT '[]', project TEXT, highlights TEXT NOT NULL DEFAULT '[]',
    analysis_attempts INTEGER NOT NULL DEFAULT 0, analysis_retry_at INTEGER,
    created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
CREATE TABLE activity_events (
    id TEXT PRIMARY KEY, session_id TEXT NOT NULL, timestamp INTEGER NOT NULL, kind TEXT NOT NULL,
    app_name TEXT, data TEXT NOT NULL DEFAULT '{}', created_at INTEGER NOT NULL);
CREATE INDEX idx_activity_events_kind ON activity_events(kind);
CREATE TABLE activity_snapshots (
    id TEXT PRIMARY KEY, session_id TEXT NOT NULL, timestamp INTEGER NOT NULL, file_path TEXT NOT NULL,
    width INTEGER NOT NULL DEFAULT 0, height INTEGER NOT NULL DEFAULT 0, size_bytes INTEGER NOT NULL DEFAULT 0,
    trigger TEXT NOT NULL DEFAULT 'heartbeat', app_name TEXT, window_title TEXT, hash_hex TEXT, histogram TEXT, diff_pct REAL,
    storage_tier TEXT NOT NULL DEFAULT 'hot', created_at INTEGER NOT NULL);`;

const DAY = 24 * 60 * 60 * 1000;
const dirs: string[] = [];
afterEach(() => {
    vi.useRealTimers();
    for (const d of dirs.splice(0)) fs.rmSync(d, { recursive: true, force: true });
});

/** A database file, made with auto_vacuum NONE (as before it was the default) or INCREMENTAL. */
function openDb(autoVacuum: 'NONE' | 'INCREMENTAL') {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'activity-maint-'));
    dirs.push(dir);
    const file = path.join(dir, 'chat_threads.db');
    const db = new DatabaseSync(file);
    db.exec(`PRAGMA auto_vacuum = ${autoVacuum}`);
    db.exec(SCHEMA);
    const store = new (class extends ActivityStore {
        databasePath() {
            return file;
        }
    })(db);
    return { db, file, store };
}

function addEvents(db: any, from: number, n: number, kind: string, ts: number) {
    const ins = db.prepare('INSERT INTO activity_events (id, session_id, timestamp, kind, app_name, data, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)');
    const pad = 'x'.repeat(400);
    db.exec('BEGIN');
    for (let i = from; i < from + n; i++) ins.run(`e${i}`, 's1', ts + i, kind, 'Code', JSON.stringify({ key: 'a', pad }), ts + i);
    db.exec('COMMIT');
}

const kinds = (db: any) =>
    Object.fromEntries((db.prepare('SELECT kind, COUNT(*) AS n FROM activity_events GROUP BY kind').all() as any[]).map(r => [r.kind, r.n]));

const cfg = { ...DEFAULT_ROTATOR_CONFIG, eventPruneBatch: 1000, autoVacuumMigrateMinFreeBytes: 1024 * 1024 };

describe('ActivityRotator event retention (#620)', () => {
    it('deletes old clicks and keypresses in batches and keeps everything else', async () => {
        const { db, store } = openDb('INCREMENTAL');
        const now = Date.now();
        addEvents(db, 0, 2500, 'keypress', now - 30 * DAY);
        addEvents(db, 10_000, 1500, 'click', now - 20 * DAY);
        addEvents(db, 20_000, 300, 'keypress', now - DAY);
        addEvents(db, 30_000, 200, 'app_focus', now - 60 * DAY);
        const prune = vi.spyOn(store, 'pruneInputEvents');

        const r = await new ActivityRotator(store, cfg).maintainEvents(now);

        expect(r.eventsPruned).toBe(4000);
        expect(prune.mock.calls.every(([, limit]) => limit <= 1000)).toBe(true);
        expect(prune.mock.calls.length).toBeGreaterThanOrEqual(4);
        expect(kinds(db)).toEqual({ keypress: 300, app_focus: 200 });
        // INCREMENTAL: the freed pages go back to the file system.
        expect(r.migratedAutoVacuum).toBe(false);
        expect(r.pagesReclaimed).toBeGreaterThan(0);
        expect(store.pageStats().freelistPages).toBe(0);
    });

    it('stops at the per-pass cap and finishes on the next pass', async () => {
        const { db, store } = openDb('INCREMENTAL');
        const now = Date.now();
        addEvents(db, 0, 3000, 'click', now - 30 * DAY);
        const rotator = new ActivityRotator(store, { ...cfg, maxEventPrunePerPass: 2000 });
        expect((await rotator.maintainEvents(now)).eventsPruned).toBe(2000);
        expect((await rotator.maintainEvents(now)).eventsPruned).toBe(1000);
        expect(kinds(db)).toEqual({});
    });

    it('switches an old auto_vacuum=NONE database once, while idle, and the file shrinks', async () => {
        const { db, file, store } = openDb('NONE');
        const now = Date.now();
        addEvents(db, 0, 6000, 'keypress', now - 30 * DAY);
        addEvents(db, 10_000, 100, 'keypress', now);
        expect(store.pageStats().autoVacuum).toBe(0);
        const before = fs.statSync(file).size;

        const rotator = new ActivityRotator(store, cfg);
        const r = await rotator.maintainEvents(now);

        expect(r.eventsPruned).toBe(6000);
        expect(r.migratedAutoVacuum).toBe(true);
        const after = store.pageStats();
        expect(after.autoVacuum).toBe(2);
        expect(after.freelistPages).toBe(0);
        expect(fs.statSync(file).size).toBeLessThan(before / 4);
        expect(kinds(db)).toEqual({ keypress: 100 });
        // Once: the next pass finds it INCREMENTAL and runs no VACUUM.
        const vacuum = vi.spyOn(store, 'enableIncrementalAutoVacuum');
        expect((await rotator.maintainEvents(now)).migratedAutoVacuum).toBe(false);
        expect(vacuum).not.toHaveBeenCalled();
    });

    it('leaves a NONE database alone when little is free, or when the user is active', async () => {
        const { db, store } = openDb('NONE');
        const now = Date.now();
        addEvents(db, 0, 50, 'click', now - 30 * DAY);
        const vacuum = vi.spyOn(store, 'enableIncrementalAutoVacuum');
        const r = await new ActivityRotator(store, cfg).maintainEvents(now);
        expect(r.eventsPruned).toBe(50);
        expect(vacuum).not.toHaveBeenCalled();
        expect(store.pageStats().autoVacuum).toBe(0);

        addEvents(db, 100, 6000, 'click', now - 30 * DAY);
        const prune = vi.spyOn(store, 'pruneInputEvents');
        const busy = new ActivityRotator(store, cfg, undefined, () => false);
        expect(await busy.runOnce()).toEqual({ demoted: 0, deleted: 0, bytesFreed: 0, recompressed: 0 });
        expect(prune).not.toHaveBeenCalled();
        expect(vacuum).not.toHaveBeenCalled();
    });

    it('prunes orphan activity_ocr_fts rows in bounded batches and single-pass session delete', async () => {
        const { db, store } = openDb('INCREMENTAL');
        db.exec(`
            PRAGMA foreign_keys = ON;
            CREATE TABLE fts_metadata (key TEXT PRIMARY KEY, value TEXT);
            CREATE TABLE activity_ocr_frames (
                id TEXT PRIMARY KEY,
                snapshot_id TEXT NOT NULL,
                session_id TEXT NOT NULL,
                text TEXT NOT NULL,
                char_count INTEGER NOT NULL DEFAULT 0,
                token_count INTEGER NOT NULL DEFAULT 0,
                embedding BLOB,
                embedding_model TEXT,
                embedding_dim INTEGER,
                created_at INTEGER NOT NULL,
                FOREIGN KEY (snapshot_id) REFERENCES activity_snapshots(id) ON DELETE CASCADE,
                FOREIGN KEY (session_id) REFERENCES activity_sessions(id) ON DELETE CASCADE
            );
            CREATE INDEX idx_activity_ocr_frames_session ON activity_ocr_frames(session_id);
            CREATE VIRTUAL TABLE activity_ocr_fts USING fts5(frame_id UNINDEXED, text, tokenize='trigram');
            INSERT INTO fts_metadata VALUES ('ocr_fts_trigram', '1');
            INSERT INTO activity_sessions (id, started_at, created_at, updated_at) VALUES ('s1', 1, 1, 1), ('s2', 1, 1, 1);
            INSERT INTO activity_snapshots (id, session_id, timestamp, file_path, created_at)
            VALUES ('p1', 's1', 1, '', 1), ('p2', 's2', 1, '', 1), ('p-old', 's2', 1, '', 1);
        `);
        const insFrame = db.prepare('INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, created_at) VALUES (?, ?, ?, ?, 1)');
        const insFts = db.prepare('INSERT INTO activity_ocr_fts (frame_id, text) VALUES (?, ?)');
        for (let i = 0; i < 3; i++) {
            insFrame.run(`s1-${i}`, 'p1', 's1', `session one kubernetes ${i}`);
            insFts.run(`s1-${i}`, `session one kubernetes ${i}`);
        }
        insFrame.run('s2-live', 'p2', 's2', 'session two kubernetes live');
        insFts.run('s2-live', 'session two kubernetes live');
        for (let i = 0; i < 6; i++) {
            insFrame.run(`old-${i}`, 'p-old', 's2', `expired kubernetes snap ${i}`);
            insFts.run(`old-${i}`, `expired kubernetes snap ${i}`);
        }

        // Deleting s1 removes its OCR FTS rows immediately while keeping s2 intact.
        store.deleteSession('s1');
        expect((db.prepare("SELECT COUNT(*) AS n FROM activity_ocr_fts WHERE frame_id LIKE 's1-%'").get() as any).n).toBe(0);

        // Cascade-deleting snapshot p-old leaves 6 orphan FTS rows until idle maintenance runs.
        store.deleteSnapshot('p-old');
        expect((db.prepare('SELECT COUNT(*) AS n FROM activity_ocr_fts').get() as any).n).toBe(7);

        const rotator = new ActivityRotator(store, { ...cfg, ocrFtsPruneBatch: 2, maxOcrFtsPrunePerPass: 4 });
        expect((await rotator.maintainEvents(Date.now())).ocrFtsPruned).toBe(4);
        expect((await rotator.maintainEvents(Date.now())).ocrFtsPruned).toBe(2);
        expect((db.prepare('SELECT group_concat(frame_id) AS ids FROM activity_ocr_fts').get() as any).ids).toBe('s2-live');
        expect((db.prepare(`SELECT COUNT(*) AS n FROM activity_ocr_fts WHERE activity_ocr_fts MATCH '"kubernetes"'`).get() as any).n).toBe(1);
    });
});

describe('ActivityAnalyzer failed-session retry (#620)', () => {
    class Quick extends ActivityAnalyzer {
        protected pause() {
            return Promise.resolve();
        }
    }

    function setup(outcomes: Array<'failed' | 'analyzed' | 'throw'>) {
        const db = new DatabaseSync(':memory:');
        db.exec(SCHEMA);
        const store = new ActivityStore(db);
        const delegate = vi.fn(async (id: string) => {
            const o = outcomes.shift() ?? 'failed';
            if (o === 'throw') throw new Error('socket hang up');
            // As Go's processSession: it writes the status itself.
            store.setSessionAnalysis(id, o === 'failed' ? { status: 'failed', error: 'model 500' } : { status: 'analyzed', title: 't' });
            return o;
        });
        const analyzer = new Quick(store, DEFAULT_ANALYZER_CONFIG, () => false, delegate);
        const add = (id: string, status = 'pending', attempts = 0, retryAt: number | null = null) =>
            db
                .prepare(
                    `INSERT INTO activity_sessions (id, started_at, ended_at, duration_ms, event_count, snapshot_count, analysis_status,
                                                    analysis_attempts, analysis_retry_at, created_at, updated_at)
                     VALUES (?, ?, ?, 600000, 100, 10, ?, ?, ?, 1, 1)`
                )
                .run(id, Date.now() - 3600_000, Date.now() - 60_000, status, attempts, retryAt);
        const row = (id: string) => db.prepare('SELECT analysis_status AS status, analysis_attempts AS attempts, analysis_retry_at AS retryAt FROM activity_sessions WHERE id = ?').get(id);
        return { db, store, analyzer, delegate, add, row };
    }

    it('backs off exponentially, capped', () => {
        expect(retryDelayMs(1)).toBe(30 * 60_000);
        expect(retryDelayMs(2)).toBe(60 * 60_000);
        expect(retryDelayMs(3)).toBe(120 * 60_000);
        expect(retryDelayMs(10)).toBe(DAY);
    });

    it('retries a failed session when its backoff runs out, and gives up after maxRetries', async () => {
        vi.useFakeTimers({ toFake: ['Date'] });
        const t0 = new Date('2026-11-01T00:00:00Z').getTime();
        vi.setSystemTime(t0);
        const { analyzer, delegate, add, row } = setup([]);
        add('s1');

        await analyzer.runOnce();
        expect(delegate).toHaveBeenCalledTimes(1);
        expect(row('s1')).toEqual({ status: 'failed', attempts: 1, retryAt: t0 + 30 * 60_000 });

        // Not yet due.
        vi.setSystemTime(t0 + 29 * 60_000);
        await analyzer.runOnce();
        expect(delegate).toHaveBeenCalledTimes(1);

        let t = t0;
        for (let attempt = 2; attempt <= DEFAULT_ANALYZER_CONFIG.maxRetries; attempt++) {
            t = (row('s1') as any).retryAt;
            vi.setSystemTime(t);
            const r = await analyzer.runOnce();
            expect(r.retried).toBe(1);
            expect(row('s1')).toEqual({ status: 'failed', attempts: attempt, retryAt: t + retryDelayMs(attempt) });
        }
        // Out of retries: it stays failed, however long we wait.
        vi.setSystemTime(t + 10 * DAY);
        expect((await analyzer.runOnce()).retried).toBe(0);
        expect(delegate).toHaveBeenCalledTimes(DEFAULT_ANALYZER_CONFIG.maxRetries);
    });

    it('a session that failed before retries existed gets one now; success clears the budget', async () => {
        const { analyzer, add, row } = setup(['analyzed']);
        add('old', 'failed');
        const r = await analyzer.runOnce();
        expect(r.retried).toBe(1);
        expect(row('old')).toEqual({ status: 'analyzed', attempts: 0, retryAt: null });
    });

    // X: @AnderLu29 — a model that timed out on one session was sent the
    // next one 3s later, and the next: a cancelled request every ~30s.
    it('a failure ends the pass: the rest wait for the next one', async () => {
        const { analyzer, delegate, add, row } = setup(['failed', 'analyzed', 'analyzed']);
        add('a');
        add('b');
        add('old', 'failed', 1, Date.now() - 1000);
        const r = await analyzer.runOnce();
        expect(delegate).toHaveBeenCalledTimes(1);
        expect(r).toMatchObject({ processed: 1, failed: 1, retried: 0 });
        const pending = ['a', 'b'].filter(id => (row(id) as any).status === 'pending');
        expect(pending).toHaveLength(1);
        expect(row('old')).toMatchObject({ status: 'failed', attempts: 1 });

        // The next pass goes on where this one stopped.
        const r2 = await analyzer.runOnce();
        expect(r2).toMatchObject({ analyzed: 2, failed: 0, retried: 1 });
        expect((row(pending[0]) as any).status).toBe('analyzed');
    });

    it('a throw before any write still ends as failed and counted, not pending forever', async () => {
        const { analyzer, add, row } = setup(['throw']);
        add('s1');
        const r = await analyzer.runOnce();
        expect(r.failed).toBe(1);
        expect(row('s1')).toMatchObject({ status: 'failed', attempts: 1 });
    });

    it('re-analyze by hand starts the budget over, one session or every failed one', async () => {
        const { analyzer, delegate, add, row } = setup(['failed']);
        add('spent', 'failed', 5, Date.now() - 1000);
        add('also', 'failed', 3, Date.now() + DAY);
        add('fine', 'analyzed');

        expect(await analyzer.analyzeSession('spent')).toBe('failed');
        expect(row('spent')).toMatchObject({ status: 'failed', attempts: 1 });

        const runOnce = vi.spyOn(analyzer, 'runOnce').mockResolvedValue({} as any);
        expect(analyzer.retryFailed()).toBe(2);
        expect(runOnce).toHaveBeenCalledTimes(1);
        expect(row('spent')).toEqual({ status: 'pending', attempts: 0, retryAt: null });
        expect(row('also')).toEqual({ status: 'pending', attempts: 0, retryAt: null });
        expect(row('fine')).toMatchObject({ status: 'analyzed' });
        expect(delegate).toHaveBeenCalledTimes(1);
    });
});

describe('Wave-5 activity store, rotator & embedder cache', () => {
    it('prunes orphan activity_ocr_frames + FTS rows and stale turn_contexts while honoring ALMA_NO_TURN_CONTEXT_PRUNE', async () => {
        const db = new DatabaseSync(':memory:');
        db.exec(`
            CREATE TABLE activity_events (id TEXT PRIMARY KEY, session_id TEXT, timestamp INTEGER, kind TEXT);
            CREATE TABLE activity_sessions (id TEXT PRIMARY KEY, started_at INTEGER, ended_at INTEGER, duration_ms INTEGER, trigger_kind TEXT DEFAULT 'idle', app_names TEXT DEFAULT '[]', event_count INTEGER DEFAULT 0, snapshot_count INTEGER DEFAULT 0, total_bytes INTEGER DEFAULT 0, analysis_status TEXT DEFAULT 'pending', storage_tier TEXT DEFAULT 'hot', created_at INTEGER DEFAULT 1, updated_at INTEGER DEFAULT 1);
            CREATE INDEX idx_activity_sessions_id_lower ON activity_sessions(LOWER(id));
            CREATE TABLE activity_snapshots (id TEXT PRIMARY KEY);
            CREATE TABLE activity_ocr_frames (id TEXT PRIMARY KEY, snapshot_id TEXT, session_id TEXT, text TEXT, char_count INTEGER DEFAULT 0, token_count INTEGER DEFAULT 0, embedding BLOB, embedding_model TEXT, embedding_dim INTEGER, created_at INTEGER);
            CREATE VIRTUAL TABLE activity_ocr_fts USING fts5(frame_id UNINDEXED, text, tokenize='trigram');
            CREATE TABLE fts_metadata (key TEXT PRIMARY KEY, value TEXT);
            INSERT INTO fts_metadata VALUES ('ocr_fts_trigram', '1');
            CREATE TABLE chat_threads (id TEXT PRIMARY KEY, updated_at TEXT);
            CREATE TABLE turn_contexts (message_id TEXT PRIMARY KEY, thread_id TEXT, memory TEXT, dynamic TEXT, created_at TEXT);
        `);
        db.exec(`
            INSERT INTO activity_sessions (id, started_at) VALUES ('sess_abc123def', 1);
            INSERT INTO activity_snapshots VALUES ('snap-live');
            INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, created_at) VALUES
                ('f-live', 'snap-live', 'sess_abc123def', 'live frame', 1),
                ('f-orphan', 'snap-gone', 'sess_abc123def', 'orphan frame', 1);
            INSERT INTO activity_ocr_fts (frame_id, text) VALUES ('f-live', 'live frame'), ('f-orphan', 'orphan frame');
            INSERT INTO chat_threads VALUES ('t-fresh', '2026-12-01T00:00:00.000Z'), ('t-stale', '2026-11-01T00:00:00.000Z');
            INSERT INTO turn_contexts VALUES
                ('m-fresh', 't-fresh', 'mem', 'dyn', '2026-12-01T00:00:00.000Z'),
                ('m-stale', 't-stale', 'mem', 'dyn', '2026-11-01T00:00:00.000Z'),
                ('m-orphan', 't-gone', 'mem', 'dyn', '2026-12-06T00:00:00.000Z');
        `);
        const store = new ActivityStore(db as any);
        expect(store.getSession('SESS_ABC1')?.id).toBe('sess_abc123def');
        expect(store.getSession('sess_ab_1')?.id).toBe('sess_abc123def');

        const rotator = new ActivityRotator(store, { ...DEFAULT_ROTATOR_CONFIG, autoVacuumMigrateMinFreeBytes: 1e12 }, undefined, () => true);
        const now = Date.parse('2026-12-07T12:00:00.000Z');
        process.env.ALMA_NO_TURN_CONTEXT_PRUNE = '1';
        try {
            const r1 = await rotator.maintainEvents(now);
            expect(r1.ocrFramesPruned).toBe(1);
            expect(r1.ocrFtsPruned).toBe(1);
            expect(r1.turnContextsPruned).toBe(0);
        } finally {
            delete process.env.ALMA_NO_TURN_CONTEXT_PRUNE;
        }
        const r2 = await rotator.maintainEvents(now);
        expect(r2.turnContextsPruned).toBe(2);
        expect((db.prepare('SELECT COUNT(*) AS c FROM turn_contexts').get() as any).c).toBe(1);
        db.close();
    });

    it('ActivityEmbedder normalized cache reuses matrix, filters sinceMs, invalidates on update, and matches uncached results', async () => {
        const { ActivityEmbedder } = await import('./activityEmbedder');
        const db = new DatabaseSync(':memory:');
        db.exec(`
            CREATE TABLE activity_ocr_frames (id TEXT PRIMARY KEY, snapshot_id TEXT, session_id TEXT, text TEXT, char_count INTEGER DEFAULT 0, token_count INTEGER DEFAULT 0, embedding BLOB, embedding_model TEXT, embedding_dim INTEGER, created_at INTEGER);
        `);
        const store = new ActivityStore(db as any);
        const insert = db.prepare('INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, created_at) VALUES (?, ?, ?, ?, ?)');
        insert.run('f1', 'p1', 's1', 'kubernetes rollout', 100);
        insert.run('f2', 'p2', 's1', 'sqlite fts5 index', 200);
        insert.run('f3', 'p3', 's1', 'zzzz unrelated', 300);

        const prevFake = process.env.ALMA_TEST_LOCAL_EMBEDDING;
        process.env.ALMA_TEST_LOCAL_EMBEDDING = 'fake';
        try {
            const embedder = new ActivityEmbedder(store);
            await embedder.runOnce();
            const listSpy = vi.spyOn(store, 'listOcrEmbeddingsForSearch');

            const first = await embedder.search('kubernetes', 2);
            const second = await embedder.search('kubernetes', 2);
            expect(listSpy).toHaveBeenCalledTimes(1); // second search reused flat cache
            expect(first.map(r => r.frame.id)).toEqual(second.map(r => r.frame.id));

            // sinceMs filters strictly to created_at >= 200 without rebuilding cache
            const recent = await embedder.search('kubernetes', 5, 200);
            expect(listSpy).toHaveBeenCalledTimes(1);
            expect(recent.every(r => r.frame.createdAt >= 200)).toBe(true);

            // In-place embedding update bumps revision and invalidates cache
            const boost = new Float32Array(16).fill(0);
            for (const ch of 'kubernetes') boost[ch.charCodeAt(0) % 16] += 1;
            store.updateOcrEmbedding('f3', boost, 'multilingual-e5-small');
            const afterUpdate = await embedder.search('kubernetes', 1);
            expect(listSpy).toHaveBeenCalledTimes(2);
            expect(afterUpdate[0].frame.id).toBe('f3');

            // Uncached fallback matches cached top-K ranking & scores
            process.env.ALMA_NO_OCR_EMBED_CACHE = '1';
            const uncached = await embedder.search('kubernetes', 3);
            delete process.env.ALMA_NO_OCR_EMBED_CACHE;
            const cached = await embedder.search('kubernetes', 3);
            expect(cached.map(r => r.frame.id)).toEqual(uncached.map(r => r.frame.id));
            for (let i = 0; i < cached.length; i++) {
                expect(cached[i].score).toBeCloseTo(uncached[i].score, 5);
            }
            embedder.stop();
        } finally {
            delete process.env.ALMA_NO_OCR_EMBED_CACHE;
            if (prevFake === undefined) delete process.env.ALMA_TEST_LOCAL_EMBEDDING;
            else process.env.ALMA_TEST_LOCAL_EMBEDDING = prevFake;
            db.close();
        }
    });

    it('creates covering index idx_activity_events_session_kind_ts and caches closed-session perAppDurations', () => {
        const { db, store } = openDb('INCREMENTAL');
        store.ensureEventPruneIndex();
        const now = Date.now();
        db.prepare(
            `INSERT INTO activity_sessions (id, started_at, ended_at, duration_ms, app_names, event_count, created_at, updated_at)
             VALUES ('s-closed', ?, ?, 600000, '["Code","Safari"]', 2, 1, 10)`
        ).run(now - 600_000, now);
        db.prepare(
            `INSERT INTO activity_events (id, session_id, timestamp, kind, app_name, data, created_at)
             VALUES ('ef1', 's-closed', ?, 'app_focus', 'Code', '{}', 1),
                    ('ef2', 's-closed', ?, 'app_focus', 'Safari', '{}', 2)`
        ).run(now - 500_000, now - 200_000);

        const plan = db
            .prepare(
                `EXPLAIN QUERY PLAN SELECT timestamp, app_name FROM activity_events WHERE session_id = ? AND kind = 'app_focus' ORDER BY timestamp ASC`
            )
            .all('s-closed') as Array<{ detail: string }>;
        expect(plan.some(r => r.detail.includes('COVERING INDEX idx_activity_events_session_kind_ts'))).toBe(true);

        const first = store.perAppDurationsForSession('s-closed');
        expect(first.get('Code')).toBe(400_000);
        expect(first.get('Safari')).toBe(200_000);

        // Delete events behind the cache while updated_at stays unchanged: closed-session cache serves O(1) hit.
        db.prepare(`DELETE FROM activity_events WHERE session_id = 's-closed'`).run();
        const cached = store.perAppDurationsForSession('s-closed');
        expect(cached.get('Code')).toBe(400_000);
        expect(cached.get('Safari')).toBe(200_000);

        // Bumping updated_at invalidates the fingerprint and recomputes.
        db.prepare(`UPDATE activity_sessions SET updated_at = 20 WHERE id = 's-closed'`).run();
        const recomputed = store.perAppDurationsForSession('s-closed');
        expect(recomputed.get('Code')).toBe(300_000);
        expect(recomputed.get('Safari')).toBe(300_000);
        db.close();
    });
});
