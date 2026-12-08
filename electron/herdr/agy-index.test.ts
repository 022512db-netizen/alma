import fs from 'fs';
import os from 'os';
import path from 'path';
import Database from 'better-sqlite3';
import { afterEach, describe, expect, it } from 'vitest';
import { agyIndexEntry } from './agy-session';

const ID = '5b0f3c1e-2d4a-4c8e-9f10-0a1b2c3d4e5f';
const dirs: string[] = [];
afterEach(() => {
    for (const d of dirs.splice(0)) fs.rmSync(d, { recursive: true, force: true });
});

function root(index: { count: number; at: string }, meta?: { NumSteps: number; UpdatedAt: string }): string {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'agy-index-'));
    dirs.push(dir);
    fs.mkdirSync(path.join(dir, 'brain', ID, '.system_generated', 'logs'), { recursive: true });
    const db = new Database(path.join(dir, 'conversation_summaries.db'));
    db.exec('CREATE TABLE conversation_summaries (conversation_id text PRIMARY KEY, step_count integer, last_modified_time text)');
    db.prepare('INSERT INTO conversation_summaries VALUES (?, ?, ?)').run(ID, index.count, index.at);
    db.close();
    if (meta) {
        fs.mkdirSync(path.join(dir, 'cache'));
        fs.writeFileSync(path.join(dir, 'cache', 'conversation_metadata.json'), JSON.stringify({ conversations: { [ID]: { summary: { ID, ...meta } } } }));
    }
    return path.join(dir, 'brain', ID, '.system_generated', 'logs', 'transcript.jsonl');
}

// conversation_summaries.db can lag hours behind agy: its stale count read as
// a rewind and cut a 221-step conversation at step 102 (Discord: xiangri1124).
describe('agyIndexEntry', () => {
    it('takes conversation_metadata.json when it changed after the index', () => {
        const t = root({ count: 102, at: '2026-12-08 04:00:00.000000+00:00' }, { NumSteps: 221, UpdatedAt: '2026-12-08T09:00:00.000000Z' });
        expect(agyIndexEntry(t)).toEqual({ count: 221, at: Date.parse('2026-12-08T09:00:00.000Z') });
    });

    it('keeps the index when it changed last, as a /rewind does', () => {
        const t = root({ count: 6, at: '2026-12-08 09:05:00.000000+00:00' }, { NumSteps: 13, UpdatedAt: '2026-12-08T09:00:00.000000Z' });
        expect(agyIndexEntry(t)).toEqual({ count: 6, at: Date.parse('2026-12-08T09:05:00.000Z') });
    });

    it('reads the index alone without the metadata file', () => {
        const t = root({ count: 8, at: '2026-12-08 09:05:00.000000+00:00' });
        expect(agyIndexEntry(t)?.count).toBe(8);
    });
});
