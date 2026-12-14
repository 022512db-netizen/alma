import Database from 'better-sqlite3';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, describe, expect, it } from 'vitest';
import { agySessionTitle } from './agy-session';
import { piSessionTitle } from './pi-session';

const dirs: string[] = [];
function tmp(): string {
    const d = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-session-title-'));
    dirs.push(d);
    return d;
}

afterEach(() => {
    for (const d of dirs.splice(0)) fs.rmSync(d, { recursive: true, force: true });
});

describe('agySessionTitle', () => {
    it('reads titles from conversation_summaries.db and conversation_metadata.json, preferring the newer timestamp', () => {
        const root = tmp();
        const dbPath = path.join(root, 'conversation_summaries.db');
        const db = new Database(dbPath);
        db.exec(`CREATE TABLE conversation_summaries (
            conversation_id TEXT PRIMARY KEY,
            title TEXT,
            workspace_uris TEXT,
            step_count INTEGER,
            last_modified_time TEXT
        )`);
        const id1 = '427f323a-977b-4b49-8d2f-587c294bbb71';
        const id2 = '10c06ae6-f7bc-42b5-a4c6-c45a7ec0649e';
        const id3 = '59126241-cd45-49e5-8d5a-eb7c103f8584';
        db.prepare('INSERT INTO conversation_summaries VALUES (?, ?, ?, ?, ?)').run(
            id1,
            'Discord Bug Polling And Fixing',
            '[]',
            5,
            '2026-12-14 09:12:55+00:00'
        );
        db.prepare('INSERT INTO conversation_summaries VALUES (?, ?, ?, ?, ?)').run(id2, 'Old DB Title', '[]', 2, '2026-12-14 08:00:00+00:00');
        db.close();

        expect(agySessionTitle(id1, [root])).toBe('Discord Bug Polling And Fixing');
        expect(agySessionTitle('not-a-uuid', [root])).toBeNull();
        expect(agySessionTitle(id3, [root])).toBeNull();

        fs.mkdirSync(path.join(root, 'cache'), { recursive: true });
        fs.writeFileSync(
            path.join(root, 'cache', 'conversation_metadata.json'),
            JSON.stringify({
                conversations: {
                    [id1]: { summary: { Title: 'Stale Meta Title', UpdatedAt: '2026-12-14T07:00:00Z' } },
                    [id2]: { summary: { Title: 'Newer Meta Title', UpdatedAt: '2026-12-14T10:00:00Z' } },
                    [id3]: { summary: { Title: 'Fresh Meta Only', UpdatedAt: '2026-12-14T11:00:00Z' } },
                },
            })
        );

        expect(agySessionTitle(id1, [root])).toBe('Discord Bug Polling And Fixing');
        expect(agySessionTitle(id2, [root])).toBe('Newer Meta Title');
        expect(agySessionTitle(id3, [root])).toBe('Fresh Meta Only');
    });
});

describe('piSessionTitle', () => {
    it('reads line-0 title, latest title_change, and pi session_info name', () => {
        const dir = tmp();
        const ompFile = path.join(dir, '2026-12-14T14-12-58-590Z_01a274e6-485e-7236-930c-577585f86208.jsonl');
        fs.writeFileSync(
            ompFile,
            [
                JSON.stringify({ type: 'title', title: '💬 DISC: Initial' }),
                JSON.stringify({ type: 'session', id: '01a274e6-485e-7236-930c-577585f86208' }),
                JSON.stringify({ type: 'title_change', title: '💬 DISC: 轮询 Discord', source: 'auto' }),
                JSON.stringify({ type: 'title_change', title: '💬 DISC: Poll Discord and fix user bugs', source: 'manual' }),
            ].join('\n') + '\n'
        );
        expect(piSessionTitle(ompFile)).toBe('💬 DISC: Poll Discord and fix user bugs');

        fs.appendFileSync(ompFile, JSON.stringify({ type: 'title_change', title: '📡 MONIT: Renamed', source: 'manual' }) + '\n');
        expect(piSessionTitle(ompFile)).toBe('📡 MONIT: Renamed');

        const untitled = path.join(dir, 'untitled.jsonl');
        fs.writeFileSync(untitled, `${JSON.stringify({ type: 'title', title: '' })}\n${JSON.stringify({ type: 'session', id: 'u1' })}\n`);
        expect(piSessionTitle(untitled)).toBeNull();

        const piFile = path.join(dir, 'pi.jsonl');
        fs.writeFileSync(piFile, `${JSON.stringify({ type: 'session', id: 'p1' })}\n${JSON.stringify({ type: 'session_info', name: 'Fix login flow' })}\n`);
        expect(piSessionTitle(piFile)).toBe('Fix login flow');
    });
});
