import { createRequire } from 'module';
import { describe, expect, it, vi } from 'vitest';

vi.mock('../tool-model', () => ({ getEffectiveToolModel: () => null }));
vi.mock('../ai-model', () => ({ getAIModelByProviderId: async () => null }));
import { ActivityStore } from './activityStore';
import { __testables, generateActivityReport } from './activityReport';

// node:sqlite (Node 22+) stands in for better-sqlite3, which is built for Electron.
const { DatabaseSync } = createRequire(import.meta.url)('node:sqlite') as { DatabaseSync: new (path: string) => any };

function seed() {
    const db = new DatabaseSync(':memory:');
    db.exec(`CREATE TABLE activity_events (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, timestamp INTEGER NOT NULL, kind TEXT NOT NULL,
                                           app_name TEXT, data TEXT NOT NULL DEFAULT '{}', created_at INTEGER NOT NULL);
             CREATE TABLE activity_summaries (id TEXT PRIMARY KEY, kind TEXT NOT NULL, date_key TEXT NOT NULL, summary TEXT,
                                              stats TEXT NOT NULL DEFAULT '{}', model TEXT, is_partial INTEGER NOT NULL DEFAULT 1,
                                              created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, UNIQUE(kind, date_key));`);
    return { db, store: new ActivityStore(db) };
}

function addEvent(db: any, n: number, kind: string, data: Record<string, unknown>) {
    db.prepare('INSERT INTO activity_events (id, session_id, timestamp, kind, app_name, data, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)').run(
        `e${n}`,
        's1',
        n,
        kind,
        'Chrome',
        JSON.stringify(data),
        n
    );
}

describe('activity events by kind (#475)', () => {
    it('finds visits and titles that come after hundreds of other events', () => {
        const { db, store } = seed();
        let n = 0;
        for (; n < 600; n++) addEvent(db, n, 'app_focus', {});
        addEvent(db, n++, 'browser_visit', { url: 'https://github.com/yetone/alma/pull/1', title: 'PR 1' });
        addEvent(db, n++, 'window_title', { title: 'alma — main.go' });

        expect(store.listEvents('s1', 200).some(e => e.kind === 'browser_visit')).toBe(false);
        expect(store.listEventsByKind('s1', ['browser_visit', 'window_title']).map(e => e.kind)).toEqual(['browser_visit', 'window_title']);

        store.listOcrForSession = () => []; // no OCR table here
        const enriched = __testables.enrichSession(store, { id: 's1' } as any);
        expect(enriched.browserVisits).toEqual([{ url: 'https://github.com/yetone/alma/pull/1', title: 'PR 1' }]);
        expect(enriched.windowTitles).toEqual(['alma — main.go']);
    });
});

describe('journal report cache (#475)', () => {
    const dateKey = '2026-01-02';
    const put = (store: ActivityStore, kind: 'daily' | 'daily_report', stats: Record<string, unknown>) =>
        store.upsertSummary({ kind, dateKey, summary: null, stats, isPartial: false });

    it('is its own kind, so the daily stats summary cannot overwrite it', async () => {
        const { store } = seed();
        put(store, 'daily_report', { report: '# new', reportGeneratedAt: 1 });
        put(store, 'daily', { totalActiveMinutes: 5 }); // the stats summary for the same day
        expect((await generateActivityReport(store, { dateKey })).markdown).toBe('# new');
    });

    it("still reads a report written into the old 'daily' row", async () => {
        const { store } = seed();
        put(store, 'daily', { report: '# old', reportGeneratedAt: 1 });
        expect((await generateActivityReport(store, { dateKey })).markdown).toBe('# old');
    });
});
